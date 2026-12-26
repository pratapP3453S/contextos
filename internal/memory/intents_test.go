package memory

import (
	"strings"
	"testing"
)

func TestExtractInlineIntentAndLifecycle(t *testing.T) {
	raw := "Updated the limiter.\n\n```diff\n--- a/x.go\n+++ b/x.go\n```\n\nINTENT: Prevent burst==0 panic in invoice limiter\n"
	cleaned, intent := ExtractInlineIntent(raw)
	if intent != "Prevent burst==0 panic in invoice limiter" {
		t.Fatalf("intent = %q", intent)
	}
	if strings.Contains(cleaned, "INTENT:") {
		t.Fatalf("expected INTENT line stripped: %q", cleaned)
	}

	cosDir := t.TempDir()
	if err := AddPendingIntent(cosDir, intent, []string{"internal/invoice/limiter.go"}, "ai_inline"); err != nil {
		t.Fatal(err)
	}
	// Duplicate consecutive entry is skipped.
	_ = AddPendingIntent(cosDir, intent, []string{"internal/invoice/limiter.go"}, "ai_inline")
	_ = AddPendingIntent(cosDir, "Add Redis timeout guard", []string{"internal/redis/client.go"}, "ai_inline")

	all := LoadPendingIntents(cosDir)
	if len(all) != 2 {
		t.Fatalf("expected 2 pending intents, got %d: %+v", len(all), all)
	}

	msg, body := SummarizePendingIntents(all)
	if msg == "" || !strings.Contains(body, "Prevent burst==0") || !strings.Contains(body, "Redis timeout guard") {
		t.Fatalf("bad summary: msg=%q body=%q", msg, body)
	}

	// Clearing only invoice file keeps redis intent intact!
	if err := ClearCommittedIntents(cosDir, []string{"internal/invoice/limiter.go"}); err != nil {
		t.Fatal(err)
	}
	remain := LoadPendingIntents(cosDir)
	if len(remain) != 1 || remain[0].Files[0] != "internal/redis/client.go" {
		t.Fatalf("expected only redis intent remaining, got %+v", remain)
	}
}
