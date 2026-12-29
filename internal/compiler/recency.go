package compiler

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/store"
)

const (
	// Keep max boost strictly smaller than the gap between anchor (100) and
	// depth-1 neighbor (75), and between depth-1 (75) and memory notes (65),
	// so recency only breaks ties within a tier and never hides older matches.
	maxRecencyBoost  = 15.0
	dirtyFileBoost   = 15.0
	maxDirtyFiles    = 200
	dirtyCacheTTL    = 2 * time.Second
	maxDirtyRepos    = 4
	gitStatusTimeout = 1 * time.Second
)

var recentCommitDecay = []float64{10.0, 7.0, 5.0, 3.0, 2.0}

type cachedDirtyFiles struct {
	paths     []string
	expiresAt time.Time
	lastUsed  int64
}

var (
	dirtyCacheMu   sync.Mutex
	dirtyCache     = map[string]*cachedDirtyFiles{}
	dirtyCacheTick int64
)

// parsePorcelainZ extracts normalized repo-relative paths from
// `git status --porcelain=v1 -z -uall`, handling renames/copies and spaces
// without quoting bugs, while skipping .cos/ internal state.
func parsePorcelainZ(out []byte, limit int) []string {
	if len(out) == 0 || limit <= 0 {
		return nil
	}
	parts := bytes.Split(out, []byte{0})
	seen := make(map[string]bool)
	var paths []string
	add := func(raw string) {
		p := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(raw)), "./")
		if p == "" || strings.HasPrefix(p, ".cos/") || p == ".cos" || seen[p] {
			return
		}
		seen[p] = true
		paths = append(paths, p)
	}
	for i := 0; i < len(parts) && len(paths) < limit; i++ {
		entry := string(parts[i])
		if len(entry) < 4 {
			continue
		}
		x, y := entry[0], entry[1]
		add(entry[3:])
		// Rename ('R') or copy ('C') entries carry an extra NUL-terminated orig path.
		if (x == 'R' || x == 'C' || y == 'R' || y == 'C') && i+1 < len(parts) {
			i++
		}
	}
	return paths
}

func gitDirtyFiles(ctx context.Context, repoRoot string) []string {
	if strings.TrimSpace(repoRoot) == "" {
		return nil
	}
	absRepo, err := filepath.Abs(repoRoot)
	if err != nil {
		absRepo = repoRoot
	}
	now := time.Now()
	dirtyCacheMu.Lock()
	if entry, ok := dirtyCache[absRepo]; ok && now.Before(entry.expiresAt) {
		dirtyCacheTick++
		entry.lastUsed = dirtyCacheTick
		paths := entry.paths
		dirtyCacheMu.Unlock()
		return paths
	}
	dirtyCacheMu.Unlock()

	gctx, cancel := context.WithTimeout(ctx, gitStatusTimeout)
	defer cancel()
	cmd := exec.CommandContext(gctx, "git", "status", "--porcelain=v1", "-z", "-uall")
	cmd.Dir = absRepo
	out, err := cmd.Output()
	if err != nil {
		// Cache empty result briefly for non-git repos so we don't respawn git on every query.
		out = nil
	}
	paths := parsePorcelainZ(out, maxDirtyFiles)

	dirtyCacheMu.Lock()
	dirtyCacheTick++
	if _, exists := dirtyCache[absRepo]; !exists && len(dirtyCache) >= maxDirtyRepos {
		var oldestKey string
		var oldestTick int64
		for k, v := range dirtyCache {
			if oldestKey == "" || v.lastUsed < oldestTick {
				oldestKey = k
				oldestTick = v.lastUsed
			}
		}
		delete(dirtyCache, oldestKey)
	}
	dirtyCache[absRepo] = &cachedDirtyFiles{
		paths:     paths,
		expiresAt: now.Add(dirtyCacheTTL),
		lastUsed:  dirtyCacheTick,
	}
	dirtyCacheMu.Unlock()
	return paths
}

// recentDiffBoosts merges uncommitted working-tree changes and the last few
// commits stored in SQLite into a bounded per-path priority bonus.
func recentDiffBoosts(ctx context.Context, db *store.DB, repoRoot string) map[string]float64 {
	boosts := map[string]float64{}
	setMax := func(raw string, score float64) {
		if score > maxRecencyBoost {
			score = maxRecencyBoost
		}
		p := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(raw)), "./")
		if p == "" || score <= boosts[p] {
			return
		}
		boosts[p] = score
	}
	for _, p := range gitDirtyFiles(ctx, repoRoot) {
		setMax(p, dirtyFileBoost)
	}
	if db != nil {
		recent, err := db.ListRecentCommits(ctx, len(recentCommitDecay))
		if err == nil {
			for i, c := range recent {
				if i >= len(recentCommitDecay) {
					break
				}
				w := recentCommitDecay[i]
				for _, f := range c.FilesChanged {
					setMax(f, w)
				}
			}
		}
	}
	if len(boosts) == 0 {
		return nil
	}
	return boosts
}

// applyRecencyBoosts adds bounded tie-break priority to already matched file
// and symbol candidates without ever adding unrelated dirty/recent files.
func applyRecencyBoosts(ctx context.Context, db *store.DB, repoRoot string, cg *graph.CodeGraph, candidates []ContextCandidate) {
	if len(candidates) == 0 || cg == nil {
		return
	}
	boosts := recentDiffBoosts(ctx, db, repoRoot)
	if len(boosts) == 0 {
		return
	}
	for i := range candidates {
		c := &candidates[i]
		if c.FileID == 0 || (c.ItemKind != "file" && c.ItemKind != "symbol") {
			continue
		}
		f, ok := cg.FilesByID[c.FileID]
		if !ok {
			continue
		}
		if b := boosts[filepath.ToSlash(f.Path)]; b > 0 {
			c.Priority += b
		}
	}
}
