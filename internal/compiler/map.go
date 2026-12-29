package compiler

import (
	"fmt"
	"sort"
	"strings"

	"github.com/pratapP3453S/contextos/internal/store"
)

// symbolMapEntry renders a compact, body-free symbol entry with clickable line range.
func symbolMapEntry(s store.SymbolTrieRow) (ref, text, shortSig string) {
	ref = fmt.Sprintf("%s:%d", s.FilePath, s.StartLine)
	if s.EndLine > s.StartLine {
		ref = fmt.Sprintf("%s:%d-%d", s.FilePath, s.StartLine, s.EndLine)
	}
	shortSig = oneLineMapText(s.Signature, 160)
	if shortSig == "" {
		shortSig = strings.TrimSpace(s.Kind + " " + s.QualifiedName)
	}
	text = shortSig
	if doc := firstLineMapText(s.Docstring, 120); doc != "" {
		text = shortSig + "\n// " + doc
	}
	return ref, text, shortSig
}

// fileMapDigest lists a file's indexed symbols with their line numbers (a table
// of contents for the file) instead of the file's raw body.
func fileMapDigest(rows []store.SymbolTrieRow, fileID int64, maxLines int) string {
	var fileRows []store.SymbolTrieRow
	for _, r := range rows {
		if r.FileID == fileID {
			fileRows = append(fileRows, r)
		}
	}
	if len(fileRows) == 0 {
		return ""
	}
	sort.SliceStable(fileRows, func(i, j int) bool {
		if fileRows[i].StartLine != fileRows[j].StartLine {
			return fileRows[i].StartLine < fileRows[j].StartLine
		}
		return fileRows[i].ID < fileRows[j].ID
	})
	shown := fileRows
	if maxLines > 0 && len(shown) > maxLines {
		shown = shown[:maxLines]
	}
	lines := make([]string, 0, len(shown)+1)
	for _, r := range shown {
		sig := oneLineMapText(r.Signature, 140)
		if sig == "" {
			sig = strings.TrimSpace(r.Kind + " " + r.QualifiedName)
		}
		lines = append(lines, fmt.Sprintf("- L%d: %s", r.StartLine, sig))
	}
	if len(shown) < len(fileRows) {
		lines = append(lines, fmt.Sprintf("- … (+%d more symbols; read file for rest)", len(fileRows)-len(shown)))
	}
	return strings.Join(lines, "\n")
}

func renderMapPrompt(query string, packed []PackedItem, grepHits []GrepHit) string {
	var sb strings.Builder
	writeTaskAndBriefing(&sb, query, packed)

	sb.WriteString("\n\n## Code Map (paths, line ranges, signatures — raw code not pre-packed)\n")
	sb.WriteString("Read only the listed files/line ranges you need with your own file tools. `anchor` = direct match; lower priorities are graph neighbors.\n")
	codeCount := 0
	for _, p := range packed {
		if p.Candidate.ItemKind == "memory_note" || p.Candidate.ItemKind == "briefing" {
			continue
		}
		codeCount++
		role := "related neighbor"
		if p.Candidate.Priority >= 100 {
			role = "anchor"
		} else if p.Candidate.Priority >= 75 {
			role = "direct neighbor"
		}
		fmt.Fprintf(&sb, "\n### %s (%s)\n%s\n", p.Candidate.DisplayRef, role, strings.TrimSpace(p.Text))
	}
	if codeCount == 0 {
		sb.WriteString("(no matching indexed code map entries — no unrelated files were added; refine with a symbol/file name, pass files=[...], or use cos_search/cos_wiki)\n")
	}

	if len(grepHits) > 0 {
		sb.WriteString("\n## Exact Text Matches (grep fallback)\n")
		for _, h := range grepHits {
			fmt.Fprintf(&sb, "- `%s:%d`: %s\n", h.Path, h.Line, h.Snippet)
		}
	}

	memCount := 0
	for _, p := range packed {
		if p.Candidate.ItemKind != "memory_note" {
			continue
		}
		if memCount == 0 {
			sb.WriteString("\n## Team Decisions\n")
		}
		memCount++
		fmt.Fprintf(&sb, "### %s\n%s\n\n", p.Candidate.DisplayRef, strings.TrimSpace(p.Text))
	}

	sb.WriteString("\n## Next Step\n")
	sb.WriteString("Open the listed paths/line ranges above with your file-read tools as needed (use cos_wiki for linked wiki pages, cos_blast_radius before editing shared code). Pass include_code=true to cos_context only if you cannot read files directly.\n")
	return sb.String()
}

func oneLineMapText(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if maxRunes > 0 && len(r) > maxRunes {
		return strings.TrimSpace(string(r[:maxRunes])) + "…"
	}
	return s
}

func firstLineMapText(s string, maxRunes int) string {
	for _, ln := range strings.Split(s, "\n") {
		ln = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(ln), "//"))
		if ln != "" {
			return oneLineMapText(ln, maxRunes)
		}
	}
	return ""
}
