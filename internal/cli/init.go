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

// initRepoWithOptions scaffolds .cos/ idempotently and prepares the database.
func initRepoWithOptions(ctx context.Context, repo string, opts InitOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if !opts.Force && !isCodeProject(repo) {
		return fmt.Errorf("Not a code project (no .git, manifest, or supported source files found). Pass --force to initialize anyway.")
	}
	cosDir := filepath.Join(repo, ".cos")
	for _, d := range []string{
		filepath.Join(cosDir, "cache"),
		filepath.Join(cosDir, "memory", "decisions"),
		filepath.Join(cosDir, "memory", "commits"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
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
	stats, err := parser.SyncRepo(ctx, db, repo, branch.ID, cfg)
	if err != nil {
		return err
	}
	if _, err := db.ResolveEdges(ctx, branch.ID); err != nil {
		return err
	}
	if ws, werr := wiki.SyncWiki(ctx, db, repo, branch.ID); werr == nil {
		fmt.Printf("Wiki synced: modules=%d generated=%d imported_docs=%d\n", ws.Modules, ws.Generated, ws.ImportedDocs)
	}

	fmt.Println("Initialized .cos in", repo)
	fmt.Println(stats.String())
	if !opts.NoRules {
		if changed, err := rules.EnsureRuleFiles(repo); err != nil {
			fmt.Fprintln(os.Stderr, "warning: could not write rule files:", err)
		} else if len(changed) > 0 {
			fmt.Println("Agent rules updated:", strings.Join(changed, ", "))
		}
	}
	maybeUpdateGitignore(repo, opts)
	fmt.Println("Tip: connect Antigravity / Claude Code / Cursor with 'cos mcp install --target all'")
	return nil
}

// maybeUpdateGitignore asks permission (unless --yes) before appending only
// missing local ContextOS entries (.cos/index.db*, .cos/cache/) to .gitignore.
func maybeUpdateGitignore(repo string, opts InitOptions) {
	required := []string{".cos/index.db*", ".cos/cache/"}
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
