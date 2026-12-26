package parser

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// WorkspaceInfo records a detected project root/sub-package (supports monorepos).
type WorkspaceInfo struct {
	Path       string   `json:"path"`
	Frameworks []string `json:"frameworks"`
}

// ArchProfile describes detected architecture pattern(s), nested workspaces,
// and what responsibility lives in each directory.
type ArchProfile struct {
	Patterns   []string          `json:"patterns"`
	Workspaces []WorkspaceInfo   `json:"workspaces"`
	RoleMap    map[string]string `json:"role_map"`
}

// DetectArchitecture inspects repoRoot up to depth 2 for workspaces, frameworks,
// architecture patterns (monorepo, ddd, clean-architecture, layered-mvc,
// feature-modules, go-standard-layout) and directory roles.
func DetectArchitecture(repoRoot string, filePaths []string) ArchProfile {
	workspaces := DetectWorkspaces(repoRoot)
	roleMap := BuildRoleMap(filePaths)
	patterns := map[string]bool{}

	dirs := collectDirs(filePaths)
	hasSeg := func(names ...string) bool {
		for _, d := range dirs {
			for _, seg := range strings.Split(strings.ToLower(d), "/") {
				for _, want := range names {
					if seg == want {
						return true
					}
				}
			}
		}
		return false
	}

	// Monorepo check: workspace manifest or 2+ nested manifests / top-level app dirs.
	for _, marker := range []string{"pnpm-workspace.yaml", "turbo.json", "nx.json", "lerna.json", "go.work"} {
		if _, err := os.Stat(filepath.Join(repoRoot, marker)); err == nil {
			patterns["monorepo"] = true
		}
	}
	nestedCount := 0
	for _, ws := range workspaces {
		if ws.Path != "." {
			nestedCount++
		}
	}
	if nestedCount >= 2 || (hasSeg("backend") && hasSeg("frontend")) || hasSeg("apps") && hasSeg("packages") {
		patterns["monorepo"] = true
	}

	// DDD / Clean Architecture checks.
	if hasSeg("domain") && (hasSeg("application") || hasSeg("infrastructure")) {
		patterns["ddd"] = true
	}
	if hasSeg("entities") && (hasSeg("usecases") || hasSeg("use-cases") || hasSeg("adapters")) {
		patterns["clean-architecture"] = true
	}

	// Layered MVC check.
	mvcHits := 0
	for _, group := range [][]string{{"controllers", "controller", "handlers"}, {"services", "service"}, {"models", "entities"}, {"repositories", "repository", "repos"}} {
		if hasSeg(group...) {
			mvcHits++
		}
	}
	if mvcHits >= 2 {
		patterns["layered-mvc"] = true
	}

	// Feature modules check.
	modDirs := map[string]bool{}
	for _, d := range dirs {
		parts := strings.Split(strings.ToLower(d), "/")
		for i := 0; i < len(parts)-1; i++ {
			if parts[i] == "modules" || parts[i] == "features" {
				modDirs[parts[i+1]] = true
			}
		}
	}
	if len(modDirs) >= 2 {
		patterns["feature-modules"] = true
	}

	// Go standard layout check.
	if hasSeg("cmd") && hasSeg("internal") {
		patterns["go-standard-layout"] = true
	}

	patList := make([]string, 0, len(patterns))
	for p := range patterns {
		patList = append(patList, p)
	}
	sort.Strings(patList)
	if len(patList) == 0 {
		patList = []string{"standard"}
	}

	return ArchProfile{
		Patterns:   patList,
		Workspaces: workspaces,
		RoleMap:    roleMap,
	}
}

// DetectWorkspaces runs DetectFrameworks at repoRoot and up to depth 2 sub-folders
// so monorepos (e.g. backend/ + frontend/) are detected cleanly.
func DetectWorkspaces(repoRoot string) []WorkspaceInfo {
	seen := map[string]bool{}
	var out []WorkspaceInfo
	check := func(rel string) {
		if seen[rel] {
			return
		}
		abs := repoRoot
		if rel != "." {
			abs = filepath.Join(repoRoot, filepath.FromSlash(rel))
		}
		fws := DetectFrameworks(abs)
		if len(fws) > 0 || (rel != "." && hasManifest(abs)) {
			seen[rel] = true
			if fws == nil {
				fws = []string{}
			}
			out = append(out, WorkspaceInfo{Path: rel, Frameworks: fws})
		}
	}
	check(".")
	skip := map[string]bool{".git": true, ".cos": true, "node_modules": true, "vendor": true, "dist": true, "build": true, ".venv": true, "target": true}
	lvl1, _ := os.ReadDir(repoRoot)
	for _, e1 := range lvl1 {
		if !e1.IsDir() || skip[e1.Name()] {
			continue
		}
		r1 := e1.Name()
		check(r1)
		lvl2, _ := os.ReadDir(filepath.Join(repoRoot, r1))
		for _, e2 := range lvl2 {
			if !e2.IsDir() || skip[e2.Name()] {
				continue
			}
			check(r1 + "/" + e2.Name())
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// BuildRoleMap labels each directory with its main responsibility.
func BuildRoleMap(filePaths []string) map[string]string {
	out := map[string]string{}
	for _, d := range collectDirs(filePaths) {
		out[d] = ClassifyDirRole(d)
	}
	return out
}

// ClassifyDirRole classifies a relative directory path into a concise role label.
func ClassifyDirRole(relDir string) string {
	lower := strings.ToLower(relDir)
	if lower == "." || lower == "" {
		return "root"
	}
	segs := strings.Split(lower, "/")
	for i := len(segs) - 1; i >= 0; i-- {
		switch segs[i] {
		case "cmd", "main", "bin":
			return "entrypoint"
		case "routes", "router", "controllers", "controller", "handlers", "handler", "api", "http", "rest", "graphql":
			return "api/routes"
		case "services", "service", "usecases", "use-cases", "application":
			return "service/usecase"
		case "domain", "entities", "models", "model", "schemas", "schema":
			return "domain/model"
		case "repositories", "repository", "repos", "store", "db", "database", "prisma", "migrations", "infrastructure":
			return "data/infra"
		case "workers", "worker", "jobs", "queues", "consumers", "cron":
			return "worker/jobs"
		case "components", "pages", "views", "ui", "screens", "frontend", "web":
			return "ui/frontend"
		case "tests", "test", "__tests__", "spec", "e2e":
			return "tests"
		case "config", "configs", "settings", "env":
			return "config"
		case "middleware", "guards", "interceptors", "filters":
			return "middleware"
		case "utils", "helpers", "lib", "common", "shared", "pkg":
			return "shared/util"
		case "context", "docs", "adr", "decisions", "memory":
			return "docs/memory"
		}
	}
	return "module"
}

func hasManifest(dir string) bool {
	for _, name := range []string{"go.mod", "package.json", "pyproject.toml", "requirements.txt", "pom.xml", "build.gradle", "build.gradle.kts", "Cargo.toml", "composer.json", "Gemfile"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

func collectDirs(filePaths []string) []string {
	seen := map[string]bool{}
	for _, p := range filePaths {
		dir := "."
		if i := strings.LastIndex(p, "/"); i >= 0 {
			dir = p[:i]
		}
		seen[dir] = true
	}
	out := make([]string, 0, len(seen))
	for d := range seen {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}
