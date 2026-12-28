// Package mcpserver exposes the ContextOS local engine over the Model Context
// Protocol using the official Go SDK. Stdout is reserved for JSON-RPC frames;
// all logs go to stderr.
package mcpserver

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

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
const Instructions = "ContextOS (.cos) is active for this repository. Prefer cos_context over blindly searching or reading many files, cos_wiki for architecture/module overview, cos_blast_radius before modifying shared code, cos_why before refactoring, cos_status for repo health, and cos_verify_patch on proposed diffs. Every cos_context result starts with a Project Briefing (wiki index, current state, active decisions) followed by a Code Map (file paths, line ranges, signatures, roles): read the briefing first, open only relevant linked wiki pages via cos_wiki, and use your own file-read tools on just the listed paths/line ranges you need instead of scanning the repo (cos_context omits raw code bodies unless include_code=true). Record key architecture choices with cos_save_decision, save concise plain-English module summaries with cos_save_wiki_summary, and save core LLM Wiki pages (architecture.md, conventions.md, decisions.md, concepts/<name>.md) with cos_save_wiki_page. When cos_wiki or cos_status flags a one-time LLM Wiki bootstrap, run it once so future context calls stay accurate. Before ending a session or pausing mid-task, call cos_handoff with focus, next, blockers and key files so the next session's Project Briefing starts briefed (clear it with clear=true once done). Keep responses concise by default: lead with the direct answer, match requested length (one word, one line, short, summary, or bullet points), and skip filler."

// ErrNotInitialized is returned when .cos/index.db is missing.
var ErrNotInitialized = errors.New("ContextOS is not initialized in this repo. Run 'cos init' first.")

// engine holds the warm local state shared by all tool handlers.
type engine struct {
	repoRoot string
	cosDir   string
	cfg      config.Config
	db       *store.DB
	branch   store.Branch
	trie     *parser.SymbolTrie
	cg       *graph.CodeGraph
	mu       sync.Mutex
	ready    bool
	logger   *slog.Logger
}

// NewServer builds the MCP server for repoRoot. The returned cleanup function
// closes the database. NewServer never fails when .cos is missing; tool calls
// then return a friendly "run cos init" error.
func NewServer(repoRoot string) (*mcp.Server, func() error, error) {
	abs, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, nil, err
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	e := &engine{
		repoRoot: abs,
		cosDir:   filepath.Join(abs, ".cos"),
		trie:     parser.NewSymbolTrie(),
		logger:   logger,
	}
	srv := mcp.NewServer(&mcp.Implementation{
		Name:        "contextos",
		Title:       "ContextOS",
		Description: "Local code context, dependency graph, memory and patch verification engine.",
		Version:     ServerVersion,
	}, &mcp.ServerOptions{
		Instructions: Instructions,
		Logger:       logger,
	})
	registerTools(srv, e)
	registerResource(srv, e)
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
		if _, err := os.Stat(filepath.Join(e.cosDir, "index.db")); err == nil {
			_, _ = wiki.UpdateNow(context.Background(), nil, e.repoRoot)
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
				for _, c := range commits {
					_ = e.db.UpsertCommit(ctx, store.CommitRecord{
						SHA:          c.SHA,
						BranchName:   branchName,
						AuthorName:   c.AuthorName,
						AuthorEmail:  c.AuthorEmail,
						Message:      c.Message,
						ParentSHAs:   c.ParentSHAs,
						FilesChanged: c.FilesChanged,
						CommittedAt:  c.CommittedAt,
					})
				}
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
		if err := e.reloadLocked(ctx); err != nil {
			return err
		}
		e.ready = true
	}
	if changedFiles || changedBranch {
		if e.logger != nil {
			e.logger.Debug("contextos state refreshed", "parsed", stats.Parsed, "deleted", stats.Deleted, "branch", branchName)
		}
	}
	return nil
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
