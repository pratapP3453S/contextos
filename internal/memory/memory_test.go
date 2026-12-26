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
