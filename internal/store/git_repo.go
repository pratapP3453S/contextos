package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"path"
	"sort"
	"strings"
)

// CommitRecord mirrors a row in commits.
type CommitRecord struct {
	SHA          string
	BranchName   string
	AuthorName   string
	AuthorEmail  string
	Message      string
	ParentSHAs   []string
	FilesChanged []string
	CommittedAt  int64
}

// GraphFile is a file node.
type GraphFile struct {
	ID       int64
	Path     string
	Language string
}

// GraphSymbol is a symbol node.
type GraphSymbol struct {
	ID            int64
	FileID        int64
	Name          string
	QualifiedName string
	Kind          string
	StartLine     int
}

// GraphEdge is a directed edge A -> B (A imports or calls B).
type GraphEdge struct {
	ID          int64
	SrcFileID   int64
	DstFileID   int64 // 0 = unresolved
	SrcSymbolID int64 // 0 = none
	DstSymbolID int64 // 0 = unresolved
	Kind        string
	DstRawName  string
}

// GraphData holds all graph nodes and edges for one branch.
type GraphData struct {
	Files   []GraphFile
	Symbols []GraphSymbol
	Edges   []GraphEdge
}

// UpsertCommit inserts a commit if it does not exist yet.
func (d *DB) UpsertCommit(ctx context.Context, c CommitRecord) error {
	parents, _ := json.Marshal(nonNilStrings(c.ParentSHAs))
	files, _ := json.Marshal(nonNilStrings(c.FilesChanged))
	_, err := d.SQL.ExecContext(ctx,
		`INSERT OR IGNORE INTO commits(sha, branch_name, author_name, author_email, message, parent_shas, files_changed, committed_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
		c.SHA, c.BranchName, c.AuthorName, c.AuthorEmail, c.Message, string(parents), string(files), c.CommittedAt)
	return err
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// ListCommitsForFile returns recent commits that changed relPath.
func (d *DB) ListCommitsForFile(ctx context.Context, relPath string, limit int) ([]CommitRecord, error) {
	if limit <= 0 {
		limit = 10
	}
	like := `%"` + relPath + `"%`
	rows, err := d.reader().QueryContext(ctx,
		`SELECT sha, author_name, author_email, message, parent_shas, files_changed, committed_at
		 FROM commits WHERE files_changed LIKE ? ORDER BY committed_at DESC LIMIT ?`, like, limit*3)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CommitRecord
	for rows.Next() {
		var c CommitRecord
		var parents, files string
		if err := rows.Scan(&c.SHA, &c.AuthorName, &c.AuthorEmail, &c.Message, &parents, &files, &c.CommittedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(parents), &c.ParentSHAs)
		_ = json.Unmarshal([]byte(files), &c.FilesChanged)
		matched := false
		for _, f := range c.FilesChanged {
			if f == relPath {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		out = append(out, c)
		if len(out) >= limit {
			break
		}
	}
	return out, rows.Err()
}

// ListRecentCommits returns the newest commits regardless of file.
func (d *DB) ListRecentCommits(ctx context.Context, limit int) ([]CommitRecord, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := d.reader().QueryContext(ctx,
		`SELECT sha, author_name, author_email, message, parent_shas, files_changed, committed_at
		 FROM commits ORDER BY committed_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CommitRecord
	for rows.Next() {
		var c CommitRecord
		var parents, files string
		if err := rows.Scan(&c.SHA, &c.AuthorName, &c.AuthorEmail, &c.Message, &parents, &files, &c.CommittedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(parents), &c.ParentSHAs)
		_ = json.Unmarshal([]byte(files), &c.FilesChanged)
		out = append(out, c)
	}
	return out, rows.Err()
}

// ResolveEdges resolves unresolved import and call edges for a branch.
func (d *DB) ResolveEdges(ctx context.Context, branchID string) (int, error) {
	gd, err := d.LoadBranchGraph(ctx, branchID)
	if err != nil {
		return 0, err
	}
	filesByID := map[int64]GraphFile{}
	fileByPath := map[string]int64{}
	for _, f := range gd.Files {
		filesByID[f.ID] = f
		fileByPath[f.Path] = f.ID
	}

	// symbols by name, by file, and by directory+name (same-package heuristic).
	symsByName := map[string][]GraphSymbol{}
	symsByFile := map[int64][]GraphSymbol{}
	symsByDir := map[string][]GraphSymbol{}
	for _, s := range gd.Symbols {
		symsByName[s.Name] = append(symsByName[s.Name], s)
		symsByFile[s.FileID] = append(symsByFile[s.FileID], s)
		if f, ok := filesByID[s.FileID]; ok {
			key := path.Dir(f.Path) + "\x00" + s.Name
			symsByDir[key] = append(symsByDir[key], s)
		}
	}

	// Build srcFile -> imported file IDs (after resolving imports).
	importTargets := map[int64]map[int64]bool{}
	type pending struct {
		edge      GraphEdge
		dstFileID int64
	}
	var updates []pending

	for _, e := range gd.Edges {
		if strings.EqualFold(e.Kind, "imports") && e.DstFileID == 0 && e.SrcFileID != 0 {
			srcFile, ok := filesByID[e.SrcFileID]
			if !ok {
				continue
			}
			if dst, ok := resolveImportTarget(e.DstRawName, srcFile.Path, gd.Files); ok {
				updates = append(updates, pending{edge: e, dstFileID: dst})
				if importTargets[e.SrcFileID] == nil {
					importTargets[e.SrcFileID] = map[int64]bool{}
				}
				importTargets[e.SrcFileID][dst] = true
			}
		}
	}
	// Also include already-resolved import edges in importTargets.
	for _, e := range gd.Edges {
		if strings.EqualFold(e.Kind, "imports") && e.DstFileID != 0 {
			if importTargets[e.SrcFileID] == nil {
				importTargets[e.SrcFileID] = map[int64]bool{}
			}
			importTargets[e.SrcFileID][e.DstFileID] = true
		}
	}
	// Sorted slices so multi-package name collisions resolve deterministically.
	importTargetsSorted := map[int64][]int64{}
	for srcID, set := range importTargets {
		for fid := range set {
			importTargetsSorted[srcID] = append(importTargetsSorted[srcID], fid)
		}
		sort.Slice(importTargetsSorted[srcID], func(i, j int) bool { return importTargetsSorted[srcID][i] < importTargetsSorted[srcID][j] })
	}

	var stale []int64
	for _, e := range gd.Edges {
		if !strings.EqualFold(e.Kind, "calls") || e.DstSymbolID != 0 || e.SrcFileID == 0 {
			continue
		}
		srcFile, ok := filesByID[e.SrcFileID]
		if !ok {
			continue
		}
		name := strings.TrimSpace(e.DstRawName)
		if name == "" {
			continue
		}
		// 1. Same file.
		dstSym := matchSymInFile(symsByFile[e.SrcFileID], name)
		// 2. Imported files (deterministic order).
		if dstSym == nil {
			for _, fid := range importTargetsSorted[e.SrcFileID] {
				if s := matchSymInFile(symsByFile[fid], name); s != nil {
					dstSym = s
					break
				}
			}
		}
		// 3. Unambiguous symbol in the same directory/package (Go same-package calls have no import edge).
		if dstSym == nil {
			dstSym = uniqueSymByName(symsByDir[path.Dir(srcFile.Path)+"\x00"+name])
		}
		// 4. Fallback: globally unique symbol name.
		if dstSym == nil {
			if cands := symsByName[name]; len(cands) == 1 {
				c := cands[0]
				dstSym = &c
			}
		}
		if dstSym != nil {
			ed := e
			ed.DstSymbolID = dstSym.ID
			ed.DstFileID = dstSym.FileID
			updates = append(updates, pending{edge: ed, dstFileID: dstSym.FileID})
		} else if e.DstFileID != 0 {
			// Target symbol disappeared: clear stale file link so FileGraph stays accurate.
			stale = append(stale, e.ID)
		}
	}

	if len(updates) == 0 && len(stale) == 0 {
		return 0, nil
	}
	err = d.WithTx(ctx, func(tx *sql.Tx) error {
		for _, u := range updates {
			if _, err := tx.ExecContext(ctx,
				`UPDATE edges SET dst_file_id = ?, dst_symbol_id = ? WHERE id = ?`,
				nullIfZero(u.dstFileID), nullIfZero(u.edge.DstSymbolID), u.edge.ID); err != nil {
				return err
			}
		}
		for _, id := range stale {
			if _, err := tx.ExecContext(ctx,
				`UPDATE edges SET dst_file_id = NULL, dst_symbol_id = NULL WHERE id = ?`, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(updates), nil
}

// matchSymInFile finds a symbol by name in a file's symbol list (ordered by ID),
// preferring callable kinds when both callable and non-callable share a name.
func matchSymInFile(syms []GraphSymbol, name string) *GraphSymbol {
	for i := range syms {
		if syms[i].Name == name && (syms[i].Kind == "function" || syms[i].Kind == "method") {
			return &syms[i]
		}
	}
	for i := range syms {
		if syms[i].Name == name {
			return &syms[i]
		}
	}
	return nil
}

func uniqueSymByName(cands []GraphSymbol) *GraphSymbol {
	var onlyCallable *GraphSymbol
	nCallable := 0
	for i := range cands {
		if cands[i].Kind == "function" || cands[i].Kind == "method" {
			nCallable++
			onlyCallable = &cands[i]
		}
	}
	if nCallable == 1 {
		return onlyCallable
	}
	if len(cands) == 1 {
		c := cands[0]
		return &c
	}
	return nil
}

func nullIfZero(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

// LoadBranchGraph reads files, symbols and edges for a branch from a single
// WAL read-only snapshot so concurrent writers cannot produce a torn graph.
func (d *DB) LoadBranchGraph(ctx context.Context, branchID string) (GraphData, error) {
	var gd GraphData
	tx, err := d.reader().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return gd, err
	}
	defer tx.Rollback()

	frows, err := tx.QueryContext(ctx, `SELECT id, path, language FROM files WHERE branch_id = ? ORDER BY id`, branchID)
	if err != nil {
		return gd, err
	}
	for frows.Next() {
		var f GraphFile
		if err := frows.Scan(&f.ID, &f.Path, &f.Language); err != nil {
			frows.Close()
			return gd, err
		}
		gd.Files = append(gd.Files, f)
	}
	frows.Close()
	if err := frows.Err(); err != nil {
		return gd, err
	}

	srows, err := tx.QueryContext(ctx,
		`SELECT s.id, s.file_id, s.name, s.qualified_name, s.kind, s.start_line
		 FROM symbols s JOIN files f ON f.id = s.file_id WHERE f.branch_id = ? ORDER BY s.id`, branchID)
	if err != nil {
		return gd, err
	}
	for srows.Next() {
		var s GraphSymbol
		if err := srows.Scan(&s.ID, &s.FileID, &s.Name, &s.QualifiedName, &s.Kind, &s.StartLine); err != nil {
			srows.Close()
			return gd, err
		}
		gd.Symbols = append(gd.Symbols, s)
	}
	srows.Close()
	if err := srows.Err(); err != nil {
		return gd, err
	}

	erows, err := tx.QueryContext(ctx,
		`SELECT id, COALESCE(src_file_id,0), COALESCE(dst_file_id,0), COALESCE(src_symbol_id,0), COALESCE(dst_symbol_id,0), edge_kind, dst_raw_name
		 FROM edges WHERE branch_id = ? ORDER BY id`, branchID)
	if err != nil {
		return gd, err
	}
	for erows.Next() {
		var e GraphEdge
		if err := erows.Scan(&e.ID, &e.SrcFileID, &e.DstFileID, &e.SrcSymbolID, &e.DstSymbolID, &e.Kind, &e.DstRawName); err != nil {
			erows.Close()
			return gd, err
		}
		gd.Edges = append(gd.Edges, e)
	}
	erows.Close()
	return gd, erows.Err()
}

var importExts = []string{".ts", ".tsx", ".js", ".jsx", ".py", ".php", ".rb", ".c", ".h", ".cpp", ".hpp", ".go", ".java", ".kt", ".cs", ".rs"}

// resolveImportTarget maps an import statement to a file id in the repo.
func resolveImportTarget(raw, srcPath string, files []GraphFile) (int64, bool) {
	cleaned := cleanImportRaw(raw)
	if cleaned == "" {
		return 0, false
	}
	dir := path.Dir(srcPath)

	tryCandidates := func(base string, relative bool) (int64, bool) {
		var candidates []string
		if relative {
			joined := path.Clean(path.Join(dir, base))
			candidates = append(candidates, joined)
		} else {
			candidates = append(candidates, base)
		}
		expand := func(c string) []string {
			out := []string{c}
			for _, ext := range importExts {
				out = append(out, c+ext)
			}
			for _, idx := range []string{"/index.ts", "/index.tsx", "/index.js", "/index.jsx", "/__init__.py"} {
				out = append(out, c+idx)
			}
			return out
		}
		var all []string
		for _, c := range candidates {
			all = append(all, expand(c)...)
		}
		for _, target := range all {
			for _, f := range files {
				if f.Path == target || strings.EqualFold(f.Path, target) {
					return f.ID, true
				}
				if relative {
					continue
				}
				// Suffix match for package/module paths.
				if strings.HasSuffix(f.Path, "/"+target) {
					return f.ID, true
				}
				// Directory suffix match (Go packages etc).
				fdir := path.Dir(f.Path)
				if fdir == target || strings.HasSuffix(fdir, "/"+target) {
					return f.ID, true
				}
			}
		}
		// Python package dir: base may match a file in a subdirectory.
		if relative {
			abs := path.Clean(path.Join(dir, base))
			for _, f := range files {
				if strings.HasPrefix(f.Path, abs+"/") {
					return f.ID, true
				}
			}
		}
		return 0, false
	}

	if strings.HasPrefix(cleaned, "./") || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return tryCandidates(strings.TrimPrefix(cleaned, "/"), true)
	}
	if strings.HasPrefix(cleaned, ".") {
		// Python relative: ".foo" / "..bar"
		dots := 0
		for dots < len(cleaned) && cleaned[dots] == '.' {
			dots++
		}
		base := strings.TrimPrefix(cleaned[dots:], "/")
		up := ""
		for i := 1; i < dots; i++ {
			up += "../"
		}
		candidate := up + base
		if candidate == "" {
			candidate = "."
		}
		return tryCandidates(candidate, true)
	}
	if id, ok := tryCandidates(cleaned, false); ok {
		return id, true
	}
	// Try replacing dots with slashes (dotted imports).
	if strings.Contains(cleaned, ".") {
		slashed := strings.ReplaceAll(cleaned, ".", "/")
		if id, ok := tryCandidates(slashed, false); ok {
			return id, true
		}
	}
	// Try last path segments progressively ("github.com/a/b/internal/x" -> "internal/x").
	parts := strings.Split(cleaned, "/")
	for i := 1; i < len(parts); i++ {
		suffix := strings.Join(parts[i:], "/")
		if suffix == "" {
			continue
		}
		if id, ok := tryCandidates(suffix, false); ok {
			return id, true
		}
	}
	return 0, false
}

func cleanImportRaw(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// Include with angle brackets: system header, not local.
	if strings.HasPrefix(s, "#include") {
		s = strings.TrimSpace(strings.TrimPrefix(s, "#include"))
	}
	if strings.HasPrefix(s, "<") {
		if i := strings.Index(s, ">"); i > 0 {
			return strings.TrimSpace(s[1:i])
		}
	}
	// Quoted string in import.
	if i := strings.IndexAny(s, "\"'`"); i >= 0 {
		q := s[i]
		if j := strings.IndexByte(s[i+1:], q); j >= 0 {
			inner := s[i+1 : i+1+j]
			// Go import alias like `alias "path"`.
			if q != '\'' || strings.Contains(s, "require") || strings.HasPrefix(s, "#include") {
				return strings.TrimSpace(inner)
			}
			return strings.TrimSpace(inner)
		}
	}
	// Strip keywords.
	fields := strings.Fields(s)
	for len(fields) > 0 {
		f0 := fields[0]
		switch f0 {
		case "import", "from", "using", "use", "require", "require_relative", "include", "static", "pub":
			fields = fields[1:]
			continue
		}
		break
	}
	s = strings.Join(fields, " ")
	// Python: `from X import Y` -> X
	if idx := strings.Index(s, " import "); idx >= 0 {
		s = s[:idx]
	}
	s = strings.TrimRight(s, ";")
	s = strings.Trim(s, "()")
	s = strings.TrimSpace(s)
	// PHP / namespace backslashes.
	s = strings.ReplaceAll(s, "\\", "/")
	// Go imports sometimes quoted inside: already handled.
	s = strings.TrimPrefix(s, "/")
	if strings.Contains(s, " ") {
		s = strings.Fields(s)[0]
	}
	return s
}
