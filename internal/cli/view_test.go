package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/store"
)

func TestBuildViewSnapshotAndExportHTML(t *testing.T) {
	repo := t.TempDir()
	writeRepoFile(t, repo, "api/handler.go", "package api\n\nfunc Handle() {}\n")
	writeRepoFile(t, repo, "core/auth.go", "package core\n\nfunc Verify() bool { return true }\n")

	ctx := context.Background()
	if err := initRepo(ctx, repo); err != nil {
		t.Fatal(err)
	}
	if err := runSync(ctx, repo, false); err != nil {
		t.Fatal(err)
	}

	// Right after cos init (no AI summaries yet): structural data works gracefully.
	snap, err := BuildViewSnapshot(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Modules) < 2 {
		t.Fatalf("expected at least 2 modules, got %d", len(snap.Modules))
	}
	if snap.EnrichedCount != 0 {
		t.Fatalf("expected 0 AI summaries on fresh init, got %d", snap.EnrichedCount)
	}
	if !strings.Contains(snap.Mermaid, "flowchart LR") {
		t.Fatalf("expected Mermaid diagram, got:\n%s", snap.Mermaid)
	}

	// Seed an [AVOID] note targeting core/auth.go and ensure it attaches to core module.
	db, err := openDB(repo)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = db.UpsertMemoryNote(ctx, store.MemoryNote{
		ID:         "avoid-core-1",
		NoteKind:   "rejected",
		Title:      "Do not bypass auth",
		Body:       "Bypassing broke prod checks.",
		FilePath:   ".cos/memory/decisions/avoid-auth.md",
		TargetPath: "core/auth.go",
		Source:     "test",
		Status:     "active",
	})
	db.Close()

	snap2, err := BuildViewSnapshot(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	foundAvoid := false
	for _, m := range snap2.Modules {
		if m.Name == "core" && m.AvoidCount == 1 {
			foundAvoid = true
		}
	}
	if !foundAvoid {
		t.Fatalf("expected [AVOID] lesson attached to core module, got %+v", snap2.Modules)
	}

	// Standalone HTML export must be self-contained (no external CDN URLs).
	outHTML := filepath.Join(t.TempDir(), "overview.html")
	if err := writeExportHTML(outHTML, snap2); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(outHTML)
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	if !strings.Contains(html, "Do not bypass auth") || strings.Contains(html, "https://cdn") {
		t.Fatalf("unexpected exported HTML (missing note or contains external CDN)")
	}
}
