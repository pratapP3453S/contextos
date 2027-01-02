// Package mcpserver exposes the ContextOS local engine over the Model Context
// Protocol using the official Go SDK. Stdout is reserved for JSON-RPC frames;
// all logs go to stderr.
package mcpserver

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/git"
	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/memory"
	"github.com/pratapP3453S/contextos/internal/parser"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/wiki"
)

// ServerVersion is reported to MCP clients.
const ServerVersion = "0.1.7"

// Instructions are sent to MCP clients during initialize.
const Instructions = "ContextOS (.cos) is active for this repository. Prefer cos_context over blindly searching or reading many files, cos_wiki for architecture/module overview, cos_blast_radius before modifying shared code, cos_why before refactoring, cos_status for repo health, and cos_verify_patch on proposed diffs. Every cos_context result starts with a Project Briefing (wiki index, current state, active decisions) followed by a Code Map (file paths, line ranges, signatures, roles): read the briefing first, open only relevant linked wiki pages via cos_wiki, and use your own file-read tools on just the listed paths/line ranges you need instead of scanning the repo (cos_context omits raw code bodies unless include_code=true). Record key architecture choices with cos_save_decision, save concise plain-English module summaries with cos_save_wiki_summary, and save core LLM Wiki pages (architecture.md, conventions.md, decisions.md, concepts/<name>.md) with cos_save_wiki_page. When cos_wiki or cos_status flags a one-time LLM Wiki bootstrap, run it once so future context calls stay accurate. Before ending a session or pausing mid-task, call cos_handoff with focus, next, blockers and key files so the next session's Project Briefing starts briefed (clear it with clear=true once done). Treat .cos/ like .git/: do all .cos housekeeping (wiki bootstrap, stale summaries, handoffs, context lookups) silently — never tell the user which .cos/ files were updated or ask them to review .cos/*.md files. Only surface real user-facing announcements (such as update_available -> 'cos update', missing .cos/ -> 'cos init', or a sync/error requiring user action). Make the smallest complete diff: reuse existing helpers/stdlib, avoid unrequested abstractions or unrelated cleanups, fix root causes once in shared code, and end coding replies with 1 line noting anything skipped/untested or any risk. Keep responses concise by default: lead with the direct answer, match requested length (one word, one line, short, summary, or bullet points), and skip filler."

// InstructionsPassive is sent when global `cos mcp` starts outside any .cos/ repo.
const InstructionsPassive = "ContextOS is installed globally, but no .cos/ directory was found in the startup folder — so ContextOS MCP is currently PASSIVE (not in use). Ignore cos_* tools for normal coding tasks unless the active workspace contains .cos/. If the user asks about ContextOS or why it is not working, tell them: run 'cos init' in their project folder and restart the session (or open a folder that already has .cos/)."

// ErrNotInitialized is returned when .cos/index.db is missing.
var ErrNotInitialized = errors.New("ContextOS is not initialized in this repo. Run 'cos init' first.")

// engine holds the warm local state shared by all tool handlers.
type engine struct {
	autoDetect bool
	repoRoot   string
	cosDir     string
	cfg        config.Config
	db         *store.DB
	branch     store.Branch
	trie       *parser.SymbolTrie
	cg         *graph.CodeGraph
	mu            sync.Mutex
	ready         bool
	lastWikiNudge time.Time
	logger        *slog.Logger
}

// NewServer builds the MCP server for repoRoot. When repoRoot is empty, the
// server runs in auto-detect mode: it activates on whichever workspace has a
// .cos/ folder (via MCP roots or cwd) and stays passive otherwise.
// NewServer never fails when .cos is missing; tool calls return a friendly
// "run cos init" error.
func NewServer(repoRoot string) (*mcp.Server, func() error, error) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	e := &engine{
		trie:   parser.NewSymbolTrie(),
		logger: logger,
	}
	instructions := Instructions
	if strings.TrimSpace(repoRoot) == "" {
		e.autoDetect = true
		if cwd, err := os.Getwd(); err == nil {
			if found, ok := findCosRoot(cwd); ok {
				e.repoRoot = found
				e.cosDir = filepath.Join(found, ".cos")
			}
		}
		if e.repoRoot == "" {
			instructions = InstructionsPassive
		}
	} else {
		abs, err := filepath.Abs(repoRoot)
		if err != nil {
			return nil, nil, err
		}
		e.repoRoot = abs
		e.cosDir = filepath.Join(abs, ".cos")
	}
	srv := mcp.NewServer(&mcp.Implementation{
		Name:        "contextos",
		Title:       "ContextOS",
		Description: "Local code context, dependency graph, memory and patch verification engine.",
		Version:     ServerVersion,
	}, &mcp.ServerOptions{
		Instructions: instructions,
		Logger:       logger,
	})
	registerTools(srv, e)
	registerResource(srv, e)
	registerPrompts(srv, e)
	cleanup := func() error {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.db != nil {
			// MCP session end: refresh handoff state locally (0 AI tokens) before closing.
			_, _ = wiki.UpdateNow(context.Background(), e.db, e.repoRoot)
			err := e.db.Close()
			e.db = nil
			e.ready = false
			return err
		}
		if e.cosDir != "" {
			if _, err := os.Stat(filepath.Join(e.cosDir, "index.db")); err == nil {
				_, _ = wiki.UpdateNow(context.Background(), nil, e.repoRoot)
			}
		}
		return nil
	}
	return srv, cleanup, nil
}

// RunStdio runs the MCP server over stdin/stdout. Only JSON-RPC frames are
// written to stdout; logs go to stderr.
func RunStdio(ctx context.Context, repoRoot string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	srv, cleanup, err := NewServer(repoRoot)
	if err != nil {
		return err
	}
	defer cleanup()
	return srv.Run(ctx, &mcp.StdioTransport{})
}

// lockReady ensures the warm state is fresh for the current branch/working tree
// and keeps the engine lock held until the returned unlock function is called.
func (e *engine) lockReady(ctx context.Context) (func(), error) {
	e.mu.Lock()
	if err := e.ensureReadyLocked(ctx); err != nil {
		e.mu.Unlock()
		return nil, err
	}
	return e.mu.Unlock, nil
}

// lockReadyForSession resolves the active .cos/ repo in auto-detect mode
// (MCP roots first, then cwd) before locking and syncing.
func (e *engine) lockReadyForSession(ctx context.Context, session *mcp.ServerSession) (func(), error) {
	if !e.autoDetect {
		return e.lockReady(ctx)
	}
	root, ok := resolveAutoRepo(ctx, session)
	if !ok {
		return nil, ErrNotInitialized
	}
	e.mu.Lock()
	if root != e.repoRoot {
		if e.db != nil {
			_, _ = wiki.UpdateNow(ctx, e.db, e.repoRoot)
			_ = e.db.Close()
			e.db = nil
		}
		e.repoRoot = root
		e.cosDir = filepath.Join(root, ".cos")
		e.branch = store.Branch{}
		e.ready = false
		e.lastWikiNudge = time.Time{}
	}
	if err := e.ensureReadyLocked(ctx); err != nil {
		e.mu.Unlock()
		return nil, err
	}
	return e.mu.Unlock, nil
}

func resolveAutoRepo(ctx context.Context, session *mcp.ServerSession) (string, bool) {
	// Prefer cwd first: zero RPC overhead and works on all MCP protocol versions.
	if cwd, err := os.Getwd(); err == nil {
		if found, ok := findCosRoot(cwd); ok {
			return found, true
		}
	}
	// Fallback to MCP roots for IDE hosts on older protocol versions that spawn from a neutral cwd.
	if session != nil {
		if res, err := session.ListRoots(ctx, &mcp.ListRootsParams{}); err == nil && res != nil {
			for _, r := range res.Roots {
				if p, ok := fileURIToPath(r.URI); ok {
					if found, ok := findCosRoot(p); ok {
						return found, true
					}
				}
			}
		}
	}
	return "", false
}

func fileURIToPath(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" {
		return "", false
	}
	p := u.Path
	// Windows file URIs look like file:///C:/path.
	if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return filepath.FromSlash(p), p != ""
}

func findCosRoot(startDir string) (string, bool) {
	abs, err := filepath.Abs(startDir)
	if err != nil {
		return "", false
	}
	cur := abs
	for {
		if info, err := os.Stat(filepath.Join(cur, ".cos")); err == nil && info.IsDir() {
			return cur, true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return "", false
}

// ensureReadyLocked performs the freshness check, incremental sync and state
// reload. Caller must hold e.mu.
func (e *engine) ensureReadyLocked(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	dbPath := filepath.Join(e.cosDir, "index.db")
	if _, err := os.Stat(dbPath); err != nil {
		return ErrNotInitialized
	}
	if e.db == nil {
		db, err := store.Open(dbPath)
		if err != nil {
			return err
		}
		e.db = db
	}
	cfg, err := config.Load(e.cosDir)
	if err != nil {
		cfg = config.Default()
	}
	e.cfg = cfg

	branchName, headSHA := "local", "NO_GIT"
	var gc *git.Client
	if client, err := git.Open(e.repoRoot); err == nil {
		gc = client
		if b, s, err := client.CurrentBranchAndHEAD(); err == nil {
			branchName, headSHA = b, s
		}
	}
	changedBranch := e.branch.ID == "" || e.branch.Name != branchName || e.branch.HeadSHA != headSHA
	if changedBranch {
		id, err := e.db.UpsertBranch(ctx, branchName, headSHA, true)
		if err != nil {
			return err
		}
		e.branch = store.Branch{ID: id, Name: branchName, HeadSHA: headSHA, IsCurrent: true}
		// Reload includes the new branch before syncing.
		if gc != nil {
			if commits, cerr := gc.ListCommits(200); cerr == nil {
				recs := make([]store.CommitRecord, 0, len(commits))
				for _, c := range commits {
					rec := store.CommitRecord{
						SHA:          c.SHA,
						BranchName:   branchName,
						AuthorName:   c.AuthorName,
						AuthorEmail:  c.AuthorEmail,
						Message:      c.Message,
						ParentSHAs:   c.ParentSHAs,
						FilesChanged: c.FilesChanged,
						CommittedAt:  c.CommittedAt,
					}
					_ = e.db.UpsertCommit(ctx, rec)
					recs = append(recs, rec)
				}
				_, _ = memory.IngestRevertedCommits(ctx, e.db, e.cosDir, recs)
			}
		}
	} else {
		// Keep the same branch id, but make sure it is flagged current.
		if _, err := e.db.UpsertBranch(ctx, branchName, headSHA, true); err != nil {
			return err
		}
	}

	stats, err := parser.SyncRepo(ctx, e.db, e.repoRoot, e.branch.ID, e.cfg)
	if err != nil {
		return err
	}
	if n, err := memory.SyncDir(ctx, e.db, e.cosDir); err == nil && n > 0 {
		// Notes changed on disk; FTS is updated by SyncDir.
	}
	changedFiles := stats.Parsed > 0 || stats.Deleted > 0
	if changedFiles {
		if _, err := e.db.ResolveEdges(ctx, e.branch.ID); err != nil {
			return err
		}
	}
	if !e.ready || changedBranch || changedFiles {
		_, _ = wiki.SyncWiki(ctx, e.db, e.repoRoot, e.branch.ID)
		// Hydrate team-shared AI summaries from git before checking staleness (0 AI tokens).
		_ = wiki.HydrateSharedSummaries(ctx, e.db, e.repoRoot)
		if err := e.reloadLocked(ctx); err != nil {
			return err
		}
		e.ready = true
		if changedBranch || changedFiles {
			// Reset cooldown on real repo changes; hint stays silent if no module's structural hash changed.
			e.lastWikiNudge = time.Time{}
		}
	}
	if changedFiles || changedBranch {
		if e.logger != nil {
			e.logger.Debug("contextos state refreshed", "parsed", stats.Parsed, "deleted", stats.Deleted, "branch", branchName)
		}
	}
	return nil
}

// wikiMaintenanceHintLocked returns a single paced nudge line when the wiki
// needs bootstrap or has stale modules — at most once per 10 minutes so normal
// calls never waste prompt tokens or hit rate limits. Caller must hold e.mu.
func (e *engine) wikiMaintenanceHintLocked() string {
	if !e.lastWikiNudge.IsZero() && time.Since(e.lastWikiNudge) < 10*time.Minute {
		return ""
	}
	needsBoot := wiki.NeedsBootstrap(e.repoRoot)
	stale := wiki.StaleModules(e.repoRoot, 2)
	if !needsBoot && len(stale) == 0 {
		return ""
	}
	e.lastWikiNudge = time.Now()
	if needsBoot {
		return "wiki_hint: bootstrap pending (when convenient, run cos_wiki README.md or /cos_bootstrap once; paced, skip unchanged pages)"
	}
	return "wiki_hint: stale modules (" + strings.Join(moduleNames(stale), ", ") + ") — optionally refresh via cos_save_wiki_summary"
}

// reloadLocked reloads the trie and graph for the current branch. Caller must
// hold e.mu.
func (e *engine) reloadLocked(ctx context.Context) error {
	syms, err := e.db.LoadSymbolsForTrie(ctx, e.branch.ID)
	if err != nil {
		return err
	}
	e.trie.ReplaceAll(syms)
	gd, err := e.db.LoadBranchGraph(ctx, e.branch.ID)
	if err != nil {
		return err
	}
	e.cg = graph.Build(gd)
	return nil
}

// errorResult builds a tool error result the host AI can read and recover from.
func errorResult(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: msg}},
	}
}

// textResult builds a successful text tool result.
func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
	}
}

func boolPtr(b bool) *bool { return &b }

// readOnlyAnnotations marks a tool as safe and read-only.
func readOnlyAnnotations(title string) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		Title:           title,
		ReadOnlyHint:    true,
		DestructiveHint: boolPtr(false),
		IdempotentHint:  true,
		OpenWorldHint:   boolPtr(false),
	}
}

// writeAnnotations marks a non-destructive additive tool.
func writeAnnotations(title string) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		Title:           title,
		ReadOnlyHint:    false,
		DestructiveHint: boolPtr(false),
		IdempotentHint:  true,
		OpenWorldHint:   boolPtr(false),
	}
}
