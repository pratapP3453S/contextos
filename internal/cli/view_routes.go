package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// ViewAPIEndpoint is one backend route definition or frontend HTTP call.
type ViewAPIEndpoint struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Norm   string `json:"norm"`
	File   string `json:"file"`
	Line   int    `json:"line"`
}

// ViewAPILink connects a normalized HTTP route between backend handlers and frontend callers.
type ViewAPILink struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Back    []ViewAPIEndpoint `json:"back,omitempty"`
	Front   []ViewAPIEndpoint `json:"front,omitempty"`
	Matched bool              `json:"matched"`
}

var (
	reNestCtrl   = regexp.MustCompile(`@Controller\(\s*['"\x60]([^'"\x60]*)['"\x60]\s*\)`)
	reNestRoute  = regexp.MustCompile(`@(Get|Post|Put|Patch|Delete)\(\s*(?:['"\x60]([^'"\x60]*)['"\x60])?\s*\)`)
	reExpress    = regexp.MustCompile(`\b(?:app|router|r|api|mux)\.(get|post|put|patch|delete|GET|POST|PUT|PATCH|DELETE)\(\s*['"\x60](/[^'"\x60\s)]*)['"\x60]`)
	reGoHandle   = regexp.MustCompile(`HandleFunc\(\s*"(?:(GET|POST|PUT|PATCH|DELETE)\s+)?(/[^"\s]*)"`)
	rePyRoute    = regexp.MustCompile(`@(?:app|router|bp)\.(get|post|put|patch|delete|route)\(\s*['"](/[^'"\s)]*)['"]`)
	reFetchCall  = regexp.MustCompile(`\bfetch\(\s*['"\x60]((?:https?://[^'"\x60/]+)?/[^'"\x60\s)]*)['"\x60]`)
	reAxiosCall  = regexp.MustCompile(`\b(?:axios|http|api|client)\.(get|post|put|patch|delete)\(\s*['"\x60]((?:https?://[^'"\x60/]+)?/[^'"\x60\s)]*)['"\x60]`)
	reParamBrack = regexp.MustCompile(`\$\{[^}]+\}|\{[^}]+\}|<[A-Za-z0-9_:]+>|:[A-Za-z_][A-Za-z0-9_]*`)
)

func normalizeAPIPath(raw string) string {
	p := strings.TrimSpace(raw)
	if idx := strings.Index(p, "://"); idx >= 0 {
		rest := p[idx+3:]
		if slash := strings.IndexByte(rest, '/'); slash >= 0 {
			p = rest[slash:]
		} else {
			p = "/"
		}
	}
	if q := strings.IndexByte(p, '?'); q >= 0 {
		p = p[:q]
	}
	if h := strings.IndexByte(p, '#'); h >= 0 {
		p = p[:h]
	}
	p = reParamBrack.ReplaceAllString(p, ":param")
	for strings.Contains(p, "//") {
		p = strings.ReplaceAll(p, "//", "/")
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	return p
}

func joinRoutePath(prefix, sub string) string {
	if prefix == "" {
		if sub == "" {
			return "/"
		}
		return normalizeAPIPath(sub)
	}
	if sub == "" {
		return normalizeAPIPath(prefix)
	}
	return normalizeAPIPath("/" + strings.Trim(prefix, "/") + "/" + strings.Trim(sub, "/"))
}

func loadViewAPILinks(repo string, files []string) ([]ViewAPILink, string) {
	var backs, fronts []ViewAPIEndpoint
	scanned := 0
	for _, rel := range files {
		if scanned >= 400 {
			break
		}
		ext := strings.ToLower(filepath.Ext(rel))
		switch ext {
		case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".go", ".py":
		default:
			continue
		}
		low := strings.ToLower(rel)
		if strings.Contains(low, "_test.go") || strings.Contains(low, ".spec.") || strings.Contains(low, ".test.") {
			continue
		}
		scanned++
		raw, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(rel)))
		if err != nil || len(raw) > 512*1024 {
			continue
		}
		text := string(raw)
		if !strings.Contains(text, "/") {
			continue
		}
		lines := strings.Split(text, "\n")

		// Detect NestJS class-level @Controller('prefix') if present.
		nestPrefix := ""
		if ext == ".ts" || ext == ".js" {
			if cm := reNestCtrl.FindStringSubmatch(text); len(cm) > 1 {
				nestPrefix = cm[1]
			}
		}

		for i, ln := range lines {
			lineNo := i + 1
			if strings.Contains(ln, "@") && (ext == ".ts" || ext == ".js") {
				for _, m := range reNestRoute.FindAllStringSubmatch(ln, -1) {
					sub := ""
					if len(m) > 2 {
						sub = m[2]
					}
					full := joinRoutePath(nestPrefix, sub)
					backs = append(backs, ViewAPIEndpoint{
						Method: strings.ToUpper(m[1]), Path: full, Norm: normalizeAPIPath(full), File: rel, Line: lineNo,
					})
				}
			}
			if ext == ".ts" || ext == ".js" || ext == ".mjs" || ext == ".go" {
				for _, m := range reExpress.FindAllStringSubmatch(ln, -1) {
					full := normalizeAPIPath(m[2])
					backs = append(backs, ViewAPIEndpoint{
						Method: strings.ToUpper(m[1]), Path: full, Norm: full, File: rel, Line: lineNo,
					})
				}
			}
			if ext == ".go" {
				for _, m := range reGoHandle.FindAllStringSubmatch(ln, -1) {
					method := strings.ToUpper(m[1])
					if method == "" {
						method = "ANY"
					}
					full := normalizeAPIPath(m[2])
					backs = append(backs, ViewAPIEndpoint{
						Method: method, Path: full, Norm: full, File: rel, Line: lineNo,
					})
				}
			}
			if ext == ".py" {
				for _, m := range rePyRoute.FindAllStringSubmatch(ln, -1) {
					method := strings.ToUpper(m[1])
					if method == "ROUTE" {
						method = "ANY"
					}
					full := normalizeAPIPath(m[2])
					backs = append(backs, ViewAPIEndpoint{
						Method: method, Path: full, Norm: full, File: rel, Line: lineNo,
					})
				}
			}
			if ext == ".ts" || ext == ".tsx" || ext == ".js" || ext == ".jsx" || ext == ".mjs" || ext == ".cjs" {
				for _, m := range reFetchCall.FindAllStringSubmatch(ln, -1) {
					full := normalizeAPIPath(m[1])
					if strings.HasPrefix(full, "/_next") || strings.HasPrefix(full, "/static") {
						continue
					}
					fronts = append(fronts, ViewAPIEndpoint{
						Method: "ANY", Path: full, Norm: full, File: rel, Line: lineNo,
					})
				}
				for _, m := range reAxiosCall.FindAllStringSubmatch(ln, -1) {
					full := normalizeAPIPath(m[2])
					fronts = append(fronts, ViewAPIEndpoint{
						Method: strings.ToUpper(m[1]), Path: full, Norm: full, File: rel, Line: lineNo,
					})
				}
			}
		}
	}

	if len(backs) == 0 && len(fronts) == 0 {
		return nil, ""
	}

	byNorm := map[string]*ViewAPILink{}
	getLink := func(norm, method string) *ViewAPILink {
		if l, ok := byNorm[norm]; ok {
			if l.Method == "ANY" && method != "ANY" {
				l.Method = method
			}
			return l
		}
		l := &ViewAPILink{Method: method, Path: norm}
		byNorm[norm] = l
		return l
	}

	for _, b := range backs {
		l := getLink(b.Norm, b.Method)
		l.Back = append(l.Back, b)
	}
	for _, f := range fronts {
		// Exact match first, then prefix-aware suffix match (e.g. /api/v1/orders vs /orders).
		targetKey := f.Norm
		if _, ok := byNorm[targetKey]; !ok {
			for k := range byNorm {
				if len(k) > 1 && (strings.HasSuffix(f.Norm, k) || strings.HasSuffix(k, f.Norm)) {
					targetKey = k
					break
				}
			}
		}
		l := getLink(targetKey, f.Method)
		l.Front = append(l.Front, f)
	}

	var links []ViewAPILink
	for _, l := range byNorm {
		l.Matched = len(l.Back) > 0 && len(l.Front) > 0
		links = append(links, *l)
	}
	sort.Slice(links, func(i, j int) bool {
		if links[i].Matched != links[j].Matched {
			return links[i].Matched
		}
		return links[i].Path < links[j].Path
	})
	if len(links) > 60 {
		links = links[:60]
	}
	return links, buildMermaidAPILinks(links)
}

func buildMermaidAPILinks(links []ViewAPILink) string {
	var sb strings.Builder
	sb.WriteString("flowchart LR\n")
	added := 0
	for i, l := range links {
		if !l.Matched && added >= 15 {
			continue
		}
		rid := fmt.Sprintf("r%d", i)
		lbl := strings.ReplaceAll(l.Method+" "+l.Path, `"`, "'")
		sb.WriteString(fmt.Sprintf("  %s([\"%s\"])\n", rid, lbl))
		for fi, f := range l.Front {
			if fi >= 2 {
				break
			}
			fid := fmt.Sprintf("f%d_%d", i, fi)
			sb.WriteString(fmt.Sprintf("  %s[\"%s\"] --> %s\n", fid, filepath.Base(f.File), rid))
		}
		for bi, b := range l.Back {
			if bi >= 2 {
				break
			}
			bid := fmt.Sprintf("b%d_%d", i, bi)
			sb.WriteString(fmt.Sprintf("  %s --> %s[\"%s\"]\n", rid, bid, filepath.Base(b.File)))
		}
		added++
		if added >= 25 {
			break
		}
	}
	return sb.String()
}
