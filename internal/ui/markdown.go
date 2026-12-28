package ui

import (
	"fmt"
	"strings"
	"sync"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/styles"
	"charm.land/lipgloss/v2"
)

// CodeBlock captures one raw fenced code block extracted from an assistant reply
// so /copy [n] and click-to-copy place clean source code on the clipboard.
type CodeBlock struct {
	ID   int
	Lang string
	File string
	Code string
}

var (
	mdCacheMu sync.Mutex
	mdCache   = map[int]*glamour.TermRenderer{}
)

func getMarkdownRenderer(wrap int) (*glamour.TermRenderer, error) {
	mdCacheMu.Lock()
	defer mdCacheMu.Unlock()
	if r, ok := mdCache[wrap]; ok {
		return r, nil
	}
	st := styles.DarkStyleConfig
	codeFG := "#5fe7ab"
	codeBG := "#12261e"
	blockFG := "#c9d6d0"
	st.Code.Color = &codeFG
	st.Code.BackgroundColor = &codeBG
	st.CodeBlock.Color = &blockFG
	r, err := glamour.NewTermRenderer(
		glamour.WithStyles(st),
		glamour.WithWordWrap(wrap),
	)
	if err != nil {
		return nil, err
	}
	if len(mdCache) > 12 {
		mdCache = map[int]*glamour.TermRenderer{}
	}
	mdCache[wrap] = r
	return r, nil
}

// RenderMarkdown renders Markdown using a cached glamour renderer and WebStorm-
// style IDE code blocks (preserving backwards compatibility).
func RenderMarkdown(md string, width int, color bool) string {
	out, _ := RenderMarkdownWithCode(md, width, color, 1)
	return out
}

// RenderMarkdownWithCode renders prose via glamour and wraps every fenced code
// block inside a sleek WebStorm/JetBrains-inspired IDE panel with line-number
// gutter, language tab, #N index, and clickable/command copy header.
func RenderMarkdownWithCode(md string, width int, color bool, startID int) (string, []CodeBlock) {
	if md == "" {
		return "", nil
	}
	if startID <= 0 {
		startID = 1
	}
	segs := splitMarkdownCodeFences(md)
	if !color {
		var blocks []CodeBlock
		id := startID
		for _, seg := range segs {
			if seg.isCode {
				blocks = append(blocks, CodeBlock{ID: id, Lang: seg.lang, File: seg.file, Code: seg.text})
				id++
			}
		}
		return md, blocks
	}

	w := LayoutWidth(width)
	wrap := w - 2
	if wrap < 24 {
		wrap = 24
	}
	renderer, err := getMarkdownRenderer(wrap)
	if err != nil {
		return md, nil
	}

	var parts []string
	var blocks []CodeBlock
	id := startID
	for _, seg := range segs {
		if !seg.isCode {
			if strings.TrimSpace(seg.text) == "" {
				continue
			}
			rendered, rerr := renderer.Render(seg.text)
			if rerr != nil {
				parts = append(parts, strings.TrimSpace(seg.text))
			} else {
				parts = append(parts, strings.TrimSpace(rendered))
			}
			continue
		}
		cb := CodeBlock{ID: id, Lang: seg.lang, File: seg.file, Code: seg.text}
		blocks = append(blocks, cb)
		parts = append(parts, renderIDECodeBlock(cb, wrap, renderer))
		id++
	}
	return strings.Join(parts, "\n\n"), blocks
}

type mdSegment struct {
	isCode bool
	lang   string
	file   string
	text   string
}

func splitMarkdownCodeFences(md string) []mdSegment {
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	var out []mdSegment
	var buf []string
	inCode := false
	lang := ""
	file := ""
	fence := ""
	flush := func(code bool) {
		if len(buf) == 0 {
			return
		}
		text := strings.Join(buf, "\n")
		f := file
		if code && f == "" {
			f = detectFileFromFirstComment(text)
		}
		out = append(out, mdSegment{isCode: code, lang: lang, file: f, text: text})
		buf = nil
	}
	for _, ln := range lines {
		trimmed := strings.TrimSpace(ln)
		if !inCode {
			if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
				flush(false)
				inCode = true
				fence = trimmed[:3]
				lang, file = parseFenceInfo(strings.TrimSpace(strings.TrimPrefix(trimmed, fence)))
				continue
			}
			buf = append(buf, ln)
		} else {
			if strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, string(fence[0])) == "" {
				flush(true)
				inCode = false
				lang = ""
				file = ""
				fence = ""
				continue
			}
			buf = append(buf, ln)
		}
	}
	flush(inCode)
	return out
}

func parseFenceInfo(info string) (lang, file string) {
	if info == "" {
		return "", ""
	}
	parts := strings.Fields(info)
	lang = parts[0]
	if colon := strings.IndexByte(lang, ':'); colon > 0 {
		file = strings.Trim(lang[colon+1:], `"'`)
		lang = lang[:colon]
	}
	for _, p := range parts[1:] {
		clean := strings.Trim(p, `"'`)
		if strings.HasPrefix(strings.ToLower(clean), "title=") {
			file = strings.Trim(clean[6:], `"'`)
			break
		}
		if strings.HasPrefix(strings.ToLower(clean), "file=") {
			file = strings.Trim(clean[5:], `"'`)
			break
		}
		if looksLikeRepoPath(clean) {
			file = clean
			break
		}
	}
	return lang, file
}

func detectFileFromFirstComment(code string) string {
	first := code
	if nl := strings.IndexByte(code, '\n'); nl >= 0 {
		first = code[:nl]
	}
	t := strings.TrimSpace(first)
	for _, pfx := range []string{"//", "#", "--"} {
		if strings.HasPrefix(t, pfx) {
			cand := strings.TrimSpace(strings.TrimPrefix(t, pfx))
			cand = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(cand, "file:"), "path:"))
			if looksLikeRepoPath(cand) && !strings.Contains(cand, " ") {
				return cand
			}
		}
	}
	return ""
}

func looksLikeRepoPath(s string) bool {
	if len(s) < 3 || len(s) > 120 || strings.Contains(s, "://") {
		return false
	}
	if !strings.Contains(s, ".") {
		return false
	}
	return strings.ContainsAny(s, "/\\") || isSourceFileExt(strings.ToLower(s))
}

func isSourceFileExt(lower string) bool {
	for _, ext := range []string{".go", ".ts", ".tsx", ".js", ".jsx", ".py", ".rs", ".java", ".kt", ".md", ".json", ".toml", ".yaml", ".yml", ".sql"} {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

func renderIDECodeBlock(cb CodeBlock, width int, renderer *glamour.TermRenderer) string {
	boxW := width
	if boxW < 34 {
		boxW = 34
	}
	innerW := boxW - 2 // rounded left/right borders

	langLabel := cb.Lang
	if langLabel == "" {
		langLabel = "code"
	}
	rawLines := strings.Split(strings.TrimRight(cb.Code, "\n"), "\n")
	numW := len(fmt.Sprintf("%d", len(rawLines)))
	if numW < 2 {
		numW = 2
	}
	gutterW := numW + 3 // " " + digits + " │"

	// Syntax highlight the code body through glamour, trimming extra empty lines.
	highlighted := rawLines
	maxCodeW := maxInt(innerW-gutterW-2, 10)
	codeRenderer := renderer
	if r2, err := getMarkdownRenderer(maxCodeW); err == nil {
		codeRenderer = r2
	}
	if codeRenderer != nil {
		fenced := "```" + cb.Lang + "\n" + strings.TrimRight(cb.Code, "\n") + "\n```"
		if out, err := codeRenderer.Render(fenced); err == nil {
			var clean []string
			for _, ln := range strings.Split(strings.Trim(out, "\n"), "\n") {
				clean = append(clean, strings.TrimPrefix(ln, "  "))
			}
			for len(clean) > 0 && strings.TrimSpace(stripANSI(clean[0])) == "" {
				clean = clean[1:]
			}
			for len(clean) > 0 && strings.TrimSpace(stripANSI(clean[len(clean)-1])) == "" {
				clean = clean[:len(clean)-1]
			}
			if len(clean) >= len(rawLines) {
				highlighted = clean
			}
		}
	}

	const darkCodeHex = "#0a1511"
	const darkCodeBGSeq = "\x1b[48;2;10;21;17m"
	darkBG := lipgloss.Color(darkCodeHex)
	borderSt := lipgloss.NewStyle().Foreground(lipgloss.Color("#1f332b")).Background(darkBG)
	gutterSt := lipgloss.NewStyle().Foreground(lipgloss.Color("#4d6058")).Background(darkBG)
	codeFillSt := lipgloss.NewStyle().Background(darkBG)
	tabSt := lipgloss.NewStyle().Foreground(lipgloss.Color("#23e08a")).Background(lipgloss.Color("#123326")).Bold(true)
	fileSt := lipgloss.NewStyle().Foreground(lipgloss.Color("#c9d6d0")).Background(darkBG)
	idSt := lipgloss.NewStyle().Foreground(lipgloss.Color("#7d9188")).Background(darkBG)
	copySt := lipgloss.NewStyle().Foreground(lipgloss.Color("#d1fae5")).Background(lipgloss.Color("#16251f"))
	ruleSt := lipgloss.NewStyle().Foreground(lipgloss.Color("#182a22")).Background(darkBG)
	footSt := lipgloss.NewStyle().Foreground(lipgloss.Color("#5f746b")).Background(darkBG)

	// Top IDE header tab bar: ╭─ [ ts ]  libs/auth/bcrypt.ts ───── #1 [ ⧉ copy #1 ] ─╮
	leftHdr := ruleSt.Render("─ ") + tabSt.Render(" "+langLabel+" ")
	rightHdr := idSt.Render(fmt.Sprintf("#%d ", cb.ID)) + copySt.Render(fmt.Sprintf(" ⧉ copy #%d ", cb.ID)) + ruleSt.Render(" ─")
	if cb.File != "" {
		maxFile := maxInt(innerW-lipgloss.Width(leftHdr)-lipgloss.Width(rightHdr)-4, 8)
		leftHdr += fileSt.Render("  " + truncate(cb.File, maxFile) + " ")
	}
	hdrGap := maxInt(innerW-lipgloss.Width(leftHdr)-lipgloss.Width(rightHdr), 1)
	top := borderSt.Render("╭") + leftHdr + ruleSt.Render(strings.Repeat("─", hdrGap)) + rightHdr + borderSt.Render("╮")

	rows := make([]string, 0, len(highlighted)+3)
	rows = append(rows, top)
	for i, ln := range highlighted {
		num := fmt.Sprintf("%*d", numW, i+1)
		gutter := gutterSt.Render(" " + num + " │")
		codeLn := ln
		if lipgloss.Width(codeLn) > maxCodeW {
			codeLn = truncate(stripANSI(codeLn), maxCodeW)
		}
		used := gutterW + 1 + lipgloss.Width(codeLn)
		pad := maxInt(innerW-used, 0)
		codeLn = darkCodeBGSeq + strings.ReplaceAll(strings.ReplaceAll(codeLn, "\x1b[0m", "\x1b[0m"+darkCodeBGSeq), "\x1b[m", "\x1b[m"+darkCodeBGSeq)
		rows = append(rows, borderSt.Render("│")+gutter+codeFillSt.Render(" ")+codeLn+codeFillSt.Render(strings.Repeat(" ", pad))+borderSt.Render("│"))
	}

	// Bottom IDE status bar: ╰──────────────── 12 lines · /copy 1 ─╯
	meta := footSt.Render(fmt.Sprintf(" %d lines · %dB · /copy %d ", len(rawLines), len(cb.Code), cb.ID))
	footGap := maxInt(innerW-lipgloss.Width(meta)-1, 0)
	bottom := borderSt.Render("╰") + ruleSt.Render(strings.Repeat("─", footGap)) + meta + ruleSt.Render("─") + borderSt.Render("╯")
	rows = append(rows, bottom)
	return strings.Join(rows, "\n")
}
