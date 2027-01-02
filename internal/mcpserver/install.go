package mcpserver

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Target describes one MCP host config location.
type Target struct {
	Name        string
	ProjectRel  string // slash path relative to the repository root
	GlobalRels  []string // slash paths relative to the user home directory
	DisplayName string
}

// Targets are the supported MCP hosts in stable order.
var Targets = []Target{
	{Name: "antigravity", ProjectRel: ".agents/mcp_config.json", GlobalRels: []string{".gemini/antigravity/mcp_config.json"}, DisplayName: "Antigravity Desktop"},
	{Name: "agy", ProjectRel: ".agents/mcp_config.json", GlobalRels: []string{".gemini/antigravity-cli/mcp_config.json"}, DisplayName: "Antigravity CLI (agy)"},
	{Name: "claude", ProjectRel: ".mcp.json", GlobalRels: []string{".claude.json"}, DisplayName: "Claude Code"},
	{Name: "cursor", ProjectRel: ".cursor/mcp.json", GlobalRels: []string{".cursor/mcp.json"}, DisplayName: "Cursor"},
}

// TargetNames returns the supported target names.
func TargetNames() []string {
	out := make([]string, 0, len(Targets))
	for _, t := range Targets {
		out = append(out, t.Name)
	}
	return out
}

func findTarget(name string) (Target, error) {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, t := range Targets {
		if t.Name == n {
			return t, nil
		}
	}
	return Target{}, fmt.Errorf("unknown target %q (valid: antigravity, agy, claude, cursor, all)", name)
}

// ResolveTargetPath returns the config file path for target.
func ResolveTargetPath(target, repoRoot string, global bool) (string, error) {
	t, err := findTarget(target)
	if err != nil {
		return "", err
	}
	absRepo, err := filepath.Abs(repoRoot)
	if err != nil {
		return "", err
	}
	if global {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, filepath.FromSlash(t.GlobalRels[0])), nil
	}
	return filepath.Join(absRepo, filepath.FromSlash(t.ProjectRel)), nil
}

// CommandPath returns the absolute path of the running cos binary (or "cos").
func CommandPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "cos"
	}
	abs, err := filepath.Abs(exe)
	if err != nil {
		return "cos"
	}
	return abs
}

// ServerEntry builds the mcpServers.cos entry for repoRoot.
func ServerEntry(repoRoot string) (map[string]any, error) {
	absRepo, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"command": CommandPath(),
		"args":    []string{"mcp", "--repo", absRepo},
	}, nil
}

// GlobalServerEntry builds the repo-agnostic mcpServers.cos entry.
// Without --repo, `cos mcp` auto-detects .cos/ from the active workspace.
func GlobalServerEntry() map[string]any {
	return map[string]any{
		"command": CommandPath(),
		"args":    []string{"mcp"},
	}
}

// ConfigSnippet returns the exact JSON block for one host config.
func ConfigSnippet(repoRoot string) (string, error) {
	entry, err := ServerEntry(repoRoot)
	if err != nil {
		return "", err
	}
	root := map[string]any{"mcpServers": map[string]any{"cos": entry}}
	b, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b) + "\n", nil
}

// InstallConfig safely merges the cos server entry into target's config file.
// Existing keys and other servers are preserved. Malformed JSON returns an
// error and is never overwritten. Returns the path that was written.
func InstallConfig(target, repoRoot string, global bool) (string, error) {
	path, err := ResolveTargetPath(target, repoRoot, global)
	if err != nil {
		return "", err
	}
	var entry map[string]any
	if global {
		entry = GlobalServerEntry()
	} else {
		entry, err = ServerEntry(repoRoot)
		if err != nil {
			return "", err
		}
	}

	root := map[string]any{}
	raw, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return "", err
		}
	} else if strings.TrimSpace(string(raw)) != "" {
		if err := json.Unmarshal(raw, &root); err != nil {
			return "", fmt.Errorf("invalid JSON in %s (not overwritten): %w", path, err)
		}
		if root == nil {
			return "", fmt.Errorf("invalid JSON in %s (not overwritten): expected an object", path)
		}
	}

	servers := map[string]any{}
	if existing, ok := root["mcpServers"]; ok && existing != nil {
		m, ok := existing.(map[string]any)
		if !ok {
			return "", fmt.Errorf("invalid JSON in %s (not overwritten): mcpServers is not an object", path)
		}
		servers = m
	}
	servers["cos"] = entry
	root["mcpServers"] = servers

	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return "", err
	}
	out = append(out, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := writeFileAtomic(path, out); err != nil {
		return "", err
	}
	return path, nil
}

// RemoveConfig safely removes only the mcpServers.cos entry from target's
// config file, preserving all other keys and servers. Returns (path, changed, err).
func RemoveConfig(target, repoRoot string, global bool) (string, bool, error) {
	path, err := ResolveTargetPath(target, repoRoot, global)
	if err != nil {
		return "", false, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return path, false, nil
		}
		return path, false, err
	}
	if strings.TrimSpace(string(raw)) == "" {
		return path, false, nil
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return path, false, fmt.Errorf("invalid JSON in %s (not modified): %w", path, err)
	}
	servers, ok := root["mcpServers"].(map[string]any)
	if !ok {
		return path, false, nil
	}
	if _, exists := servers["cos"]; !exists {
		return path, false, nil
	}
	delete(servers, "cos")
	root["mcpServers"] = servers
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return path, false, err
	}
	out = append(out, '\n')
	if err := writeFileAtomic(path, out); err != nil {
		return path, false, err
	}
	return path, true, nil
}

// configHasCos reports whether path is valid JSON with an mcpServers.cos entry.
func configHasCos(path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return false
	}
	servers, ok := root["mcpServers"].(map[string]any)
	if !ok {
		return false
	}
	_, ok = servers["cos"]
	return ok
}

// InstalledPaths maps each detected target to the config file that contains cos.
func InstalledPaths(repoRoot string) map[string]string {
	absRepo, err := filepath.Abs(repoRoot)
	if err != nil {
		absRepo = repoRoot
	}
	home, _ := os.UserHomeDir()
	out := map[string]string{}
	for _, t := range Targets {
		candidates := []string{filepath.Join(absRepo, filepath.FromSlash(t.ProjectRel))}
		if home != "" {
			for _, rel := range t.GlobalRels {
				candidates = append(candidates, filepath.Join(home, filepath.FromSlash(rel)))
			}
		}
		for _, c := range candidates {
			if configHasCos(c) {
				out[t.Name] = c
				break
			}
		}
	}
	return out
}

// DetectInstalled returns the target names whose config file already contains
// the cos server entry (project or global).
func DetectInstalled(repoRoot string) []string {
	installed := InstalledPaths(repoRoot)
	var out []string
	for _, t := range Targets {
		if _, ok := installed[t.Name]; ok {
			out = append(out, t.Name)
		}
	}
	return out
}

// TargetQuery resolves "all" or a single target name into a list of names.
func TargetQuery(target string) ([]string, error) {
	n := strings.ToLower(strings.TrimSpace(target))
	if n == "" || n == "all" {
		return TargetNames(), nil
	}
	if _, err := findTarget(n); err != nil {
		return nil, err
	}
	return []string{n}, nil
}
