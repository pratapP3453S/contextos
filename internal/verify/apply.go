package verify

import (
	"os"
	"path/filepath"
	"strings"
)

// FormatColoredDiff colorizes a unified diff unless color is disabled.
// NO_COLOR always disables colors.
func FormatColoredDiff(diffText string, useColor bool) string {
	if !useColor || os.Getenv("NO_COLOR") != "" {
		return diffText
	}
	const (
		reset  = "\x1b[0m"
		green  = "\x1b[32m"
		red    = "\x1b[31m"
		cyan   = "\x1b[36m"
		bold   = "\x1b[1m"
	)
	lines := strings.Split(diffText, "\n")
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"), strings.HasPrefix(line, "diff --git "):
			lines[i] = bold + line + reset
		case strings.HasPrefix(line, "@@"):
			lines[i] = cyan + line + reset
		case strings.HasPrefix(line, "+"):
			lines[i] = green + line + reset
		case strings.HasPrefix(line, "-"):
			lines[i] = red + line + reset
		}
	}
	return strings.Join(lines, "\n")
}

// ApplyToDisk writes files atomically (temp file + rename). Every path is
// re-validated against traversal before writing.
func ApplyToDisk(repoRoot string, files map[string][]byte) error {
	for rel, content := range files {
		if err := ValidateRepoPath(repoRoot, rel); err != nil {
			return err
		}
		abs := filepath.Join(repoRoot, filepath.FromSlash(rel))
		dir := filepath.Dir(abs)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		tmp, err := os.CreateTemp(dir, ".cos-apply-*")
		if err != nil {
			return err
		}
		tmpName := tmp.Name()
		if _, err := tmp.Write(content); err != nil {
			tmp.Close()
			os.Remove(tmpName)
			return err
		}
		if err := tmp.Close(); err != nil {
			os.Remove(tmpName)
			return err
		}
		info, err := os.Stat(abs)
		mode := os.FileMode(0o644)
		if err == nil {
			mode = info.Mode()
		}
		_ = os.Chmod(tmpName, mode)
		if err := os.Rename(tmpName, abs); err != nil {
			os.Remove(tmpName)
			return err
		}
	}
	return nil
}
