package mcpserver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var root map[string]any
	if err := json.Unmarshal(b, &root); err != nil {
		t.Fatalf("invalid JSON in %s: %v\n%s", path, err, b)
	}
	return root
}

func TestInstallEmptyDirCreatesConfigs(t *testing.T) {
	repo := t.TempDir()
	want := map[string]string{
		"antigravity": ".agents/mcp_config.json",
		"claude":      ".mcp.json",
		"cursor":      ".cursor/mcp.json",
	}
	for name, rel := range want {
		path, err := InstallConfig(name, repo, false)
		if err != nil {
			t.Fatalf("InstallConfig(%s): %v", name, err)
		}
		if path != filepath.Join(repo, filepath.FromSlash(rel)) {
			t.Errorf("path = %s, want %s", path, filepath.Join(repo, rel))
		}
		root := readJSON(t, path)
		servers, ok := root["mcpServers"].(map[string]any)
		if !ok {
			t.Fatalf("%s: mcpServers missing: %v", name, root)
		}
		cos, ok := servers["cos"].(map[string]any)
		if !ok {
			t.Fatalf("%s: cos entry missing: %v", name, servers)
		}
		if cmd, _ := cos["command"].(string); strings.TrimSpace(cmd) == "" {
			t.Errorf("%s: command is empty", name)
		}
		args, _ := cos["args"].([]any)
		if len(args) != 3 || args[0] != "mcp" || args[1] != "--repo" {
			t.Errorf("%s: args = %v", name, args)
		}
	}
	installed := DetectInstalled(repo)
	if len(installed) != len(Targets) {
		t.Fatalf("DetectInstalled = %v, want %d", installed, len(Targets))
	}
}

func TestInstallMergesExistingServers(t *testing.T) {
	repo := t.TempDir()
	path := filepath.Join(repo, ".mcp.json")
	existing := `{
  "theme": "dark",
  "mcpServers": {
    "other": {"command": "node", "args": ["server.js"]}
  }
}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallConfig("claude", repo, false); err != nil {
		t.Fatalf("install: %v", err)
	}
	root := readJSON(t, path)
	if root["theme"] != "dark" {
		t.Errorf("top-level key lost: %v", root)
	}
	servers := root["mcpServers"].(map[string]any)
	other, ok := servers["other"].(map[string]any)
	if !ok || other["command"] != "node" {
		t.Errorf("existing server lost: %v", servers)
	}
	if _, ok := servers["cos"]; !ok {
		t.Errorf("cos server missing: %v", servers)
	}
}

func TestInstallIdempotent(t *testing.T) {
	repo := t.TempDir()
	path, err := InstallConfig("cursor", repo, false)
	if err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(path)
	if _, err := InstallConfig("cursor", repo, false); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(path)
	if string(first) != string(second) {
		t.Fatalf("second install changed file:\n%s\n---\n%s", first, second)
	}
}

func TestInstallMalformedJSONLeavesFileUntouched(t *testing.T) {
	repo := t.TempDir()
	path := filepath.Join(repo, ".mcp.json")
	bad := "{not valid json!!"
	if err := os.WriteFile(path, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallConfig("claude", repo, false); err == nil {
		t.Fatal("expected error for malformed JSON")
	} else if !strings.Contains(err.Error(), path) {
		t.Errorf("error should name the path: %v", err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != bad {
		t.Fatalf("malformed file was modified: %q", after)
	}
}

func TestInstallEmptyFileTreatedAsFresh(t *testing.T) {
	repo := t.TempDir()
	path := filepath.Join(repo, ".cursor", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallConfig("cursor", repo, false); err != nil {
		t.Fatalf("install into empty file: %v", err)
	}
	root := readJSON(t, path)
	if _, ok := root["mcpServers"].(map[string]any)["cos"]; !ok {
		t.Fatalf("cos entry missing: %v", root)
	}
}

func TestInstallUnknownTarget(t *testing.T) {
	if _, err := InstallConfig("vscode", t.TempDir(), false); err == nil {
		t.Fatal("expected error for unknown target")
	}
}

func TestInstallGlobalOmitsRepoFlag(t *testing.T) {
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("HOME", os.Getenv("USERPROFILE"))
	path, err := InstallConfig("claude", t.TempDir(), true)
	if err != nil {
		t.Fatalf("InstallConfig global: %v", err)
	}
	root := readJSON(t, path)
	cos := root["mcpServers"].(map[string]any)["cos"].(map[string]any)
	args, _ := cos["args"].([]any)
	if len(args) != 1 || args[0] != "mcp" {
		t.Fatalf("global args = %v, want [mcp]", args)
	}
}
