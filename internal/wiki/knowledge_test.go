package wiki

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/pratapP3453S/contextos/internal/store"
)

func TestQANoteSaveAndFind(t *testing.T) {
	repo := t.TempDir()
	db, err := store.Open(filepath.Join(repo, ".cos", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	err = SaveQANote(context.Background(), db, repo,
		"How does billing authentication work",
		"Billing routes validate JWT bearer tokens via auth middleware before charging invoices.",
		"billing")
	if err != nil {
		t.Fatalf("SaveQANote failed: %v", err)
	}

	title, body, ok := FindQANote(repo, "how does billing authentication work?")
	if !ok {
		t.Fatal("expected FindQANote to match saved QA note")
	}
	if title == "" || body == "" {
		t.Fatalf("empty title/body: %q %q", title, body)
	}

	// Unrelated query must not falsely match.
	if _, _, ok := FindQANote(repo, "explain kubernetes deployment"); ok {
		t.Fatal("unrelated query should not match billing QA note")
	}

	// Ensure markdown file created under .cos/memory/qa/
	entries, err := os.ReadDir(filepath.Join(repo, ".cos", "memory", "qa"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 QA markdown file, got %v err=%v", entries, err)
	}
}
