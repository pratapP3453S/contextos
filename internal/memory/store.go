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
	"go.yaml.in/yaml/v3"
)

type noteFrontmatter struct {
	Kind       string `yaml:"kind,omitempty"`
	CommitSHA  string `yaml:"commit_sha,omitempty"`
	Title      string `yaml:"title,omitempty"`
	TargetPath string `yaml:"target_path,omitempty"`
	TargetSym  string `yaml:"target_sym,omitempty"`
	Source     string `yaml:"source,omitempty"`
	Status     string `yaml:"status,omitempty"`
}

// CommitIntentInput is the data for a commit note file.
type CommitIntentInput struct {
	SHA        string
	Kind       string // optional: defaults to "commit_intent"; use "rejected" for reverted-commit lessons
	Title      string
	Body       string
	TargetPath string
	TargetSym  string
	Source     string
	Status     string
}

// DecisionInput is the data for a shared decision or rejected-approach note under .cos/memory/decisions/.
type DecisionInput struct {
	Slug       string
	Kind       string // "adr" (default) or "rejected"
	Title      string
	Body       string
	TargetPath string
	TargetSym  string
	Source     string
	Status     string
}

// NormalizeDecisionKind validates and normalizes a decision note kind.
func NormalizeDecisionKind(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "adr", "decision":
		return "adr", nil
	case "rejected", "avoid", "lesson":
		return "rejected", nil
	default:
		return "", errors.New(`invalid kind (allowed: "adr", "rejected")`)
	}
}

// WriteDecision writes .cos/memory/decisions/{Slug}.md atomically with valid YAML
// frontmatter and upserts the matching memory_notes + memory_fts rows.
func WriteDecision(ctx context.Context, db *store.DB, cosDir string, in DecisionInput) (string, error) {
	if strings.TrimSpace(in.Slug) == "" {
		return "", errors.New("decision slug is required")
	}
	kind, err := NormalizeDecisionKind(in.Kind)
	if err != nil {
		return "", err
	}
	source := strings.TrimSpace(in.Source)
	if source == "" {
		source = "human"
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = "active"
	}
	dir := filepath.Join(cosDir, "memory", "decisions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	fm := noteFrontmatter{
		Kind:       kind,
		Title:      oneLine(in.Title),
		TargetPath: filepath.ToSlash(strings.TrimSpace(in.TargetPath)),
		TargetSym:  strings.TrimSpace(in.TargetSym),
		Source:     source,
		Status:     status,
	}
	fmBytes, err := yaml.Marshal(&fm)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.Write(fmBytes)
	if len(fmBytes) > 0 && fmBytes[len(fmBytes)-1] != '\n' {
		sb.WriteByte('\n')
	}
	sb.WriteString("---\n\n")
	sb.WriteString(strings.TrimSpace(in.Body))
	sb.WriteString("\n")
	diskPath := filepath.Join(dir, in.Slug+".md")
	if err := writeAtomic(diskPath, []byte(sb.String())); err != nil {
		return "", err
	}
	now := time.Now().UnixMilli()
	note := store.MemoryNote{
		NoteKind:   kind,
		Title:      strings.TrimSpace(in.Title),
		Body:       strings.TrimSpace(in.Body),
		FilePath:   ".cos/memory/decisions/" + in.Slug + ".md",
		TargetPath: fm.TargetPath,
		TargetSym:  fm.TargetSym,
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
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = "commit_intent"
	}
	fm := noteFrontmatter{
		Kind:       kind,
		CommitSHA:  in.SHA,
		Title:      oneLine(in.Title),
		TargetPath: filepath.ToSlash(in.TargetPath),
		TargetSym:  in.TargetSym,
		Source:     source,
		Status:     status,
	}
	fmBytes, err := yaml.Marshal(&fm)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.Write(fmBytes)
	if len(fmBytes) > 0 && fmBytes[len(fmBytes)-1] != '\n' {
		sb.WriteByte('\n')
	}
	sb.WriteString("---\n\n")
	sb.WriteString(strings.TrimSpace(in.Body))
	sb.WriteString("\n")

	diskPath := filepath.Join(dir, in.SHA+".md")
	if err := writeAtomic(diskPath, []byte(sb.String())); err != nil {
		return "", err
	}

	now := time.Now().UnixMilli()
	note := store.MemoryNote{
		NoteKind:   kind,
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
	// Flush contents to stable storage before atomic rename (WAL-grade durability
	// against power loss mid-write).
	if err := tmp.Sync(); err != nil {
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

	if front, body, ok := splitFrontmatter(trimmed); ok {
		var fm noteFrontmatter
		if err := yaml.Unmarshal([]byte(front), &fm); err == nil {
			if fm.Kind != "" {
				note.NoteKind = strings.TrimSpace(fm.Kind)
			}
			note.CommitSHA = strings.TrimSpace(fm.CommitSHA)
			note.Title = strings.TrimSpace(fm.Title)
			note.TargetPath = strings.TrimSpace(fm.TargetPath)
			note.TargetSym = strings.TrimSpace(fm.TargetSym)
			if fm.Source != "" {
				note.Source = strings.TrimSpace(fm.Source)
			}
			if fm.Status != "" {
				note.Status = strings.TrimSpace(fm.Status)
			}
			note.Body = strings.TrimSpace(body)
		} else {
			return store.MemoryNote{}, err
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

// splitFrontmatter extracts a YAML frontmatter block fenced by standalone "---"
// lines without clipping on "---" appearing inside YAML values.
func splitFrontmatter(s string) (front, body string, ok bool) {
	if !strings.HasPrefix(s, "---\n") {
		return "", "", false
	}
	rest := s[4:]
	pos := 0
	for pos <= len(rest) {
		nl := strings.IndexByte(rest[pos:], '\n')
		var line string
		var next int
		if nl < 0 {
			line = rest[pos:]
			next = len(rest)
		} else {
			line = rest[pos : pos+nl]
			next = pos + nl + 1
		}
		if strings.TrimSpace(line) == "---" {
			return rest[:pos], rest[next:], true
		}
		if nl < 0 {
			break
		}
		pos = next
	}
	return "", "", false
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

// ParseRevertCommit extracts the reverted subject and optional commit SHA from
// a standard Git revert commit message.
func ParseRevertCommit(msg string) (subject, revertedSHA string, ok bool) {
	lines := strings.Split(strings.ReplaceAll(msg, "\r\n", "\n"), "\n")
	if len(lines) == 0 {
		return "", "", false
	}
	first := strings.TrimSpace(lines[0])
	if !strings.HasPrefix(first, `Revert "`) && !strings.HasPrefix(first, `Revert '`) {
		return "", "", false
	}
	for _, ln := range lines[1:] {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "This reverts commit ") {
			sha := strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(t, "This reverts commit ")), ".")
			revertedSHA = sha
			break
		}
	}
	return first, revertedSHA, true
}

// IngestRevertedCommits records reverted commits as note_kind="rejected"
// lessons with zero AI tokens. Existing notes (human or auto) are never overwritten.
func IngestRevertedCommits(ctx context.Context, db *store.DB, cosDir string, commits []store.CommitRecord) (int, error) {
	if db == nil || len(commits) == 0 {
		return 0, nil
	}
	added := 0
	for _, c := range commits {
		if c.SHA == "" {
			continue
		}
		subj, revSHA, isRevert := ParseRevertCommit(c.Message)
		if !isRevert {
			continue
		}
		diskPath := filepath.Join(cosDir, "memory", "commits", c.SHA+".md")
		if _, err := os.Stat(diskPath); err == nil {
			continue
		}
		if _, err := db.GetMemoryByCommit(ctx, c.SHA); err == nil {
			continue
		}
		target := ""
		if len(c.FilesChanged) > 0 {
			target = filepath.ToSlash(c.FilesChanged[0])
		}
		body := "Approach was reverted in commit " + shortSHA(c.SHA) + "."
		if revSHA != "" {
			body = "Reverted commit " + shortSHA(revSHA) + " (via " + shortSHA(c.SHA) + "); do not reapply blindly without understanding why it failed."
		}
		if len(c.FilesChanged) > 1 {
			body += " Files: " + strings.Join(c.FilesChanged[:min(5, len(c.FilesChanged))], ", ") + "."
		}
		if _, err := WriteCommitIntent(ctx, db, cosDir, CommitIntentInput{
			SHA:        c.SHA,
			Kind:       "rejected",
			Title:      subj,
			Body:       body,
			TargetPath: target,
			Source:     "git_revert",
			Status:     "active",
		}); err != nil {
			return added, err
		}
		added++
	}
	return added, nil
}

func shortSHA(sha string) string {
	if len(sha) > 10 {
		return sha[:10]
	}
	return sha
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
