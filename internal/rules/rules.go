// Package rules writes and updates the short ContextOS instruction block in
// AGENTS.md and CLAUDE.md. User content is never overwritten.
package rules

import (
	"os"
	"path/filepath"
	"strings"
)

// MarkerStart and MarkerEnd delimit the managed block.
const (
	MarkerStart = "<!-- cos:start -->"
	MarkerEnd   = "<!-- cos:end -->"
)

// RuleFiles are the agent instruction files managed by ContextOS.
var RuleFiles = []string{"AGENTS.md", "CLAUDE.md"}

// Block is the exact 5-line ContextOS instruction block.
var Block = strings.Join([]string{
	MarkerStart,
	"## ContextOS (`.cos`) — Use First",
	"- Before searching or reading multiple files, call `cos_context` (or check `.cos/wiki/README.md` and `context/README.md` if present).",
	"- Before editing shared code, call `cos_blast_radius` to see callers and tests.",
	"- Before refactoring old code, call `cos_why` to read intent notes and ADRs.",
	"- Before finalizing changes, call `cos_verify_patch` on your unified diff.",
	"- After making an important design choice, save a short note via `cos_save_decision`.",
	MarkerEnd,
}, "\n")

// EnsureRuleFiles creates or updates AGENTS.md and CLAUDE.md in repoRoot.
// It returns the names of files that were created or changed.
// Existing content before and after the marker block is preserved.
func EnsureRuleFiles(repoRoot string) ([]string, error) {
	var changed []string
	for _, name := range RuleFiles {
		ok, err := ensureFile(filepath.Join(repoRoot, name))
		if err != nil {
			return changed, err
		}
		if ok {
			changed = append(changed, name)
		}
	}
	return changed, nil
}

// ensureFile returns true when the file was created or changed.
func ensureFile(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return false, err
		}
		if err := writeAtomic(path, []byte(Block+"\n")); err != nil {
			return false, err
		}
		return true, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	old := string(raw)
	start := strings.Index(old, MarkerStart)
	end := strings.Index(old, MarkerEnd)
	var next string
	switch {
	case start >= 0 && end > start:
		next = old[:start] + Block + old[end+len(MarkerEnd):]
	case start >= 0 && end < 0:
		// Incomplete marker: treat as plain content and append a clean block.
		next = strings.TrimRight(old, "\r\n") + "\n\n" + Block + "\n"
	default:
		next = strings.TrimRight(old, "\r\n") + "\n\n" + Block + "\n"
	}
	if next == old {
		return false, nil
	}
	if err := writeAtomic(path, []byte(next)); err != nil {
		return false, err
	}
	_ = info
	return true, nil
}

// DetectRuleFiles returns the rule files present in repoRoot that contain the
// ContextOS marker block.
func DetectRuleFiles(repoRoot string) []string {
	var out []string
	for _, name := range RuleFiles {
		b, err := os.ReadFile(filepath.Join(repoRoot, name))
		if err != nil {
			continue
		}
		s := string(b)
		if strings.Contains(s, MarkerStart) && strings.Contains(s, MarkerEnd) {
			out = append(out, name)
		}
	}
	return out
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".cos-rules-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}
