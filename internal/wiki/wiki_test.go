package wiki

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/store"
)

func TestWikiIndexListsNowOnlyWhenPresent(t *testing.T) {
	repo := t.TempDir()
	ctx := context.Background()
	db, err := store.Open(filepath.Join(repo, ".cos", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	branchID, err := db.UpsertBranch(ctx, "main", "abc", true)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ReplaceParsedFile(ctx, branchID, store.ParsedFileRecord{
		Path: "auth/login.go", Language: "go", ContentHash: "h1",
		Symbols: []store.ParsedSymbolRecord{{Name: "Login", QualifiedName: "auth.Login", Kind: "function", Signature: "func Login()", BodyHash: "b1", ParentLocalIdx: -1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SyncWiki(ctx, db, repo, branchID); err != nil {
		t.Fatal(err)
	}
	idxPath := filepath.Join(repo, ".cos", "wiki", "index.md")
	readIdx := func() string {
		b, err := os.ReadFile(idxPath)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if strings.Contains(readIdx(), "NOW.md") {
		t.Fatalf("index.md should not list missing NOW.md")
	}
	if err := os.WriteFile(filepath.Join(repo, ".cos", "wiki", "NOW.md"), []byte("# Now\n- Goal: ship auth\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	RefreshWikiIndex(repo)
	if !strings.Contains(readIdx(), "(NOW.md)") || !strings.Contains(readIdx(), "auth/login.go") && !strings.Contains(readIdx(), "modules/auth.md") {
		t.Fatalf("index.md missing NOW.md link or module link:\n%s", readIdx())
	}
}

func TestImportContextDocsAndSyncWikiIncremental(t *testing.T) {
	repo := t.TempDir()
	ctx := context.Background()

	// Create a human LLM-wiki like pdf/backend/context/.
	humanReadme := "# Repository Knowledge System\n\nRoute tasks to modules.\n"
	humanInvoice := "# Invoice Module\n\nGST tax calculation and numbering.\n"
	_ = os.MkdirAll(filepath.Join(repo, "context", "modules"), 0o755)
	_ = os.WriteFile(filepath.Join(repo, "context", "README.md"), []byte(humanReadme), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "context", "modules", "invoice.md"), []byte(humanInvoice), 0o644)

	// Write enriched sitemap.
	_ = os.MkdirAll(filepath.Join(repo, ".cos"), 0o755)
	sitemap := `{"patterns":["monorepo","feature-modules"],"frameworks":["nestjs"],"workspaces":[{"path":"backend","frameworks":["nestjs"]},{"path":"frontend","frameworks":["react"]}],"role_map":{"backend/src/modules/invoice":"service/usecase","frontend/src/ui":"ui/frontend"}}`
	_ = os.WriteFile(filepath.Join(repo, ".cos", "sitemap.json"), []byte(sitemap), 0o644)

	db, err := store.Open(filepath.Join(repo, ".cos", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	branchID, err := db.UpsertBranch(ctx, "main", "abc", true)
	if err != nil {
		t.Fatal(err)
	}

	// Seed 2 files across 2 modules.
	_, err = db.ReplaceParsedFile(ctx, branchID, store.ParsedFileRecord{
		Path: "backend/src/modules/invoice/invoice.service.ts", Language: "ts", ContentHash: "h1",
		Symbols: []store.ParsedSymbolRecord{{Name: "InvoiceService", QualifiedName: "invoice.InvoiceService", Kind: "class", Signature: "export class InvoiceService", BodyHash: "b1", ParentLocalIdx: -1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ReplaceParsedFile(ctx, branchID, store.ParsedFileRecord{
		Path: "frontend/src/ui/InvoiceCard.tsx", Language: "tsx", ContentHash: "h2",
		Symbols: []store.ParsedSymbolRecord{{Name: "InvoiceCard", QualifiedName: "ui.InvoiceCard", Kind: "function", Signature: "export function InvoiceCard()", BodyHash: "b2", ParentLocalIdx: -1}},
	})
	if err != nil {
		t.Fatal(err)
	}

	st, err := SyncWiki(ctx, db, repo, branchID)
	if err != nil {
		t.Fatal(err)
	}
	if st.ImportedDocs != 2 || st.Modules != 2 || st.Generated < 4 {
		t.Fatalf("unexpected stats: %+v", st)
	}

	// Human file MUST remain untouched.
	gotHuman, _ := os.ReadFile(filepath.Join(repo, "context", "modules", "invoice.md"))
	if string(gotHuman) != humanInvoice {
		t.Fatal("human context doc was modified!")
	}

	// Human doc must be searchable in memory_fts!
	hits, err := db.SearchMemoryFTS(ctx, "GST numbering", 5)
	if err != nil || len(hits) == 0 {
		t.Fatalf("expected human wiki doc in memory_fts, hits=%v err=%v", hits, err)
	}

	// Router README should link to human context/README.md, Common Commands, Linked Repos, and list architecture.
	_ = os.WriteFile(filepath.Join(repo, "package.json"), []byte(`{"name":"demo","scripts":{"test":"vitest","build":"tsc"}}`), 0o644)
	_ = os.MkdirAll(filepath.Join(repo, "frontend", ".cos", "wiki"), 0o755)
	_ = os.WriteFile(filepath.Join(repo, "frontend", ".cos", "wiki", "README.md"), []byte("# Frontend Wiki\n"), 0o644)
	if _, err := SyncWiki(ctx, db, repo, branchID); err != nil {
		t.Fatal(err)
	}
	router, _ := os.ReadFile(filepath.Join(repo, ".cos", "wiki", "README.md"))
	rs := string(router)
	if !strings.Contains(rs, "monorepo") || !strings.Contains(rs, "context/README.md") ||
		!strings.Contains(rs, "Common Commands") || !strings.Contains(rs, "vitest") ||
		!strings.Contains(rs, "Linked Repositories") || !strings.Contains(rs, "frontend") {
		t.Fatalf("router missing expected sections/links:\n%s", rs)
	}

	// Next run MUST skip all unchanged generated pages!
	st2, err := SyncWiki(ctx, db, repo, branchID)
	if err != nil {
		t.Fatal(err)
	}
	if st2.Generated != 0 || st2.Skipped < 4 {
		t.Fatalf("expected 0 regenerated pages on 2nd run, got %+v", st2)
	}
}
