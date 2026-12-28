package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/llm"
	"github.com/pratapP3453S/contextos/internal/wiki"
	"github.com/spf13/cobra"
)

func newWikiCmd() *cobra.Command {
	var force bool
	var fix bool
	var maxMods int
	cmd := &cobra.Command{
		Use:   "wiki [status|build|lint] [module]",
		Short: "Inspect, lint, or AI-enrich the .cos/wiki/ knowledge base",
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			action := "status"
			target := ""
			if len(args) > 0 {
				action = strings.ToLower(args[0])
			}
			if len(args) > 1 {
				target = strings.Join(args[1:], " ")
			}
			switch action {
			case "status":
				fmt.Fprintln(cmd.OutOrStdout(), wikiStatusReport(repo))
				return nil
			case "lint":
				if fix {
					removed, _ := wiki.PruneWiki(repo)
					if len(removed) > 0 {
						fmt.Fprintf(cmd.OutOrStdout(), "Pruned orphan summaries: %s\n", strings.Join(removed, ", "))
					}
				}
				fmt.Fprintln(cmd.OutOrStdout(), wiki.LintWiki(repo).Format())
				return nil
			case "build", "enrich":
				if maxMods <= 0 {
					maxMods = 8
				}
				var only []string
				if target != "" && !strings.EqualFold(target, "all") {
					only = []string{target}
				}
				msg := RunWikiEnrich(cmd.Context(), repo, only, maxMods, force)
				fmt.Fprintln(cmd.OutOrStdout(), msg)
				return nil
			default:
				out, err := readWikiPage(repo, strings.Join(args, " "))
				if err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), out)
				return nil
			}
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "re-generate summaries even when module hashes are unchanged")
	cmd.Flags().BoolVar(&fix, "fix", false, "prune orphan summaries when running 'cos wiki lint'")
	cmd.Flags().IntVar(&maxMods, "max", 8, "maximum stale modules to summarize in one run")
	return cmd
}

func wikiStatusReport(repo string) string {
	st := wiki.LoadSummaryStatus(repo)
	if !st.HasAny {
		return wiki.FormatWikiStaleness(repo)
	}
	boot := "pending first AI/MCP bootstrap"
	if st.Bootstrapped {
		boot = "bootstrapped"
		if st.BootstrapSource != "" {
			boot += " via " + st.BootstrapSource
		}
	}
	return fmt.Sprintf("Wiki LLM knowledge: %s · summaries %d/%d · last updated %s (via %s)\nRouter: `.cos/wiki/README.md` · Index: `.cos/wiki/index.md` · Log: `.cos/wiki/log.md`",
		boot, st.Summarized, st.TotalModules, st.LastAIUpdate.Local().Format("2006-01-02 15:04:05"), st.Provider)
}

// RunWikiEnrich incrementally updates AI-written summaries (or bootstraps core
// LLM Wiki pages on first run). When no AI key is configured, returns a clear
// staleness timestamp.
func RunWikiEnrich(ctx context.Context, repo string, onlyModules []string, maxModules int, force bool) string {
	return RunWikiEnrichProgress(ctx, repo, onlyModules, maxModules, force, nil)
}

// RunWikiEnrichProgress is like RunWikiEnrich with live per-module progress callbacks.
func RunWikiEnrichProgress(ctx context.Context, repo string, onlyModules []string, maxModules int, force bool, onProgress func(done, max int, module string)) string {
	cfg, err := config.Load(filepath.Join(repo, ".cos"))
	if err != nil {
		cfg = config.Default()
	}
	prov, model, perr := resolveLLMProvider(cfg, "", "summarize module wiki", "quick")
	if perr != nil || prov == nil {
		return wiki.FormatWikiStaleness(repo)
	}
	db, err := openDB(repo)
	if err != nil {
		return "error opening index: " + err.Error()
	}
	defer db.Close()

	needsBoot := len(onlyModules) == 0 && wiki.NeedsBootstrap(repo)
	timeout := 30 * time.Second
	if needsBoot {
		timeout = 45 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	sumFn := func(c context.Context, sys, prompt string) (string, error) {
		r, gerr := prov.Generate(c, llm.Request{
			Model:       model,
			System:      sys,
			Messages:    []llm.ChatMessage{{Role: "user", Content: prompt}},
			MaxTokens:   550,
			Temperature: 0.1,
		})
		if gerr != nil {
			return "", gerr
		}
		wiki.RecordAutoTokensSpent(repo, r.InTokens+r.OutTokens, 0)
		return r.Content, nil
	}
	opts := wiki.EnrichOptions{
		Force:       force,
		MaxModules:  maxModules,
		OnlyModules: onlyModules,
		OnProgress:  onProgress,
	}
	var stats wiki.EnrichStats
	if needsBoot {
		stats, err = wiki.BootstrapWiki(runCtx, db, repo, prov.Name(), model, sumFn, opts)
	} else {
		stats, err = wiki.EnrichWiki(runCtx, db, repo, prov.Name(), model, sumFn, opts)
	}
	if err != nil {
		return fmt.Sprintf("Wiki AI enrichment paused — %s Structural .cos/wiki/ is up to date; run /wiki-build to retry.", FormatFriendlyAIError(err, prov.Name(), model))
	}
	if stats.Updated == 0 && stats.CacheHits == 0 {
		return fmt.Sprintf("Wiki summaries are already up to date (%d/%d modules). %s",
			stats.Total-stats.Skipped, stats.Total, wikiStatusReport(repo))
	}
	verb := "Updated"
	if needsBoot {
		verb = "Bootstrapped wiki:"
	}
	return fmt.Sprintf("%s %d page/summary update(s) (cache hits %d, skipped %d unchanged) via %s (%s).\n%s",
		verb, stats.Updated, stats.CacheHits, stats.Skipped, prov.Name(), model, wikiStatusReport(repo))
}

var (
	autoWikiMu     sync.Mutex
	autoWikiQueues = map[string]*wiki.AutoEnrichQueue{}
)

// EnqueueAutoWikiEnrich schedules non-blocking, debounced, single-flight wiki
// enrichment ONLY for touched modules using the quick profile and daily budget.
// It is a silent no-op when COS_NO_AUTO_WIKI=1, offline, over budget, or using mock.
func EnqueueAutoWikiEnrich(repo string, touchedFiles []string, commitSHA string) {
	if os.Getenv("COS_NO_AUTO_WIKI") == "1" || len(touchedFiles) == 0 || strings.TrimSpace(repo) == "" {
		return
	}
	if !wiki.CanSpendAutoTokens(repo, 0) {
		return
	}
	cfg, err := config.Load(filepath.Join(repo, ".cos"))
	if err != nil {
		return
	}
	prov, _, perr := resolveLLMProvider(cfg, "", "summarize module wiki", "quick")
	if perr != nil || prov == nil || strings.EqualFold(prov.Name(), "mock") {
		return
	}

	absRepo, _ := filepath.Abs(repo)
	if absRepo == "" {
		absRepo = repo
	}
	autoWikiMu.Lock()
	q := autoWikiQueues[absRepo]
	if q == nil {
		q = wiki.NewAutoEnrichQueue(wiki.DefaultAutoDebounce, wiki.DefaultAutoBatchCap, func(ctx context.Context, job wiki.AutoEnrichJob) error {
			return runAutoWikiBatch(ctx, absRepo, job)
		})
		autoWikiQueues[absRepo] = q
	}
	autoWikiMu.Unlock()

	diffs := collectModuleDiffs(absRepo, touchedFiles, commitSHA)
	q.Enqueue(touchedFiles, commitSHA, diffs)
}

func runAutoWikiBatch(ctx context.Context, repo string, job wiki.AutoEnrichJob) error {
	if !wiki.CanSpendAutoTokens(repo, 0) {
		return nil
	}
	cfg, err := config.Load(filepath.Join(repo, ".cos"))
	if err != nil {
		return nil
	}
	prov, model, perr := resolveLLMProvider(cfg, "", "summarize module wiki", "quick")
	if perr != nil || prov == nil || strings.EqualFold(prov.Name(), "mock") {
		return nil
	}
	db, err := openDB(repo)
	if err != nil {
		return err
	}
	defer db.Close()

	runCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	sumFn := func(c context.Context, sys, prompt string) (string, error) {
		r, gerr := prov.Generate(c, llm.Request{
			Model:       model,
			System:      sys,
			Messages:    []llm.ChatMessage{{Role: "user", Content: prompt}},
			MaxTokens:   450,
			Temperature: 0.1,
		})
		if gerr != nil {
			return "", gerr
		}
		wiki.RecordAutoTokensSpent(repo, r.InTokens+r.OutTokens, 0)
		return r.Content, nil
	}
	_, err = wiki.EnrichWiki(runCtx, db, repo, prov.Name(), model, sumFn, wiki.EnrichOptions{
		MaxModules:   wiki.DefaultAutoBatchCap,
		OnlyModules:  job.Modules,
		CommitSHA:    job.CommitSHA,
		DiffByModule: job.Diffs,
	})
	return err
}

func gitChangedFiles(ctx context.Context, repo string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "git", "diff", "--name-only", "HEAD")
	cmd.Dir = repo
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var files []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if f := strings.TrimSpace(line); f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

func collectModuleDiffs(repo string, files []string, commitSHA string) map[string]string {
	out := map[string]string{}
	args := []string{"diff", "--unified=2"}
	if commitSHA != "" {
		args = []string{"show", "--format=", "--unified=2", commitSHA}
	}
	for _, f := range files {
		if len(out) >= wiki.DefaultAutoBatchCap {
			break
		}
		mod := filepath.ToSlash(filepath.Dir(f))
		if mod == "." || mod == "" {
			mod = filepath.ToSlash(f)
		}
		if _, exists := out[mod]; exists {
			continue
		}
		cmdArgs := append(append([]string(nil), args...), "--", f)
		cmd := exec.CommandContext(context.Background(), "git", cmdArgs...)
		cmd.Dir = repo
		if b, err := cmd.Output(); err == nil {
			res := strings.TrimSpace(string(b))
			if res != "" {
				if len(res) > 2500 {
					res = res[:2497] + "\n…"
				}
				out[mod] = res
			}
		}
	}
	return out
}

// FormatFriendlyAIError translates raw HTTP/context/provider errors into clear,
// accurate single-line summaries without leaking URLs or Go internals.
func FormatFriendlyAIError(err error, provider, model string) string {
	if err == nil {
		return ""
	}
	raw := strings.ToLower(err.Error())
	target := provider
	if model != "" {
		target = fmt.Sprintf("%s (%s)", provider, model)
	}
	if target == "" {
		target = "your AI provider"
	}
	switch {
	case strings.Contains(raw, "deadline exceeded") || strings.Contains(raw, "timeout"):
		return fmt.Sprintf("Timed out waiting for %s (provider busy or slow). Try again or switch model in /ai-provider.", target)
	case strings.Contains(raw, "context canceled"):
		return "Cancelled before finishing."
	case strings.Contains(raw, "429") || strings.Contains(raw, "rate limit"):
		return fmt.Sprintf("Rate limit reached on %s. Wait a moment or switch model in /ai-provider.", target)
	case strings.Contains(raw, "401") || strings.Contains(raw, "403") || strings.Contains(raw, "unauthorized") || strings.Contains(raw, "invalid api key") || strings.Contains(raw, "authentication"):
		return fmt.Sprintf("Authentication failed for %s. Check your API key in /ai-provider.", target)
	case strings.Contains(raw, "no such host") || strings.Contains(raw, "connection refused") || strings.Contains(raw, "dial tcp") || strings.Contains(raw, "network is unreachable"):
		return fmt.Sprintf("Could not reach %s. Check your internet connection.", target)
	default:
		clean := strings.TrimSpace(strings.ReplaceAll(err.Error(), "\n", " "))
		if i := strings.Index(clean, "Post \""); i >= 0 {
			if j := strings.Index(clean[i:], "\": "); j >= 0 {
				clean = strings.TrimSpace(clean[i+j+3:])
			}
		}
		if len(clean) > 120 {
			clean = clean[:117] + "…"
		}
		return fmt.Sprintf("%s returned an error: %s.", target, clean)
	}
}
