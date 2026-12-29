package compiler

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/store"
)

func TestParsePorcelainZ(t *testing.T) {
	raw := []byte(" M internal/auth/jwt.go\x00" +
		"?? docs/my notes.md\x00" +
		"R  internal/new name.go\x00internal/old name.go\x00" +
		" M .cos/wiki/NOW.md\x00" +
		"M  internal/auth/jwt.go\x00")
	got := parsePorcelainZ(raw, 10)
	want := []string{
		"internal/auth/jwt.go",
		"docs/my notes.md",
		"internal/new name.go",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parsePorcelainZ = %v, want %v", got, want)
	}
	if capped := parsePorcelainZ(raw, 2); len(capped) != 2 {
		t.Fatalf("expected limit 2, got %v", capped)
	}
}

func TestRecencyBoostPreservesTiersAndBreaksTies(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	// Latest commit touches neighbor.go (+10) and unrelated.go (+10).
	if err := db.UpsertCommit(ctx, store.CommitRecord{
		SHA: "head1", AuthorName: "Dev", AuthorEmail: "d@x.com", Message: "feat: recent",
		FilesChanged: []string{"pkg/neighbor_recent.go", "pkg/unrelated_recent.go"},
		CommittedAt:  200,
	}); err != nil {
		t.Fatal(err)
	}
	// Older commit touches old_helper.go (+7).
	if err := db.UpsertCommit(ctx, store.CommitRecord{
		SHA: "prev1", AuthorName: "Dev", AuthorEmail: "d@x.com", Message: "chore: prev",
		FilesChanged: []string{"pkg/neighbor_prev.go"},
		CommittedAt:  100,
	}); err != nil {
		t.Fatal(err)
	}

	cg := &graph.CodeGraph{
		FilesByID: map[int64]store.GraphFile{
			1: {ID: 1, Path: "pkg/legacy_anchor.go"},
			2: {ID: 2, Path: "pkg/neighbor_recent.go"},
			3: {ID: 3, Path: "pkg/neighbor_prev.go"},
			4: {ID: 4, Path: "pkg/neighbor_old.go"},
		},
	}
	cands := []ContextCandidate{
		{ItemKind: "file", FileID: 1, DisplayRef: "pkg/legacy_anchor.go", Priority: 100, FullTokens: 50, FullText: "anchor"},
		{ItemKind: "file", FileID: 4, DisplayRef: "pkg/neighbor_old.go", Priority: 75, FullTokens: 50, FullText: "old"},
		{ItemKind: "file", FileID: 3, DisplayRef: "pkg/neighbor_prev.go", Priority: 75, FullTokens: 50, FullText: "prev"},
		{ItemKind: "file", FileID: 2, DisplayRef: "pkg/neighbor_recent.go", Priority: 75, FullTokens: 50, FullText: "recent"},
		{ItemKind: "memory_note", MemoryID: "m1", DisplayRef: ".cos/memory/adr.md", Priority: 65, FullTokens: 50, FullText: "adr"},
	}

	applyRecencyBoosts(ctx, db, t.TempDir(), cg, cands)

	// Unrelated recent file must never be added.
	if len(cands) != 5 {
		t.Fatalf("expected 5 candidates, got %d", len(cands))
	}
	// Untouched anchor still outranks boosted depth-1 neighbor.
	if cands[0].Priority != 100 {
		t.Fatalf("anchor priority = %v, want 100", cands[0].Priority)
	}
	if cands[3].Priority != 85 || cands[2].Priority != 82 || cands[1].Priority != 75 {
		t.Fatalf("neighbor priorities = recent:%v prev:%v old:%v", cands[3].Priority, cands[2].Priority, cands[1].Priority)
	}
	if cands[3].Priority >= cands[0].Priority {
		t.Fatalf("boosted neighbor (%v) must stay strictly below anchor (%v)", cands[3].Priority, cands[0].Priority)
	}
	// Memory note priority must remain untouched.
	if cands[4].Priority != 65 {
		t.Fatalf("memory note priority = %v, want 65", cands[4].Priority)
	}

	// Under a tight budget (room for 2 items after reserve), anchor + most recent neighbor win.
	packed, _ := PackGreedy(cands, 120)
	if len(packed) != 2 || packed[0].Candidate.DisplayRef != "pkg/legacy_anchor.go" || packed[1].Candidate.DisplayRef != "pkg/neighbor_recent.go" {
		t.Fatalf("unexpected tight-budget packed order: %+v", packed)
	}
}
