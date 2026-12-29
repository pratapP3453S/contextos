package wiki

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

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

func TestImportContextDocsChunkingCapAndCleanup(t *testing.T) {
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

	docDir := filepath.Join(repo, "context", "modules")
	if err := os.MkdirAll(docDir, 0o755); err != nil {
		t.Fatal(err)
	}
	docPath := filepath.Join(docDir, "billing.md")

	// Build a >20 KB doc with a fake heading inside a code fence and a real section past 16 KB.
	big := "# Billing Guide\n\n## Overview\n" +
		strings.Repeat("Early billing overview line for testing chunk boundaries.\n", 260) +
		"\n```md\n## NotAHeading\ncode fence content\n```\n\n" +
		"## Late Settlement Rules\nLATE_SECTION_SENTINEL_XYZ explains idempotent payouts.\n" +
		strings.Repeat("Late section detail line — multi-byte check ✓\n", 40)
	if len(big) <= singleDocLimitBytes {
		t.Fatalf("expected test doc > %d bytes, got %d", singleDocLimitBytes, len(big))
	}
	if err := os.WriteFile(docPath, []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Initial sync chunks the doc; count stays 1 distinct doc; late sentinel is searchable.
	st, err := SyncWiki(ctx, db, repo, branchID)
	if err != nil {
		t.Fatal(err)
	}
	if st.ImportedDocs != 1 {
		t.Fatalf("ImportedDocs = %d, want 1", st.ImportedDocs)
	}
	docCount, err := db.CountMemoryNotes(ctx, "wiki_doc")
	if err != nil || docCount != 1 {
		t.Fatalf("CountMemoryNotes(wiki_doc) = %d (err=%v), want 1", docCount, err)
	}
	rows, err := db.ListMemoryNotesByKind(ctx, "wiki_doc")
	if err != nil || len(rows) < 2 {
		t.Fatalf("expected >=2 chunks for large doc, got %d (err=%v)", len(rows), err)
	}
	for _, r := range rows {
		if strings.Contains(r.FilePath, "notaheading") {
			t.Fatalf("heading inside code fence created bogus chunk: %s", r.FilePath)
		}
		if !utf8.ValidString(r.Body) {
			t.Fatalf("chunk %s has invalid UTF-8", r.FilePath)
		}
	}
	hits, err := db.SearchMemoryFTS(ctx, "LATE_SECTION_SENTINEL_XYZ", 5)
	if err != nil || len(hits) != 1 || !strings.Contains(hits[0].FilePath, "#late-settlement-rules") {
		t.Fatalf("expected late section chunk hit, got %+v err=%v", hits, err)
	}
	if strings.Contains(hits[0].Body, "Early billing overview line") {
		t.Fatalf("late section hit unexpectedly bundled early section text")
	}

	// decisions.md links the chunked doc once using the base file path (no #slug suffix).
	decBytes, err := os.ReadFile(filepath.Join(repo, ".cos", "wiki", "decisions.md"))
	if err != nil {
		t.Fatal(err)
	}
	dec := string(decBytes)
	if strings.Count(dec, "context/modules/billing.md") != 1 || strings.Contains(dec, "billing.md#") {
		t.Fatalf("decisions.md should link chunked doc once without #slug:\n%s", dec)
	}

	// 2. Unchanged re-import skips writes (updated_at unchanged).
	prevUpdated := map[string]int64{}
	for _, r := range rows {
		prevUpdated[r.ID] = r.UpdatedAt
	}
	if n, err := ImportContextDocs(ctx, db, repo); err != nil || n != 1 {
		t.Fatalf("2nd ImportContextDocs: n=%d err=%v", n, err)
	}
	rows2, err := db.ListMemoryNotesByKind(ctx, "wiki_doc")
	if err != nil || len(rows2) != len(rows) {
		t.Fatalf("2nd import changed chunk count: %d vs %d", len(rows2), len(rows))
	}
	for _, r := range rows2 {
		if r.UpdatedAt != prevUpdated[r.ID] {
			t.Fatalf("unchanged chunk %s was rewritten (%d -> %d)", r.FilePath, prevUpdated[r.ID], r.UpdatedAt)
		}
	}

	// 3. Oversized >256 KB doc stays capped and UTF-8 safe.
	huge := "# Huge Doc\n\n## Section\n" + strings.Repeat("éééé line text for utf8 cap test\n", 9000)
	if len(huge) <= maxContextDocBytes {
		t.Fatalf("expected huge doc > %d bytes, got %d", maxContextDocBytes, len(huge))
	}
	if err := os.WriteFile(docPath, []byte(huge), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportContextDocs(ctx, db, repo); err != nil {
		t.Fatal(err)
	}
	hugeRows, err := db.ListMemoryNotesByKind(ctx, "wiki_doc")
	if err != nil || len(hugeRows) == 0 {
		t.Fatalf("huge doc rows: %d err=%v", len(hugeRows), err)
	}
	totalBytes := 0
	foundCapNote := false
	for _, r := range hugeRows {
		if !utf8.ValidString(r.Body) {
			t.Fatalf("huge doc chunk %s has invalid UTF-8", r.FilePath)
		}
		if strings.Contains(r.Body, "capped at 256 KB") {
			foundCapNote = true
		}
		totalBytes += len(r.Body)
	}
	if totalBytes > maxContextDocBytes+1024 || !foundCapNote {
		t.Fatalf("huge doc was not properly capped: totalBytes=%d chunks=%d foundCapNote=%v", totalBytes, len(hugeRows), foundCapNote)
	}

	// 4. Shrinking back to <=16 KB removes old chunks and restores single row.
	if err := os.WriteFile(docPath, []byte("# Billing\n\nShort again.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportContextDocs(ctx, db, repo); err != nil {
		t.Fatal(err)
	}
	shrunk, err := db.ListMemoryNotesByKind(ctx, "wiki_doc")
	if err != nil || len(shrunk) != 1 || shrunk[0].FilePath != "context/modules/billing.md" {
		t.Fatalf("expected single unchunked row after shrink, got %+v err=%v", shrunk, err)
	}

	// 5. Deleting the file removes both memory_notes and memory_fts rows.
	if err := os.Remove(docPath); err != nil {
		t.Fatal(err)
	}
	if n, err := ImportContextDocs(ctx, db, repo); err != nil || n != 0 {
		t.Fatalf("ImportContextDocs after delete: n=%d err=%v", n, err)
	}
	if left, err := db.ListMemoryNotesByKind(ctx, "wiki_doc"); err != nil || len(left) != 0 {
		t.Fatalf("expected 0 wiki_doc rows after delete, got %+v err=%v", left, err)
	}
	var ftsLeft int
	if err := db.SQL.QueryRow(`SELECT COUNT(*) FROM memory_fts`).Scan(&ftsLeft); err != nil || ftsLeft != 0 {
		t.Fatalf("expected 0 memory_fts rows after delete, got %d err=%v", ftsLeft, err)
	}
}
