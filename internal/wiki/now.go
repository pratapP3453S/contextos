package wiki

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pratapP3453S/contextos/internal/git"
	"github.com/pratapP3453S/contextos/internal/memory"
	"github.com/pratapP3453S/contextos/internal/store"
)

const (
	nowStartMarker = "<!-- cos:now:start -->"
	nowEndMarker   = "<!-- cos:now:end -->"
)

// UpdateNow refreshes .cos/wiki/NOW.md from local git state, recent conversation
// turns, and pending intents using ZERO AI tokens. Content outside the managed
// <!-- cos:now:start --> / <!-- cos:now:end --> markers is preserved verbatim.
// Lines are ordered so Focus/Next/Blockers survive whole-line budget clipping.
func UpdateNow(ctx context.Context, db *store.DB, repoRoot string) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	// Session-end callers often arrive with an already-cancelled context (Ctrl+C
	// or MCP shutdown); local DB/git reads still must finish.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	cosDir := filepath.Join(repoRoot, ".cos")
	nowPath := filepath.Join(cosDir, "wiki", "NOW.md")

	// Allow session-end callers without a warm DB handle (MCP cold cleanup, hooks)
	// to read the same local conversation/branch state instead of wiping Focus.
	if db == nil {
		if _, err := os.Stat(filepath.Join(cosDir, "index.db")); err == nil {
			if tmpDB, err := store.Open(filepath.Join(cosDir, "index.db")); err == nil {
				defer tmpDB.Close()
				db = tmpDB
			}
		}
	}

	branch, headSHA, lastCommitLine := "", "", ""
	client, gitErr := git.Open(repoRoot)
	if gitErr == nil {
		if b, sha, berr := client.CurrentBranchAndHEAD(); berr == nil {
			branch, headSHA = b, sha
		}
		if commits, lerr := client.ListCommits(1); lerr == nil && len(commits) > 0 {
			subject := strings.TrimSpace(strings.Split(commits[0].Message, "\n")[0])
			lastCommitLine = oneLineWikiText(subject, 70) + " (" + strconv.Itoa(len(commits[0].FilesChanged)) + " files)"
		}
	}
	if db != nil {
		if br, err := db.GetCurrentBranch(ctx); err == nil {
			if branch == "" {
				branch = br.Name
			}
			if headSHA == "" || headSHA == "NO_GIT" || headSHA == "UNBORN" {
				headSHA = br.HeadSHA
			}
		}
	}
	shortSHA := headSHA
	if len(shortSHA) > 7 {
		shortSHA = shortSHA[:7]
	}

	// Focus = last real user request; blockers = failed last assistant turn.
	focus, lastErr := "", ""
	if db != nil {
		if convs, err := db.ListConversations(ctx, 1); err == nil && len(convs) > 0 {
			msgs, _ := db.LoadRecentMessages(ctx, convs[0].ID, 40)
			for i := len(msgs) - 1; i >= 0; i-- {
				m := msgs[i]
				if m.Role == "assistant" && lastErr == "" && strings.EqualFold(m.Status, "error") {
					lastErr = m.ErrorMessage
					if lastErr == "" {
						lastErr = "generation failed"
					}
				}
				if m.Role == "user" && strings.TrimSpace(m.Content) != "" {
					focus = compactNowText(m.Content, 110)
					break
				}
			}
			if focus == "" && strings.TrimSpace(convs[0].Title) != "" {
				focus = compactNowText(convs[0].Title, 110)
			}
		}
	}

	changed := uncommittedWorkFiles(repoRoot)
	pending := memory.LoadPendingIntents(cosDir)
	handoff := memory.LoadHandoff(cosDir)
	if handoff != nil && handoff.Focus != "" {
		focus = compactNowText(handoff.Focus, 110)
	}

	next := ""
	switch {
	case handoff != nil && handoff.Next != "":
		next = compactNowText(handoff.Next, 110)
	case lastErr != "":
		next = "Retry the failed request or unblock the error above"
	case len(pending) > 0:
		next = compactNowText(pending[len(pending)-1].Text, 90)
	case len(changed) > 0:
		next = "Continue or review/commit work in " + strings.Join(changed[:min(2, len(changed))], ", ")
	case handoff != nil:
		next = "Continue from handoff focus above"
	case focus != "":
		next = "Pick next task (last focus above; no open handoff)"
	default:
		next = "No active task yet — start with a request or edit"
	}

	// Highest-signal handoff lines first so Point 1 briefing budget caps never
	// clip Focus, Next, or Blockers off the bottom.
	var blockLines []string
	if focus != "" {
		blockLines = append(blockLines, "- Focus: "+focus)
	}
	blockLines = append(blockLines, "- Next: "+next)
	switch {
	case handoff != nil && handoff.Blockers != "":
		blockLines = append(blockLines, "- Blockers: "+compactNowText(handoff.Blockers, 100))
	case lastErr != "":
		blockLines = append(blockLines, "- Blockers: last AI turn errored — "+compactNowText(lastErr, 70))
	}
	if handoff != nil && handoff.Summary != "" {
		blockLines = append(blockLines, "- Summary: "+compactNowText(handoff.Summary, 110))
	}
	if handoff != nil && len(handoff.Files) > 0 {
		shown := handoff.Files
		suffix := ""
		if len(shown) > 4 {
			shown = shown[:4]
			suffix = " (+" + strconv.Itoa(len(handoff.Files)-4) + " more)"
		}
		blockLines = append(blockLines, "- Files: "+strings.Join(shown, ", ")+suffix)
	}
	if branch != "" {
		branchLine := branch
		if shortSHA != "" && shortSHA != "NO_GIT" && shortSHA != "UNBORN" {
			branchLine += " (`" + shortSHA + "`)"
		}
		blockLines = append(blockLines, "- Branch: "+branchLine)
	}
	if lastCommitLine != "" {
		blockLines = append(blockLines, "- Last commit: "+lastCommitLine)
	}
	if len(changed) == 0 {
		blockLines = append(blockLines, "- Working tree: clean")
	} else {
		shown := changed
		suffix := ""
		if len(shown) > 3 {
			shown = shown[:3]
			suffix = " (+" + strconv.Itoa(len(changed)-3) + " more)"
		}
		blockLines = append(blockLines, "- Working tree: "+strconv.Itoa(len(changed))+" file(s): "+
			strings.Join(shown, ", ")+suffix)
	}
	if len(pending) > 0 {
		extra := ""
		if len(pending) > 1 {
			extra = " (+" + strconv.Itoa(len(pending)-1) + " more open)"
		}
		blockLines = append(blockLines, "- Open intents: "+compactNowText(pending[len(pending)-1].Text, 80)+extra)
	}

	managed := nowStartMarker + "\n" + strings.Join(blockLines, "\n") + "\n" + nowEndMarker

	oldBytes, _ := os.ReadFile(nowPath)
	old := strings.ReplaceAll(string(oldBytes), "\r\n", "\n")
	var nextContent string
	start, end := strings.Index(old, nowStartMarker), strings.Index(old, nowEndMarker)
	switch {
	case start >= 0 && end > start:
		nextContent = old[:start] + managed + old[end+len(nowEndMarker):]
	case strings.TrimSpace(old) == "":
		nextContent = "# Now\n\n" + managed + "\n"
	default:
		// Preserve pre-existing human-authored NOW.md below a separator, dropping
		// only its duplicate top-level "# Now" heading if present.
		rest := strings.TrimSpace(old)
		if idx := strings.IndexByte(rest, '\n'); idx >= 0 && strings.EqualFold(strings.TrimSpace(rest[:idx]), "# Now") {
			rest = strings.TrimSpace(rest[idx+1:])
		} else if strings.EqualFold(rest, "# Now") {
			rest = ""
		}
		if rest != "" {
			nextContent = "# Now\n\n" + managed + "\n\n---\n\n" + rest + "\n"
		} else {
			nextContent = "# Now\n\n" + managed + "\n"
		}
	}

	changedOut, err := writeIfChanged(nowPath, nextContent)
	if err == nil && changedOut {
		RefreshWikiIndex(repoRoot)
	}
	return changedOut, err
}

// uncommittedWorkFiles lists dirty project files, hiding ContextOS's own
// generated/cache/memory files so NOW.md never reports its own noise as user work.
func uncommittedWorkFiles(repoRoot string) []string {
	files, err := git.ListChangedFiles(repoRoot)
	if err != nil {
		return nil
	}
	var out []string
	for _, f := range files {
		f = filepath.ToSlash(strings.TrimSpace(f))
		if f == "" || strings.HasPrefix(f, ".cos/wiki/") || strings.HasPrefix(f, ".cos/cache/") ||
			strings.HasPrefix(f, ".cos/memory/") || strings.HasPrefix(f, ".cos/index.db") ||
			strings.HasPrefix(f, ".cos/sitemap.json") {
			continue
		}
		out = append(out, f)
	}
	return out
}

func compactNowText(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	cut := strings.TrimSpace(string(r[:maxRunes]))
	if sp := strings.LastIndexByte(cut, ' '); sp >= maxRunes/2 {
		cut = strings.TrimSpace(cut[:sp])
	}
	return cut + "…"
}
