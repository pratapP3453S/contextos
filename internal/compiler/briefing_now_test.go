package compiler

import (
	"fmt"
	"strings"
	"testing"
)

func TestBriefingKeepsNowFocusNextAndBlockersWhenHeavy(t *testing.T) {
	repo := t.TempDir()
	var idx strings.Builder
	idx.WriteString("# ContextOS Wiki Index\n\n## Core Knowledge\n")
	for _, p := range []string{"README.md", "architecture.md", "conventions.md", "decisions.md", "NOW.md", "file-map.md"} {
		fmt.Fprintf(&idx, "- [%s](%s) — project knowledge\n", p, p)
	}
	idx.WriteString("\n## Modules\n")
	for i := 0; i < 25; i++ {
		fmt.Fprintf(&idx, "- [module_%02d](modules/module_%02d.md)\n", i, i)
	}
	writeWikiFile(t, repo, "index.md", idx.String())

	var dec strings.Builder
	dec.WriteString("# Decisions\n\n## ADRs\n")
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&dec, "- **Decision number %d with a reasonably detailed title** — context and rationale details that are long enough to compact\n", i+1)
	}
	writeWikiFile(t, repo, "decisions.md", dec.String())

	nowBlock := strings.Join([]string{
		"# Now", "",
		"<!-- cos:now:start -->",
		"- Focus: Refactor the billing webhook pipeline to use idempotent outbox events across regions",
		"- Next: Update the webhook dispatcher and add regression coverage for retries",
		"- Blockers: last AI turn errored — provider rate limit exceeded on upstream gateway",
		"- Branch: main (`abc1234`)",
		"- Last commit: fix webhook signature validation for rotated secrets (3 files)",
		"- Working tree: 5 file(s): internal/billing/webhook_dispatcher.go, internal/billing/outbox_worker.go, internal/billing/retry_policy.go (+2 more)",
		"- Open intents: Make outbox publishing resilient to partial broker outages (+2 more open)",
		"<!-- cos:now:end -->",
	}, "\n")
	writeWikiFile(t, repo, "NOW.md", nowBlock)

	items, used := buildBriefing(repo, 8000)
	if used > BriefingTokenTarget {
		t.Fatalf("briefing exceeded target: used=%d target=%d", used, BriefingTokenTarget)
	}
	nowText := ""
	for _, it := range items {
		if strings.Contains(it.Candidate.DisplayRef, "NOW.md") {
			nowText = it.Text
		}
	}
	for _, want := range []string{
		"- Focus: Refactor the billing webhook pipeline",
		"- Next: Update the webhook dispatcher",
		"- Blockers: last AI turn errored",
	} {
		if !strings.Contains(nowText, want) {
			t.Fatalf("briefing NOW.md clipped %q:\n%s", want, nowText)
		}
	}
}
