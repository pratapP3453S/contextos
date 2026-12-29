package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// MemoryNote mirrors a row in memory_notes.
type MemoryNote struct {
	ID         string
	NoteKind   string
	Title      string
	Body       string
	FilePath   string
	CommitSHA  string
	TargetPath string
	TargetSym  string
	Source     string
	Status     string
	CreatedAt  int64
	UpdatedAt  int64
}

// UpsertMemoryNote inserts or updates a note by file_path, keeping the original
// ID, and refreshes its memory_fts row. Returns the note ID.
func (d *DB) UpsertMemoryNote(ctx context.Context, n MemoryNote) (string, error) {
	var id string
	err := d.WithTx(ctx, func(tx *sql.Tx) error {
		// Keep the FK on commit_sha valid: clear it when the commit is unknown.
		if n.CommitSHA != "" {
			var found string
			if err := tx.QueryRowContext(ctx, `SELECT sha FROM commits WHERE sha = ?`, n.CommitSHA).Scan(&found); err != nil {
				n.CommitSHA = ""
			}
		}
		var existing string
		err := tx.QueryRowContext(ctx, `SELECT id FROM memory_notes WHERE file_path = ?`, n.FilePath).Scan(&existing)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			id = n.ID
			if id == "" {
				id = NewID()
			}
			if n.Status == "" {
				n.Status = "active"
			}
			_, err = tx.ExecContext(ctx,
				`INSERT INTO memory_notes(id, note_kind, title, body, file_path, commit_sha, target_path, target_sym, source, status, created_at, updated_at)
				 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				id, n.NoteKind, n.Title, n.Body, n.FilePath, nullStr(n.CommitSHA), nullStr(n.TargetPath), nullStr(n.TargetSym),
				n.Source, n.Status, n.CreatedAt, n.UpdatedAt)
			if err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			id = existing
			_, err = tx.ExecContext(ctx,
				`UPDATE memory_notes SET note_kind = ?, title = ?, body = ?, commit_sha = ?, target_path = ?, target_sym = ?, source = ?, status = ?, updated_at = ? WHERE id = ?`,
				n.NoteKind, n.Title, n.Body, nullStr(n.CommitSHA), nullStr(n.TargetPath), nullStr(n.TargetSym), n.Source, n.Status, n.UpdatedAt, id)
			if err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM memory_fts WHERE memory_id = ?`, id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO memory_fts(memory_id, title, body, target_path) VALUES(?, ?, ?, ?)`,
			id, n.Title, n.Body, n.TargetPath)
		return err
	})
	return id, err
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func scanMemoryNote(sc interface{ Scan(...any) error }) (MemoryNote, error) {
	var n MemoryNote
	var commitSHA, targetPath, targetSym sql.NullString
	err := sc.Scan(&n.ID, &n.NoteKind, &n.Title, &n.Body, &n.FilePath, &commitSHA, &targetPath, &targetSym, &n.Source, &n.Status, &n.CreatedAt, &n.UpdatedAt)
	if err != nil {
		return n, err
	}
	n.CommitSHA = commitSHA.String
	n.TargetPath = targetPath.String
	n.TargetSym = targetSym.String
	return n, nil
}

const memoryCols = `id, note_kind, title, body, file_path, commit_sha, target_path, target_sym, source, status, created_at, updated_at`

// GetMemoryByCommit returns the note linked to a commit SHA.
func (d *DB) GetMemoryByCommit(ctx context.Context, sha string) (MemoryNote, error) {
	row := d.reader().QueryRowContext(ctx, `SELECT `+memoryCols+` FROM memory_notes WHERE commit_sha = ? ORDER BY updated_at DESC LIMIT 1`, sha)
	return scanMemoryNote(row)
}

// ListMemoryForPath returns active (non-superseded) notes whose target_path matches path.
func (d *DB) ListMemoryForPath(ctx context.Context, path string) ([]MemoryNote, error) {
	rows, err := d.reader().QueryContext(ctx, `SELECT `+memoryCols+` FROM memory_notes WHERE target_path = ? AND status <> 'superseded' ORDER BY updated_at DESC`, path)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MemoryNote
	for rows.Next() {
		n, err := scanMemoryNote(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// ListMemoryForModules returns all notes whose target_path (or its basename)
// matches any of the given lowercase module names, without a row cap.
func (d *DB) ListMemoryForModules(ctx context.Context, modules []string) ([]MemoryNote, error) {
	if len(modules) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool, len(modules))
	var args []any
	var placeholders []string
	for _, m := range modules {
		m = strings.ToLower(strings.TrimSpace(m))
		if m == "" || seen[m] {
			continue
		}
		seen[m] = true
		args = append(args, m)
		placeholders = append(placeholders, "?")
	}
	if len(args) == 0 {
		return nil, nil
	}
	in := strings.Join(placeholders, ",")
	q := `SELECT ` + memoryCols + ` FROM memory_notes
		WHERE status <> 'superseded' AND target_path IS NOT NULL AND target_path <> '' AND (
			LOWER(target_path) IN (` + in + `)
			OR LOWER(CASE WHEN instr(target_path, '/') > 0 THEN substr(target_path, length(rtrim(target_path, replace(target_path, '/', ''))) + 1) ELSE target_path END) IN (` + in + `)
		)
		ORDER BY updated_at DESC`
	queryArgs := append(append([]any{}, args...), args...)
	rows, err := d.reader().QueryContext(ctx, q, queryArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MemoryNote
	for rows.Next() {
		n, err := scanMemoryNote(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// ListMemoryNotes returns all notes, newest first.
func (d *DB) ListMemoryNotes(ctx context.Context, limit int) ([]MemoryNote, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := d.reader().QueryContext(ctx, `SELECT `+memoryCols+` FROM memory_notes ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MemoryNote
	for rows.Next() {
		n, err := scanMemoryNote(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// SearchMemoryFTS searches memory_fts ordered by bm25.
func (d *DB) SearchMemoryFTS(ctx context.Context, query string, limit int) ([]MemoryNote, error) {
	match := sanitizeFTSTokens(query)
	if match == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 5
	}
	rows, err := d.reader().QueryContext(ctx,
		`SELECT n.id, n.note_kind, n.title, n.body, n.file_path, n.commit_sha, n.target_path, n.target_sym, n.source, n.status, n.created_at, n.updated_at
		 FROM memory_fts JOIN memory_notes n ON n.id = CAST(memory_fts.memory_id AS TEXT)
		 WHERE memory_fts MATCH ? AND n.status <> 'superseded' ORDER BY bm25(memory_fts) LIMIT ?`, match, limit)
	if err != nil {
		// Memory FTS may be empty before Phase 5; do not break callers.
		if strings.Contains(err.Error(), "no such") {
			return nil, nil
		}
		return nil, err
	}
	defer rows.Close()
	var out []MemoryNote
	for rows.Next() {
		n, err := scanMemoryNote(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// DeleteMemoryNote removes a note and its memory_fts row.
func (d *DB) DeleteMemoryNote(ctx context.Context, id string) error {
	return d.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM memory_fts WHERE memory_id = ?`, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM memory_notes WHERE id = ?`, id)
		return err
	})
}

// ListMemoryNotesByKind returns all notes of a single note_kind without truncation.
func (d *DB) ListMemoryNotesByKind(ctx context.Context, kind string) ([]MemoryNote, error) {
	rows, err := d.reader().QueryContext(ctx, `SELECT `+memoryCols+` FROM memory_notes WHERE note_kind = ? ORDER BY file_path`, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MemoryNote
	for rows.Next() {
		n, err := scanMemoryNote(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// CountMemoryNotes counts notes by kind (for wiki_doc, counts distinct base docs
// rather than individual section chunks keyed as path#section).
func (d *DB) CountMemoryNotes(ctx context.Context, kind string) (int, error) {
	var n int
	var err error
	switch kind {
	case "":
		err = d.reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM memory_notes`).Scan(&n)
	case "wiki_doc":
		err = d.reader().QueryRowContext(ctx,
			`SELECT COUNT(DISTINCT CASE WHEN instr(file_path, '#') > 0 THEN substr(file_path, 1, instr(file_path, '#') - 1) ELSE file_path END)
			 FROM memory_notes WHERE note_kind = ?`, kind).Scan(&n)
	default:
		err = d.reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM memory_notes WHERE note_kind = ?`, kind).Scan(&n)
	}
	return n, err
}

// CountFiles returns the number of indexed files for a branch.
func (d *DB) CountFiles(ctx context.Context, branchID string) (int, error) {
	var n int
	err := d.reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM files WHERE branch_id = ?`, branchID).Scan(&n)
	return n, err
}

// CountSymbols returns the number of indexed symbols for a branch.
func (d *DB) CountSymbols(ctx context.Context, branchID string) (int, error) {
	var n int
	err := d.reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM symbols s JOIN files f ON f.id = s.file_id WHERE f.branch_id = ?`, branchID).Scan(&n)
	return n, err
}

// CountEdges returns the number of edges for a branch.
func (d *DB) CountEdges(ctx context.Context, branchID string) (int, error) {
	var n int
	err := d.reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM edges WHERE branch_id = ?`, branchID).Scan(&n)
	return n, err
}
