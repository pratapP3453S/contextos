package mcpserver

import (
	"strings"
	"testing"
)

func TestMCPCosBlastRadiusSymbolTargets(t *testing.T) {
	repo := newTestRepo(t)
	session := connectTestServer(t, repo)

	for _, target := range []string{"GetUserID", "service.go:GetUserID"} {
		res := callTool(t, session, "cos_blast_radius", map[string]any{"target": target})
		if res.IsError {
			t.Fatalf("cos_blast_radius(%q) error: %s", target, resultText(res))
		}
		text := resultText(res)
		for _, want := range []string{"symbol", "Direct callers (depth 1)", "Related test files", "service_test.go:5", "TestGetUserID"} {
			if !strings.Contains(text, want) {
				t.Errorf("cos_blast_radius(%q) missing %q:\n%s", target, want, text)
			}
		}
	}

	// File target still uses file blast sections.
	res := callTool(t, session, "cos_blast_radius", map[string]any{"target": "service.go"})
	if res.IsError {
		t.Fatalf("cos_blast_radius(service.go) error: %s", resultText(res))
	}
	if text := resultText(res); !strings.Contains(text, "Blast radius for service.go (depth 3)") || !strings.Contains(text, "service_test.go") {
		t.Errorf("file blast output changed unexpectedly:\n%s", text)
	}
}
