package compiler

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDetectLiteralTermsAndSmartGrep(t *testing.T) {
	terms := DetectLiteralTerms(`why does "JWT_EXPIRED" happen when REDIS_URL or ECONNREFUSED fails in auth.service.ts and app.retry_ms?`)
	joined := strings.Join(terms, " ")
	for _, want := range []string{"JWT_EXPIRED", "REDIS_URL", "ECONNREFUSED", "app.retry_ms"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing literal term %q in %v", want, terms)
		}
	}
	if strings.Contains(joined, "auth.service.ts") {
		t.Fatalf("source filename should not be treated as literal grep term: %v", terms)
	}

	repo := t.TempDir()
	_ = os.MkdirAll(filepath.Join(repo, "src"), 0o755)
	_ = os.MkdirAll(filepath.Join(repo, ".cos"), 0o755)
	_ = os.WriteFile(filepath.Join(repo, "src", "env.go"), []byte("package src\nconst k = \"CUSTOM_SECRET_KEY\"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, ".cos", "skip.txt"), []byte("CUSTOM_SECRET_KEY\n"), 0o644)

	hits := SmartGrep(context.Background(), repo, []string{"CUSTOM_SECRET_KEY"}, 5)
	if len(hits) != 1 || hits[0].Path != "src/env.go" || hits[0].Line != 2 {
		t.Fatalf("unexpected grep hits: %+v", hits)
	}
}
