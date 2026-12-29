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

func TestCountMemoryNotesWikiDocDistinctBase(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, n := range []MemoryNote{
		{NoteKind: "wiki_doc", Title: "Guide — A", Body: "a", FilePath: "context/guide.md#a", Source: "human", Status: "active", CreatedAt: 1, UpdatedAt: 1},
		{NoteKind: "wiki_doc", Title: "Guide — B", Body: "b", FilePath: "context/guide.md#b", Source: "human", Status: "active", CreatedAt: 1, UpdatedAt: 1},
		{NoteKind: "wiki_doc", Title: "Short", Body: "c", FilePath: "context/short.md", Source: "human", Status: "active", CreatedAt: 1, UpdatedAt: 1},
		{NoteKind: "adr", Title: "ADR", Body: "d", FilePath: ".cos/memory/decisions/001.md", Source: "human", Status: "active", CreatedAt: 1, UpdatedAt: 1},
	} {
		if _, err := db.UpsertMemoryNote(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	docs, err := db.CountMemoryNotes(ctx, "wiki_doc")
	if err != nil || docs != 2 {
		t.Fatalf("CountMemoryNotes(wiki_doc) = %d (err=%v), want 2", docs, err)
	}
	rows, err := db.ListMemoryNotesByKind(ctx, "wiki_doc")
	if err != nil || len(rows) != 3 {
		t.Fatalf("ListMemoryNotesByKind(wiki_doc) = %d (err=%v), want 3", len(rows), err)
	}
	total, err := db.CountMemoryNotes(ctx, "")
	if err != nil || total != 4 {
		t.Fatalf("CountMemoryNotes(all) = %d (err=%v), want 4", total, err)
	}
}
