package compiler

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// GrepHit represents one exact literal match from the bounded grep fallback.
type GrepHit struct {
	Path    string
	Line    int
	Snippet string
}

var (
	quotedLitRe = regexp.MustCompile(`"([^"\r\n]{3,80})"|'([^'\r\n]{3,80})'`)
	envVarRe    = regexp.MustCompile(`\b[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+\b`)
	errCodeRe   = regexp.MustCompile(`\bE[A-Z]{4,}\b`)
	dottedKeyRe = regexp.MustCompile(`\b[a-zA-Z_][a-zA-Z0-9_]*\.[a-zA-Z0-9_.-]{2,}\b`)
)

// DetectLiteralTerms extracts exact literal patterns (quoted strings, ENV_VARS,
// error codes, or dotted config keys) that AST/FTS5 indexing can miss.
func DetectLiteralTerms(query string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		t := strings.TrimSpace(s)
		k := strings.ToLower(t)
		if len(t) < 3 || seen[k] || len(out) >= 4 {
			return
		}
		seen[k] = true
		out = append(out, t)
	}
	for _, m := range quotedLitRe.FindAllStringSubmatch(query, 4) {
		if m[1] != "" {
			add(m[1])
		} else {
			add(m[2])
		}
	}
	for _, m := range envVarRe.FindAllString(query, 4) {
		add(m)
	}
	for _, m := range errCodeRe.FindAllString(query, 4) {
		add(m)
	}
	for _, m := range dottedKeyRe.FindAllString(query, 4) {
		// Skip obvious source filenames (handled directly by anchorFiles).
		l := strings.ToLower(m)
		if isSourceFileExt(l) {
			continue
		}
		add(m)
	}
	return out
}

func isSourceFileExt(lower string) bool {
	for _, ext := range []string{".go", ".ts", ".tsx", ".js", ".jsx", ".py", ".rs", ".java", ".kt", ".md", ".json", ".toml", ".yaml", ".yml", ".sql"} {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// SmartGrep runs a fast, bounded exact-literal search (preferring git grep, with
// a pure-Go fallback outside git repos). Skips .cos/, .git/, node_modules/, etc.
func SmartGrep(ctx context.Context, repoRoot string, terms []string, maxHits int) []GrepHit {
	if len(terms) == 0 || strings.TrimSpace(repoRoot) == "" {
		return nil
	}
	if maxHits <= 0 {
		maxHits = 12
	}
	if len(terms) > 4 {
		terms = terms[:4]
	}
	if ctx == nil {
		ctx = context.Background()
	}
	gctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	if hits, ok := runGitGrep(gctx, repoRoot, terms, maxHits); ok {
		return hits
	}
	return runBoundedScanGrep(gctx, repoRoot, terms, maxHits)
}

func runGitGrep(ctx context.Context, repoRoot string, terms []string, maxHits int) ([]GrepHit, bool) {
	args := []string{"-C", repoRoot, "grep", "-n", "-I", "-F", "-i", "--max-count=3"}
	for _, t := range terms {
		args = append(args, "-e", t)
	}
	args = append(args, "--", ".", ":!.cos", ":!node_modules", ":!dist", ":!build", ":!vendor", ":!.next")
	cmd := exec.CommandContext(ctx, "git", args...)
	out, err := cmd.Output()
	if err != nil {
		// Exit code 1 means "no matches" in git grep — still authoritative, skip Go scan.
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
			return nil, true
		}
		return nil, false
	}
	return parseGrepOutput(string(out), maxHits), true
}

func parseGrepOutput(raw string, maxHits int) []GrepHit {
	seen := map[string]bool{}
	var hits []GrepHit
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ":", 3)
		if len(parts) < 3 {
			continue
		}
		ln, err := strconv.Atoi(parts[1])
		if err != nil || ln <= 0 {
			continue
		}
		p := filepath.ToSlash(strings.TrimSpace(parts[0]))
		key := p + ":" + parts[1]
		if seen[key] {
			continue
		}
		seen[key] = true
		snip := strings.TrimSpace(parts[2])
		if len(snip) > 160 {
			snip = snip[:157] + "…"
		}
		hits = append(hits, GrepHit{Path: p, Line: ln, Snippet: snip})
		if len(hits) >= maxHits {
			break
		}
	}
	return hits
}

var grepSkipDirs = map[string]bool{
	".git": true, ".cos": true, "node_modules": true, "vendor": true,
	"dist": true, "build": true, ".next": true, ".venv": true, "venv": true,
	"__pycache__": true, "target": true,
}

func runBoundedScanGrep(ctx context.Context, repoRoot string, terms []string, maxHits int) []GrepHit {
	lowerTerms := make([]string, 0, len(terms))
	for _, t := range terms {
		if l := strings.ToLower(strings.TrimSpace(t)); l != "" {
			lowerTerms = append(lowerTerms, l)
		}
	}
	if len(lowerTerms) == 0 {
		return nil
	}
	var hits []GrepHit
	scanned := 0
	_ = filepath.WalkDir(repoRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil || len(hits) >= maxHits || scanned >= 400 {
			if len(hits) >= maxHits || scanned >= 400 || ctx.Err() != nil {
				return fs.SkipAll
			}
			return nil
		}
		if d.IsDir() {
			if grepSkipDirs[strings.ToLower(d.Name())] {
				return filepath.SkipDir
			}
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil || info.Size() == 0 || info.Size() > 256*1024 {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		head := data
		if len(head) > 512 {
			head = head[:512]
		}
		if bytes.IndexByte(head, 0) >= 0 {
			return nil
		}
		scanned++
		rel, _ := filepath.Rel(repoRoot, path)
		rel = filepath.ToSlash(rel)
		lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		fileHits := 0
		for i, ln := range lines {
			ll := strings.ToLower(ln)
			matched := false
			for _, t := range lowerTerms {
				if strings.Contains(ll, t) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
			snip := strings.TrimSpace(ln)
			if len(snip) > 160 {
				snip = snip[:157] + "…"
			}
			hits = append(hits, GrepHit{Path: rel, Line: i + 1, Snippet: snip})
			fileHits++
			if len(hits) >= maxHits || fileHits >= 3 {
				break
			}
		}
		return nil
	})
	return hits
}
