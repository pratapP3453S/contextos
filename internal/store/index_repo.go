package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// ParsedFileRecord is a parsed file ready to be stored.
type ParsedFileRecord struct {
	Path        string
	Language    string
	ContentHash string
	SizeBytes   int64
	TokenCount  int
	IndexedAt   int64
	Symbols     []ParsedSymbolRecord
	Edges       []ParsedEdgeRecord
}

// ParsedSymbolRecord describes one extracted symbol.
type ParsedSymbolRecord struct {
	LocalIdx       int
	ParentLocalIdx int // -1 for none
	Name           string
	QualifiedName  string
	Kind           string
	Signature      string
	Docstring      string
	StartLine      int
	EndLine        int
	SigTokens      int
	BodyTokens     int
	BodyHash       string
}

// ParsedEdgeRecord describes an unresolved edge from a file.
type ParsedEdgeRecord struct {
	SrcSymbolLocalIdx int // -1 for none
	EdgeKind          string
	DstRawName        string
}

// FileHashRow is a lightweight file row used to skip unchanged files and estimate baseline tokens.
type FileHashRow struct {
	ID          int64
	Path        string
	Language    string
	ContentHash string
	SizeBytes   int64
	TokenCount  int
}

// SymbolTrieRow is the data loaded into the Radix Trie.
type SymbolTrieRow struct {
	ID            int64
	FileID        int64
	Name          string
	QualifiedName string
	Kind          string
	Signature     string
	Docstring     string
	FilePath      string
	StartLine     int
	EndLine       int
}

// SymbolSearchHit is a symbol with its FTS rank.
type SymbolSearchHit struct {
	SymbolTrieRow
	Score float64
}

// ListFileHashes returns existing file rows for a branch keyed by path.
func (d *DB) ListFileHashes(ctx context.Context, branchID string) (map[string]FileHashRow, error) {
	rows, err := d.reader().QueryContext(ctx,
		`SELECT id, path, language, content_hash, size_bytes, token_count FROM files WHERE branch_id = ?`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]FileHashRow{}
	for rows.Next() {
		var r FileHashRow
		if err := rows.Scan(&r.ID, &r.Path, &r.Language, &r.ContentHash, &r.SizeBytes, &r.TokenCount); err != nil {
			return nil, err
		}
		out[r.Path] = r
	}
	return out, rows.Err()
}

// ReplaceParsedFile upserts a file and replaces its symbols, FTS rows and edges.
// Returns the file id.
func (d *DB) ReplaceParsedFile(ctx context.Context, branchID string, pf ParsedFileRecord) (int64, error) {
	var fileID int64
	err := d.WithTx(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `SELECT id FROM files WHERE branch_id = ? AND path = ?`, branchID, pf.Path).Scan(&fileID); err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			res, err := tx.ExecContext(ctx,
				`INSERT INTO files(branch_id, path, language, content_hash, size_bytes, token_count, indexed_at)
				 VALUES(?, ?, ?, ?, ?, ?, ?)`,
				branchID, pf.Path, pf.Language, pf.ContentHash, pf.SizeBytes, pf.TokenCount, pf.IndexedAt)
			if err != nil {
				return err
			}
			fileID, err = res.LastInsertId()
			if err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx,
				`UPDATE files SET language = ?, content_hash = ?, size_bytes = ?, token_count = ?, indexed_at = ? WHERE id = ?`,
				pf.Language, pf.ContentHash, pf.SizeBytes, pf.TokenCount, pf.IndexedAt, fileID); err != nil {
				return err
			}
		}

		// Remove old FTS rows then old symbols/edges. Detach incoming symbol links
		// from unchanged callers first so FK cascades never delete their call edges;
		// ResolveEdges re-links them to the new symbol IDs afterwards.
		if _, err := tx.ExecContext(ctx, `UPDATE edges SET dst_symbol_id = NULL WHERE dst_symbol_id IN (SELECT id FROM symbols WHERE file_id = ?)`, fileID); err != nil {
			return err
		}
		if err := deleteSymbolsFTSForFile(ctx, tx, fileID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM symbols WHERE file_id = ?`, fileID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM edges WHERE src_file_id = ?`, fileID); err != nil {
			return err
		}

		localToDB := make([]int64, len(pf.Symbols))
		for i, s := range pf.Symbols {
			var parentID *int64
			if s.ParentLocalIdx >= 0 && s.ParentLocalIdx < len(localToDB) && localToDB[s.ParentLocalIdx] != 0 {
				p := localToDB[s.ParentLocalIdx]
				parentID = &p
			}
			res, err := tx.ExecContext(ctx,
				`INSERT INTO symbols(file_id, parent_id, name, qualified_name, kind, signature, docstring, start_line, end_line, sig_tokens, body_tokens, body_hash)
				 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				fileID, parentID, s.Name, s.QualifiedName, s.Kind, s.Signature, s.Docstring,
				s.StartLine, s.EndLine, s.SigTokens, s.BodyTokens, s.BodyHash)
			if err != nil {
				return err
			}
			symID, err := res.LastInsertId()
			if err != nil {
				return err
			}
			localToDB[i] = symID
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO symbols_fts(symbol_id, qualified_name, signature, docstring) VALUES(?, ?, ?, ?)`,
				symID, s.QualifiedName, s.Signature, s.Docstring); err != nil {
				return err
			}
		}

		for _, e := range pf.Edges {
			var srcSym *int64
			if e.SrcSymbolLocalIdx >= 0 && e.SrcSymbolLocalIdx < len(localToDB) && localToDB[e.SrcSymbolLocalIdx] != 0 {
				s := localToDB[e.SrcSymbolLocalIdx]
				srcSym = &s
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO edges(branch_id, src_file_id, src_symbol_id, edge_kind, dst_raw_name) VALUES(?, ?, ?, ?, ?)`,
				branchID, fileID, srcSym, e.EdgeKind, e.DstRawName); err != nil {
				return err
			}
		}
		return nil
	})
	return fileID, err
}

func deleteSymbolsFTSForFile(ctx context.Context, tx *sql.Tx, fileID int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM symbols WHERE file_id = ?`, fileID)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `DELETE FROM symbols_fts WHERE symbol_id = ?`, id); err != nil {
			return err
		}
	}
	return nil
}

// DeleteMissingFiles removes files whose path is not in keepPaths. Returns count deleted.
func (d *DB) DeleteMissingFiles(ctx context.Context, branchID string, keepPaths map[string]bool) (int, error) {
	deleted := 0
	err := d.WithTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id, path FROM files WHERE branch_id = ?`, branchID)
		if err != nil {
			return err
		}
		type row struct {
			id   int64
			path string
		}
		var victims []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.path); err != nil {
				rows.Close()
				return err
			}
			if !keepPaths[r.path] {
				victims = append(victims, r)
			}
		}
		rows.Close()
		for _, v := range victims {
			// Keep unchanged callers' outgoing edges as unresolved if the target returns.
			if _, err := tx.ExecContext(ctx, `UPDATE edges SET dst_symbol_id = NULL, dst_file_id = NULL WHERE dst_file_id = ?`, v.id); err != nil {
				return err
			}
			if err := deleteSymbolsFTSForFile(ctx, tx, v.id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM files WHERE id = ?`, v.id); err != nil {
				return err
			}
			deleted++
		}
		return nil
	})
	return deleted, err
}

func scanSymbolTrieRows(rows *sql.Rows) ([]SymbolTrieRow, error) {
	var out []SymbolTrieRow
	for rows.Next() {
		var r SymbolTrieRow
		if err := rows.Scan(&r.ID, &r.FileID, &r.Name, &r.QualifiedName, &r.Kind, &r.Signature, &r.Docstring, &r.FilePath, &r.StartLine, &r.EndLine); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// LoadSymbolsForTrie loads all symbols for a branch with their file paths.
func (d *DB) LoadSymbolsForTrie(ctx context.Context, branchID string) ([]SymbolTrieRow, error) {
	rows, err := d.reader().QueryContext(ctx,
		`SELECT s.id, s.file_id, s.name, s.qualified_name, s.kind, s.signature, s.docstring, f.path, s.start_line, s.end_line
		 FROM symbols s JOIN files f ON f.id = s.file_id
		 WHERE f.branch_id = ? ORDER BY s.id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSymbolTrieRows(rows)
}

// ListSymbolsForFile loads all symbols for a single file ordered by id.
func (d *DB) ListSymbolsForFile(ctx context.Context, fileID int64) ([]SymbolTrieRow, error) {
	rows, err := d.reader().QueryContext(ctx,
		`SELECT s.id, s.file_id, s.name, s.qualified_name, s.kind, s.signature, s.docstring, f.path, s.start_line, s.end_line
		 FROM symbols s JOIN files f ON f.id = s.file_id
		 WHERE s.file_id = ? ORDER BY s.id`, fileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSymbolTrieRows(rows)
}

// FindSymbolsExactOnBranch returns symbols whose name or qualified_name matches
// name case-insensitively, scoped to branchID when non-empty.
func (d *DB) FindSymbolsExactOnBranch(ctx context.Context, branchID, name string) ([]SymbolTrieRow, error) {
	key := strings.ToLower(name)
	if key == "" {
		return nil, nil
	}
	q := `SELECT s.id, s.file_id, s.name, s.qualified_name, s.kind, s.signature, s.docstring, f.path, s.start_line, s.end_line
		 FROM symbols s JOIN files f ON f.id = s.file_id
		 WHERE s.id IN (
			SELECT id FROM symbols WHERE LOWER(qualified_name) = ?
			UNION
			SELECT id FROM symbols WHERE LOWER(name) = ?
		 )`
	args := []any{key, key}
	if branchID != "" {
		q += ` AND f.branch_id = ?`
		args = append(args, branchID)
	}
	q += ` ORDER BY LOWER(s.qualified_name), s.id`
	rows, err := d.reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSymbolTrieRows(rows)
}

// SearchSymbolsPrefixOnBranch returns up to limit symbols whose name or
// qualified_name starts with prefix (case-insensitive, literal match), scoped
// to branchID when non-empty.
func (d *DB) SearchSymbolsPrefixOnBranch(ctx context.Context, branchID, prefix string, limit int) ([]SymbolTrieRow, error) {
	key := strings.ToLower(prefix)
	if key == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}
	// U+10FFFF bounds all valid UTF-8 strings sharing key without LIKE wildcard escaping.
	upper := key + "\U0010ffff"
	q := `SELECT s.id, s.file_id, s.name, s.qualified_name, s.kind, s.signature, s.docstring, f.path, s.start_line, s.end_line
		 FROM symbols s JOIN files f ON f.id = s.file_id
		 WHERE s.id IN (
			SELECT id FROM symbols WHERE LOWER(qualified_name) >= ? AND LOWER(qualified_name) <= ?
			UNION
			SELECT id FROM symbols WHERE LOWER(name) >= ? AND LOWER(name) <= ?
		 )`
	args := []any{key, upper, key, upper}
	if branchID != "" {
		q += ` AND f.branch_id = ?`
		args = append(args, branchID)
	}
	q += ` ORDER BY LOWER(s.qualified_name), s.id LIMIT ?`
	args = append(args, limit)
	rows, err := d.reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSymbolTrieRows(rows)
}

// sanitizeFTSTokens turns arbitrary query text into a safe FTS5 MATCH query.
func sanitizeFTSTokens(query string) string {
	fields := strings.FieldsFunc(query, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_')
	})
	var parts []string
	for _, f := range fields {
		if f == "" {
			continue
		}
		parts = append(parts, `"`+f+`"*`)
	}
	return strings.Join(parts, " OR ")
}

// SearchSymbolsFTS searches symbols_fts ordered by bm25 across all branches.
func (d *DB) SearchSymbolsFTS(ctx context.Context, query string, limit int) ([]SymbolSearchHit, error) {
	return d.SearchSymbolsFTSOnBranch(ctx, "", query, limit)
}

// SearchSymbolsFTSOnBranch searches symbols_fts scoped to branchID when non-empty,
// preventing stale symbols from other branches leaking into anchors and search.
func (d *DB) SearchSymbolsFTSOnBranch(ctx context.Context, branchID, query string, limit int) ([]SymbolSearchHit, error) {
	match := sanitizeFTSTokens(query)
	if match == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}
	q := `SELECT s.id, s.file_id, s.name, s.qualified_name, s.kind, s.signature, s.docstring, f.path, s.start_line, s.end_line, bm25(symbols_fts) AS score
		 FROM symbols_fts JOIN symbols s ON s.id = CAST(symbols_fts.symbol_id AS INTEGER)
		 JOIN files f ON f.id = s.file_id
		 WHERE symbols_fts MATCH ?`
	args := []any{match}
	if branchID != "" {
		q += ` AND f.branch_id = ?`
		args = append(args, branchID)
	}
	q += ` ORDER BY score LIMIT ?`
	args = append(args, limit)
	rows, err := d.reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SymbolSearchHit
	for rows.Next() {
		var h SymbolSearchHit
		if err := rows.Scan(&h.ID, &h.FileID, &h.Name, &h.QualifiedName, &h.Kind, &h.Signature, &h.Docstring, &h.FilePath, &h.StartLine, &h.EndLine, &h.Score); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
