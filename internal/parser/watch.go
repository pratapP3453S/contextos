package parser

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/fsnotify/fsnotify"
)

// WatchRepo watches repoRoot and re-indexes changed files (250ms debounce).
// It blocks until ctx is cancelled.
func WatchRepo(ctx context.Context, db *store.DB, repoRoot, branchID string, cfg config.Config, onUpdate ...func()) error {
	var notify func()
	if len(onUpdate) > 0 {
		notify = onUpdate[0]
	}
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer watcher.Close()

	ignored := map[string]bool{}
	for _, p := range cfg.IgnorePaths {
		ignored[strings.ToLower(strings.Trim(p, "/\\"))] = true
	}

	addDirs := func() {
		_ = filepath.WalkDir(repoRoot, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if path != repoRoot && ignored[strings.ToLower(d.Name())] {
					return filepath.SkipDir
				}
				_ = watcher.Add(path)
			}
			return nil
		})
	}
	addDirs()

	var mu sync.Mutex
	timers := map[string]*time.Timer{}

	schedule := func(path string, removed bool) {
		mu.Lock()
		defer mu.Unlock()
		if t, ok := timers[path]; ok {
			t.Stop()
		}
		timers[path] = time.AfterFunc(250*time.Millisecond, func() {
			mu.Lock()
			delete(timers, path)
			mu.Unlock()
			rel, err := filepath.Rel(repoRoot, path)
			if err != nil {
				return
			}
			relSlash := filepath.ToSlash(rel)
			if removed {
				_ = db.DeleteFileByPath(ctx, branchID, relSlash)
				if notify != nil {
					notify()
				}
				return
			}
			if DetectLanguage(relSlash) == "" {
				return
			}
			if SyncOneFile(ctx, db, repoRoot, branchID, relSlash) == nil && notify != nil {
				notify()
			}
		})
	}

	for {
		select {
		case <-ctx.Done():
			mu.Lock()
			for _, t := range timers {
				t.Stop()
			}
			mu.Unlock()
			return ctx.Err()
		case ev, ok := <-watcher.Events:
			if !ok {
				return nil
			}
			if ev.Has(fsnotify.Create) {
				if info, err := statIsDir(ev.Name); err == nil && info {
					_ = watcher.Add(ev.Name)
					continue
				}
			}
			if ev.Has(fsnotify.Remove) || ev.Has(fsnotify.Rename) {
				schedule(ev.Name, true)
			} else if ev.Has(fsnotify.Write) || ev.Has(fsnotify.Create) {
				schedule(ev.Name, false)
			}
		case _, ok := <-watcher.Errors:
			if !ok {
				return nil
			}
		}
	}
}

func statIsDir(path string) (bool, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	return fi.IsDir(), nil
}
