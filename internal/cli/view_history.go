package cli

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pratapP3453S/contextos/internal/store"
)

// ViewCommitFile represents one file touched by a commit with its git status (A/M/D/R).
type ViewCommitFile struct {
	Path   string `json:"path"`
	Status string `json:"status"` // A | M | D | R
}

// ViewCommit is one node in the visual GitGraph history tab.
type ViewCommit struct {
	SHA      string           `json:"sha"`
	ShortSHA string           `json:"short_sha"`
	Parents  []string         `json:"parents,omitempty"`
	Refs     []string         `json:"refs,omitempty"`
	Author   string           `json:"author"`
	DateUnix int64            `json:"date_unix"`
	Subject  string           `json:"subject"`
	Intent   string           `json:"intent,omitempty"`
	Files    []ViewCommitFile `json:"files,omitempty"`
	Modules  []string         `json:"modules,omitempty"`
	Lane     int              `json:"lane"`
}

func loadViewHistory(ctx context.Context, repo string, db *store.DB, limit int) ([]ViewCommit, string) {
	if limit <= 0 {
		limit = 60
	}
	cmd := exec.CommandContext(ctx, "git", "log", "--all", "--date-order",
		fmt.Sprintf("--max-count=%d", limit),
		"--format=%H%x1f%P%x1f%D%x1f%an%x1f%at%x1f%s")
	cmd.Dir = repo
	out, err := cmd.Output()
	if err != nil {
		return nil, ""
	}

	var commits []ViewCommit
	for _, raw := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		parts := strings.Split(raw, "\x1f")
		if len(parts) < 6 {
			continue
		}
		sha := strings.TrimSpace(parts[0])
		if len(sha) < 7 {
			continue
		}
		var parents []string
		if p := strings.TrimSpace(parts[1]); p != "" {
			parents = strings.Fields(p)
		}
		var refs []string
		if r := strings.TrimSpace(parts[2]); r != "" {
			for _, tok := range strings.Split(r, ",") {
				tok = strings.TrimSpace(tok)
				if tok != "" {
					refs = append(refs, tok)
				}
			}
		}
		ts, _ := strconv.ParseInt(strings.TrimSpace(parts[4]), 10, 64)
		c := ViewCommit{
			SHA:      sha,
			ShortSHA: sha[:7],
			Parents:  parents,
			Refs:     refs,
			Author:   strings.TrimSpace(parts[3]),
			DateUnix: ts,
			Subject:  strings.TrimSpace(parts[5]),
		}
		if db != nil {
			if note, nErr := db.GetMemoryByCommit(ctx, sha); nErr == nil {
				c.Intent = strings.TrimSpace(note.Title)
				if body := strings.TrimSpace(note.Body); body != "" {
					if c.Intent != "" {
						c.Intent += " — " + body
					} else {
						c.Intent = body
					}
				}
			}
		}
		c.Files, c.Modules = commitChangedFiles(ctx, repo, sha)
		commits = append(commits, c)
	}

	assignCommitLanes(commits)
	return commits, buildMermaidGitGraph(commits)
}

func commitChangedFiles(ctx context.Context, repo, sha string) ([]ViewCommitFile, []string) {
	cmd := exec.CommandContext(ctx, "git", "diff-tree", "--no-commit-id", "--name-status", "--root", "-r", sha)
	cmd.Dir = repo
	out, err := cmd.Output()
	if err != nil {
		return nil, nil
	}
	var files []ViewCommitFile
	modSeen := map[string]bool{}
	var mods []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		status := fields[0]
		if len(status) > 1 {
			status = status[:1]
		}
		path := filepath.ToSlash(fields[len(fields)-1])
		if len(files) < 25 {
			files = append(files, ViewCommitFile{Path: path, Status: status})
		}
		mod := "."
		if idx := strings.IndexByte(path, '/'); idx > 0 {
			mod = path[:idx]
		}
		if !modSeen[mod] {
			modSeen[mod] = true
			mods = append(mods, mod)
		}
	}
	return files, mods
}

// assignCommitLanes assigns compact GitGraph-style vertical swimlanes deterministically.
func assignCommitLanes(commits []ViewCommit) {
	var lanes []string // expected next SHA per lane
	findLane := func(sha string) int {
		for i, want := range lanes {
			if want == sha {
				return i
			}
		}
		return -1
	}
	for i := range commits {
		c := &commits[i]
		lane := findLane(c.SHA)
		if lane < 0 {
			lane = findLane("")
			if lane < 0 {
				lanes = append(lanes, c.SHA)
				lane = len(lanes) - 1
			} else {
				lanes[lane] = c.SHA
			}
		}
		c.Lane = lane
		if len(c.Parents) > 0 {
			lanes[lane] = c.Parents[0]
			for _, extra := range c.Parents[1:] {
				if findLane(extra) < 0 {
					slot := findLane("")
					if slot < 0 {
						lanes = append(lanes, extra)
					} else {
						lanes[slot] = extra
					}
				}
			}
		} else {
			lanes[lane] = ""
		}
	}
}

func buildMermaidGitGraph(commits []ViewCommit) string {
	if len(commits) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("gitGraph\n")
	max := len(commits)
	if max > 18 {
		max = 18
	}
	// Render oldest -> newest for Mermaid gitGraph.
	for i := max - 1; i >= 0; i-- {
		c := commits[i]
		msg := strings.ReplaceAll(c.Subject, `"`, "'")
		if len(msg) > 42 {
			msg = msg[:39] + "..."
		}
		sb.WriteString(fmt.Sprintf("  commit id: %q msg: %q\n", c.ShortSHA, msg))
	}
	return sb.String()
}
