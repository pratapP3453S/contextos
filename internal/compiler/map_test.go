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

func TestBuildContextMapOmitsRawBodiesAndKeepsBriefing(t *testing.T) {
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
	// Large bodies with body-only sentinels that never appear in signatures.
	bodyFiller := strings.Repeat("\t// padding line to grow raw body size for baseline comparison\n", 80)
	write("types/types.go", "package types\n\n// User is a customer.\ntype User struct {\n\tName string\n\tEmail string\n}\n")
	write("service.go", "package main\n\nimport \"demo/types\"\n\n// GetUserID returns the id.\nfunc GetUserID(u types.User) string {\n\tsecretAlpha := \"BODY_ONLY_SENTINEL_ALPHA\"\n\t_ = secretAlpha\n"+bodyFiller+"\treturn u.Name\n}\n")
	write("routes.go", "package main\n\nimport \"fmt\"\n\nfunc Handle() string {\n\treturn fmt.Sprintf(\"%s\", GetUserID(types.User{})) // BODY_ONLY_SENTINEL_ROUTE\n}\n")
	write(".cos/wiki/index.md", "<!-- cos:generated -->\n# ContextOS Wiki Index\n\n- [service.go](modules/service.md) — MAP_INDEX_SENTINEL service module\n")
	write(".cos/wiki/NOW.md", "# Now\nNOW_MAP_SENTINEL current focus\n")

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
	if _, err := db.ResolveEdges(ctx, branchID); err != nil {
		t.Fatal(err)
	}

	// Control: full BuildContext (CLI path) still packs raw bodies.
	full, err := BuildContext(ctx, db, repo, branchID, "how does GetUserID work", 8000)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(full.Prompt, "BODY_ONLY_SENTINEL_ALPHA") || !strings.Contains(full.Prompt, "## Context") {
		t.Fatalf("full BuildContext lost raw code packing:\n%s", full.Prompt[:min(600, len(full.Prompt))])
	}

	for _, budget := range []int{8000, 1200, 600} {
		res, err := BuildContextMap(ctx, db, repo, branchID, "how does GetUserID work", budget)
		if err != nil {
			t.Fatalf("budget %d: %v", budget, err)
		}
		actualTok := CountTokens(res.Prompt).Tokens
		if res.UsedTokens != actualTok {
			t.Fatalf("budget %d: UsedTokens (%d) != actual prompt tokens (%d)", budget, res.UsedTokens, actualTok)
		}
		if res.UsedTokens > res.Budget || actualTok > budget {
			t.Fatalf("budget %d exceeded: used=%d budget=%d", budget, res.UsedTokens, budget)
		}
		for _, want := range []string{
			"## Task", "## Project Briefing", "MAP_INDEX_SENTINEL", "NOW_MAP_SENTINEL",
			"## Code Map", "GetUserID", "(anchor)", "## Next Step",
		} {
			if !strings.Contains(res.Prompt, want) {
				t.Fatalf("budget %d map prompt missing %q:\n%s", budget, want, res.Prompt)
			}
		}
		for _, banned := range []string{"BODY_ONLY_SENTINEL_ALPHA", "BODY_ONLY_SENTINEL_ROUTE", "padding line to grow raw body", "return u.Name"} {
			if strings.Contains(res.Prompt, banned) {
				t.Fatalf("budget %d map prompt leaked raw body content %q:\n%s", budget, banned, res.Prompt)
			}
		}
	}

	// At normal budget: topo order, line refs and honest savings.
	res, err := BuildContextMap(ctx, db, repo, branchID, "how does GetUserID work", 8000)
	if err != nil {
		t.Fatal(err)
	}
	codeMapIdx := strings.Index(res.Prompt, "## Code Map")
	codeSection := res.Prompt[codeMapIdx:]
	idxTypes := strings.Index(codeSection, "types/types.go")
	idxRoutes := strings.Index(codeSection, "routes.go")
	if idxTypes < 0 || idxRoutes < 0 || idxTypes > idxRoutes {
		t.Fatalf("map code section missing or mis-ordered dependency/caller (types=%d routes=%d):\n%s", idxTypes, idxRoutes, codeSection)
	}
	if !strings.Contains(codeSection, "service.go:") {
		t.Fatalf("map code section missing path:line reference:\n%s", codeSection)
	}
	if res.BaselineTokens <= 0 || res.TouchedFiles == 0 || res.SavedPercent <= 0 {
		t.Fatalf("expected positive baseline/touched/savings in map mode, got baseline=%d touched=%d saved=%.1f (used=%d)", res.BaselineTokens, res.TouchedFiles, res.SavedPercent, res.UsedTokens)
	}
}

func TestBuildContextMapSkipsRawFileReadsForBaseline(t *testing.T) {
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
	filler := strings.Repeat("\t// filler line so full file is larger than map entry\n", 80)
	write("report.go", "package main\n\n// BuildReport builds a summary.\nfunc BuildReport() string {\n"+filler+"\treturn \"ok\"\n}\n")
	write("handler.go", "package main\n\nfunc HandleReport() string {\n\treturn BuildReport()\n}\n")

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
	if _, err := db.ResolveEdges(ctx, branchID); err != nil {
		t.Fatal(err)
	}
	hashes, err := db.ListFileHashes(ctx, branchID)
	if err != nil {
		t.Fatal(err)
	}
	reportRow := hashes["report.go"]
	if reportRow.TokenCount <= 0 || reportRow.SizeBytes <= 0 {
		t.Fatalf("expected positive indexed token_count/size_bytes, got %+v", reportRow)
	}

	// Remove source files so any raw file read in map mode would fail to populate BaselineTokens.
	for _, rel := range []string{"report.go", "handler.go"} {
		if err := os.Remove(filepath.Join(repo, rel)); err != nil {
			t.Fatal(err)
		}
	}

	res, err := BuildContextMap(ctx, db, repo, branchID, "how does BuildReport work", 8000)
	if err != nil {
		t.Fatal(err)
	}
	if res.BaselineTokens != reportRow.TokenCount {
		t.Fatalf("expected BaselineTokens=%d from index, got %d", reportRow.TokenCount, res.BaselineTokens)
	}
	if res.TouchedFiles != 1 || res.SavedPercent <= 0 {
		t.Fatalf("expected TouchedFiles=1 and positive SavedPercent, got touched=%d saved=%.1f (used=%d base=%d)",
			res.TouchedFiles, res.SavedPercent, res.UsedTokens, res.BaselineTokens)
	}
	if res.RepoBaselineTokens <= 0 {
		t.Fatalf("expected RepoBaselineTokens > 0 from neighbor index, got %d", res.RepoBaselineTokens)
	}

	// Fallback: when token_count is 0 (legacy row), estimate from size_bytes without disk reads.
	if _, err := db.SQL.ExecContext(ctx, `UPDATE files SET token_count = 0`); err != nil {
		t.Fatal(err)
	}
	fallbackRes, err := BuildContextMap(ctx, db, repo, branchID, "how does BuildReport work", 8000)
	if err != nil {
		t.Fatal(err)
	}
	wantFallback := int((reportRow.SizeBytes + 3) / 4)
	if fallbackRes.BaselineTokens != wantFallback {
		t.Fatalf("expected fallback BaselineTokens=%d from size_bytes, got %d", wantFallback, fallbackRes.BaselineTokens)
	}
}
