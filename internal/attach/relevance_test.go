package attach

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSelectRelevantExcerptsAndVideoMessage(t *testing.T) {
	// Small doc stays untouched.
	small := "Short invoice spec."
	if got := SelectRelevantExcerpts(small, "invoice", 200); got != small {
		t.Fatalf("expected small doc unchanged, got %q", got)
	}

	// Large doc keeps matching section and skips unrelated filler.
	filler := strings.Repeat("unrelated billing footer text ", 30)
	doc := filler + "\n\n" +
		"Rate limiting middleware uses Redis token bucket for invoice endpoints." + "\n\n" +
		filler
	got := SelectRelevantExcerpts(doc, "redis rate limit invoice", 260)
	if !strings.Contains(got, "token bucket") {
		t.Fatalf("expected relevant section selected, got %q", got)
	}
	if !strings.Contains(got, "matching sections sent") {
		t.Fatalf("expected trimmed footer, got %q", got)
	}

	// Video file gives helpful v1 hint.
	dir := t.TempDir()
	vid := filepath.Join(dir, "bug.mp4")
	_ = os.WriteFile(vid, []byte("fake"), 0o644)
	_, err := FromPath(vid)
	if err == nil || !strings.Contains(err.Error(), "screenshots") {
		t.Fatalf("expected video v1 hint error, got %v", err)
	}
}
