package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/git"
	"github.com/pratapP3453S/contextos/internal/memory"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/wiki"
	"github.com/spf13/cobra"
)

// SmartCommitOptions configures RunSmartCommit.
type SmartCommitOptions struct {
	Repo     string
	Message  string
	Intent   string
	Yes      bool
	NoAI     bool
	Provider string
	Model    string
	In       io.Reader
	Out      io.Writer
}

func newCommitCmd() *cobra.Command {
	var opts SmartCommitOptions
	cmd := &cobra.Command{
		Use:   "commit",
		Short: "Smart commit: safe auto-stage, draft message and intent",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			opts.Repo = repo
			_, _, err = RunSmartCommit(cmd.Context(), opts)
			return err
		},
	}
	cmd.Flags().StringVarP(&opts.Message, "message", "m", "", "commit message")
	cmd.Flags().StringVar(&opts.Intent, "intent", "", "short why note for this commit")
	cmd.Flags().BoolVarP(&opts.Yes, "yes", "y", false, "confirm without prompting (never stages secrets)")
	cmd.Flags().BoolVar(&opts.NoAI, "no-ai", false, "never call AI to draft message/intent")
	cmd.Flags().StringVar(&opts.Provider, "provider", "", "provider override")
	cmd.Flags().StringVar(&opts.Model, "model", "", "model override")
	return cmd
}

// filterLocalCosFiles removes local-only .cos files (database, cache, NOW.md) from
// the auto-stage candidates.
func filterLocalCosFiles(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if strings.HasPrefix(p, ".cos/index.db") || strings.HasPrefix(p, ".cos/cache/") || p == ".cos/wiki/NOW.md" {
			continue
		}
		out = append(out, p)
	}
	return out
}

// RunSmartCommit stages changes safely, drafts missing message/intent, commits
// and saves the intent note. Exported for the interactive shell.
func RunSmartCommit(ctx context.Context, opts SmartCommitOptions) (string, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	in := opts.In
	if in == nil {
		in = os.Stdin
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	reader := bufio.NewReader(in)

	client, err := git.Open(opts.Repo)
	if err != nil {
		return "", false, fmt.Errorf("open git repo: %w", err)
	}
	dirty, err := client.HasUncommittedChanges()
	if err != nil {
		return "", false, err
	}
	if !dirty {
		fmt.Fprintln(out, "Nothing to commit.")
		return "", false, nil
	}

	changed, err := git.ListChangedFiles(opts.Repo)
	if err != nil {
		return "", false, err
	}
	changed = filterLocalCosFiles(changed)
	if len(changed) == 0 {
		fmt.Fprintln(out, "Nothing to commit.")
		return "", false, nil
	}
	sensitive := git.FindSensitiveFiles(changed)
	sensitiveSet := map[string]bool{}
	for _, s := range sensitive {
		sensitiveSet[s] = true
	}
	var safe []string
	for _, c := range changed {
		if !sensitiveSet[c] {
			safe = append(safe, c)
		}
	}

	includeSensitive := false
	if len(sensitive) > 0 {
		fmt.Fprintln(out, "WARNING: sensitive files detected:")
		for _, s := range sensitive {
			fmt.Fprintf(out, "  - %s\n", s)
		}
		if opts.Yes {
			fmt.Fprintln(out, "Sensitive files are never auto-staged with --yes; staging only safe files.")
		} else {
			fmt.Fprint(out, "Include sensitive files? [y/N] ")
			line, _ := reader.ReadString('\n')
			ans := strings.ToLower(strings.TrimSpace(line))
			includeSensitive = ans == "y" || ans == "yes"
		}
	}

	var staged []string
	if includeSensitive {
		if err := git.StageAll(opts.Repo); err != nil {
			return "", false, err
		}
		staged = changed
	} else {
		if err := git.StageFiles(opts.Repo, safe); err != nil {
			return "", false, err
		}
		staged = safe
	}
	if len(staged) == 0 {
		fmt.Fprintln(out, "No safe files to stage.")
		return "", false, nil
	}

	diff, _ := client.DiffWorkingTree(true)
	stagedSet := map[string]bool{}
	for _, s := range staged {
		stagedSet[s] = true
	}
	var changedSymbols []string
	db, dbErr := openDB(opts.Repo)
	if dbErr == nil {
		defer db.Close()
		if branch, berr := db.GetCurrentBranch(ctx); berr == nil {
			if syms, serr := db.LoadSymbolsForTrie(ctx, branch.ID); serr == nil {
				seen := map[string]bool{}
				for _, s := range syms {
					if stagedSet[s.FilePath] && !seen[s.QualifiedName] {
						seen[s.QualifiedName] = true
						changedSymbols = append(changedSymbols, s.QualifiedName)
					}
				}
			}
		}
	}

	message, intent := opts.Message, opts.Intent
	aiUsed := false
	cosDir := filepath.Join(opts.Repo, ".cos")
	// Use auto-captured session intents first (ZERO extra AI calls!).
	if strings.TrimSpace(message) == "" || strings.TrimSpace(intent) == "" {
		if pending := memory.LoadPendingIntents(cosDir); len(pending) > 0 {
			pMsg, pIntent := memory.SummarizePendingIntents(pending)
			if strings.TrimSpace(message) == "" {
				message = pMsg
			}
			if strings.TrimSpace(intent) == "" {
				intent = pIntent
			}
		}
	}
	if strings.TrimSpace(message) == "" || strings.TrimSpace(intent) == "" {
		if opts.NoAI {
			return "", false, errors.New("message and intent are required with --no-ai")
		}
		cfg, err := config.Load(cosDir)
		if err != nil {
			return "", false, err
		}
		if opts.Provider != "" {
			cfg.Provider = opts.Provider
		}
		if opts.Model != "" {
			cfg.Model = opts.Model
		}
		provider, _, err := resolveLLMProvider(cfg, opts.Provider, "review commit diff", "review")
		if err != nil {
			return "", false, fmt.Errorf("cannot draft commit with AI (%w); pass -m and --intent", err)
		}
		msg2, intent2, err := memory.DraftCommitAndIntent(ctx, provider, diff, changedSymbols)
		if err != nil {
			return "", false, err
		}
		if strings.TrimSpace(message) == "" {
			message = msg2
		}
		if strings.TrimSpace(intent) == "" {
			intent = intent2
		}
		aiUsed = true
	}

	if !opts.Yes {
		for {
			fmt.Fprintf(out, "Staged %d file(s)\nMessage: %s\nIntent: %s\nCommit? [y/e/n] ", len(staged), message, intent)
			line, _ := reader.ReadString('\n')
			ans := strings.ToLower(strings.TrimSpace(line))
			switch ans {
			case "", "y", "yes":
				goto confirm
			case "n", "no":
				_ = git.UnstageFiles(opts.Repo, staged)
				fmt.Fprintln(out, "Aborted; staged files were unstaged.")
				return "", false, nil
			case "e", "edit":
				fmt.Fprint(out, "New message: ")
				m, _ := reader.ReadString('\n')
				if strings.TrimSpace(m) != "" {
					message = strings.TrimSpace(m)
				}
				fmt.Fprint(out, "New intent: ")
				it, _ := reader.ReadString('\n')
				if strings.TrimSpace(it) != "" {
					intent = strings.TrimSpace(it)
				}
				aiUsed = false
			default:
				fmt.Fprintln(out, "Please answer y, e, or n.")
			}
		}
	}
confirm:
	sha, err := git.Commit(opts.Repo, message)
	if err != nil {
		return "", false, err
	}

	// Record commit + intent note (best effort; commit already exists).
	if dbErr == nil {
		branchName := ""
		if b, _, err := client.CurrentBranchAndHEAD(); err == nil {
			branchName = b
		}
		var rec store.CommitRecord
		if commits, err := client.ListCommits(1); err == nil && len(commits) > 0 {
			c := commits[0]
			rec = store.CommitRecord{
				SHA: c.SHA, BranchName: branchName, AuthorName: c.AuthorName, AuthorEmail: c.AuthorEmail,
				Message: c.Message, ParentSHAs: c.ParentSHAs, FilesChanged: c.FilesChanged, CommittedAt: c.CommittedAt,
			}
		} else {
			rec = store.CommitRecord{SHA: sha, BranchName: branchName, Message: message, FilesChanged: staged}
		}
		if err := db.UpsertCommit(ctx, rec); err != nil {
			fmt.Fprintln(out, "warning: could not save commit row:", err)
		}
		if err := db.LinkLatestAppliedPatchToCommit(ctx, sha); err != nil {
			fmt.Fprintln(out, "warning: could not link patch to commit:", err)
		}
		source := "human"
		if aiUsed {
			source = "ai_approved"
		}
		title := message
		if i := strings.IndexByte(title, '\n'); i >= 0 {
			title = title[:i]
		}
		target := staged[0]
		notePath, err := memory.WriteCommitIntent(ctx, db, filepath.Join(opts.Repo, ".cos"), memory.CommitIntentInput{
			SHA:        sha,
			Title:      title,
			Body:       intent,
			TargetPath: target,
			Source:     source,
		})
		if err != nil {
			fmt.Fprintln(out, "warning: could not save intent note:", err)
		} else {
			fmt.Fprintf(out, "Saved note: %s\n", notePath)
		}
		if br, berr := db.GetCurrentBranch(ctx); berr == nil {
			_, _ = wiki.SyncWiki(ctx, db, opts.Repo, br.ID)
		}
	}
	_ = memory.ClearCommittedIntents(cosDir, staged)
	// Refresh handoff state locally (0 AI tokens) now that committed intents are cleared.
	if dbErr == nil {
		_, _ = wiki.UpdateNow(ctx, db, opts.Repo)
	}
	if !opts.NoAI {
		EnqueueAutoWikiEnrich(opts.Repo, staged, sha)
	}
	fmt.Fprintf(out, "Committed %s (%d file(s))\n", sha, len(staged))
	return sha, true, nil
}
