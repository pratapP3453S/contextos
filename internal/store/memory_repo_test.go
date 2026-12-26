package store

import (
	"context"
	"testing"
)

func TestMemoryRepoUpsertSearchDelete(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	id, err := db.UpsertMemoryNote(ctx, MemoryNote{
		NoteKind: "adr", Title: "Use JWT", Body: "Stateless auth for mobile clients",
		FilePath: ".cos/memory/decisions/001.md", TargetPath: "auth/jwt.go", Source: "human", Status: "active", CreatedAt: 1, UpdatedAt: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Upsert same file_path keeps ID and updates body.
	id2, err := db.UpsertMemoryNote(ctx, MemoryNote{
		NoteKind: "adr", Title: "Use JWT", Body: "Stateless auth for mobile and web clients",
		FilePath: ".cos/memory/decisions/001.md", TargetPath: "auth/jwt.go", Source: "human", Status: "active", CreatedAt: 1, UpdatedAt: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if id2 != id {
		t.Fatalf("id changed: %s != %s", id2, id)
	}
	var ftsCount int
	_ = db.SQL.QueryRow(`SELECT COUNT(*) FROM memory_fts`).Scan(&ftsCount)
	if ftsCount != 1 {
		t.Fatalf("memory_fts rows = %d, want 1", ftsCount)
	}
	hits, err := db.SearchMemoryFTS(ctx, "stateless mobile", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != id {
		t.Fatalf("hits = %+v", hits)
	}
	pathNotes, err := db.ListMemoryForPath(ctx, "auth/jwt.go")
	if err != nil || len(pathNotes) != 1 {
		t.Fatalf("path notes = %+v err=%v", pathNotes, err)
	}
	if err := db.DeleteMemoryNote(ctx, id); err != nil {
		t.Fatal(err)
	}
	_ = db.SQL.QueryRow(`SELECT COUNT(*) FROM memory_fts`).Scan(&ftsCount)
	if ftsCount != 0 {
		t.Fatalf("orphan memory_fts rows = %d", ftsCount)
	}
}
