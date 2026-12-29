package compiler

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/parser"
	"github.com/pratapP3453S/contextos/internal/store"
)

func writeWikiFile(t *testing.T, repo, name, content string) {
	t.Helper()
	p := filepath.Join(repo, ".cos", "wiki", name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBuildBriefingFullIndexNOWAndTop10Decisions(t *testing.T) {
	repo := t.TempDir()

	// Realistic 25-module router index.md (>800 chars so any byte-slicing like the old 800-char cut fails).
	var idx strings.Builder
	idx.WriteString("<!-- cos:generated -->\n# ContextOS Wiki Index\n\n## Modules\n")
	for i := 0; i < 25; i++ {
		fmt.Fprintf(&idx, "- [service%02d](modules/service%02d.md)\n", i, i)
	}
	idx.WriteString("- [finalrouterpage](modules/finalrouterpage.md)\n")
	idx.WriteString("END_OF_INDEX_MARKER\n")
	writeWikiFile(t, repo, "index.md", idx.String())

	writeWikiFile(t, repo, "NOW.md", "<!-- cos:state -->\n# Now\n\n- Goal: ship billing webhooks\n- Blocker: STRIPE_WEBHOOK_SECRET missing\n")

	var dec strings.Builder
	dec.WriteString("<!-- cos:generated -->\n# Decisions & Commit Intent\n\n> Boilerplate quote.\n\n## Architecture Decisions (ADRs)\n")
	for i := 1; i <= 12; i++ {
		fmt.Fprintf(&dec, "- **ADR-%02d title** (`pkg/a`) — rationale for ADR-%02d decision\n", i, i)
	}
	dec.WriteString("\n## Recent Commit Intents\n")
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(&dec, "- **Commit %d** — INTENT-%02d body\n", i, i)
	}
	dec.WriteString("\n## Human Context Docs\n- [Doc](../../context/readme.md)\n")
	writeWikiFile(t, repo, "decisions.md", dec.String())

	items, used := buildBriefing(repo, 8000)
	if len(items) != 3 {
		t.Fatalf("expected 3 briefing items (index, NOW, decisions), got %d: %+v", len(items), items)
	}
	sumTok := 0
	for _, it := range items {
		if it.Candidate.ItemKind != "briefing" || it.Candidate.MemoryID != "" || it.Candidate.FileID != 0 || it.IncludeMode != "full" {
			t.Fatalf("unexpected briefing item metadata: %+v", it)
		}
		sumTok += it.Tokens
	}
	if used != sumTok || used <= 0 {
		t.Fatalf("used=%d does not match sum of item tokens=%d", used, sumTok)
	}

	// 1. Full index.md, untruncated, comments stripped.
	if len(items[0].Text) <= 800 || !strings.Contains(items[0].Text, "END_OF_INDEX_MARKER") || !strings.Contains(items[0].Text, "modules/service24.md") {
		t.Fatalf("index.md was truncated (len=%d):\n%s", len(items[0].Text), items[0].Text)
	}
	if strings.Contains(items[0].Text, "<!--") {
		t.Fatalf("HTML comment not stripped from index.md:\n%s", items[0].Text)
	}

	// 2. NOW.md present with current state.
	if !strings.Contains(items[1].Candidate.DisplayRef, "NOW.md") || !strings.Contains(items[1].Text, "STRIPE_WEBHOOK_SECRET missing") {
		t.Fatalf("NOW.md missing from briefing: %+v", items[1])
	}

	// 3. Top 10 decisions: ADRs first, max 10 items, no Human Context Docs links.
	lines := strings.Split(items[2].Text, "\n")
	if len(lines) != 10 {
		t.Fatalf("expected 10 decision bullets, got %d:\n%s", len(lines), items[2].Text)
	}
	for i := 0; i < 10; i++ {
		want := fmt.Sprintf("ADR-%02d", i+1)
		if !strings.Contains(lines[i], want) {
			t.Fatalf("decision line %d = %q, expected ADR %s (ADRs must lead and cap at 10)", i, lines[i], want)
		}
	}
	if used > BriefingTokenTarget {
		t.Fatalf("briefing used %d tokens, target is %d (index tokens=%d)", used, BriefingTokenTarget, items[0].Tokens)
	}
}

func TestBuildBriefingFillsCommitIntentsAfterFewerADRs(t *testing.T) {
	repo := t.TempDir()
	writeWikiFile(t, repo, "decisions.md", "## Architecture Decisions (ADRs)\n- **One ADR** — body\n\n## Recent Commit Intents\n- Intent A\n- Intent B\n")
	bullets := topDecisionBullets(
		"<!-- cos:ai-page -->\n# Decisions\n\n## Storage\n1. Use WAL mode for SQLite\n- Prefer ULIDs over UUIDv4\n\n## Human Context Docs\n- [skip me](x.md)\n", 10)
	if len(bullets) != 2 || bullets[0] != "Use WAL mode for SQLite" || bullets[1] != "Prefer ULIDs over UUIDv4" {
		t.Fatalf("unexpected parsed bullets from AI decisions.md: %+v", bullets)
	}

	items, _ := buildBriefing(repo, 8000)
	if len(items) != 1 || !strings.Contains(items[0].Text, "- **One ADR** — body\n- Intent A\n- Intent B") {
		t.Fatalf("ADRs + intents merge failed: %+v", items)
	}
}

func TestTopDecisionBulletsPrioritizesAndCapsRejected(t *testing.T) {
	raw := "## Avoid / Rejected Approaches\n" +
		"- Avoid 1\n- Avoid 2\n- Avoid 3\n- Avoid 4\n\n" +
		"## Architecture Decisions (ADRs)\n- ADR 1\n\n" +
		"## Recent Commit Intents\n- Intent 1\n"
	got := topDecisionBullets(raw, 10)
	if len(got) != 5 {
		t.Fatalf("expected 3 rejected + 1 ADR + 1 intent = 5, got %+v", got)
	}
	if got[0] != "[AVOID] Avoid 1" || got[1] != "[AVOID] Avoid 2" || got[2] != "[AVOID] Avoid 3" {
		t.Fatalf("expected capped [AVOID] entries first, got %+v", got)
	}
	if got[3] != "ADR 1" || got[4] != "Intent 1" {
		t.Fatalf("unexpected order after rejected entries: %+v", got)
	}
}

func TestBuildBriefingBudgetSafety(t *testing.T) {
	// Missing wiki files -> empty briefing, zero tokens.
	items, used := buildBriefing(t.TempDir(), 8000)
	if len(items) != 0 || used != 0 {
		t.Fatalf("expected empty briefing for missing wiki files, got %d items used=%d", len(items), used)
	}

	// Tiny budget with oversized index/NOW/decisions: briefing never exceeds budget/2.
	repo := t.TempDir()
	writeWikiFile(t, repo, "index.md", strings.Repeat("- [long-module-entry](modules/long-module-entry.md) — some descriptive text about this module\n", 80))
	writeWikiFile(t, repo, "NOW.md", strings.Repeat("- current progress line with substantial description text here\n", 40))
	writeWikiFile(t, repo, "decisions.md", strings.Repeat("- **Decision title** — long body explaining the tradeoffs carefully\n", 30))
	for _, budget := range []int{100, 300, 1200, 8000} {
		items, used := buildBriefing(repo, budget)
		if budget < BriefingTokenTarget*2 {
			if used > budget/2 {
				t.Fatalf("budget=%d: briefing used %d exceeds budget/2", budget, used)
			}
		} else if used > BriefingTokenTarget {
			// Only allowed to exceed target if full index.md alone needed more than target (and is untruncated).
			idxText, _ := os.ReadFile(filepath.Join(repo, ".cos", "wiki", "index.md"))
			fullIdxTokens := CountTokens(cleanWikiText(string(idxText))).Tokens
			if used != items[0].Tokens || items[0].Tokens != fullIdxTokens {
				t.Fatalf("budget=%d: briefing used %d exceeds target %d without untruncated index reason", budget, used, BriefingTokenTarget)
			}
		}
	}
}

func TestBuildContextInjectsBriefingBeforeCode(t *testing.T) {
	repo := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(repo, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("service.go", "package main\n\n// ValidateToken checks a token.\nfunc ValidateToken(tok string) bool {\n\treturn tok != \"\"\n}\n")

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

	writeWikiFile(t, repo, "index.md", "<!-- cos:generated -->\n# ContextOS Wiki Index\n\n- [architecture.md](architecture.md) — Architecture\n\nINDEX_TAIL_SENTINEL\n")
	writeWikiFile(t, repo, "NOW.md", "# Now\nNOW_SENTINEL current goal\n")
	// ADR whose wording does NOT match the query: must still arrive via briefing.
	writeWikiFile(t, repo, "decisions.md", "## Architecture Decisions (ADRs)\n- **Queue choice** — NEVER_MATCH_QUERY_KWDRADRs use NATS JetStream\n")

	res, err := BuildContext(ctx, db, repo, branchID, "how does ValidateToken work", 8000)
	if err != nil {
		t.Fatal(err)
	}
	if res.UsedTokens > res.Budget {
		t.Fatalf("used %d > budget %d", res.UsedTokens, res.Budget)
	}
	for _, want := range []string{"## Project Briefing", "INDEX_TAIL_SENTINEL", "NOW_SENTINEL", "NEVER_MATCH_QUERY_KWDRADRs", "ValidateToken"} {
		if !strings.Contains(res.Prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, res.Prompt)
		}
	}
	iTask := strings.Index(res.Prompt, "## Task")
	iBrief := strings.Index(res.Prompt, "## Project Briefing")
	iCode := strings.Index(res.Prompt, "### service.go")
	if !(iTask >= 0 && iBrief > iTask && iCode > iBrief) {
		t.Fatalf("section order wrong (task=%d briefing=%d code=%d):\n%s", iTask, iBrief, iCode, res.Prompt)
	}
	if len(res.Packed) == 0 || res.Packed[0].Candidate.ItemKind != "briefing" {
		t.Fatalf("briefing items not first in Packed: %+v", res.Packed)
	}
	// Team Decisions section must not duplicate the briefing items.
	if strings.Count(res.Prompt, "NEVER_MATCH_QUERY_KWDRADRs") != 1 {
		t.Fatalf("briefing decision duplicated in prompt:\n%s", res.Prompt)
	}

	// Small budget must still include a briefing and stay within budget.
	small, err := BuildContext(ctx, db, repo, branchID, "ValidateToken", 600)
	if err != nil {
		t.Fatal(err)
	}
	if small.UsedTokens > small.Budget {
		t.Fatalf("small budget exceeded: used=%d budget=%d", small.UsedTokens, small.Budget)
	}
	if !strings.Contains(small.Prompt, "## Project Briefing") || !strings.Contains(small.Prompt, "INDEX_TAIL_SENTINEL") {
		t.Fatalf("small budget dropped full index.md:\n%s", small.Prompt)
	}
}
