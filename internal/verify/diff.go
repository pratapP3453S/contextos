package verify

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Hunk is one @@ hunk inside a file patch.
type Hunk struct {
	OldStart int
	OldCount int
	NewStart int
	NewCount int
	Lines    []string // each line keeps its leading ' ', '+', '-'
}

// FilePatch is the parsed patch for one file.
type FilePatch struct {
	OldPath   string
	NewPath   string
	IsNew     bool
	IsDeleted bool
	Hunks     []Hunk
}

// TargetPath returns the path the patch writes to.
func (fp FilePatch) TargetPath() string {
	if fp.IsDeleted || fp.NewPath == "" {
		return fp.OldPath
	}
	return fp.NewPath
}

// ExtractDiffFromResponse returns the unified diff contained in text, if any.
func ExtractDiffFromResponse(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	// 1. Fenced ```diff block.
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```diff") {
			var out []string
			for j := i + 1; j < len(lines); j++ {
				if strings.HasPrefix(strings.TrimSpace(lines[j]), "```") {
					return strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"
				}
				out = append(out, lines[j])
			}
			if len(out) > 0 {
				return strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"
			}
		}
	}
	// 2. Plain diff: from `diff --git` or `--- ` onward.
	for i, line := range lines {
		if strings.HasPrefix(line, "diff --git ") || strings.HasPrefix(line, "--- ") {
			return strings.TrimRight(strings.Join(lines[i:], "\n"), "\n") + "\n"
		}
	}
	return ""
}

// ValidateRepoPath rejects empty, absolute, drive-letter and traversal paths.
func ValidateRepoPath(repoRoot, relPath string) error {
	if strings.TrimSpace(relPath) == "" {
		return errors.New("empty path")
	}
	p := strings.ReplaceAll(relPath, "\\", "/")
	if strings.HasPrefix(p, "/") {
		return fmt.Errorf("absolute path not allowed: %s", relPath)
	}
	if len(p) >= 2 && p[1] == ':' {
		return fmt.Errorf("drive-letter path not allowed: %s", relPath)
	}
	cleaned := path.Clean(p)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || cleaned == "." {
		return fmt.Errorf("path traversal not allowed: %s", relPath)
	}
	joined := filepath.Join(repoRoot, filepath.FromSlash(cleaned))
	rel, err := filepath.Rel(repoRoot, joined)
	if err != nil {
		return fmt.Errorf("invalid path %s: %w", relPath, err)
	}
	relSlash := filepath.ToSlash(rel)
	if relSlash == ".." || strings.HasPrefix(relSlash, "../") {
		return fmt.Errorf("path traversal not allowed: %s", relPath)
	}
	return nil
}

var hunkHeaderRe = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

func parsePathHeader(s string) string {
	s = strings.TrimSpace(s)
	// Drop trailing timestamp after tab (or space if it looks like a date).
	if i := strings.IndexByte(s, '\t'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// ParseUnifiedDiff parses unified diff text into file patches.
func ParseUnifiedDiff(diffText string) ([]FilePatch, error) {
	text := strings.ReplaceAll(diffText, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	var patches []FilePatch
	var cur *FilePatch
	var curHunk *Hunk

	flushHunk := func() {
		if cur != nil && curHunk != nil {
			cur.Hunks = append(cur.Hunks, *curHunk)
			curHunk = nil
		}
	}
	flushPatch := func() {
		flushHunk()
		if cur != nil {
			patches = append(patches, *cur)
			cur = nil
		}
	}

	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "diff --git "):
			flushPatch()
			cur = &FilePatch{}
		case strings.HasPrefix(line, "--- "):
			if curHunk != nil {
				flushHunk()
			}
			if cur == nil {
				cur = &FilePatch{}
			}
			p := parsePathHeader(strings.TrimPrefix(line, "--- "))
			if p == "/dev/null" {
				cur.IsNew = true
			} else {
				cur.OldPath = strings.TrimPrefix(p, "a/")
			}
		case strings.HasPrefix(line, "+++ "):
			if cur == nil {
				cur = &FilePatch{}
			}
			p := parsePathHeader(strings.TrimPrefix(line, "+++ "))
			if p == "/dev/null" {
				cur.IsDeleted = true
			} else {
				cur.NewPath = strings.TrimPrefix(p, "b/")
			}
		case strings.HasPrefix(line, "@@ "):
			if cur == nil {
				return nil, errors.New("hunk found before file header")
			}
			flushHunk()
			m := hunkHeaderRe.FindStringSubmatch(line)
			if m == nil {
				return nil, fmt.Errorf("invalid hunk header: %s", line)
			}
			oldStart, _ := strconv.Atoi(m[1])
			oldCount := 1
			if m[2] != "" {
				oldCount, _ = strconv.Atoi(m[2])
			}
			newStart, _ := strconv.Atoi(m[3])
			newCount := 1
			if m[4] != "" {
				newCount, _ = strconv.Atoi(m[4])
			}
			curHunk = &Hunk{OldStart: oldStart, OldCount: oldCount, NewStart: newStart, NewCount: newCount}
		default:
			if curHunk != nil {
				if strings.HasPrefix(line, "\\") {
					continue // "\ No newline at end of file"
				}
				if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "+") || strings.HasPrefix(line, "-") {
					curHunk.Lines = append(curHunk.Lines, line)
				}
			}
		}
	}
	flushPatch()

	if strings.TrimSpace(diffText) != "" && len(patches) == 0 {
		return nil, errors.New("no file patches found in diff")
	}
	for i := range patches {
		fp := &patches[i]
		if fp.OldPath == "" && fp.NewPath == "" {
			return nil, errors.New("patch missing file paths")
		}
		if fp.NewPath == "" && fp.OldPath != "" {
			if !fp.IsDeleted {
				fp.NewPath = fp.OldPath
			}
		}
		if fp.OldPath == "" && fp.NewPath != "" {
			if !fp.IsNew {
				fp.OldPath = fp.NewPath
			}
		}
		if !fp.IsNew && fp.OldPath != "" {
			if err := ValidateRepoPath(".", fp.OldPath); err != nil {
				return nil, err
			}
		}
		if !fp.IsDeleted && fp.NewPath != "" {
			if err := ValidateRepoPath(".", fp.NewPath); err != nil {
				return nil, err
			}
		}
	}
	return patches, nil
}

// ApplyInMemory applies one file patch in memory. Disk is never touched.
func ApplyInMemory(repoRoot string, fp FilePatch) ([]byte, error) {
	rel := fp.TargetPath()
	if err := ValidateRepoPath(repoRoot, rel); err != nil {
		return nil, err
	}
	abs := filepath.Join(repoRoot, filepath.FromSlash(rel))
	original := ""
	if !fp.IsNew {
		b, err := os.ReadFile(abs)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		original = strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	if fp.IsDeleted {
		return []byte{}, nil
	}
	var origLines []string
	if original != "" {
		origLines = strings.Split(strings.TrimSuffix(original, "\n"), "\n")
	}

	var out []string
	pos := 0
	for _, h := range fp.Hunks {
		start := h.OldStart - 1
		if start < 0 {
			start = 0
		}
		if start < pos {
			return nil, fmt.Errorf("overlapping hunk at line %d in %s", h.OldStart, rel)
		}
		if start > len(origLines) {
			return nil, fmt.Errorf("hunk starts past end of file %s (line %d)", rel, h.OldStart)
		}
		out = append(out, origLines[pos:start]...)
		pos = start
		for _, l := range h.Lines {
			if l == "" {
				continue
			}
			prefix := l[0]
			content := l[1:]
			switch prefix {
			case ' ':
				if pos >= len(origLines) || origLines[pos] != content {
					got := "<EOF>"
					if pos < len(origLines) {
						got = origLines[pos]
					}
					return nil, fmt.Errorf("context mismatch in %s at line %d: expected %q, got %q", rel, pos+1, content, got)
				}
				out = append(out, content)
				pos++
			case '-':
				if pos >= len(origLines) || origLines[pos] != content {
					got := "<EOF>"
					if pos < len(origLines) {
						got = origLines[pos]
					}
					return nil, fmt.Errorf("remove mismatch in %s at line %d: expected %q, got %q", rel, pos+1, content, got)
				}
				pos++
			case '+':
				out = append(out, content)
			}
		}
	}
	out = append(out, origLines[pos:]...)
	if len(out) == 0 {
		return []byte{}, nil
	}
	return []byte(strings.Join(out, "\n") + "\n"), nil
}

// BuildPatchedFiles applies all patches in memory and returns the new content
// for every non-deleted file.
func BuildPatchedFiles(repoRoot string, patches []FilePatch) (map[string][]byte, error) {
	files := map[string][]byte{}
	for _, fp := range patches {
		content, err := ApplyInMemory(repoRoot, fp)
		if err != nil {
			return nil, err
		}
		if fp.IsDeleted {
			continue
		}
		files[fp.TargetPath()] = content
	}
	return files, nil
}
