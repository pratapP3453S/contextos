package compiler

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/parser"
	"github.com/pratapP3453S/contextos/internal/store"
)

func TestTokens(t *testing.T) {
	e := CountTokens("hello world")
	if e.Tokens <= 0 {
		t.Fatalf("tokens = %d", e.Tokens)
	}
	if CountTokens("").Tokens != 0 {
		t.Fatal("empty string should be 0 tokens")
	}
}

func TestPackGreedyBudgetAndSignature(t *testing.T) {
	var items []ContextCandidate
	for i := 0; i < 10; i++ {
		items = append(items, ContextCandidate{
			DisplayRef: "big" + string(rune('a'+i)),
			FullText:   strings.Repeat("x", 4000),
			FullTokens: 1000,
			SigTokens:  10,
			Priority:   50,
		})
		_ = i
	}
	packed, used := PackGreedy(items, 500)
	if used > 500 {
		t.Fatalf("used %d exceeds budget 500", used)
	}
	for _, p := range packed {
		if p.IncludeMode == "full" {
			t.Fatalf("huge item should not fit full: %+v", p)
		}
	}

	// Prune to signature when only 100 tokens remain.
	packed, used = PackGreedy([]ContextCandidate{
		{DisplayRef: "a", FullText: "full", FullTokens: 400, SignatureText: "sig", SigTokens: 60, Priority: 10},
	}, 100)
	if len(packed) != 1 || packed[0].IncludeMode != "signature" || used > 100 {
		t.Fatalf("signature prune failed: %+v used=%d", packed, used)
	}

	// Priority 100 beats 50.
	packed, _ = PackGreedy([]ContextCandidate{
		{DisplayRef: "target", FullTokens: 50, SigTokens: 0, Priority: 100},
		{DisplayRef: "distant", FullTokens: 50, SigTokens: 0, Priority: 30},
	}, 60) // reserve 6 -> remaining 54 -> only target fits
	if len(packed) != 1 || packed[0].Candidate.DisplayRef != "target" {
		t.Fatalf("priority ordering failed: %+v", packed)
	}
}

func TestBuildContextIntegration(t *testing.T) {
	repo := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(repo, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("types/types.go", "package types\n\n// User is a customer.\ntype User struct {\n\tName string\n}\n")
	write("service.go", "package main\n\nimport \"demo/types\"\n\n// GetUserID returns the id.\nfunc GetUserID(u types.User) string {\n\tvar result string\n\tresult = u.Name\n\treturn result\n}\n")
	write("routes.go", "package main\n\nimport \"fmt\"\n\nfunc Handle() {\n\tfmt.Println(GetUserID(types.User{}))\n}\n")

	db, err := store.Open(filepath.Join(repo, ".cos", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	branchID, _ := db.UpsertBranch(ctx, "main", "UNBORN", true)
	cfg := config.Default()
	if _, err := parser.SyncRepo(ctx, db, repo, branchID, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ResolveEdges(ctx, branchID); err != nil {
		t.Fatal(err)
	}

	res, err := BuildContext(ctx, db, repo, branchID, "how does GetUserID work", 8000)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Prompt, "GetUserID") {
		t.Fatalf("prompt missing target symbol:\n%s", res.Prompt)
	}
	if res.UsedTokens > res.Budget {
		t.Fatalf("used %d > budget %d", res.UsedTokens, res.Budget)
	}
	// Budget very small must still hold.
	small, err := BuildContext(ctx, db, repo, branchID, "GetUserID", 300)
	if err != nil {
		t.Fatal(err)
	}
	if small.UsedTokens > small.Budget {
		t.Fatalf("small used %d > budget %d", small.UsedTokens, small.Budget)
	}

	// Dependency (types/types.go) should appear before caller (routes.go) in the prompt.
	idxTypes := strings.Index(res.Prompt, "types/types.go")
	idxRoutes := strings.Index(res.Prompt, "routes.go")
	if idxTypes >= 0 && idxRoutes >= 0 && idxTypes > idxRoutes {
		t.Fatalf("dependency placed after caller:\n%s", res.Prompt)
	}
	if res.BaselineTokens <= 0 {
		t.Fatalf("baseline tokens = %d", res.BaselineTokens)
	}
	if res.TouchedFiles <= 0 {
		t.Fatalf("expected TouchedFiles > 0, got %d", res.TouchedFiles)
	}
	if res.RepoBaselineTokens < res.BaselineTokens {
		t.Fatalf("repo baseline %d < touched baseline %d", res.RepoBaselineTokens, res.BaselineTokens)
	}
	if got := FormatSavings(8000, 48000, 5, 83.3); !strings.Contains(got, "48.0k est.") || !strings.Contains(got, "5 core") || !strings.Contains(got, "83% smaller") {
		t.Fatalf("unexpected FormatSavings output: %q", got)
	}
	if got := FormatSavings(500, 400, 2, 0); strings.Contains(got, "smaller") {
		t.Fatalf("expected no fake savings when used >= baseline: %q", got)
	}
}

func TestBuildContextNoMatchDoesNotAddRandomFiles(t *testing.T) {
	repo := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("alpha.go", "package main\nfunc AlphaFunc() string { return \"alpha\" }\n")
	write("beta.go", "package main\nfunc BetaFunc() string { return \"beta\" }\n")
	write(".cos/wiki/NOW.md", "# Now\n- Focus: NOMATCH_BRIEFING_SENTINEL\n")

	db, err := store.Open(filepath.Join(repo, ".cos", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	branchID, _ := db.UpsertBranch(ctx, "main", "UNBORN", true)
	if _, err := parser.SyncRepo(ctx, db, repo, branchID, config.Default()); err != nil {
		t.Fatal(err)
	}

	const missQuery = "zzzNoSuchSymbolOrTerm98765"
	for _, tc := range []struct {
		name string
		run  func() (BuildResult, error)
		want string
	}{
		{"full", func() (BuildResult, error) { return BuildContext(ctx, db, repo, branchID, missQuery, 8000) }, "no matching indexed code context"},
		{"map", func() (BuildResult, error) { return BuildContextMap(ctx, db, repo, branchID, missQuery, 8000) }, "no matching indexed code map entries"},
	} {
		res, err := tc.run()
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if len(res.Anchors) != 0 || len(res.GrepHits) != 0 || res.TouchedFiles != 0 || res.SavedPercent != 0 {
			t.Fatalf("%s: expected clean zero-match result, got anchors=%v grep=%v touched=%d saved=%.1f",
				tc.name, res.Anchors, res.GrepHits, res.TouchedFiles, res.SavedPercent)
		}
		for _, p := range res.Packed {
			if p.Candidate.ItemKind != "briefing" {
				t.Fatalf("%s: unexpected non-briefing item packed on miss: %+v", tc.name, p.Candidate)
			}
		}
		if !strings.Contains(res.Prompt, tc.want) || !strings.Contains(res.Prompt, "NOMATCH_BRIEFING_SENTINEL") {
			t.Fatalf("%s: prompt missing zero-match explanation or briefing:\n%s", tc.name, res.Prompt)
		}
		if strings.Contains(res.Prompt, "AlphaFunc") || strings.Contains(res.Prompt, "BetaFunc") {
			t.Fatalf("%s: leaked unrelated files on zero match:\n%s", tc.name, res.Prompt)
		}
	}
}

func TestExtractKeywordsDropsConversationalFillers(t *testing.T) {
	got := ExtractKeywords("can you please explain me very shortly about how the notifications in fablab working? like how it is triggering")
	want := []string{"notifications", "fablab", "triggering"}
	if len(got) != len(want) {
		t.Fatalf("ExtractKeywords = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ExtractKeywords[%d] = %q, want %q (all=%v)", i, got[i], want[i], got)
		}
	}
}

func TestFollowUpSearchQueryCarriesPriorTopic(t *testing.T) {
	prior := []string{"can you please explain me very shortly about how the notifications in fablab working?"}
	got := FollowUpSearchQuery("but how it is triggering?", prior)
	if !strings.Contains(got, "notifications") || !strings.Contains(got, "triggering") {
		t.Fatalf("expected prior topic carried into follow-up query, got %q", got)
	}

	// Self-contained query with >= 3 domain keywords stays untouched.
	self := "refactor invoice pdf generator tax calculation"
	if gotSelf := FollowUpSearchQuery(self, prior); gotSelf != self {
		t.Fatalf("expected self-contained query untouched, got %q", gotSelf)
	}
}

func TestConversationStateFollowUpAnchoring(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "auth.go"), []byte("package auth\n\nfunc AuthFunc(s string) bool { return s != \"\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(repo, ".cos", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	branchID, err := db.UpsertBranch(ctx, "main", "sha1", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReplaceParsedFile(ctx, branchID, store.ParsedFileRecord{
		Path: "auth.go", Language: "go", ContentHash: "h1", SizeBytes: 60, TokenCount: 15, IndexedAt: 1,
		Symbols: []store.ParsedSymbolRecord{{
			LocalIdx: 0, ParentLocalIdx: -1, Name: "AuthFunc", QualifiedName: "auth.AuthFunc",
			Kind: "function", Signature: "func AuthFunc(s string) bool", StartLine: 3, EndLine: 3,
			SigTokens: 8, BodyTokens: 15, BodyHash: "b1",
		}},
	}); err != nil {
		t.Fatal(err)
	}
	opts := BuildOptions{SessionID: "web:chatgpt.com:/c/test-123"}

	// Turn 1: explicit topic touches AuthFunc / auth.go.
	r1, err := BuildContextWithOptions(ctx, db, repo, branchID, "how does AuthFunc validate?", 4000, false, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r1.Prompt, "AuthFunc") {
		t.Fatalf("turn 1 missing AuthFunc:\n%s", r1.Prompt)
	}
	st, ok, err := db.GetConversationState(ctx, opts.SessionID)
	if err != nil || !ok || len(st.ActiveFiles) == 0 {
		t.Fatalf("expected conversation_state persisted after turn 1, ok=%v st=%+v err=%v", ok, st, err)
	}

	// Turn 2: vague follow-up repeating ZERO keywords from turn 1 must still stay anchored!
	r2, err := BuildContextWithOptions(ctx, db, repo, branchID, "but when is it triggered?", 4000, false, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r2.Prompt, "auth.go") && !strings.Contains(r2.Prompt, "AuthFunc") {
		t.Fatalf("turn 2 lost per-chat working memory on follow-up:\n%s", r2.Prompt)
	}
	st2, _, _ := db.GetConversationState(ctx, opts.SessionID)
	if st2.Topic != st.Topic {
		t.Fatalf("expected follow-up to preserve topic %q, got %q", st.Topic, st2.Topic)
	}
}
