package memory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/llm"
	"github.com/pratapP3453S/contextos/internal/store"
)

func openMemDB(t *testing.T) (*store.DB, string) {
	t.Helper()
	repo := t.TempDir()
	cosDir := filepath.Join(repo, ".cos")
	for _, d := range []string{"memory/decisions", "memory/commits"} {
		if err := os.MkdirAll(filepath.Join(cosDir, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	db, err := store.Open(filepath.Join(cosDir, "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, cosDir
}

func TestWriteCommitIntentRoundTrip(t *testing.T) {
	db, cosDir := openMemDB(t)
	ctx := context.Background()
	if err := db.UpsertCommit(ctx, store.CommitRecord{SHA: "abcdef1234567890", AuthorName: "A", AuthorEmail: "a@x.com", Message: "refactor(auth): switch to JWT", CommittedAt: 1}); err != nil {
		t.Fatal(err)
	}
	path, err := WriteCommitIntent(ctx, db, cosDir, CommitIntentInput{
		SHA:        "abcdef1234567890",
		Title:      "refactor(auth): switch to JWT",
		Body:       "Faster mobile login and simpler stateless API scaling.",
		TargetPath: "internal/auth/jwt.go",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("note file missing: %v", err)
	}
	note, err := db.GetMemoryByCommit(ctx, "abcdef1234567890")
	if err != nil {
		t.Fatalf("GetMemoryByCommit: %v", err)
	}
	if note.NoteKind != "commit_intent" || note.Title != "refactor(auth): switch to JWT" || !strings.Contains(note.Body, "Faster mobile login") {
		t.Fatalf("note = %+v", note)
	}
	parsed, err := ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.CommitSHA != "abcdef1234567890" || parsed.TargetPath != "internal/auth/jwt.go" {
		t.Fatalf("parsed = %+v", parsed)
	}
	hits, err := db.SearchMemoryFTS(ctx, "mobile login", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != note.ID {
		t.Fatalf("fts hits = %+v", hits)
	}
}

func TestSyncDirPlainADR(t *testing.T) {
	db, cosDir := openMemDB(t)
	ctx := context.Background()
	adr := "# Use JWT tokens for auth\n\nTokens expire after 15 minutes.\n"
	if err := os.WriteFile(filepath.Join(cosDir, "memory", "decisions", "001-auth.md"), []byte(adr), 0o644); err != nil {
		t.Fatal(err)
	}
	n, err := SyncDir(ctx, db, cosDir)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("synced = %d", n)
	}
	notes, err := db.ListMemoryNotes(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 {
		t.Fatalf("notes = %+v", notes)
	}
	if notes[0].NoteKind != "adr" || notes[0].Title != "Use JWT tokens for auth" {
		t.Fatalf("adr note = %+v", notes[0])
	}
	if !strings.Contains(notes[0].Body, "15 minutes") {
		t.Fatalf("body = %q", notes[0].Body)
	}
	// Re-sync must not duplicate rows.
	if _, err := SyncDir(ctx, db, cosDir); err != nil {
		t.Fatal(err)
	}
	notes, _ = db.ListMemoryNotes(ctx, 10)
	if len(notes) != 1 {
		t.Fatalf("duplicate notes after re-sync: %d", len(notes))
	}
}

func TestDraftCommitAndIntent(t *testing.T) {
	m := llm.NewMockProvider()
	m.ResponseText = "```json\n{\"message\": \"feat: add limiter\", \"intent\": \"Protect invoice API from abuse\"}\n```"
	msg, intent, err := DraftCommitAndIntent(context.Background(), m, "diff --git a/x.go b/x.go\n+limiter", []string{"ApplyLimit"})
	if err != nil {
		t.Fatal(err)
	}
	if msg != "feat: add limiter" || intent != "Protect invoice API from abuse" {
		t.Fatalf("msg=%q intent=%q", msg, intent)
	}
}

func TestFrontmatterSpecialYAMLValues(t *testing.T) {
	db, cosDir := openMemDB(t)
	ctx := context.Background()
	title := `fix(api): handle "quoted": value --- edge #1`
	path, err := WriteCommitIntent(ctx, db, cosDir, CommitIntentInput{
		SHA:        "1234567890abcdef",
		Title:      title,
		Body:       "Ensures YAML frontmatter round-trips cleanly.",
		TargetPath: "internal/api/handler:v2.go",
		TargetSym:  "Handle:V2",
	})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseFile(path)
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	if parsed.Title != title {
		t.Fatalf("title = %q, want %q", parsed.Title, title)
	}
	if parsed.TargetPath != "internal/api/handler:v2.go" || parsed.TargetSym != "Handle:V2" {
		t.Fatalf("targets = %q / %q", parsed.TargetPath, parsed.TargetSym)
	}
	if !strings.Contains(parsed.Body, "round-trips cleanly") {
		t.Fatalf("body = %q", parsed.Body)
	}

	// Multiline block scalar title in a hand-written ADR.
	adr := "---\nkind: adr\ntitle: >\n  Use WAL mode:\n  better reads\ntarget_path: \"internal/store/db.go\"\n---\n\nDetails here.\n"
	adrPath := filepath.Join(cosDir, "memory", "decisions", "002-wal.md")
	if err := os.WriteFile(adrPath, []byte(adr), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ParseFile(adrPath)
	if err != nil {
		t.Fatalf("ParseFile multiline ADR failed: %v", err)
	}
	if got.Title != "Use WAL mode: better reads" {
		t.Fatalf("multiline title = %q", got.Title)
	}
	if got.TargetPath != "internal/store/db.go" {
		t.Fatalf("quoted target_path = %q", got.TargetPath)
	}
	if got.Body != "Details here." {
		t.Fatalf("body = %q", got.Body)
	}
}

func TestNegativeMemoryDecisionAndRevertIngest(t *testing.T) {
	db, cosDir := openMemDB(t)
	ctx := context.Background()

	// Invalid kind rejected.
	if _, err := WriteDecision(ctx, db, cosDir, DecisionInput{Slug: "bad", Kind: "bogus", Title: "T", Body: "B"}); err == nil {
		t.Fatal("expected invalid kind error")
	}
	// Save rejected approach and superseded note on same target path.
	if _, err := WriteDecision(ctx, db, cosDir, DecisionInput{
		Slug: "no-global-mutex", Kind: "rejected", Title: "Global mutex on cache",
		Body: "Caused deadlocks under concurrent reads.", TargetPath: "internal/store/db.go", Source: "ai",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteDecision(ctx, db, cosDir, DecisionInput{
		Slug: "old-note", Kind: "rejected", Title: "Superseded warning",
		Body: "No longer applies.", TargetPath: "internal/store/db.go", Status: "superseded",
	}); err != nil {
		t.Fatal(err)
	}

	// Superseded note must be excluded from path/module/FTS queries.
	forPath, err := db.ListMemoryForPath(ctx, "internal/store/db.go")
	if err != nil {
		t.Fatal(err)
	}
	if len(forPath) != 1 || forPath[0].NoteKind != "rejected" || forPath[0].Title != "Global mutex on cache" {
		t.Fatalf("ListMemoryForPath = %+v", forPath)
	}
	ftsHits, err := db.SearchMemoryFTS(ctx, "Superseded warning", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(ftsHits) != 0 {
		t.Fatalf("superseded note leaked into FTS: %+v", ftsHits)
	}

	// Revert commit ingestion is idempotent and skips non-reverts.
	revCommit := store.CommitRecord{
		SHA:          "rev1111111111111",
		AuthorName:   "Dev",
		AuthorEmail:  "d@x.com",
		Message:      "Revert \"switch parser to regex\"\n\nThis reverts commit abc9999999999999.\n",
		FilesChanged: []string{"internal/parser/treesitter.go", "internal/parser/hash.go"},
		CommittedAt:  10,
	}
	normalCommit := store.CommitRecord{
		SHA: "norm222222222222", AuthorName: "Dev", AuthorEmail: "d@x.com", Message: "feat: ok", CommittedAt: 20,
	}
	_ = db.UpsertCommit(ctx, revCommit)
	_ = db.UpsertCommit(ctx, normalCommit)
	n, err := IngestRevertedCommits(ctx, db, cosDir, []store.CommitRecord{revCommit, normalCommit})
	if err != nil || n != 1 {
		t.Fatalf("IngestRevertedCommits = %d, err=%v", n, err)
	}
	// Second pass must add 0 (never overwrite).
	if n2, err := IngestRevertedCommits(ctx, db, cosDir, []store.CommitRecord{revCommit}); err != nil || n2 != 0 {
		t.Fatalf("expected idempotent 0, got %d (err=%v)", n2, err)
	}
	note, err := db.GetMemoryByCommit(ctx, revCommit.SHA)
	if err != nil {
		t.Fatal(err)
	}
	if note.NoteKind != "rejected" || note.Source != "git_revert" || !strings.Contains(note.Body, "abc9999999") {
		t.Fatalf("unexpected revert note: %+v", note)
	}
}
