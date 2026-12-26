package compiler

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/pratapP3453S/contextos/internal/llm"
)

func TestCacheReuse(t *testing.T) {
	if !ShouldReuseCache("add rate limit to invoice.go", "add rate limit to invoice.go please", 0) {
		t.Fatal("expected cache reuse when only stop words changed")
	}
	if ShouldReuseCache("add rate limit to invoice.go", "add rate limit to auth.go", 0) {
		t.Fatal("expected cache invalidation when file changed")
	}
	if ShouldReuseCache("fix login", "fix login @auth.go", 0) {
		t.Fatal("expected cache invalidation on new @mention")
	}
	if ShouldReuseCache("fix login", "fix login", 1) {
		t.Fatal("expected cache invalidation when new attachment added")
	}
}

func TestPromptEnhancer(t *testing.T) {
	repo := t.TempDir()
	_ = os.MkdirAll(filepath.Join(repo, ".cos"), 0o755)
	_ = os.WriteFile(filepath.Join(repo, ".cos", "sitemap.json"), []byte(`{"dirs":["internal/auth","internal/invoice"]}`), 0o644)

	mock := llm.NewMockProvider()
	mock.ResponseText = "```json\n{\"rewritten_query\":\"JWT login latency\",\"targets\":[\"internal/auth/jwt.go\"]}\n```"
	eq, ok := EnhanceQuery(context.Background(), mock, "mock", repo, "fix slow login thing")
	if !ok || eq.Query != "JWT login latency" || len(eq.Targets) != 1 || eq.Targets[0] != "internal/auth/jwt.go" {
		t.Fatalf("unexpected enhanced query: ok=%v eq=%+v", ok, eq)
	}
}
