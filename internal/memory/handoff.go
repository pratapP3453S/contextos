package memory

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Handoff is an explicit session-to-session summary written via cos_handoff.
// It overrides inferred NOW.md Focus/Next/Blockers until replaced or cleared.
type Handoff struct {
	Focus     string   `json:"focus,omitempty"`
	Next      string   `json:"next,omitempty"`
	Blockers  string   `json:"blockers,omitempty"`
	Summary   string   `json:"summary,omitempty"`
	Files     []string `json:"files,omitempty"`
	UpdatedAt int64    `json:"updated_at"`
}

func handoffPath(cosDir string) string {
	return filepath.Join(cosDir, "cache", "handoff.json")
}

// SaveHandoff validates and persists a handoff atomically to .cos/cache/handoff.json
// (0 AI tokens). It never partially overwrites an existing handoff on bad input.
func SaveHandoff(cosDir string, h Handoff) error {
	h.Focus = oneLineHandoff(h.Focus)
	h.Next = oneLineHandoff(h.Next)
	h.Blockers = oneLineHandoff(h.Blockers)
	h.Summary = oneLineHandoff(h.Summary)

	seen := map[string]bool{}
	var files []string
	for _, f := range h.Files {
		p := strings.ReplaceAll(strings.TrimSpace(f), "\\", "/")
		if p == "" {
			continue
		}
		cleaned := path.Clean(p)
		if strings.HasPrefix(p, "/") || (len(p) >= 2 && p[1] == ':') || cleaned == ".." || strings.HasPrefix(cleaned, "../") || cleaned == "." {
			return fmt.Errorf("invalid handoff file path %q: must be repo-relative without traversal", f)
		}
		if !seen[cleaned] {
			seen[cleaned] = true
			files = append(files, cleaned)
		}
	}
	if len(files) > 12 {
		files = files[:12]
	}
	h.Files = files
	if h.Focus == "" && h.Next == "" && h.Blockers == "" && h.Summary == "" && len(h.Files) == 0 {
		return errors.New("handoff requires at least one of focus, next, blockers, summary or files (or clear=true to remove)")
	}
	h.UpdatedAt = time.Now().UnixMilli()

	p := handoffPath(cosDir)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".handoff-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, p); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// LoadHandoff returns the saved handoff, or nil when absent/corrupt/empty.
func LoadHandoff(cosDir string) *Handoff {
	b, err := os.ReadFile(handoffPath(cosDir))
	if err != nil {
		return nil
	}
	var h Handoff
	if err := json.Unmarshal(b, &h); err != nil {
		return nil
	}
	if h.Focus == "" && h.Next == "" && h.Blockers == "" && h.Summary == "" && len(h.Files) == 0 {
		return nil
	}
	return &h
}

// ClearHandoff removes the saved handoff (idempotent).
func ClearHandoff(cosDir string) error {
	err := os.Remove(handoffPath(cosDir))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func oneLineHandoff(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
