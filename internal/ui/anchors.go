package ui

import "strings"

// ExtractAnchors pulls headings/code/terms from markdown.
func ExtractAnchors(markdown string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(markdown, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "# ") {
			t := strings.TrimLeft(line, "# ")
			t = strings.TrimSpace(t)
			if t != "" && !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	// inline code
	for {
		i := strings.Index(markdown, "`")
		if i < 0 {
			break
		}
		rest := markdown[i+1:]
		j := strings.Index(rest, "`")
		if j < 0 {
			break
		}
		code := rest[:j]
		if code != "" && !strings.Contains(code, " ") && !seen[code] {
			seen[code] = true
			out = append(out, code)
		}
		markdown = rest[j+1:]
	}
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}
