package memory

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHandoffSaveLoadClearAndValidation(t *testing.T) {
	cosDir := filepath.Join(t.TempDir(), ".cos")
	if LoadHandoff(cosDir) != nil {
		t.Fatal("expected nil handoff initially")
	}
	if err := SaveHandoff(cosDir, Handoff{}); err == nil {
		t.Fatal("expected error for empty handoff")
	}

	err := SaveHandoff(cosDir, Handoff{
		Focus:    "Migrate\n  webhook queue",
		Next:     "Wire Redis consumer",
		Blockers: "None so far",
		Summary:  "Halfway through",
		Files:    []string{"internal\\svc.go", "internal/svc.go", "./README.md"},
	})
	if err != nil {
		t.Fatalf("SaveHandoff: %v", err)
	}
	h := LoadHandoff(cosDir)
	if h == nil || h.Focus != "Migrate webhook queue" || h.UpdatedAt == 0 {
		t.Fatalf("unexpected loaded handoff: %+v", h)
	}
	if len(h.Files) != 2 || h.Files[0] != "internal/svc.go" || h.Files[1] != "README.md" {
		t.Fatalf("files not cleaned/deduped: %v", h.Files)
	}

	// Invalid updates must not clobber the existing handoff.
	for _, bad := range []Handoff{
		{},
		{Focus: "ok", Files: []string{"../outside.go"}},
		{Focus: "ok", Files: []string{"/abs/path.go"}},
		{Focus: "ok", Files: []string{"C:\\evil.go"}},
	} {
		if err := SaveHandoff(cosDir, bad); err == nil {
			t.Fatalf("expected validation error for %+v", bad)
		}
	}
	if got := LoadHandoff(cosDir); got == nil || got.Focus != "Migrate webhook queue" {
		t.Fatalf("existing handoff clobbered after invalid save: %+v", got)
	}

	// Corrupt file degrades to nil without panicking.
	if err := os.WriteFile(handoffPath(cosDir), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if LoadHandoff(cosDir) != nil {
		t.Fatal("corrupt handoff should return nil")
	}
	// Clear is idempotent.
	if err := ClearHandoff(cosDir); err != nil {
		t.Fatal(err)
	}
	if err := ClearHandoff(cosDir); err != nil || LoadHandoff(cosDir) != nil {
		t.Fatal("ClearHandoff not idempotent")
	}
}
