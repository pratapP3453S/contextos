package graph

import (
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// BlastTarget is a resolved blast-radius target: either a file (FileID != 0)
// or one or more symbols (len(SymbolIDs) > 0, FileID == 0).
type BlastTarget struct {
	FileID    int64
	FilePath  string
	SymbolIDs []int64
	Label     string
}

// SourceFileIDs returns the target's file (for file targets) or the unique sorted
// files containing the target symbols (for symbol targets).
func (t BlastTarget) SourceFileIDs(cg *CodeGraph) []int64 {
	if t.FileID != 0 {
		return []int64{t.FileID}
	}
	seen := map[int64]bool{}
	var out []int64
	for _, sid := range t.SymbolIDs {
		if s, ok := cg.SymbolsByID[sid]; ok && !seen[s.FileID] {
			seen[s.FileID] = true
			out = append(out, s.FileID)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// ResolveBlastTarget resolves a file path, path:Symbol, qualified symbol name or
// short symbol name. File paths/suffixes win first so existing file targets behave
// identically; symbol names resolve to symbols rather than their containing file.
func ResolveBlastTarget(cg *CodeGraph, target string) BlastTarget {
	t := filepath.ToSlash(strings.TrimSpace(target))
	if t == "" {
		return BlastTarget{}
	}
	if id, ok := cg.FileIDByPath[t]; ok {
		return BlastTarget{FileID: id, FilePath: t, Label: t}
	}
	// Explicit file.go:Symbol form.
	if i := strings.LastIndexByte(t, ':'); i > 0 && i < len(t)-1 {
		if fid, fpath := matchBlastFile(cg, t[:i]); fid != 0 {
			symPart := t[i+1:]
			var ids []int64
			for sid, s := range cg.SymbolsByID {
				if s.FileID == fid && (s.Name == symPart || s.QualifiedName == symPart) {
					ids = append(ids, sid)
				}
			}
			if len(ids) > 0 {
				sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
				return BlastTarget{FilePath: fpath, SymbolIDs: ids, Label: symPart}
			}
		}
	}
	if fid, fpath := matchBlastFile(cg, t); fid != 0 {
		return BlastTarget{FileID: fid, FilePath: fpath, Label: fpath}
	}
	if sid, ok := cg.SymbolsByQName[t]; ok {
		if s, ok := cg.SymbolsByID[sid]; ok {
			return BlastTarget{FilePath: cg.FilesByID[s.FileID].Path, SymbolIDs: []int64{sid}, Label: t}
		}
	}
	if ids := cg.SymbolsByName[t]; len(ids) > 0 {
		cp := append([]int64(nil), ids...)
		sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
		fp := ""
		if s, ok := cg.SymbolsByID[cp[0]]; ok {
			fp = cg.FilesByID[s.FileID].Path
		}
		return BlastTarget{FilePath: fp, SymbolIDs: cp, Label: t}
	}
	return BlastTarget{}
}

func matchBlastFile(cg *CodeGraph, t string) (int64, string) {
	if id, ok := cg.FileIDByPath[t]; ok {
		return id, t
	}
	paths := make([]string, 0, len(cg.FileIDByPath))
	for p := range cg.FileIDByPath {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if strings.HasSuffix(p, "/"+t) || (path.Base(p) == path.Base(t) && !strings.Contains(t, "/")) {
			return cg.FileIDByPath[p], p
		}
	}
	return 0, ""
}
