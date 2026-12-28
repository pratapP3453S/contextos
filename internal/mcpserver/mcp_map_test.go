package mcpserver

import (
	"strconv"
	"strings"
	"testing"
)

func TestMCPCosContextMapByDefaultAndIncludeCodeOptIn(t *testing.T) {
	repo := newTestRepo(t)
	writeTestFile(t, repo, ".cos/wiki/NOW.md", "# Now\n\n<!-- cos:now:start -->\n- Focus: MCP handoff focus sentinel\n<!-- cos:now:end -->\n")
	session := connectTestServer(t, repo)

	res := callTool(t, session, "cos_context", map[string]any{"query": "how does GetUserID work", "budget": 2000})
	if res.IsError {
		t.Fatalf("cos_context map error: %s", resultText(res))
	}
	text := resultText(res)
	for _, want := range []string{
		"used_tokens:", "baseline_tokens:", "saved_pct:", "skipped_count:",
		"## Task", "## Project Briefing", "ContextOS Wiki Index", "MCP handoff focus sentinel",
		"## Code Map", "GetUserID", "service.go:",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("cos_context map output missing %q:\n%s", want, text)
		}
	}
	if strings.Count(text, "### service.go:") > 1 {
		t.Fatalf("cos_context map duplicated anchor symbol from stale branch:\n%s", text)
	}
	if strings.Contains(text, "return u.Name") {
		t.Fatalf("default cos_context pre-packed raw code body:\n%s", text)
	}
	used, budget := parseUsedAndBudget(t, text)
	if used <= 0 || used > budget || budget != 2000 {
		t.Fatalf("bad budget accounting in MCP map output: used=%d budget=%d", used, budget)
	}

	// Explicit opt-in keeps raw code packing available when needed.
	fullRes := callTool(t, session, "cos_context", map[string]any{"query": "how does GetUserID work", "budget": 2000, "include_code": true})
	if fullRes.IsError {
		t.Fatalf("cos_context include_code error: %s", resultText(fullRes))
	}
	fullText := resultText(fullRes)
	if !strings.Contains(fullText, "return u.Name") || !strings.Contains(fullText, "## Context") {
		t.Fatalf("include_code=true did not return packed raw code:\n%s", fullText)
	}
	fullUsed, fullBudget := parseUsedAndBudget(t, fullText)
	if fullUsed > fullBudget {
		t.Fatalf("include_code used %d > budget %d", fullUsed, fullBudget)
	}
}

func parseUsedAndBudget(t *testing.T, text string) (int, int) {
	t.Helper()
	used, budget := -1, -1
	for _, ln := range strings.Split(text, "\n") {
		if strings.HasPrefix(ln, "used_tokens: ") {
			used, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(ln, "used_tokens: ")))
		}
		if strings.HasPrefix(ln, "budget: ") {
			budget, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(ln, "budget: ")))
		}
	}
	return used, budget
}
