package memory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pratapP3453S/contextos/internal/llm"
	"github.com/pratapP3453S/contextos/internal/store"
)

// CommitIntentInput is the data for a commit note file.
type CommitIntentInput struct {
	SHA        string
	Title      string
	Body       string
	TargetPath string
	TargetSym  string
	Source     string
	Status     string
}

// WriteCommitIntent writes .cos/memory/commits/{SHA}.md atomically and upserts
// the matching memory_notes + memory_fts rows.
func WriteCommitIntent(ctx context.Context, db *store.DB, cosDir string, in CommitIntentInput) (string, error) {
	if in.SHA == "" {
		return "", errors.New("commit SHA is required")
	}
	dir := filepath.Join(cosDir, "memory", "commits")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	source := in.Source
	if source == "" {
		source = "human"
	}
	status := in.Status
	if status == "" {
		status = "active"
	}
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("kind: commit_intent\n")
	sb.WriteString("commit_sha: " + in.SHA + "\n")
	sb.WriteString("title: " + oneLine(in.Title) + "\n")
	if in.TargetPath != "" {
		sb.WriteString("target_path: " + filepath.ToSlash(in.TargetPath) + "\n")
	}
	if in.TargetSym != "" {
		sb.WriteString("target_sym: " + in.TargetSym + "\n")
	}
	sb.WriteString("source: " + source + "\n")
	sb.WriteString("status: " + status + "\n")
	sb.WriteString("---\n\n")
	sb.WriteString(strings.TrimSpace(in.Body))
	sb.WriteString("\n")

	diskPath := filepath.Join(dir, in.SHA+".md")
	if err := writeAtomic(diskPath, []byte(sb.String())); err != nil {
		return "", err
	}

	now := time.Now().UnixMilli()
	note := store.MemoryNote{
		NoteKind:   "commit_intent",
		Title:      in.Title,
		Body:       strings.TrimSpace(in.Body),
		FilePath:   ".cos/memory/commits/" + in.SHA + ".md",
		CommitSHA:  in.SHA,
		TargetPath: filepath.ToSlash(in.TargetPath),
		TargetSym:  in.TargetSym,
		Source:     source,
		Status:     status,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if _, err := db.UpsertMemoryNote(ctx, note); err != nil {
		return "", err
	}
	return diskPath, nil
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "tmp-*")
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
	return os.Rename(tmpName, path)
}

// ParseFile parses a memory Markdown file with optional frontmatter.
// Plain ADR files without frontmatter are supported.
func ParseFile(path string) (store.MemoryNote, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return store.MemoryNote{}, err
	}
	content := strings.ReplaceAll(string(b), "\r\n", "\n")
	trimmed := strings.TrimLeft(content, " \t\n")
	base := filepath.Base(path)
	note := store.MemoryNote{
		NoteKind: "adr",
		Source:   "human",
		Status:   "active",
	}

	if strings.HasPrefix(trimmed, "---\n") {
		rest := trimmed[4:]
		end := strings.Index(rest, "\n---")
		if end >= 0 {
			front := rest[:end]
			body := rest[end+4:]
			body = strings.TrimPrefix(body, "\n")
			for _, line := range strings.Split(front, "\n") {
				idx := strings.Index(line, ":")
				if idx <= 0 {
					continue
				}
				key := strings.TrimSpace(line[:idx])
				val := strings.TrimSpace(line[idx+1:])
				switch key {
				case "kind":
					if val != "" {
						note.NoteKind = val
					}
				case "commit_sha":
					note.CommitSHA = val
				case "title":
					note.Title = val
				case "target_path":
					note.TargetPath = val
				case "target_sym":
					note.TargetSym = val
				case "source":
					if val != "" {
						note.Source = val
					}
				case "status":
					if val != "" {
						note.Status = val
					}
				}
			}
			note.Body = strings.TrimSpace(body)
		} else {
			note.Body = strings.TrimSpace(trimmed)
		}
	} else {
		note.Body = strings.TrimSpace(content)
	}

	if note.Title == "" {
		// First Markdown heading, else filename without extension.
		for _, line := range strings.Split(note.Body, "\n") {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "#") {
				note.Title = strings.TrimSpace(strings.TrimLeft(t, "#"))
				break
			}
		}
	}
	if note.Title == "" {
		note.Title = strings.TrimSuffix(base, filepath.Ext(base))
	}
	if note.NoteKind == "adr" && note.CommitSHA == "" && note.TargetPath == "" {
		// Plain decisions files.
	}
	return note, nil
}

// SyncDir scans .cos/memory/decisions and .cos/memory/commits and upserts all
// Markdown notes into SQLite + memory_fts. Returns number of notes synced.
func SyncDir(ctx context.Context, db *store.DB, cosDir string) (int, error) {
	now := time.Now().UnixMilli()
	count := 0
	for _, sub := range []string{"decisions", "commits"} {
		dir := filepath.Join(cosDir, "memory", sub)
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return count, err
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
				continue
			}
			full := filepath.Join(dir, e.Name())
			note, err := ParseFile(full)
			if err != nil {
				continue
			}
			if sub == "decisions" && note.NoteKind == "" {
				note.NoteKind = "adr"
			}
			if sub == "commits" && note.NoteKind == "adr" && note.CommitSHA == "" {
				note.NoteKind = "commit_intent"
			}
			note.FilePath = ".cos/memory/" + sub + "/" + e.Name()
			if note.CreatedAt == 0 {
				ts := now
				if info, err := e.Info(); err == nil {
					ts = info.ModTime().UnixMilli()
				}
				note.CreatedAt = ts
			}
			if note.UpdatedAt == 0 {
				note.UpdatedAt = now
			}
			if _, err := db.UpsertMemoryNote(ctx, note); err != nil {
				return count, err
			}
			count++
		}
	}
	return count, nil
}

// DraftCommitAndIntent asks the LLM for a commit message and an intent note.
// The diff is capped at 6000 characters. Fenced JSON is accepted.
func DraftCommitAndIntent(ctx context.Context, provider llm.Provider, diffText string, changedSymbols []string) (msg, intent string, err error) {
	if provider == nil {
		return "", "", errors.New("provider is required")
	}
	if len(diffText) > 6000 {
		diffText = diffText[:6000]
	}
	prompt := "You write concise Git commit messages and short 'why' notes.\n" +
		"Return strict JSON only: {\"message\":\"...\",\"intent\":\"...\"}\n" +
		"Changed symbols: " + strings.Join(changedSymbols, ", ") + "\n\nDiff:\n" + diffText
	resp, err := provider.Generate(ctx, llm.Request{
		System:      "You return strict JSON with keys message and intent. No markdown or extra text.",
		Messages:    []llm.ChatMessage{{Role: "user", Content: prompt}},
		MaxTokens:   300,
		Temperature: 0.2,
	})
	if err != nil {
		return "", "", err
	}
	cleaned := stripCodeFences(resp.Content)
	var parsed struct {
		Message string `json:"message"`
		Intent  string `json:"intent"`
	}
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return "", "", errors.New("could not parse AI response as JSON: " + err.Error())
	}
	return strings.TrimSpace(parsed.Message), strings.TrimSpace(parsed.Intent), nil
}

func stripCodeFences(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if i := strings.Index(s, "\n"); i >= 0 {
			s = s[i+1:]
		}
		if j := strings.LastIndex(s, "```"); j >= 0 {
			s = s[:j]
		}
	}
	return strings.TrimSpace(s)
}
