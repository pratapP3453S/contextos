package memory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PendingIntent stores a short auto-captured (or manual) intent for edits made
// during a session, before they are saved permanently by /commit or /save-point.
type PendingIntent struct {
	Text      string   `json:"text"`
	Files     []string `json:"files,omitempty"`
	Source    string   `json:"source"` // ai_inline | human
	CreatedAt int64    `json:"created_at"`
}

func pendingPath(cosDir string) string {
	return filepath.Join(cosDir, "cache", "pending_intents.json")
}

// ExtractInlineIntent pulls a trailing "INTENT: <short why>" line from an AI
// response without making any extra API call. Returns the cleaned text and intent.
func ExtractInlineIntent(reply string) (cleaned, intent string) {
	lines := strings.Split(strings.ReplaceAll(reply, "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" {
			continue
		}
		upper := strings.ToUpper(strings.TrimLeft(trimmed, "-*• "))
		var raw string
		switch {
		case strings.HasPrefix(upper, "INTENT:"):
			raw = trimmed[strings.Index(strings.ToUpper(trimmed), "INTENT:")+len("INTENT:"):]
		case strings.HasPrefix(upper, "INTE:"):
			raw = trimmed[strings.Index(strings.ToUpper(trimmed), "INTE:")+len("INTE:"):]
		default:
			break
		}
		if raw != "" || strings.HasPrefix(upper, "INTENT:") || strings.HasPrefix(upper, "INTE:") {
			intent = strings.Trim(strings.TrimSpace(raw), "`\"'.")
			// Strip boilerplate "none" lines without saving them as real commit intents.
			il := strings.ToLower(intent)
			if il == "" || il == "none" || il == "n/a" || strings.HasPrefix(il, "none ") || strings.HasPrefix(il, "none—") || strings.HasPrefix(il, "none-") || strings.Contains(il, "no code changes") {
				intent = ""
			}
			if len(intent) > 160 {
				intent = intent[:157] + "..."
			}
			// Remove the INTENT line so the chat reply stays clean.
			lines = append(lines[:i], lines[i+1:]...)
			return strings.TrimRight(strings.Join(lines, "\n"), "\n"), intent
		}
		break
	}
	return reply, ""
}

// LoadPendingIntents reads queued session intents from .cos/cache/pending_intents.json.
func LoadPendingIntents(cosDir string) []PendingIntent {
	b, err := os.ReadFile(pendingPath(cosDir))
	if err != nil {
		return nil
	}
	var out []PendingIntent
	if err := json.Unmarshal(b, &out); err != nil {
		return nil
	}
	return out
}

// AddPendingIntent appends a short intent (deduplicating identical consecutive entries).
func AddPendingIntent(cosDir, text string, files []string, source string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if source == "" {
		source = "ai_inline"
	}
	items := LoadPendingIntents(cosDir)
	if len(items) > 0 && strings.EqualFold(items[len(items)-1].Text, text) {
		return nil
	}
	cleanFiles := make([]string, 0, len(files))
	for _, f := range files {
		if nf := filepath.ToSlash(strings.TrimSpace(f)); nf != "" {
			cleanFiles = append(cleanFiles, nf)
		}
	}
	items = append(items, PendingIntent{
		Text:      text,
		Files:     cleanFiles,
		Source:    source,
		CreatedAt: time.Now().UnixMilli(),
	})
	if len(items) > 50 {
		items = items[len(items)-50:]
	}
	return savePendingIntents(cosDir, items)
}

// SummarizePendingIntents turns saved session intents into a commit message and
// combined intent note with ZERO extra AI calls.
func SummarizePendingIntents(items []PendingIntent) (message, combinedIntent string) {
	if len(items) == 0 {
		return "", ""
	}
	if len(items) == 1 {
		msg := items[0].Text
		if len(msg) > 72 {
			msg = msg[:69] + "..."
		}
		return msg, items[0].Text
	}
	first := items[len(items)-1].Text
	if len(first) > 64 {
		first = first[:61] + "..."
	}
	message = first
	var bullets []string
	seen := map[string]bool{}
	for _, it := range items {
		k := strings.ToLower(strings.TrimSpace(it.Text))
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		bullets = append(bullets, "- "+it.Text)
	}
	return message, strings.Join(bullets, "\n")
}

// ClearCommittedIntents removes intents whose files were all committed (or clears
// all when committedFiles is empty). Uncommitted files keep their intents intact.
func ClearCommittedIntents(cosDir string, committedFiles []string) error {
	if len(committedFiles) == 0 {
		_ = os.Remove(pendingPath(cosDir))
		return nil
	}
	committed := map[string]bool{}
	for _, f := range committedFiles {
		committed[filepath.ToSlash(f)] = true
	}
	items := LoadPendingIntents(cosDir)
	var keep []PendingIntent
	for _, it := range items {
		if len(it.Files) == 0 {
			// General intent belongs to this save-point commit.
			continue
		}
		allDone := true
		for _, f := range it.Files {
			if !committed[f] {
				allDone = false
				break
			}
		}
		if !allDone {
			keep = append(keep, it)
		}
	}
	if len(keep) == 0 {
		_ = os.Remove(pendingPath(cosDir))
		return nil
	}
	return savePendingIntents(cosDir, keep)
}

func savePendingIntents(cosDir string, items []PendingIntent) error {
	p := pendingPath(cosDir)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}
