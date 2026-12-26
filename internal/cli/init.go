package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/parser"
	"github.com/pratapP3453S/contextos/internal/rules"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/wiki"
	"github.com/spf13/cobra"
)

// InitOptions controls `cos init`.
type InitOptions struct {
	Force   bool
	NoRules bool
}

func newInitCmd() *cobra.Command {
	var force, noRules bool
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Initialize .cos in a repository",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			return initRepoWithOptions(cmd.Context(), repo, InitOptions{Force: force, NoRules: noRules})
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "initialize even when the folder is not a code project")
	cmd.Flags().BoolVar(&noRules, "no-rules", false, "do not write AGENTS.md and CLAUDE.md rule blocks")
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
	fmt.Println("Reminder: add .cos/index.db* and .cos/cache/ to .gitignore (not modified automatically).")
	fmt.Println("Tip: connect Antigravity / Claude Code / Cursor with 'cos mcp install --target all'")
	return nil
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
