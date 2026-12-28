package wiki

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/store"
)

func TestEnrichWikiIncrementalAndStaleness(t *testing.T) {
	repo := t.TempDir()
	cosWiki := filepath.Join(repo, ".cos", "wiki")
	if err := os.MkdirAll(cosWiki, 0o755); err != nil {
		t.Fatal(err)
	}
	pk := ProjectKnowledge{
		Version:    "1",
		Name:       "demo",
		Patterns:   []string{"monorepo"},
		Frameworks: []string{"nestjs"},
		Modules: []ModuleKnowledge{
			{Name: "apps/pi", Slug: "apps-pi", FileCount: 12, Roles: []string{"api/routes"}, KeyFiles: []string{"apps/pi/src/pi.controller.ts"}, TopSymbols: []string{"PiController"}},
			{Name: "apps/mom", Slug: "apps-mom", FileCount: 8, Roles: []string{"service/usecase"}, KeyFiles: []string{"apps/mom/src/mom.service.ts"}, TopSymbols: []string{"MomService"}},
		},
	}
	b, _ := json.MarshalIndent(pk, "", "  ")
	if err := os.WriteFile(filepath.Join(cosWiki, "knowledge.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}

	// Before enrichment, staleness message reports 0/2 modules.
	if msg := FormatWikiStaleness(repo); !strings.Contains(msg, "0/2 modules") {
		t.Fatalf("unexpected initial staleness msg: %s", msg)
	}

	db, err := store.Open(filepath.Join(repo, ".cos", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	calls := 0
	fake := func(ctx context.Context, sys, prompt string) (string, error) {
		calls++
		return "Proforma invoice service managing creation, revisions, and approvals.", nil
	}

	// First run enriches both modules.
	st1, err := EnrichWiki(context.Background(), db, repo, "openrouter", "openrouter/free", fake, EnrichOptions{MaxModules: 5})
	if err != nil || st1.Updated != 2 || calls != 2 {
		t.Fatalf("first enrich: stats=%+v calls=%d err=%v", st1, calls, err)
	}

	// Second run with unchanged hashes skips both (0 AI calls!).
	st2, err := EnrichWiki(context.Background(), db, repo, "openrouter", "openrouter/free", fake, EnrichOptions{MaxModules: 5})
	if err != nil || st2.Updated != 0 || calls != 2 {
		t.Fatalf("expected 0 calls on unchanged wiki, stats=%+v calls=%d err=%v", st2, calls, err)
	}

	// Verify overview table and staleness timestamp exist.
	ov, err := os.ReadFile(filepath.Join(cosWiki, "summaries", "_overview.md"))
	if err != nil || !strings.Contains(string(ov), "Domain Quick Reference") || !strings.Contains(string(ov), "apps/pi") {
		t.Fatalf("unexpected _overview.md: err=%v content=%s", err, string(ov))
	}
	if msg := FormatWikiStaleness(repo); !strings.Contains(msg, "2/2 modules") || !strings.Contains(msg, "openrouter") {
		t.Fatalf("unexpected staleness msg after enrich: %s", msg)
	}
	if body, updated, ok := LoadModuleSummary(repo, "apps-pi"); !ok || !strings.Contains(body, "Proforma invoice") || len(updated) < 10 || !strings.Contains(updated, ":") {
		t.Fatalf("LoadModuleSummary failed: ok=%v updated=%q body=%q", ok, updated, body)
	}
}

func TestBootstrapWikiAndLintAndSavePage(t *testing.T) {
	repo := t.TempDir()
	cosWiki := filepath.Join(repo, ".cos", "wiki")
	if err := os.MkdirAll(filepath.Join(cosWiki, "summaries"), 0o755); err != nil {
		t.Fatal(err)
	}
	pk := ProjectKnowledge{
		Version:    "1",
		Name:       "demo",
		Patterns:   []string{"monorepo"},
		Frameworks: []string{"nestjs"},
		Modules: []ModuleKnowledge{
			{Name: "apps/gateway", Slug: "apps-gateway", FileCount: 6, Roles: []string{"api/routes"}, KeyFiles: []string{"apps/gateway/main.ts"}, DependsOn: []string{"apps/pi"}},
			{Name: "apps/pi", Slug: "apps-pi", FileCount: 10, Roles: []string{"service/usecase"}, KeyFiles: []string{"apps/pi/pi.service.ts"}, UsedBy: []string{"apps/gateway"}},
		},
	}
	b, _ := json.MarshalIndent(pk, "", "  ")
	_ = os.WriteFile(filepath.Join(cosWiki, "knowledge.json"), b, 0o644)

	if !NeedsBootstrap(repo) {
		t.Fatal("expected NeedsBootstrap=true before first run")
	}

	db, err := store.Open(filepath.Join(repo, ".cos", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Seed an ADR so intent flows into bootstrap prompts.
	_, _ = db.UpsertMemoryNote(context.Background(), store.MemoryNote{
		NoteKind: "adr", Title: "Use TCP between gateway and PI", Body: "Low-latency internal RPC.",
		FilePath: ".cos/memory/decisions/tcp.md", TargetPath: "apps/pi", Source: "ai", Status: "active",
	})

	calls := 0
	var sawIntent bool
	fake := func(ctx context.Context, sys, prompt string) (string, error) {
		calls++
		if strings.Contains(prompt, "Use TCP between gateway and PI") {
			sawIntent = true
		}
		if strings.Contains(prompt, "# Architecture Overview") {
			return "# Architecture Overview\n\nGateway proxies requests to PI over TCP.", nil
		}
		if strings.Contains(prompt, "# Engineering Conventions") {
			return "# Engineering Conventions\n\nKeep controllers thin and services schema-isolated.", nil
		}
		return "Handles module responsibilities and domain intent.", nil
	}

	st1, err := BootstrapWiki(context.Background(), db, repo, "openrouter", "openrouter/free", fake, EnrichOptions{MaxModules: 5})
	if err != nil || st1.Updated != 4 || calls != 4 {
		t.Fatalf("bootstrap run: stats=%+v calls=%d err=%v", st1, calls, err)
	}
	if !sawIntent {
		t.Fatal("expected ADR intent inside bootstrap prompt")
	}
	if NeedsBootstrap(repo) {
		t.Fatal("expected NeedsBootstrap=false after bootstrap")
	}

	// Second call must delegate to incremental enrich and make 0 AI calls.
	st2, err := BootstrapWiki(context.Background(), db, repo, "gemini", "gemini-2.5-flash", fake, EnrichOptions{MaxModules: 5})
	if err != nil || st2.Updated != 0 || calls != 4 {
		t.Fatalf("expected 0 calls on 2nd bootstrap, stats=%+v calls=%d err=%v", st2, calls, err)
	}

	// SaveWikiPage rejects traversal and unsupported paths, allows concepts/*.md.
	if _, err := SaveWikiPage(context.Background(), db, repo, "../evil.md", "bad", "mcp", ""); err == nil {
		t.Fatal("expected traversal rejection")
	}
	if _, err := SaveWikiPage(context.Background(), db, repo, "random.md", "bad", "mcp", ""); err == nil {
		t.Fatal("expected allowlist rejection")
	}
	if _, err := SaveWikiPage(context.Background(), db, repo, "concepts/auth-flow.md", "# Auth Flow\n\nJWT + sessions.", "mcp", ""); err != nil {
		t.Fatalf("expected concepts/auth-flow.md saved, got %v", err)
	}

	// Orphan summary is flagged by LintWiki, then cleaned cleanly by PruneWiki.
	_ = os.WriteFile(filepath.Join(cosWiki, "summaries", "deleted-mod.md"), []byte("old"), 0o644)
	lint := LintWiki(repo)
	if !lint.Bootstrapped || len(lint.OrphanSummaries) != 1 || lint.OrphanSummaries[0] != "deleted-mod.md" {
		t.Fatalf("unexpected lint report: %+v", lint)
	}
	removed, err := PruneWiki(repo)
	if err != nil || len(removed) != 1 || removed[0] != "deleted-mod.md" {
		t.Fatalf("PruneWiki failed: removed=%v err=%v", removed, err)
	}
	if lint2 := LintWiki(repo); len(lint2.OrphanSummaries) != 0 {
		t.Fatalf("expected 0 orphans after PruneWiki, got %+v", lint2.OrphanSummaries)
	}

	// Verify log.md and index.md exist and contain key entries.
	logRaw, _ := os.ReadFile(filepath.Join(cosWiki, "log.md"))
	if !strings.Contains(string(logRaw), "bootstrap") || !strings.Contains(string(logRaw), "concepts/auth-flow.md") {
		t.Fatalf("unexpected log.md:\n%s", string(logRaw))
	}
	idxRaw, _ := os.ReadFile(filepath.Join(cosWiki, "index.md"))
	if !strings.Contains(string(idxRaw), "architecture.md") || !strings.Contains(string(idxRaw), "concepts/auth-flow.md") {
		t.Fatalf("unexpected index.md:\n%s", string(idxRaw))
	}
}
