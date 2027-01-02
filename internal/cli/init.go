package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/parser"
	"github.com/pratapP3453S/contextos/internal/rules"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/ui"
	"github.com/pratapP3453S/contextos/internal/wiki"
	"github.com/spf13/cobra"
)

// InitOptions controls `cos init`.
type InitOptions struct {
	Force   bool
	NoRules bool
	Yes     bool
	In      io.Reader
	Out     io.Writer
}

func newInitCmd() *cobra.Command {
	var force, noRules, yes bool
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Initialize .cos in a repository",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			return initRepoWithOptions(cmd.Context(), repo, InitOptions{Force: force, NoRules: noRules, Yes: yes})
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "initialize even when the folder is not a code project")
	cmd.Flags().BoolVar(&noRules, "no-rules", false, "do not write AGENTS.md and CLAUDE.md rule blocks")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "automatically add local .cos entries to .gitignore")
	return cmd
}

// InitRepo is the exported wrapper around initRepo for tests and embedding.
func InitRepo(ctx context.Context, repo string) error { return initRepo(ctx, repo) }

// InitRepoWithOptions is the exported wrapper with guard/rules options.
func InitRepoWithOptions(ctx context.Context, repo string, opts InitOptions) error {
	return initRepoWithOptions(ctx, repo, opts)
}

// initRepo scaffolds .cos/ idempotently with the default options.
func initRepo(ctx context.Context, repo string) error {
	return initRepoWithOptions(ctx, repo, InitOptions{})
}

// initSpinner displays a lightweight animated progress line on TTY terminals
// (completely silent when output is piped or redirected in tests).
type initSpinner struct {
	mu         sync.Mutex
	out        io.Writer
	active     bool
	label      string
	totalStart time.Time
	stepStart  time.Time
	done       chan struct{}
	wg         sync.WaitGroup
}

var initSpinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func startInitSpinner(out io.Writer, label string) *initSpinner {
	if out == nil {
		out = os.Stdout
	}
	now := time.Now()
	s := &initSpinner{
		out:        out,
		active:     out == os.Stdout && isTTY(),
		label:      label,
		totalStart: now,
		stepStart:  now,
		done:       make(chan struct{}),
	}
	if !s.active {
		return s
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		t := time.NewTicker(80 * time.Millisecond)
		defer t.Stop()
		i := 0
		for {
			s.mu.Lock()
			lbl := s.label
			elapsed := time.Since(s.stepStart).Seconds()
			fmt.Fprintf(s.out, "\r\x1b[K%s %s  %.1fs", initSpinnerFrames[i%len(initSpinnerFrames)], lbl, elapsed)
			s.mu.Unlock()
			i++
			select {
			case <-s.done:
				return
			case <-t.C:
			}
		}
	}()
	return s
}

func (s *initSpinner) SetLabel(label string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.label = label
	s.stepStart = time.Now()
	s.mu.Unlock()
}

func (s *initSpinner) StepDone(msg string) {
	if s == nil || !s.active {
		return
	}
	s.mu.Lock()
	elapsed := time.Since(s.stepStart)
	var label string
	if elapsed < time.Second {
		label = fmt.Sprintf("%dms", elapsed.Milliseconds())
	} else {
		label = fmt.Sprintf("%.1fs", elapsed.Seconds())
	}
	fmt.Fprintf(s.out, "\r\x1b[K✓ %s (%s)\n", msg, label)
	s.mu.Unlock()
}

func (s *initSpinner) TotalElapsed() time.Duration {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Since(s.totalStart)
}

func (s *initSpinner) Stop() {
	if s == nil || !s.active {
		return
	}
	select {
	case <-s.done:
		return
	default:
		close(s.done)
	}
	s.wg.Wait()
	s.mu.Lock()
	fmt.Fprint(s.out, "\r\x1b[K")
	s.mu.Unlock()
}

// initRepoWithOptions scaffolds .cos/ idempotently and prepares the database.
func initRepoWithOptions(ctx context.Context, repo string, opts InitOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	if !opts.Force && !isCodeProject(repo) {
		return fmt.Errorf("Not a code project (no .git, manifest, or supported source files found). Pass --force to initialize anyway.")
	}
	sp := startInitSpinner(out, "Preparing .cos workspace…")
	defer sp.Stop()

	cosDir := filepath.Join(repo, ".cos")
	_, dbStatErr := os.Stat(filepath.Join(cosDir, "index.db"))
	alreadyInit := dbStatErr == nil
	for _, d := range []string{
		filepath.Join(cosDir, "cache"),
		filepath.Join(cosDir, "memory", "decisions"),
		filepath.Join(cosDir, "memory", "commits"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	_ = hideCosDir(cosDir)
	if err := config.WriteDefault(filepath.Join(cosDir, "config.toml")); err != nil {
		return err
	}
	sitemapPath := filepath.Join(cosDir, "sitemap.json")
	if _, err := os.Stat(sitemapPath); os.IsNotExist(err) {
		initial := map[string]any{"version": "1", "frameworks": []string{}, "dirs": []string{}}
		b, err := json.MarshalIndent(initial, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(sitemapPath, b, 0o644); err != nil {
			return err
		}
	}

	db, err := store.Open(filepath.Join(cosDir, "index.db"))
	if err != nil {
		return err
	}
	defer db.Close()

	if err := db.SetMeta(ctx, "repo_root_name", filepath.Base(repo)); err != nil {
		return err
	}
	branch, err := prepareBranch(ctx, repo, db)
	if err != nil {
		return err
	}
	cfg, err := config.Load(cosDir)
	if err != nil {
		return err
	}
	sp.SetLabel("Scanning & indexing source files…")
	stats, err := parser.SyncRepo(ctx, db, repo, branch.ID, cfg)
	if err != nil {
		return err
	}
	sp.StepDone(fmt.Sprintf("Indexed repository (%d parsed, %d skipped)", stats.Parsed, stats.Skipped))

	sp.SetLabel("Resolving call & import graph…")
	if _, err := db.ResolveEdges(ctx, branch.ID); err != nil {
		return err
	}
	sp.StepDone("Resolved dependency graph")

	sp.SetLabel("Building wiki & hydrating shared summaries…")
	if ws, werr := wiki.SyncWiki(ctx, db, repo, branch.ID); werr == nil {
		if sp.active {
			sp.StepDone(fmt.Sprintf("Wiki synced (%d modules, %d generated, %d docs)", ws.Modules, ws.Generated, ws.ImportedDocs))
		} else {
			fmt.Fprintf(out, "Wiki synced: modules=%d generated=%d imported_docs=%d\n", ws.Modules, ws.Generated, ws.ImportedDocs)
		}
	}
	sp.SetLabel("Writing PM briefing (NOW.md)…")
	_, _ = wiki.UpdateNow(ctx, db, repo)
	sp.StepDone("PM briefing ready")
	totalElapsed := sp.TotalElapsed()
	sp.Stop()
	_ = db.Close()

	if alreadyInit {
		fmt.Fprintf(out, "Re-synced existing .cos in %s (%.1fs) — config, memory & wiki preserved.\n", repo, totalElapsed.Seconds())
	} else {
		fmt.Fprintf(out, "Initialized .cos in %s (%.1fs)\n", repo, totalElapsed.Seconds())
	}
	fmt.Fprintln(out, stats.String())
	fmt.Fprintln(out, "PM Briefing ready (.cos/wiki/NOW.md + index.md, 0 AI tokens). Optional AI summaries: 'cos wiki build'.")
	if !opts.NoRules {
		if changed, err := rules.EnsureRuleFiles(repo); err != nil {
			fmt.Fprintln(os.Stderr, "warning: could not write rule files:", err)
		} else if len(changed) > 0 {
			fmt.Println("Agent rules updated:", strings.Join(changed, ", "))
		}
	}
	maybeUpdateGitignore(repo, opts)
	maybeInstallHooks(repo, opts)
	maybeInstallSkills(opts)
	fmt.Println("Tip: connect Antigravity / Claude Code / Cursor with 'cos mcp install --target all'")
	return nil
}

// maybeUpdateGitignore asks permission (unless --yes) before appending only
// missing local ContextOS entries (.cos/index.db*, .cos/cache/, NOW.md, bridge.token) to .gitignore.
func maybeUpdateGitignore(repo string, opts InitOptions) {
	required := []string{".cos/index.db*", ".cos/cache/", ".cos/wiki/NOW.md", ".cos/bridge.token"}
	giPath := filepath.Join(repo, ".gitignore")
	existing := ""
	if data, err := os.ReadFile(giPath); err == nil {
		existing = string(data)
	}
	present := map[string]bool{}
	for _, ln := range strings.Split(existing, "\n") {
		present[strings.TrimSpace(ln)] = true
	}
	var missing []string
	for _, entry := range required {
		if !present[entry] {
			missing = append(missing, entry)
		}
	}
	if len(missing) == 0 {
		return
	}

	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	approved, prompted := ui.PromptConfirm(ui.PromptConfig{
		Title:      "Update .gitignore?",
		Message:    "Add " + strings.Join(missing, " and ") + " (keeps .cos/memory/ tracked for your team).",
		YesLabel:   "Add to .gitignore",
		NoLabel:    "Skip",
		DefaultYes: true,
		AutoYes:    opts.Yes,
		In:         opts.In,
		Out:        out,
	})
	if !approved {
		if !prompted {
			fmt.Fprintf(out, "Reminder: add %s to .gitignore (run '/gitignore' inside cos or 'cos init --yes').\n", strings.Join(missing, " and "))
		} else {
			fmt.Fprintf(out, "Skipped .gitignore update. Run '/gitignore' inside cos anytime to add them later.\n")
		}
		return
	}

	msg, err := UpdateGitignoreEntries(repo, missing)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not update .gitignore: %v\n", err)
		return
	}
	fmt.Fprintln(out, msg)
}

func maybeInstallHooks(repo string, opts InitOptions) {
	if _, err := os.Stat(filepath.Join(repo, ".git")); err != nil {
		return
	}
	if st := GitHooksStatus(repo); strings.Contains(st, "installed:") && strings.Contains(st, "post-commit") {
		return
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	approved, prompted := ui.PromptConfirm(ui.PromptConfig{
		Title:      "Install Git auto-sync hooks?",
		Message:    "Auto-run 'cos sync' silently on git pull/branch switch/commit (post-merge, post-checkout, post-commit). Existing hooks are preserved.",
		YesLabel:   "Install hooks",
		NoLabel:    "Skip",
		DefaultYes: true,
		AutoYes:    opts.Yes,
		In:         opts.In,
		Out:        out,
	})
	if !approved {
		if !prompted {
			fmt.Fprintln(out, "Tip: run 'cos hooks install' to auto-sync .cos and wiki after git pull/checkout.")
		}
		return
	}
	if msg, err := InstallGitHooks(repo); err == nil {
		fmt.Fprintln(out, msg)
	}
}

func maybeInstallSkills(opts InitOptions) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	missing := missingSkillTargets(home)
	if len(missing) == 0 {
		return
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	approved, prompted := ui.PromptConfirm(ui.PromptConfig{
		Title:      "Install slash-command skills?",
		Message:    "Add /cos, /cos-web, and /cos-orchestrator into detected AI tools: " + strings.Join(missing, ", ") + ".",
		YesLabel:   "Install skills",
		NoLabel:    "Skip",
		DefaultYes: true,
		AutoYes:    opts.Yes,
		In:         opts.In,
		Out:        out,
	})
	if !approved {
		if !prompted {
			fmt.Fprintln(out, "Tip: run 'cos skill install --global' to install /cos, /cos-web, and /cos-orchestrator.")
		}
		return
	}
	_ = runSkillInstall(home, "", out)
}

// UpdateGitignoreEntries idempotently appends only missing entries into repo's
// .gitignore under "# ContextOS local files" without touching existing lines.
func UpdateGitignoreEntries(repo string, entries []string) (string, error) {
	giPath := filepath.Join(repo, ".gitignore")
	existing := ""
	if data, err := os.ReadFile(giPath); err == nil {
		existing = string(data)
	}
	present := map[string]bool{}
	for _, ln := range strings.Split(existing, "\n") {
		present[strings.TrimSpace(ln)] = true
	}
	var added []string
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e != "" && !present[e] {
			added = append(added, e)
			present[e] = true
		}
	}
	if len(added) == 0 {
		return ".gitignore already contains those entries.", nil
	}
	var b strings.Builder
	b.WriteString(existing)
	if len(existing) > 0 && !strings.HasSuffix(existing, "\n") {
		b.WriteByte('\n')
	}
	if len(existing) > 0 && !strings.HasSuffix(strings.TrimRight(existing, " \t"), "\n\n") {
		b.WriteByte('\n')
	}
	if !strings.Contains(existing, "# ContextOS local files") {
		b.WriteString("# ContextOS local files\n")
	}
	for _, entry := range added {
		b.WriteString(entry + "\n")
	}
	if err := os.WriteFile(giPath, []byte(b.String()), 0o644); err != nil {
		return "", err
	}
	return "Updated .gitignore with: " + strings.Join(added, ", "), nil
}

var manifestNames = []string{
	"go.mod",
	"package.json",
	"pyproject.toml",
	"requirements.txt",
	"pom.xml",
	"build.gradle",
	"build.gradle.kts",
	"Cargo.toml",
	"composer.json",
	"Gemfile",
}

var junkDirs = map[string]bool{
	".git": true, ".cos": true, "node_modules": true, "vendor": true,
	".idea": true, ".vscode": true, ".venv": true, "venv": true,
	"__pycache__": true, ".next": true, "dist": true, "build": true,
	"target": true, ".cache": true, "bin": true, "obj": true,
}

// isCodeProject reports whether dir looks like a code project: it or a parent
// has .git, it has a known manifest, or it has a supported source file
// (shallow scan, max depth 2).
func isCodeProject(dir string) bool {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	// .git in this folder or any parent.
	cur := abs
	for {
		if info, err := os.Stat(filepath.Join(cur, ".git")); err == nil && (info.IsDir() || info.Mode().IsRegular()) {
			return true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	// Manifest at the project root.
	for _, name := range manifestNames {
		if info, err := os.Stat(filepath.Join(abs, name)); err == nil && !info.IsDir() {
			return true
		}
	}
	if entries, err := os.ReadDir(abs); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".csproj") {
				return true
			}
		}
	}
	// Shallow source scan, max depth 2.
	found := false
	_ = filepath.WalkDir(abs, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(abs, path)
		if rerr != nil {
			return nil
		}
		if rel == "." {
			return nil
		}
		depth := len(strings.Split(filepath.ToSlash(rel), "/"))
		if d.IsDir() {
			if junkDirs[strings.ToLower(d.Name())] || strings.HasPrefix(d.Name(), ".") && d.Name() != "." {
				return filepath.SkipDir
			}
			if depth >= 2 {
				return filepath.SkipDir
			}
			return nil
		}
		if depth > 2 {
			return nil
		}
		lang := parser.DetectLanguage(rel)
		if lang != "" && lang != "md" {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}
