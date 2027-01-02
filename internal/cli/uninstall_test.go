package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/mcpserver"
)

func TestRemoveConfigPreservesOtherServers(t *testing.T) {
	repo := t.TempDir()
	cfgPath := filepath.Join(repo, ".mcp.json")
	raw := `{
  "mcpServers": {
    "cos": { "command": "cos", "args": ["mcp"] },
    "other": { "command": "other", "args": [] }
  }
}
`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	_, changed, err := mcpserver.RemoveConfig("claude", repo, false)
	if err != nil || !changed {
		t.Fatalf("expected changed=true, err=nil; got changed=%v err=%v", changed, err)
	}
	after, _ := os.ReadFile(cfgPath)
	if strings.Contains(string(after), `"cos"`) {
		t.Fatalf("expected cos entry removed, got:\n%s", after)
	}
	if !strings.Contains(string(after), `"other"`) {
		t.Fatalf("expected sibling server preserved, got:\n%s", after)
	}
}

func TestRunUninstallAndReset(t *testing.T) {
	repo := t.TempDir()
	cosDir := filepath.Join(repo, ".cos")
	if err := os.MkdirAll(cosDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mcpPath := filepath.Join(repo, ".mcp.json")
	if err := os.WriteFile(mcpPath, []byte(`{"mcpServers":{"cos":{"command":"cos"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Default N cancels without deleting .cos/.
	var buf bytes.Buffer
	if err := RunUninstall(repo, false, false, false, strings.NewReader("\n"), &buf); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cosDir); err != nil {
		t.Fatalf("expected .cos to remain after cancel: %v", err)
	}

	// --yes deletes .cos/ and removes project MCP entry.
	buf.Reset()
	if err := RunUninstall(repo, true, false, false, strings.NewReader(""), &buf); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cosDir); !os.IsNotExist(err) {
		t.Fatalf("expected .cos deleted after uninstall")
	}
	after, _ := os.ReadFile(mcpPath)
	if strings.Contains(string(after), `"cos"`) {
		t.Fatalf("expected cos removed from .mcp.json, got:\n%s", after)
	}

	// cos reset deletes .cos/ cleanly and leaves MCP intact.
	if err := os.MkdirAll(cosDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mcpPath, []byte(`{"mcpServers":{"cos":{"command":"cos"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := RunReset(repo, true, strings.NewReader(""), &buf); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cosDir); !os.IsNotExist(err) {
		t.Fatalf("expected .cos deleted after reset")
	}
	after, _ = os.ReadFile(mcpPath)
	if !strings.Contains(string(after), `"cos"`) {
		t.Fatalf("expected reset to leave MCP config intact, got:\n%s", after)
	}
}
