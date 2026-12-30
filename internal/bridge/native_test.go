package bridge

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestNativeMessageFramingAndHandlers(t *testing.T) {
	_, repo, _ := setupTestBridge(t)
	ctx := context.Background()

	// Round-trip 4-byte length-prefixed JSON framing.
	var buf bytes.Buffer
	if err := WriteNativeMessage(&buf, NativeResponse{OK: true, Data: map[string]any{"ping": "pong"}}); err != nil {
		t.Fatal(err)
	}
	if buf.Len() <= 4 {
		t.Fatalf("expected length-prefixed frame, got %d bytes", buf.Len())
	}

	// Health via native handler.
	hResp := HandleNativeRequest(ctx, NativeRequest{Action: "health", RepoPath: repo}, "test")
	if !hResp.OK {
		t.Fatalf("native health failed: %+v", hResp)
	}

	// Context (map mode) via native handler returns ValidateToken and [AVOID] note.
	cResp := HandleNativeRequest(ctx, NativeRequest{Action: "context", RepoPath: repo, Query: "ValidateToken", Budget: 2000}, "test")
	if !cResp.OK {
		t.Fatalf("native context failed: %+v", cResp)
	}
	m, ok := cResp.Data.(map[string]any)
	if !ok {
		t.Fatalf("unexpected context data type: %T", cResp.Data)
	}
	prompt, _ := m["prompt"].(string)
	if !strings.Contains(prompt, "ValidateToken") || !strings.Contains(prompt, "[AVOID]") {
		t.Fatalf("native context missing ValidateToken or [AVOID]: %s", prompt)
	}

	// Missing repo_path fails cleanly.
	if bad := HandleNativeRequest(ctx, NativeRequest{Action: "health"}, "test"); bad.OK {
		t.Fatal("expected error when repo_path is empty")
	}

	// Unknown action fails cleanly.
	if bad := HandleNativeRequest(ctx, NativeRequest{Action: "nope", RepoPath: repo}, "test"); bad.OK {
		t.Fatal("expected error for unknown action")
	}
}
