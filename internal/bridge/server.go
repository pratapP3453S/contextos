// Package bridge implements the Universal AI Context Bridge: a strictly
// loopback-only, bearer-authenticated, read-only HTTP gateway over a local
// ContextOS (.cos) repository for browser extensions and custom AI clients.
package bridge

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pratapP3453S/contextos/internal/compiler"
	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/git"
	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/memory"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/verify"
)

//go:embed openapi.json
var openAPISpec []byte

const docsHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>ContextOS Bridge API Docs</title>
<style>
body{margin:0;background:#070c15;color:#e2e8f0;font-family:system-ui,-apple-system,sans-serif;line-height:1.5}
main{max-width:920px;margin:0 auto;padding:32px 20px}
h1{margin:0 0 6px;font-size:24px} .sub{color:#94a3b8;font-size:13px;margin:0 0 22px}
.ep{border:1px solid #1e293b;background:#0d1526;border-radius:10px;margin-bottom:12px;overflow:hidden}
.ep summary{padding:12px 14px;cursor:pointer;display:flex;align-items:center;gap:10px;font-family:ui-monospace,monospace;font-size:13px}
.m{padding:2px 8px;border-radius:5px;font-weight:700;font-size:11px;min-width:44px;text-align:center}
.GET{background:#14532d;color:#86efac} .POST{background:#1e3a8a;color:#93c5fd}
.b{padding:12px 14px;border-top:1px solid #1e293b;font-size:13px}
pre{background:#060a12;padding:10px;border-radius:6px;overflow:auto;font-size:12px;color:#cbd5e1}
.auth{font-size:10px;color:#fbbf24;margin-left:auto} a{color:#4ade80}
</style></head><body><main>
<h1>ContextOS Bridge API <small style="color:#4ade80;font-size:14px">OpenAPI 3.1</small></h1>
<p class="sub">Loopback-only (127.0.0.1) read-only gateway · <a href="/openapi.json">/openapi.json</a></p>
<div id="list"></div></main><script>
fetch('/openapi.json').then(r=>r.json()).then(spec=>{
  const root=document.getElementById('list');
  Object.entries(spec.paths||{}).forEach(([p,methods])=>{
    Object.entries(methods).forEach(([m,info])=>{
      const d=document.createElement('details');d.className='ep';
      const s=document.createElement('summary');
      const b=document.createElement('span');b.className='m '+m.toUpperCase();b.textContent=m.toUpperCase();
      const t=document.createElement('span');t.textContent=p+' — '+(info.summary||'');
      s.append(b,t);
      if(info.security){const a=document.createElement('span');a.className='auth';a.textContent='Bearer';s.append(a);}
      const body=document.createElement('div');body.className='b';
      const desc=document.createElement('p');desc.textContent=info.description||info.summary||'';body.append(desc);
      const ex=info.requestBody?.content?.['application/json']?.schema;
      if(ex){const pre=document.createElement('pre');pre.textContent='Request schema:\n'+JSON.stringify(ex,null,2);body.append(pre);}
      d.append(s,body);root.append(d);
    });
  });
});
</script></body></html>`

const (
	DefaultHost      = "127.0.0.1"
	DefaultPort      = 4817
	MaxRequestBytes  = 1 << 20 // 1 MiB
	MaxContextBudget = 32000
	DefaultBudget    = 4000
)

var defaultAllowedOrigins = map[string]bool{
	"https://chatgpt.com":     true,
	"https://chat.openai.com": true,
	"https://gemini.google.com": true,
	"https://claude.ai":       true,
}

// Config configures the local bridge server.
type Config struct {
	RepoRoot       string
	Host           string
	Port           int
	Token          string
	Version        string
	AllowedOrigins []string
}

// Server wraps the local HTTP gateway and warm read-only database handle.
type Server struct {
	cfg            Config
	repoRoot       string
	cosDir         string
	cosCfg         config.Config
	tokenBytes     []byte
	allowedOrigins map[string]bool

	mu          sync.Mutex
	db          *store.DB
	branch      store.Branch
	cachedStamp store.BranchGraphStamp
	cg          *graph.CodeGraph
	hasStamp    bool
}

// LoadOrCreateToken reads .cos/bridge.token or creates a cryptographically
// random 256-bit bearer token with 0600 permissions.
func LoadOrCreateToken(cosDir string, rotate bool) (string, string, error) {
	if err := os.MkdirAll(cosDir, 0o755); err != nil {
		return "", "", err
	}
	tokenPath := filepath.Join(cosDir, "bridge.token")
	if !rotate {
		if data, err := os.ReadFile(tokenPath); err == nil {
			if tok := strings.TrimSpace(string(data)); len(tok) >= 32 {
				return tok, tokenPath, nil
			}
		}
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	tok := hex.EncodeToString(raw)
	if err := os.WriteFile(tokenPath, []byte(tok+"\n"), 0o600); err != nil {
		return "", "", err
	}
	return tok, tokenPath, nil
}

// IsLoopbackHost validates that host binds strictly to loopback so local project
// context can never be exposed to a LAN or public interface.
func IsLoopbackHost(host string) bool {
	h := strings.TrimSpace(host)
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(h, "[]"))
	return ip != nil && ip.IsLoopback()
}

// NewServer constructs a read-only bridge Server for cfg.RepoRoot.
func NewServer(cfg Config) (*Server, error) {
	if strings.TrimSpace(cfg.RepoRoot) == "" {
		return nil, errors.New("repository root is required")
	}
	absRepo, err := filepath.Abs(cfg.RepoRoot)
	if err != nil {
		return nil, err
	}
	cosDir := filepath.Join(absRepo, ".cos")
	if _, err := os.Stat(filepath.Join(cosDir, "index.db")); err != nil {
		return nil, errors.New("ContextOS is not initialized in this repo (run 'cos init' first)")
	}
	if cfg.Host == "" {
		cfg.Host = DefaultHost
	}
	if !IsLoopbackHost(cfg.Host) {
		return nil, fmt.Errorf("bridge refuses non-loopback host %q (must be 127.0.0.1, ::1, or localhost)", cfg.Host)
	}
	if cfg.Port < 0 || cfg.Port > 65535 {
		return nil, fmt.Errorf("invalid port %d", cfg.Port)
	}
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, errors.New("bearer token is required")
	}
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
	cosCfg, err := config.Load(cosDir)
	if err != nil {
		cosCfg = config.Default()
	}
	allowed := make(map[string]bool, len(defaultAllowedOrigins)+len(cfg.AllowedOrigins))
	for k, v := range defaultAllowedOrigins {
		allowed[k] = v
	}
	for _, o := range cfg.AllowedOrigins {
		o = strings.TrimRight(strings.TrimSpace(o), "/")
		if o != "" {
			allowed[o] = true
		}
	}
	return &Server{
		cfg:            cfg,
		repoRoot:       absRepo,
		cosDir:         cosDir,
		cosCfg:         cosCfg,
		tokenBytes:     []byte(strings.TrimSpace(cfg.Token)),
		allowedOrigins: allowed,
	}, nil
}

// Close releases the underlying SQLite handle cleanly.
func (s *Server) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil
	}
	err := s.db.Close()
	s.db = nil
	s.cg = nil
	s.hasStamp = false
	return err
}

// Handler returns the hardened HTTP handler for tests and Run.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(openAPISpec)
	})
	mux.HandleFunc("GET /docs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(docsHTML))
	})
	mux.HandleFunc("GET /v1/status", s.requireAuth(s.handleStatus))
	mux.HandleFunc("POST /v1/context", s.requireAuth(s.handleContext))
	mux.HandleFunc("POST /v1/blast-radius", s.requireAuth(s.handleBlastRadius))
	mux.HandleFunc("POST /v1/why", s.requireAuth(s.handleWhy))
	mux.HandleFunc("POST /v1/search", s.requireAuth(s.handleSearch))
	mux.HandleFunc("POST /v1/verify", s.requireAuth(s.handleVerify))
	mux.HandleFunc("GET /v1/web-chats", s.requireAuth(s.handleWebChats))
	mux.HandleFunc("POST /v1/handoff", s.requireAuth(s.handleHandoff))
	return s.securityMiddleware(mux)
}

// ListenAndServe starts the loopback HTTP server until ctx is cancelled.
func (s *Server) ListenAndServe(ctx context.Context) (string, error) {
	addr := net.JoinHostPort(s.cfg.Host, fmt.Sprintf("%d", s.cfg.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return "", err
	}
	return ln.Addr().String(), s.Serve(ctx, ln)
}

// Serve serves HTTP on an already-bound listener until ctx is cancelled.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	httpSrv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		err := httpSrv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errCh <- err
	}()
	select {
	case err := <-errCh:
		_ = s.Close()
		return err
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
		_ = s.Close()
		return <-errCh
	}
}

func (s *Server) isAllowedOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	norm := strings.TrimRight(strings.TrimSpace(origin), "/")
	if s.allowedOrigins[norm] {
		return true
	}
	u, err := url.Parse(norm)
	if err != nil || u.Host == "" {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "chrome-extension", "moz-extension":
		return true
	default:
		return false
	}
}

func isAllowedHostHeader(hostHeader string) bool {
	if hostHeader == "" {
		return false
	}
	host := hostHeader
	if h, _, err := net.SplitHostPort(hostHeader); err == nil {
		host = h
	}
	return IsLoopbackHost(host)
}

func (s *Server) securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Prevent DNS rebinding against 127.0.0.1.
		if !isAllowedHostHeader(r.Host) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden host header"})
			return
		}
		origin := r.Header.Get("Origin")
		if origin != "" {
			if !s.isAllowedOrigin(origin) {
				writeJSON(w, http.StatusForbidden, map[string]any{"error": "origin not allowed"})
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Max-Age", "300")
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "missing bearer token"})
			return
		}
		got := []byte(strings.TrimSpace(strings.TrimPrefix(auth, "Bearer ")))
		if subtle.ConstantTimeCompare(got, s.tokenBytes) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid bearer token"})
			return
		}
		next(w, r)
	}
}

func (s *Server) openReady(ctx context.Context) (*store.DB, store.Branch, *graph.CodeGraph, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		db, err := store.Open(filepath.Join(s.cosDir, "index.db"))
		if err != nil {
			return nil, store.Branch{}, nil, err
		}
		s.db = db
	}
	branch, err := s.db.GetCurrentBranch(ctx)
	if err != nil {
		branch = store.Branch{ID: "", Name: "local", HeadSHA: "NO_GIT"}
		if gc, gerr := git.Open(s.repoRoot); gerr == nil {
			if b, sha, berr := gc.CurrentBranchAndHEAD(); berr == nil {
				branch.Name = b
				branch.HeadSHA = sha
			}
		}
	}
	if branch.ID != "" {
		stamp, serr := s.db.BranchGraphStamp(ctx, branch.ID)
		if serr != nil || !s.hasStamp || s.branch.ID != branch.ID || stamp != s.cachedStamp || s.cg == nil {
			gd, gerr := s.db.LoadBranchGraph(ctx, branch.ID)
			if gerr != nil {
				return nil, store.Branch{}, nil, gerr
			}
			s.cg = graph.Build(gd)
			s.cachedStamp = stamp
			s.hasStamp = serr == nil
		}
	}
	s.branch = branch
	return s.db, s.branch, s.cg, nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, MaxRequestBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON body: " + err.Error()})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	_, branch, _, err := s.openReady(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"version":  s.cfg.Version,
		"project":  filepath.Base(s.repoRoot),
		"branch":   branch.Name,
		"head_sha": branch.HeadSHA,
	})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	db, branch, _, err := s.openReady(ctx)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	files, _ := db.CountFiles(ctx, branch.ID)
	syms, _ := db.CountSymbols(ctx, branch.ID)
	edges, _ := db.CountEdges(ctx, branch.ID)
	adrs, _ := db.CountMemoryNotes(ctx, "adr")
	rejected, _ := db.CountMemoryNotes(ctx, "rejected")
	intents, _ := db.CountMemoryNotes(ctx, "commit_intent")
	wikiDocs, _ := db.CountMemoryNotes(ctx, "wiki_doc")
	sessions, _ := db.ListConversationStatesBySource(ctx)
	ws, _ := db.GetWeeklyTokenSavings(ctx, 0)
	writeJSON(w, http.StatusOK, map[string]any{
		"project":             filepath.Base(s.repoRoot),
		"branch":              branch.Name,
		"head_sha":            branch.HeadSHA,
		"files":               files,
		"symbols":             syms,
		"edges":               edges,
		"adrs":                adrs,
		"rejected":            rejected,
		"commit_intents":      intents,
		"wiki_docs":           wikiDocs,
		"active_sessions":     sessions,
		"token_budget":        s.cosCfg.TokenBudget,
		"weekly_tokens_saved": ws.SavedTokens,
		"weekly_savings_pct":  ws.SavedPct,
		"weekly_queries":      ws.Queries,
	})
}

func (s *Server) handleWebChats(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	db, _, _, err := s.openReady(ctx)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if sid := strings.TrimSpace(r.URL.Query().Get("session_id")); sid != "" {
		st, ok, gerr := db.GetConversationState(ctx, sid)
		if gerr != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": gerr.Error()})
			return
		}
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "web chat not found"})
			return
		}
		writeJSON(w, http.StatusOK, st)
		return
	}
	chats, err := db.ListConversationStates(ctx, "web", 30)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"chats": chats})
}

func (s *Server) handleHandoff(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Focus    string   `json:"focus"`
		Next     string   `json:"next"`
		Blockers string   `json:"blockers"`
		Summary  string   `json:"summary"`
		Files    []string `json:"files"`
		Clear    bool     `json:"clear"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON body"})
		return
	}
	if req.Clear {
		if err := memory.ClearHandoff(s.cosDir); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"cleared": true})
		return
	}
	h := memory.Handoff{
		Focus:    strings.TrimSpace(req.Focus),
		Next:     strings.TrimSpace(req.Next),
		Blockers: strings.TrimSpace(req.Blockers),
		Summary:  strings.TrimSpace(req.Summary),
		Files:    req.Files,
	}
	if err := memory.SaveHandoff(s.cosDir, h); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": true})
}

type contextReq struct {
	Query       string `json:"query"`
	Budget      int    `json:"budget,omitempty"`
	IncludeCode bool   `json:"include_code,omitempty"`
	SessionID   string `json:"session_id,omitempty"`
}

func (s *Server) handleContext(w http.ResponseWriter, r *http.Request) {
	var req contextReq
	if !decodeJSON(w, r, &req) {
		return
	}
	query := strings.TrimSpace(req.Query)
	if query == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "query is required"})
		return
	}
	budget := req.Budget
	if budget <= 0 {
		budget = DefaultBudget
		if s.cosCfg.TokenBudget > 0 && s.cosCfg.TokenBudget < budget {
			budget = s.cosCfg.TokenBudget
		}
	}
	if budget > MaxContextBudget {
		budget = MaxContextBudget
	}
	ctx := r.Context()
	db, branch, _, err := s.openReady(ctx)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	res, err := compiler.BuildContextWithOptions(ctx, db, s.repoRoot, branch.ID, query, budget, req.IncludeCode, compiler.BuildOptions{
		SessionID: req.SessionID,
		Source:    "bridge",
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	_ = s.db.RecordTokenSavings(r.Context(), "bridge", res.UsedTokens, res.BaselineTokens)
	writeJSON(w, http.StatusOK, map[string]any{
		"prompt":          res.Prompt,
		"used_tokens":     res.UsedTokens,
		"budget":          res.Budget,
		"baseline_tokens": res.BaselineTokens,
		"saved_pct":       res.SavedPercent,
		"touched_files":   res.TouchedFiles,
		"anchors":         res.Anchors,
		"mode":            map[bool]string{true: "code", false: "map"}[req.IncludeCode],
	})
}

type blastReq struct {
	Target string `json:"target"`
	Depth  int    `json:"depth,omitempty"`
}

func (s *Server) handleBlastRadius(w http.ResponseWriter, r *http.Request) {
	var req blastReq
	if !decodeJSON(w, r, &req) {
		return
	}
	target := strings.TrimSpace(req.Target)
	if target == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "target is required"})
		return
	}
	depth := req.Depth
	if depth <= 0 {
		depth = 3
	}
	if depth > 6 {
		depth = 6
	}
	_, _, cg, err := s.openReady(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if cg == nil {
		writeJSON(w, http.StatusOK, map[string]any{"target": target, "files": []any{}, "symbols": []any{}})
		return
	}
	bt := graph.ResolveBlastTarget(cg, target)
	if len(bt.SymbolIDs) > 0 {
		syms := cg.SymbolBlastRadius(bt.SymbolIDs, depth)
		files := graph.RollupSymbolFiles(syms)
		writeJSON(w, http.StatusOK, map[string]any{
			"target":  target,
			"kind":    "symbol",
			"label":   bt.Label,
			"depth":   depth,
			"symbols": syms,
			"files":   files,
		})
		return
	}
	if bt.FileID != 0 {
		files := cg.BlastRadius(bt.FileID, depth)
		writeJSON(w, http.StatusOK, map[string]any{
			"target": bt.FilePath,
			"kind":   "file",
			"label":  bt.Label,
			"depth":  depth,
			"files":  files,
		})
		return
	}
	writeJSON(w, http.StatusNotFound, map[string]any{"error": "target not found in index: " + target})
}

type whyReq struct {
	Target string `json:"target"`
	Limit  int    `json:"limit,omitempty"`
}

func (s *Server) handleWhy(w http.ResponseWriter, r *http.Request) {
	var req whyReq
	if !decodeJSON(w, r, &req) {
		return
	}
	target := strings.TrimSpace(req.Target)
	if target == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "target is required"})
		return
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 10
	}
	if limit > 30 {
		limit = 30
	}
	ctx := r.Context()
	db, _, cg, err := s.openReady(ctx)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	relPath := filepath.ToSlash(target)
	if cg != nil {
		if bt := graph.ResolveBlastTarget(cg, target); bt.FilePath != "" {
			relPath = bt.FilePath
		}
	}
	commits, err := db.ListCommitsForFile(ctx, relPath, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	notes, err := db.ListMemoryForPath(ctx, relPath)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"target":  relPath,
		"commits": commits,
		"notes":   notes,
	})
}

type searchReq struct {
	Query string `json:"query"`
	Scope string `json:"scope,omitempty"`
	Limit int    `json:"limit,omitempty"`
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	var req searchReq
	if !decodeJSON(w, r, &req) {
		return
	}
	query := strings.TrimSpace(req.Query)
	if query == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "query is required"})
		return
	}
	scope := strings.ToLower(strings.TrimSpace(req.Scope))
	if scope == "" {
		scope = "all"
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 15
	}
	if limit > 50 {
		limit = 50
	}
	ctx := r.Context()
	db, branch, _, err := s.openReady(ctx)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	resp := map[string]any{"query": query}
	if scope == "all" || scope == "symbols" {
		hits, _ := db.SearchSymbolsFTSOnBranch(ctx, branch.ID, query, limit)
		if len(hits) == 0 {
			if pref, perr := db.SearchSymbolsPrefixOnBranch(ctx, branch.ID, query, limit); perr == nil {
				for _, p := range pref {
					hits = append(hits, store.SymbolSearchHit{SymbolTrieRow: p})
				}
			}
		}
		resp["symbols"] = hits
	}
	if scope == "all" || scope == "memory" {
		notes, _ := db.SearchMemoryFTS(ctx, query, limit)
		resp["memory"] = notes
	}
	writeJSON(w, http.StatusOK, resp)
}

type verifyReq struct {
	Diff         string `json:"diff"`
	RunTypecheck bool   `json:"run_typecheck,omitempty"`
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	var req verifyReq
	if !decodeJSON(w, r, &req) {
		return
	}
	raw := strings.TrimSpace(req.Diff)
	if raw == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "diff is required"})
		return
	}
	diffText := verify.ExtractDiffFromResponse(raw)
	if diffText == "" {
		diffText = raw
	}
	patches, err := verify.ParseUnifiedDiff(diffText)
	if err != nil {
		writeJSON(w, http.StatusOK, verify.Report{
			Passed: false,
			Issues: []verify.CheckIssue{{Gate: "parse", Message: err.Error()}},
		})
		return
	}
	files, err := verify.BuildPatchedFiles(s.repoRoot, patches)
	if err != nil {
		writeJSON(w, http.StatusOK, verify.Report{
			Passed: false,
			Issues: []verify.CheckIssue{{Gate: "apply", Message: err.Error()}},
		})
		return
	}
	report := verify.CheckPatch(r.Context(), s.repoRoot, patches, files, verify.CheckOptions{
		RunTypecheck: req.RunTypecheck,
		TypeChecker:  s.cosCfg.TypeChecker,
	})
	writeJSON(w, http.StatusOK, report)
}
