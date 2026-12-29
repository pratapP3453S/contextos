package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/store"
)

func setupTestBridge(t *testing.T) (*Server, string, string) {
	t.Helper()
	repo := t.TempDir()
	cosDir := filepath.Join(repo, ".cos")
	if err := os.MkdirAll(filepath.Join(cosDir, "wiki"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "auth.go"), []byte("package auth\n\nfunc ValidateToken(s string) bool { return s != \"\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(cosDir, "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	branchID, err := db.UpsertBranch(ctx, "main", "abc123", true)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err := db.ReplaceParsedFile(ctx, branchID, store.ParsedFileRecord{
		Path: "auth.go", Language: "go", ContentHash: "h1", SizeBytes: 60, TokenCount: 15, IndexedAt: 1,
		Symbols: []store.ParsedSymbolRecord{{
			LocalIdx: 0, ParentLocalIdx: -1, Name: "ValidateToken", QualifiedName: "auth.ValidateToken",
			Kind: "function", Signature: "func ValidateToken(s string) bool", StartLine: 3, EndLine: 3,
			SigTokens: 8, BodyTokens: 15, BodyHash: "b1",
		}},
	}); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err := db.UpsertMemoryNote(ctx, store.MemoryNote{
		NoteKind: "rejected", Title: "Do not store raw tokens", Body: "Security leak.",
		FilePath: ".cos/memory/decisions/no-raw.md", TargetPath: "auth.go",
		Source: "human", Status: "active", CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()

	token, tokPath, err := LoadOrCreateToken(cosDir, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(token) < 32 {
		t.Fatalf("expected >= 32 hex token, got %q", token)
	}
	if _, err := os.Stat(tokPath); err != nil {
		t.Fatal(err)
	}

	srv, err := NewServer(Config{RepoRoot: repo, Host: "127.0.0.1", Port: 0, Token: token, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv, repo, token
}

func doJSON(t *testing.T, h http.Handler, method, path, token, origin, host string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Host = host
	if req.Host == "" {
		req.Host = "127.0.0.1:4817"
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestBridgeRefusesNonLoopbackHost(t *testing.T) {
	repo := t.TempDir()
	cosDir := filepath.Join(repo, ".cos")
	_ = os.MkdirAll(cosDir, 0o755)
	db, err := store.Open(filepath.Join(cosDir, "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.Close()

	if _, err := NewServer(Config{RepoRoot: repo, Host: "0.0.0.0", Token: "secret-token-value-1234567890123456"}); err == nil {
		t.Fatal("expected non-loopback host 0.0.0.0 to be rejected")
	}
}

func TestBridgeSecurityHeadersAuthAndCORS(t *testing.T) {
	srv, _, token := setupTestBridge(t)
	h := srv.Handler()

	// Health is minimal and unauthenticated.
	if rr := doJSON(t, h, http.MethodGet, "/health", "", "", "", nil); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"ok":true`) {
		t.Fatalf("health = %d %s", rr.Code, rr.Body.String())
	}

	// Missing / wrong token blocked.
	if rr := doJSON(t, h, http.MethodGet, "/v1/status", "", "", "", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rr.Code)
	}
	if rr := doJSON(t, h, http.MethodGet, "/v1/status", "wrong-token", "", "", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong token, got %d", rr.Code)
	}

	// Arbitrary web origin blocked.
	if rr := doJSON(t, h, http.MethodOptions, "/v1/context", "", "https://evil.example", "", nil); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for evil origin, got %d", rr.Code)
	}

	// DNS rebinding Host header blocked.
	if rr := doJSON(t, h, http.MethodGet, "/health", "", "", "evil.example:4817", nil); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback Host header, got %d", rr.Code)
	}

	// Allowed AI origin gets exact CORS header.
	rr := doJSON(t, h, http.MethodOptions, "/v1/context", "", "https://chatgpt.com", "", nil)
	if rr.Code != http.StatusNoContent || rr.Header().Get("Access-Control-Allow-Origin") != "https://chatgpt.com" {
		t.Fatalf("expected CORS for chatgpt.com, got %d %v", rr.Code, rr.Header())
	}

	// Extension origin allowed.
	rrExt := doJSON(t, h, http.MethodOptions, "/v1/context", "", "chrome-extension://abcdef", "", nil)
	if rrExt.Code != http.StatusNoContent {
		t.Fatalf("expected CORS for chrome-extension, got %d", rrExt.Code)
	}

	// Authenticated status returns expected counts.
	st := doJSON(t, h, http.MethodGet, "/v1/status", token, "https://claude.ai", "", nil)
	if st.Code != http.StatusOK || !strings.Contains(st.Body.String(), `"rejected":1`) || !strings.Contains(st.Body.String(), `"files":1`) {
		t.Fatalf("status = %d %s", st.Code, st.Body.String())
	}
}

func TestBridgeEndpointsContextSearchWhyVerify(t *testing.T) {
	srv, repo, token := setupTestBridge(t)
	h := srv.Handler()

	// Context (map mode) returns ValidateToken and [AVOID] note.
	ctxRR := doJSON(t, h, http.MethodPost, "/v1/context", token, "", "", map[string]any{
		"query":  "ValidateToken",
		"budget": 2000,
	})
	if ctxRR.Code != http.StatusOK {
		t.Fatalf("context = %d %s", ctxRR.Code, ctxRR.Body.String())
	}
	body := ctxRR.Body.String()
	if !strings.Contains(body, "ValidateToken") || !strings.Contains(body, "[AVOID]") {
		t.Fatalf("expected ValidateToken + [AVOID] in context response: %s", body)
	}

	// Search returns symbol and memory.
	sRR := doJSON(t, h, http.MethodPost, "/v1/search", token, "", "", map[string]any{"query": "ValidateToken"})
	if sRR.Code != http.StatusOK || !strings.Contains(sRR.Body.String(), "auth.ValidateToken") {
		t.Fatalf("search = %d %s", sRR.Code, sRR.Body.String())
	}

	// Why returns rejected note for auth.go.
	wRR := doJSON(t, h, http.MethodPost, "/v1/why", token, "", "", map[string]any{"target": "auth.go"})
	if wRR.Code != http.StatusOK || !strings.Contains(wRR.Body.String(), "Do not store raw tokens") {
		t.Fatalf("why = %d %s", wRR.Code, wRR.Body.String())
	}

	// Blast radius resolves file and symbol targets cleanly.
	bRR := doJSON(t, h, http.MethodPost, "/v1/blast-radius", token, "", "", map[string]any{"target": "auth.go", "depth": 2})
	if bRR.Code != http.StatusOK || !strings.Contains(bRR.Body.String(), `"kind":"file"`) {
		t.Fatalf("blast-radius file = %d %s", bRR.Code, bRR.Body.String())
	}
	bsRR := doJSON(t, h, http.MethodPost, "/v1/blast-radius", token, "", "", map[string]any{"target": "ValidateToken", "depth": 2})
	if bsRR.Code != http.StatusOK || !strings.Contains(bsRR.Body.String(), `"kind":"symbol"`) {
		t.Fatalf("blast-radius symbol = %d %s", bsRR.Code, bsRR.Body.String())
	}

	// Verify catches syntax errors in memory without modifying disk.
	badDiff := "diff --git a/auth.go b/auth.go\n--- a/auth.go\n+++ b/auth.go\n@@ -1,3 +1,3 @@\n package auth\n \n-func ValidateToken(s string) bool { return s != \"\" }\n+func ValidateToken(s string) bool { return (\n"
	vRR := doJSON(t, h, http.MethodPost, "/v1/verify", token, "", "", map[string]any{"diff": badDiff})
	if vRR.Code != http.StatusOK || !strings.Contains(vRR.Body.String(), `"passed":false`) {
		t.Fatalf("verify = %d %s", vRR.Code, vRR.Body.String())
	}
	orig, _ := os.ReadFile(filepath.Join(repo, "auth.go"))
	if !strings.Contains(string(orig), `return s != ""`) {
		t.Fatal("verify endpoint mutated disk file!")
	}
}
