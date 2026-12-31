package bridge

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/pratapP3453S/contextos/internal/compiler"
	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/git"
	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/verify"
)

// NativeHostName is the Chrome/Edge Native Messaging host identifier.
const NativeHostName = "com.contextos.bridge"

// DefaultExtensionID is the fixed extension ID derived from the public "key"
// in extensions/cos-bridge/manifest.json.
const DefaultExtensionID = "kppjoaojpibckkigimhkiilgamedggce"

// MaxNativeMessageBytes guards against oversized stdin frames (4 MiB).
const MaxNativeMessageBytes = 4 << 20

// NativeRequest is one JSON frame sent by the browser extension over stdin.
type NativeRequest struct {
	Action       string `json:"action"`                  // health | status | context | blast-radius | why | search | verify
	RepoPath     string `json:"repo_path,omitempty"`     // absolute path to repository containing .cos/
	Query        string `json:"query,omitempty"`
	Target       string `json:"target,omitempty"`
	Budget       int    `json:"budget,omitempty"`
	Depth        int    `json:"depth,omitempty"`
	Limit        int    `json:"limit,omitempty"`
	Scope        string `json:"scope,omitempty"`
	IncludeCode  bool   `json:"include_code,omitempty"`
	SessionID    string `json:"session_id,omitempty"`
	Diff         string `json:"diff,omitempty"`
	RunTypecheck bool   `json:"run_typecheck,omitempty"`
}

// NativeResponse is one JSON frame returned to the browser extension over stdout.
type NativeResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	Data  any    `json:"data,omitempty"`
}

// NativeHostManifest matches the Chrome/Edge Native Messaging host JSON format.
type NativeHostManifest struct {
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	Path           string   `json:"path"`
	Type           string   `json:"type"`
	AllowedOrigins []string `json:"allowed_origins"`
}

// ReadNativeMessage reads one 4-byte little-endian length-prefixed JSON frame.
func ReadNativeMessage(r io.Reader) (NativeRequest, error) {
	var lenBuf [4]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		return NativeRequest{}, err
	}
	n := binary.LittleEndian.Uint32(lenBuf[:])
	if n == 0 || n > MaxNativeMessageBytes {
		return NativeRequest{}, fmt.Errorf("invalid native message size: %d", n)
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(r, payload); err != nil {
		return NativeRequest{}, err
	}
	var req NativeRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return NativeRequest{}, err
	}
	return req, nil
}

// WriteNativeMessage writes one 4-byte little-endian length-prefixed JSON frame.
func WriteNativeMessage(w io.Writer, resp NativeResponse) error {
	payload, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	var lenBuf [4]byte
	binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(payload)))
	if _, err := w.Write(lenBuf[:]); err != nil {
		return err
	}
	_, err = w.Write(payload)
	return err
}

// HandleNativeRequest executes a single read-only Native Messaging request.
func HandleNativeRequest(ctx context.Context, req NativeRequest, version string) NativeResponse {
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		return NativeResponse{OK: false, Error: "action is required"}
	}
	repoRoot := strings.TrimSpace(req.RepoPath)
	if repoRoot == "" {
		return NativeResponse{OK: false, Error: "repo_path is required for native messaging"}
	}
	absRepo, err := filepath.Abs(repoRoot)
	if err != nil {
		return NativeResponse{OK: false, Error: "invalid repo_path: " + err.Error()}
	}
	cosDir := filepath.Join(absRepo, ".cos")
	if _, err := os.Stat(filepath.Join(cosDir, "index.db")); err != nil {
		return NativeResponse{OK: false, Error: "ContextOS is not initialized in " + absRepo + " (run 'cos init')"}
	}

	cosCfg, err := config.Load(cosDir)
	if err != nil {
		cosCfg = config.Default()
	}
	db, err := store.Open(filepath.Join(cosDir, "index.db"))
	if err != nil {
		return NativeResponse{OK: false, Error: err.Error()}
	}
	defer db.Close()

	branch, err := db.GetCurrentBranch(ctx)
	if err != nil {
		branch = store.Branch{ID: "", Name: "local", HeadSHA: "NO_GIT"}
		if gc, gerr := git.Open(absRepo); gerr == nil {
			if b, sha, berr := gc.CurrentBranchAndHEAD(); berr == nil {
				branch.Name = b
				branch.HeadSHA = sha
			}
		}
	}

	switch action {
	case "health":
		return NativeResponse{
			OK: true,
			Data: map[string]any{
				"ok":       true,
				"version":  version,
				"project":  filepath.Base(absRepo),
				"branch":   branch.Name,
				"head_sha": branch.HeadSHA,
				"mode":     "native",
			},
		}
	case "status":
		files, _ := db.CountFiles(ctx, branch.ID)
		syms, _ := db.CountSymbols(ctx, branch.ID)
		edges, _ := db.CountEdges(ctx, branch.ID)
		adrs, _ := db.CountMemoryNotes(ctx, "adr")
		rejected, _ := db.CountMemoryNotes(ctx, "rejected")
		intents, _ := db.CountMemoryNotes(ctx, "commit_intent")
		wikiDocs, _ := db.CountMemoryNotes(ctx, "wiki_doc")
		sessions, _ := db.ListConversationStatesBySource(ctx)
		return NativeResponse{
			OK: true,
			Data: map[string]any{
				"project":         filepath.Base(absRepo),
				"branch":          branch.Name,
				"head_sha":        branch.HeadSHA,
				"files":           files,
				"symbols":         syms,
				"edges":           edges,
				"adrs":            adrs,
				"rejected":        rejected,
				"commit_intents":  intents,
				"wiki_docs":       wikiDocs,
				"active_sessions": sessions,
				"token_budget":    cosCfg.TokenBudget,
				"mode":            "native",
			},
		}
	case "context":
		query := strings.TrimSpace(req.Query)
		if query == "" {
			return NativeResponse{OK: false, Error: "query is required"}
		}
		budget := req.Budget
		if budget <= 0 {
			budget = DefaultBudget
			if cosCfg.TokenBudget > 0 && cosCfg.TokenBudget < budget {
				budget = cosCfg.TokenBudget
			}
		}
		if budget > MaxContextBudget {
			budget = MaxContextBudget
		}
		res, err := compiler.BuildContextWithOptions(ctx, db, absRepo, branch.ID, query, budget, req.IncludeCode, compiler.BuildOptions{
			SessionID: req.SessionID,
			Source:    "bridge",
		})
		if err != nil {
			return NativeResponse{OK: false, Error: err.Error()}
		}
		return NativeResponse{
			OK: true,
			Data: map[string]any{
				"prompt":          res.Prompt,
				"used_tokens":     res.UsedTokens,
				"budget":          res.Budget,
				"baseline_tokens": res.BaselineTokens,
				"saved_pct":       res.SavedPercent,
				"touched_files":   res.TouchedFiles,
				"anchors":         res.Anchors,
				"mode":            map[bool]string{true: "code", false: "map"}[req.IncludeCode],
			},
		}
	case "blast-radius":
		target := strings.TrimSpace(req.Target)
		if target == "" {
			return NativeResponse{OK: false, Error: "target is required"}
		}
		depth := req.Depth
		if depth <= 0 {
			depth = 3
		}
		if depth > 6 {
			depth = 6
		}
		gd, gerr := db.LoadBranchGraph(ctx, branch.ID)
		if gerr != nil {
			return NativeResponse{OK: false, Error: gerr.Error()}
		}
		cg := graph.Build(gd)
		bt := graph.ResolveBlastTarget(cg, target)
		if len(bt.SymbolIDs) > 0 {
			syms := cg.SymbolBlastRadius(bt.SymbolIDs, depth)
			files := graph.RollupSymbolFiles(syms)
			return NativeResponse{OK: true, Data: map[string]any{"target": target, "kind": "symbol", "label": bt.Label, "depth": depth, "symbols": syms, "files": files}}
		}
		if bt.FileID != 0 {
			files := cg.BlastRadius(bt.FileID, depth)
			return NativeResponse{OK: true, Data: map[string]any{"target": bt.FilePath, "kind": "file", "label": bt.Label, "depth": depth, "files": files}}
		}
		return NativeResponse{OK: false, Error: "target not found in index: " + target}
	case "why":
		target := strings.TrimSpace(req.Target)
		if target == "" {
			return NativeResponse{OK: false, Error: "target is required"}
		}
		limit := req.Limit
		if limit <= 0 {
			limit = 10
		}
		if limit > 30 {
			limit = 30
		}
		relPath := filepath.ToSlash(target)
		if gd, gerr := db.LoadBranchGraph(ctx, branch.ID); gerr == nil {
			cg := graph.Build(gd)
			if bt := graph.ResolveBlastTarget(cg, target); bt.FilePath != "" {
				relPath = bt.FilePath
			}
		}
		commits, cerr := db.ListCommitsForFile(ctx, relPath, limit)
		if cerr != nil {
			return NativeResponse{OK: false, Error: cerr.Error()}
		}
		notes, nerr := db.ListMemoryForPath(ctx, relPath)
		if nerr != nil {
			return NativeResponse{OK: false, Error: nerr.Error()}
		}
		return NativeResponse{OK: true, Data: map[string]any{"target": relPath, "commits": commits, "notes": notes}}
	case "search":
		query := strings.TrimSpace(req.Query)
		if query == "" {
			return NativeResponse{OK: false, Error: "query is required"}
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
		data := map[string]any{"query": query}
		if scope == "all" || scope == "symbols" {
			hits, _ := db.SearchSymbolsFTSOnBranch(ctx, branch.ID, query, limit)
			if len(hits) == 0 {
				if pref, perr := db.SearchSymbolsPrefixOnBranch(ctx, branch.ID, query, limit); perr == nil {
					for _, p := range pref {
						hits = append(hits, store.SymbolSearchHit{SymbolTrieRow: p})
					}
				}
			}
			data["symbols"] = hits
		}
		if scope == "all" || scope == "memory" {
			notes, _ := db.SearchMemoryFTS(ctx, query, limit)
			data["memory"] = notes
		}
		return NativeResponse{OK: true, Data: data}
	case "verify":
		raw := strings.TrimSpace(req.Diff)
		if raw == "" {
			return NativeResponse{OK: false, Error: "diff is required"}
		}
		diffText := verify.ExtractDiffFromResponse(raw)
		if diffText == "" {
			diffText = raw
		}
		patches, perr := verify.ParseUnifiedDiff(diffText)
		if perr != nil {
			return NativeResponse{OK: true, Data: verify.Report{Passed: false, Issues: []verify.CheckIssue{{Gate: "parse", Message: perr.Error()}}}}
		}
		files, ferr := verify.BuildPatchedFiles(absRepo, patches)
		if ferr != nil {
			return NativeResponse{OK: true, Data: verify.Report{Passed: false, Issues: []verify.CheckIssue{{Gate: "apply", Message: ferr.Error()}}}}
		}
		report := verify.CheckPatch(ctx, absRepo, patches, files, verify.CheckOptions{
			RunTypecheck: req.RunTypecheck,
			TypeChecker:  cosCfg.TypeChecker,
		})
		return NativeResponse{OK: true, Data: report}
	default:
		return NativeResponse{OK: false, Error: "unknown action: " + action}
	}
}

// RunNativeHost runs the Chrome/Edge Native Messaging loop over stdin/stdout.
func RunNativeHost(ctx context.Context, in io.Reader, out io.Writer, version string) error {
	for {
		req, err := ReadNativeMessage(in)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		resp := HandleNativeRequest(ctx, req, version)
		if err := WriteNativeMessage(out, resp); err != nil {
			return err
		}
	}
}

// InstallNativeHost writes the Native Messaging host manifest JSON for Chrome
// and Edge (plus Windows registry entries) pointing to exePath.
func InstallNativeHost(exePath, extID string) ([]string, error) {
	extID = strings.TrimSpace(extID)
	if extID == "" {
		return nil, errors.New("extension ID is required (--ext-id <id>)")
	}
	absExe, err := filepath.Abs(exePath)
	if err != nil {
		return nil, err
	}
	manifest := NativeHostManifest{
		Name:           NativeHostName,
		Description:    "ContextOS (.cos) Native Messaging Bridge",
		Path:           absExe,
		Type:           "stdio",
		AllowedOrigins: []string{"chrome-extension://" + extID + "/"},
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}

	var written []string
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}

	if runtime.GOOS == "windows" {
		dir := filepath.Join(home, ".cos", "native-host")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		manifestPath := filepath.Join(dir, NativeHostName+".json")
		if err := os.WriteFile(manifestPath, append(data, '\n'), 0o644); err != nil {
			return nil, err
		}
		written = append(written, manifestPath)
		wrapperPath := filepath.Join(dir, "cos-native-host.cmd")
		wrapper := "@echo off\r\n\"" + absExe + "\" native-host\r\n"
		if err := os.WriteFile(wrapperPath, []byte(wrapper), 0o644); err != nil {
			return nil, err
		}
		manifest.Path = wrapperPath
		data, err = json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(manifestPath, append(data, '\n'), 0o644); err != nil {
			return nil, err
		}
		keys := []string{
			`HKCU\Software\Google\Chrome\NativeMessagingHosts\` + NativeHostName,
			`HKCU\Software\Microsoft\Edge\NativeMessagingHosts\` + NativeHostName,
		}
		for _, k := range keys {
			cmd := exec.Command("reg", "add", k, "/ve", "/t", "REG_SZ", "/d", manifestPath, "/f")
			if out, rerr := cmd.CombinedOutput(); rerr != nil {
				return written, fmt.Errorf("reg add %s failed: %v (%s)", k, rerr, strings.TrimSpace(string(out)))
			}
			written = append(written, k)
		}
		return written, nil
	}

	var targets []string
	if runtime.GOOS == "darwin" {
		targets = []string{
			filepath.Join(home, "Library", "Application Support", "Google", "Chrome", "NativeMessagingHosts", NativeHostName+".json"),
			filepath.Join(home, "Library", "Application Support", "Microsoft Edge", "NativeMessagingHosts", NativeHostName+".json"),
		}
	} else {
		targets = []string{
			filepath.Join(home, ".config", "google-chrome", "NativeMessagingHosts", NativeHostName+".json"),
			filepath.Join(home, ".config", "microsoft-edge", "NativeMessagingHosts", NativeHostName+".json"),
			filepath.Join(home, ".config", "chromium", "NativeMessagingHosts", NativeHostName+".json"),
		}
	}
	for _, dst := range targets {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return written, err
		}
		if err := os.WriteFile(dst, append(data, '\n'), 0o644); err != nil {
			return written, err
		}
		written = append(written, dst)
	}
	return written, nil
}
