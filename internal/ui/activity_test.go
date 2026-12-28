package ui

import (
	"strings"
	"testing"
	"time"
)

func TestStageSpinnersAndFixedCollapsedHeight(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	if StageSpinner("plan", 0) == StageSpinner("search", 0) && StageSpinner("pack", 0) == StageSpinner("bg", 0) {
		t.Fatal("expected distinct spinner sequences across stages")
	}
	if got := renderShimmer("Scanning code graph", 3, "dark", false); got != "Scanning code graph" {
		t.Fatalf("plain shimmer modified text: %q", got)
	}
	if got := renderShimmer("Scanning code graph", 3, "dark", true); !strings.Contains(stripANSI(got), "Scanning code graph") {
		t.Fatalf("colored shimmer lost text: %q", stripANSI(got))
	}

	m := NewShellModel(ShellConfig{Banner: BannerInfo{Repo: "demo"}, Theme: "plain"})
	m.state = "thinking"
	m.startTime = time.Now()
	empty := m.liveActivityLines(90)
	if len(empty) != 2 {
		t.Fatalf("expected fixed 2 collapsed lines before files arrive, got %d: %v", len(empty), empty)
	}
	m.drawer.Emit(EngineEvent{Stage: "files", Detail: "apps/pi/pi.controller.ts|full|400", Tokens: 1})
	withFiles := m.liveActivityLines(90)
	if len(withFiles) != 2 || !strings.Contains(withFiles[1], "pi.controller.ts") {
		t.Fatalf("expected fixed 2 lines showing active file, got %d: %v", len(withFiles), withFiles)
	}
	if !strings.Contains(withFiles[0], "ctrl+o") {
		t.Fatalf("missing ctrl+o hint: %q", withFiles[0])
	}
}
