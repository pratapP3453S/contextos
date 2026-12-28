package parser

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/store"
)

// SyncStats summarises one sync run.
type SyncStats struct {
	Scanned    int
	Parsed     int
	Skipped    int
	Deleted    int
	Symbols    int
	Frameworks []string
}

type parseJob struct {
	entry WalkEntry
}

type parseResult struct {
	rec store.ParsedFileRecord
	err error
}

// SyncRepo scans the repo, parses changed files in parallel and stores results.
// Only the main goroutine writes to SQLite.
func SyncRepo(ctx context.Context, db *store.DB, repoRoot, branchID string, cfg config.Config) (SyncStats, error) {
	var stats SyncStats
	entries, err := WalkRepo(repoRoot, cfg.IgnorePaths)
	if err != nil {
		return stats, err
	}
	stats.Scanned = len(entries)
	stats.Frameworks = DetectFrameworks(repoRoot)

	existing, err := db.ListFileHashes(ctx, branchID)
	if err != nil {
		return stats, err
	}

	// One-time per-branch full re-parse to rebuild call edges that older versions
	// cascade-deleted when re-indexing their target symbols.
	markerKey := "calls_edges_v2:" + branchID
	var marker string
	_ = db.SQL.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, markerKey).Scan(&marker)
	forceReparse := marker != "1"

	var jobs []parseJob
	keep := make(map[string]bool, len(entries))
	for _, e := range entries {
		keep[e.RelPath] = true
		if old, ok := existing[e.RelPath]; !forceReparse && ok {
			src, err := os.ReadFile(e.AbsPath)
			if err == nil && HashBytes(src) == old.ContentHash && old.Language == e.Language {
				stats.Skipped++
				continue
			}
		}
		jobs = append(jobs, parseJob{entry: e})
	}

	if len(jobs) > 0 {
		workers := runtime.NumCPU()
		if workers < 2 {
			workers = 2
		}
		if workers > len(jobs) {
			workers = len(jobs)
		}
		jobCh := make(chan parseJob)
		resCh := make(chan parseResult)
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := range jobCh {
					src, err := os.ReadFile(j.entry.AbsPath)
					if err != nil {
						resCh <- parseResult{err: err}
						continue
					}
					rec, err := ParseFile(j.entry.RelPath, j.entry.Language, src)
					resCh <- parseResult{rec: rec, err: err}
				}
			}()
		}
		go func() {
			wg.Wait()
			close(resCh)
		}()
		go func() {
			for _, j := range jobs {
				select {
				case <-ctx.Done():
					close(jobCh)
					return
				case jobCh <- j:
				}
			}
			close(jobCh)
		}()

		for res := range resCh {
			if res.err != nil {
				continue
			}
			if _, err := db.ReplaceParsedFile(ctx, branchID, res.rec); err != nil {
				return stats, err
			}
			stats.Parsed++
			stats.Symbols += len(res.rec.Symbols)
		}
	}

	deleted, err := db.DeleteMissingFiles(ctx, branchID, keep)
	if err != nil {
		return stats, err
	}
	stats.Deleted = deleted

	if err := WriteSitemap(ctx, db, repoRoot, branchID, stats.Frameworks); err != nil {
		return stats, err
	}
	if forceReparse {
		_, _ = db.SQL.ExecContext(ctx, `INSERT OR REPLACE INTO meta(key, value, updated_at) VALUES(?, '1', strftime('%s','now')*1000)`, markerKey)
	}
	return stats, nil
}

// WriteSitemap writes .cos/sitemap.json with frameworks, directory counts and top symbols.
func WriteSitemap(ctx context.Context, db *store.DB, repoRoot, branchID string, frameworks []string) error {
	cosDir := filepath.Join(repoRoot, ".cos")
	if err := os.MkdirAll(cosDir, 0o755); err != nil {
		return err
	}
	rows, err := db.ListFileHashes(ctx, branchID)
	if err != nil {
		return err
	}
	dirCount := map[string]int{}
	for path := range rows {
		dir := "."
		if i := strings.LastIndex(path, "/"); i >= 0 {
			dir = path[:i]
		}
		dirCount[dir]++
	}
	type dirEntry struct {
		Path  string `json:"path"`
		Files int    `json:"files"`
	}
	dirs := make([]dirEntry, 0, len(dirCount))
	for d, n := range dirCount {
		dirs = append(dirs, dirEntry{Path: d, Files: n})
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].Path < dirs[j].Path })
	if dirs == nil {
		dirs = []dirEntry{}
	}

	syms, _ := db.LoadSymbolsForTrie(ctx, branchID)
	names := make([]string, 0, len(syms))
	for _, s := range syms {
		names = append(names, s.QualifiedName)
	}
	sort.Strings(names)
	if len(names) > 50 {
		names = names[:50]
	}
	if names == nil {
		names = []string{}
	}
	if frameworks == nil {
		frameworks = []string{}
	}

	filePaths := make([]string, 0, len(rows))
	for path := range rows {
		filePaths = append(filePaths, path)
	}
	arch := DetectArchitecture(repoRoot, filePaths)
	// Merge workspace frameworks into top-level frameworks list for monorepos.
	fwSet := map[string]bool{}
	for _, fw := range frameworks {
		fwSet[fw] = true
	}
	for _, ws := range arch.Workspaces {
		for _, fw := range ws.Frameworks {
			fwSet[fw] = true
		}
	}
	if len(fwSet) > 0 {
		frameworks = make([]string, 0, len(fwSet))
		for fw := range fwSet {
			frameworks = append(frameworks, fw)
		}
		sort.Strings(frameworks)
	}

	sitemap := map[string]any{
		"version":     "2",
		"patterns":    arch.Patterns,
		"workspaces":  arch.Workspaces,
		"role_map":    arch.RoleMap,
		"frameworks":  frameworks,
		"dirs":        dirs,
		"top_symbols": names,
	}
	b, err := json.MarshalIndent(sitemap, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(cosDir, "sitemap.json"), b, 0o644)
}

// SyncOneFile parses and stores one file (used by the watcher).
func SyncOneFile(ctx context.Context, db *store.DB, repoRoot, branchID, relPath string) error {
	lang := DetectLanguage(relPath)
	if lang == "" {
		return nil
	}
	abs := filepath.Join(repoRoot, filepath.FromSlash(relPath))
	src, err := os.ReadFile(abs)
	if err != nil {
		return err
	}
	if len(src) > maxFileSize {
		return nil
	}
	rec, err := ParseFile(filepath.ToSlash(relPath), lang, src)
	if err != nil {
		return err
	}
	_, err = db.ReplaceParsedFile(ctx, branchID, rec)
	return err
}

// PrintStats prints a compact summary line.
func (s SyncStats) String() string {
	fw := "none"
	if len(s.Frameworks) > 0 {
		fw = strings.Join(s.Frameworks, ", ")
	}
	return fmt.Sprintf("Scanned: %d | Parsed: %d | Skipped: %d | Symbols: %d | Frameworks: %s", s.Scanned, s.Parsed, s.Skipped, s.Symbols, fw)
}
