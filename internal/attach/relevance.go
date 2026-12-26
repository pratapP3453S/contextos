package attach

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

const fullDocTokenLimit = 1500

// IsVideoExt reports whether ext is a video format skipped in v1.
func IsVideoExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".mp4", ".mov", ".mkv", ".webm", ".avi", ".m4v", ".wmv":
		return true
	default:
		return false
	}
}

// SelectRelevantExcerpts trims large text/DOCX attachments by ranking paragraph
// chunks against query keywords (local TF/BM25-style score). Small docs stay whole.
func SelectRelevantExcerpts(text, query string, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = fullDocTokenLimit * 4
	}
	if len(text) <= maxBytes {
		return text
	}
	chunks := splitChunks(text)
	if len(chunks) <= 1 {
		return text[:maxBytes] + "\n... [trimmed]"
	}
	kws := queryTokens(query)
	if len(kws) == 0 {
		return text[:maxBytes] + "\n... [trimmed]"
	}

	type scored struct {
		idx   int
		score float64
		text  string
	}
	df := map[string]int{}
	chunkLower := make([]string, len(chunks))
	for i, c := range chunks {
		cl := strings.ToLower(c)
		chunkLower[i] = cl
		for _, kw := range kws {
			if strings.Contains(cl, kw) {
				df[kw]++
			}
		}
	}
	list := make([]scored, 0, len(chunks))
	n := float64(len(chunks))
	for i, c := range chunks {
		cl := chunkLower[i]
		var sc float64
		for _, kw := range kws {
			cnt := strings.Count(cl, kw)
			if cnt == 0 {
				continue
			}
			idf := math.Log(1 + (n-float64(df[kw])+0.5)/(float64(df[kw])+0.5))
			sc += idf * float64(cnt) / (float64(cnt) + 1.5)
		}
		list = append(list, scored{idx: i, score: sc, text: c})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return list[i].idx < list[j].idx
	})

	var picked []scored
	used := 0
	for _, s := range list {
		if s.score == 0 && len(picked) > 0 {
			break
		}
		if used+len(s.text) > maxBytes && len(picked) > 0 {
			continue
		}
		picked = append(picked, s)
		used += len(s.text) + 2
		if used >= maxBytes {
			break
		}
	}
	// Restore original document reading order.
	sort.Slice(picked, func(i, j int) bool { return picked[i].idx < picked[j].idx })
	var sb strings.Builder
	for i, p := range picked {
		if i > 0 {
			sb.WriteString("\n\n...\n\n")
		}
		sb.WriteString(strings.TrimSpace(p.text))
	}
	if len(picked) < len(chunks) {
		fmt.Fprintf(&sb, "\n\n... [%d/%d matching sections sent]", len(picked), len(chunks))
	}
	return sb.String()
}

// FormatRelevantTextBlocks mirrors FormatTextBlocks using query-ranked excerpts.
func FormatRelevantTextBlocks(items []Attachment, query string) string {
	var sb strings.Builder
	for _, it := range items {
		if it.Text == "" {
			continue
		}
		body := SelectRelevantExcerpts(it.Text, query, fullDocTokenLimit*4)
		fmt.Fprintf(&sb, "\n### Attached: %s\n```\n%s\n```\n", it.Name, strings.TrimRight(body, "\n"))
	}
	return sb.String()
}

func splitChunks(text string) []string {
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	raw := strings.Split(norm, "\n\n")
	var out []string
	for _, r := range raw {
		t := strings.TrimSpace(r)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

func queryTokens(q string) []string {
	fields := strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_')
	})
	seen := map[string]bool{}
	var out []string
	for _, f := range fields {
		if len(f) < 3 || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}
