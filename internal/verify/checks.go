package verify

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/pratapP3453S/contextos/internal/parser"
)

// CheckIssue is one verification problem.
type CheckIssue struct {
	Gate    string `json:"gate"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Message string `json:"message"`
}

// Report is the result of all patch checks.
type Report struct {
	Passed bool         `json:"passed"`
	Issues []CheckIssue `json:"issues"`
}

// CheckOptions configures optional checks.
type CheckOptions struct {
	RunTypecheck bool
	TypeChecker  map[string]string
}

// CheckPatch runs syntax, local import, optional typecheck and doc link gates.
func CheckPatch(ctx context.Context, repoRoot string, patches []FilePatch, files map[string][]byte, opts CheckOptions) Report {
	if ctx == nil {
		ctx = context.Background()
	}
	report := Report{Passed: true, Issues: []CheckIssue{}}
	add := func(gate, file string, line int, msg string) {
		report.Passed = false
		report.Issues = append(report.Issues, CheckIssue{Gate: gate, File: file, Line: line, Message: msg})
	}

	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	// Gate 1: syntax for all supported Tree-sitter languages.
	for _, p := range paths {
		lang := parser.DetectLanguage(p)
		if lang == "" || lang == "md" {
			continue
		}
		line, hasErr, err := parser.SyntaxErrorLine(lang, files[p])
		if err != nil {
			add("syntax", p, 0, err.Error())
			continue
		}
		if hasErr {
			if line == 0 {
				line = 1
			}
			add("syntax", p, line, fmt.Sprintf("syntax error near line %d", line))
		}
	}

	// Gate 2: local imports only (relative, or Go module-path imports).
	modulePath := readGoModulePath(repoRoot)
	for _, p := range paths {
		lang := parser.DetectLanguage(p)
		specs := localImports(lang, p, files[p], modulePath)
		for _, sp := range specs {
			if !localTargetExists(repoRoot, p, sp.spec, files) {
				add("import", p, sp.line, fmt.Sprintf("missing local import %q", sp.spec))
			}
		}
	}

	// Gate 3: optional real type checkers.
	if opts.RunTypecheck && len(opts.TypeChecker) > 0 {
		byLang := map[string][]string{}
		for _, p := range paths {
			lang := parser.DetectLanguage(p)
			if _, ok := opts.TypeChecker[lang]; ok {
				byLang[lang] = append(byLang[lang], p)
			}
		}
		langs := make([]string, 0, len(byLang))
		for l := range byLang {
			langs = append(langs, l)
		}
		sort.Strings(langs)
		for _, lang := range langs {
			issues := runTypecheck(ctx, repoRoot, opts.TypeChecker[lang], files, lang)
			for _, msg := range issues {
				add("typecheck", byLang[lang][0], 0, msg)
			}
		}
	}

	// Gate 4: Markdown relative links.
	linkRe := regexp.MustCompile(`\[[^\]]*\]\(([^)]+)\)`)
	for _, p := range paths {
		if !strings.HasSuffix(strings.ToLower(p), ".md") {
			continue
		}
		lines := strings.Split(string(files[p]), "\n")
		for i, line := range lines {
			for _, m := range linkRe.FindAllStringSubmatch(line, -1) {
				target := strings.TrimSpace(m[1])
				if target == "" || strings.HasPrefix(target, "#") {
					continue
				}
				lower := strings.ToLower(target)
				if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "mailto:") {
					continue
				}
				if idx := strings.IndexByte(target, '#'); idx >= 0 {
					target = target[:idx]
				}
				target = strings.TrimSpace(target)
				if target == "" {
					continue
				}
				cand := path.Clean(path.Join(path.Dir(p), target))
				if _, ok := files[cand]; ok {
					continue
				}
				if _, err := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(cand))); err != nil {
					add("doclink", p, i+1, fmt.Sprintf("broken doc link %q", target))
				}
			}
		}
	}

	return report
}

type importSpec struct {
	spec string
	line int
}

var jsImportRe = regexp.MustCompile(`(?:from\s+|import\s+|require\()\s*['"]([^'"]+)['"]`)
var cIncludeRe = regexp.MustCompile(`#include\s*"([^"]+)"`)
var rbRequireRelRe = regexp.MustCompile(`require_relative\s+['"]([^'"]+)['"]`)
var quotedRe = regexp.MustCompile(`"([^"]+)"`)

func localImports(lang, filePath string, src []byte, goModule string) []importSpec {
	lines := strings.Split(string(src), "\n")
	var out []importSpec
	switch lang {
	case "ts", "tsx", "js", "jsx":
		for i, line := range lines {
			for _, m := range jsImportRe.FindAllStringSubmatch(line, -1) {
				if strings.HasPrefix(m[1], "./") || strings.HasPrefix(m[1], "../") {
					out = append(out, importSpec{m[1], i + 1})
				}
			}
		}
	case "py":
		for i, line := range lines {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "from ") && strings.Contains(t, " import ") {
				spec := strings.TrimSpace(strings.TrimPrefix(t, "from "))
				spec = spec[:strings.Index(spec, " import ")]
				if strings.HasPrefix(spec, ".") {
					out = append(out, importSpec{spec, i + 1})
				}
			}
		}
	case "c", "cpp":
		for i, line := range lines {
			for _, m := range cIncludeRe.FindAllStringSubmatch(line, -1) {
				out = append(out, importSpec{m[1], i + 1})
			}
		}
	case "rb":
		for i, line := range lines {
			for _, m := range rbRequireRelRe.FindAllStringSubmatch(line, -1) {
				out = append(out, importSpec{m[1], i + 1})
			}
		}
	case "go":
		if goModule == "" {
			return nil
		}
		inImport := false
		for i, line := range lines {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "import (") {
				inImport = true
			}
			check := inImport || strings.HasPrefix(t, "import ")
			if check {
				for _, m := range quotedRe.FindAllStringSubmatch(line, -1) {
					if m[1] == goModule || strings.HasPrefix(m[1], goModule+"/") {
						out = append(out, importSpec{m[1], i + 1})
					}
				}
			}
			if inImport && t == ")" {
				inImport = false
			}
		}
	}
	return out
}

func readGoModulePath(repoRoot string) string {
	b, err := os.ReadFile(filepath.Join(repoRoot, "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(t, "module "))
		}
	}
	return ""
}

var localExts = []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".py", ".rb", ".php", ".c", ".h", ".cpp", ".hpp", ".go", ".java", ".kt", ".cs", ".rs"}

func localTargetExists(repoRoot, fromFile, spec string, files map[string][]byte) bool {
	dir := path.Dir(fromFile)
	var base string
	if strings.HasPrefix(spec, ".") && !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
		// Python relative import: leading dots select parent directories.
		dots := 0
		for dots < len(spec) && spec[dots] == '.' {
			dots++
		}
		rest := strings.TrimPrefix(spec[dots:], ".")
		up := ""
		for i := 1; i < dots; i++ {
			up += "../"
		}
		base = path.Clean(path.Join(dir, up, strings.ReplaceAll(rest, ".", "/")))
	} else {
		base = path.Clean(path.Join(dir, spec))
	}
	if strings.HasPrefix(base, "../") || base == ".." {
		return true // outside repo; do not flag
	}
	exists := func(p string) bool {
		if _, ok := files[p]; ok {
			return true
		}
		if _, err := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(p))); err == nil {
			return true
		}
		return false
	}
	candidates := []string{base}
	for _, ext := range localExts {
		candidates = append(candidates, base+ext)
	}
	for _, idx := range []string{"index.ts", "index.tsx", "index.js", "index.jsx", "__init__.py"} {
		candidates = append(candidates, path.Join(base, idx))
	}
	for _, c := range candidates {
		if exists(c) {
			return true
		}
	}
	// Patched files created inside the target dir.
	prefix := base + "/"
	for p := range files {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

func runTypecheck(ctx context.Context, repoRoot, command string, files map[string][]byte, lang string) []string {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return nil
	}
	overlay, err := os.MkdirTemp("", "cos-typecheck-*")
	if err != nil {
		return []string{"could not create overlay: " + err.Error()}
	}
	defer os.RemoveAll(overlay)
	// Copy repo into overlay, skipping .git and .cos.
	_ = filepath.WalkDir(repoRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(repoRoot, p)
		if rerr != nil {
			return nil
		}
		base := d.Name()
		if d.IsDir() {
			if base == ".git" || base == ".cos" || base == "node_modules" || base == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if rel == "." {
			return nil
		}
		dst := filepath.Join(overlay, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil
		}
		data, rerr := os.ReadFile(p)
		if rerr == nil {
			_ = os.WriteFile(dst, data, 0o644)
		}
		return nil
	})
	// Overlay patched files.
	for rel, content := range files {
		if parser.DetectLanguage(rel) != lang {
			continue
		}
		dst := filepath.Join(overlay, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(dst), 0o755)
		_ = os.WriteFile(dst, content, 0o644)
	}
	cmd := exec.CommandContext(ctx, fields[0], fields[1:]...)
	cmd.Dir = overlay
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		if len(msg) > 1500 {
			msg = msg[:1500]
		}
		return []string{msg}
	}
	_ = io.Discard
	return nil
}
