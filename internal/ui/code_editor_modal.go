package ui

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pratapP3453S/contextos/internal/verify"
)

// diffLine is one rendered row inside a unified diff view.
type diffLine struct {
	OldNo int
	NewNo int
	Kind  byte // ' ' | '+' | '-' | 'h' (hunk header)
	Text  string
}

// splitDiffRow pairs an original line and updated line for WebStorm-style split diff.
type splitDiffRow struct {
	OldNo   int
	OldKind byte
	OldText string
	NewNo   int
	NewKind byte
	NewText string
}

// EditorFile represents one changed file or fenced code snippet inside the IDE modal.
type EditorFile struct {
	Name    string
	Lang    string
	IsDiff  bool
	IsNew   bool
	IsDel   bool
	Added   int
	Removed int
	Raw     string
	Unified []diffLine
	Split   []splitDiffRow
}

type topTabHit struct {
	x1, x2 int
	idx    int
}

type editorTreeRow struct {
	isDir   bool
	dirPath string
	name    string
	depth   int
	fileIdx int
}

// editorHitMap records clickable screen regions inside CodeEditorModal (relative to modal body top-left).
type editorHitMap struct {
	fileX1   int
	fileX2   int
	fileRows map[int]int    // bodyY -> file index
	dirRows  map[int]string // bodyY -> folder path to toggle
	tabY     int
	topTabs  []topTabHit
	uniX1    int
	uniX2    int
	splitX1  int
	splitX2  int
	codeX1   int
	codeX2   int
}

// CodeEditorModal renders an IDE-like ~88%-screen modal with a big code/diff
// viewer on the left and a hierarchical folder explorer on the right.
type CodeEditorModal struct {
	Files         []EditorFile
	Selected      int
	FocusFiles    bool
	ViewMode      string // unified | split | code
	Scroll        int
	Live          bool
	HasPatch      bool
	PatchPassed   bool
	PatchSummary  string
	ReturnTo      string
	CollapsedDirs map[string]bool
}

// NewCodeEditorFromDiff builds an IDE modal from a unified diff (live or verified).
func NewCodeEditorFromDiff(diffText string, live, hasPatch, passed bool, summary, returnTo string) *CodeEditorModal {
	files := BuildEditorFilesFromDiff(diffText)
	mode := "unified"
	if len(files) > 0 && !files[0].IsDiff {
		mode = "code"
	}
	return &CodeEditorModal{
		Files:        files,
		FocusFiles:   len(files) > 1,
		ViewMode:     mode,
		Live:         live,
		HasPatch:     hasPatch,
		PatchPassed:  passed,
		PatchSummary: summary,
		ReturnTo:     returnTo,
	}
}

// NewCodeEditorFromBlocks builds an IDE modal for regular code snippets when no diff exists.
func NewCodeEditorFromBlocks(blocks []CodeBlock, live bool, returnTo string) *CodeEditorModal {
	files := BuildEditorFilesFromCodeBlocks(blocks)
	return &CodeEditorModal{
		Files:      files,
		FocusFiles: len(files) > 1,
		ViewMode:   "code",
		Live:       live,
		ReturnTo:   returnTo,
	}
}

// UpdateFromText refreshes files in place during live streaming without resetting scroll.
func (e *CodeEditorModal) UpdateFromText(raw string, fallbackBlocks []CodeBlock) {
	if diff := verify.ExtractDiffFromResponse(raw); diff != "" {
		if files := BuildEditorFilesFromDiff(diff); len(files) > 0 {
			e.Files = files
			if e.ViewMode == "" {
				e.ViewMode = "unified"
			}
			e.clampSelection()
			return
		}
	}
	if len(fallbackBlocks) == 0 {
		_, fallbackBlocks = RenderMarkdownWithCode(raw, 100, false, 1)
	}
	if len(fallbackBlocks) > 0 {
		e.Files = BuildEditorFilesFromCodeBlocks(fallbackBlocks)
		if !e.filesHaveDiff() {
			e.ViewMode = "code"
		}
		e.clampSelection()
	}
}

func (e *CodeEditorModal) filesHaveDiff() bool {
	for _, f := range e.Files {
		if f.IsDiff {
			return true
		}
	}
	return false
}

func (e *CodeEditorModal) clampSelection() {
	if len(e.Files) == 0 {
		e.Selected = 0
		e.Scroll = 0
		return
	}
	if e.Selected >= len(e.Files) {
		e.Selected = len(e.Files) - 1
	}
	if e.Selected < 0 {
		e.Selected = 0
	}
	if e.Scroll < 0 {
		e.Scroll = 0
	}
}

// ActiveFile returns the currently selected file, or nil if empty.
func (e *CodeEditorModal) ActiveFile() *EditorFile {
	if len(e.Files) == 0 {
		return nil
	}
	e.clampSelection()
	return &e.Files[e.Selected]
}

// ActiveCopyText returns clean raw code/diff text for the active file.
func (e *CodeEditorModal) ActiveCopyText() string {
	f := e.ActiveFile()
	if f == nil {
		return ""
	}
	return f.Raw
}

// BuildEditorFilesFromDiff parses unified diff text (with a forgiving live
// fallback when a streaming diff hasn't closed cleanly yet).
func BuildEditorFilesFromDiff(diffText string) []EditorFile {
	raw := strings.TrimRight(strings.ReplaceAll(diffText, "\r\n", "\n"), "\n")
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	patches, err := verify.ParseUnifiedDiff(raw + "\n")
	if err == nil && len(patches) > 0 {
		out := make([]EditorFile, 0, len(patches))
		for _, fp := range patches {
			name := fp.TargetPath()
			if name == "" {
				name = "patch.diff"
			}
			ef := EditorFile{
				Name:   filepath.ToSlash(name),
				Lang:   langFromFilename(name),
				IsDiff: true,
				IsNew:  fp.IsNew,
				IsDel:  fp.IsDeleted,
			}
			var rawLines []string
			var unified []diffLine
			for _, h := range fp.Hunks {
				hdr := fmt.Sprintf("@@ -%d,%d +%d,%d @@", h.OldStart, h.OldCount, h.NewStart, h.NewCount)
				unified = append(unified, diffLine{Kind: 'h', Text: hdr})
				rawLines = append(rawLines, hdr)
				oldNo := h.OldStart
				newNo := h.NewStart
				for _, ln := range h.Lines {
					rawLines = append(rawLines, ln)
					if len(ln) == 0 {
						unified = append(unified, diffLine{OldNo: oldNo, NewNo: newNo, Kind: ' ', Text: ""})
						oldNo++
						newNo++
						continue
					}
					switch ln[0] {
					case '+':
						ef.Added++
						unified = append(unified, diffLine{NewNo: newNo, Kind: '+', Text: ln[1:]})
						newNo++
					case '-':
						ef.Removed++
						unified = append(unified, diffLine{OldNo: oldNo, Kind: '-', Text: ln[1:]})
						oldNo++
					default:
						body := ln
						if ln[0] == ' ' {
							body = ln[1:]
						}
						unified = append(unified, diffLine{OldNo: oldNo, NewNo: newNo, Kind: ' ', Text: body})
						oldNo++
						newNo++
					}
				}
			}
			ef.Unified = unified
			ef.Split = buildSplitDiffRows(unified)
			ef.Raw = strings.Join(rawLines, "\n")
			out = append(out, ef)
		}
		return out
	}

	// Forgiving fallback for partial/in-progress streamed diffs.
	ef := EditorFile{Name: "live.diff", Lang: "diff", IsDiff: true, Raw: raw}
	oldNo, newNo := 1, 1
	for _, ln := range strings.Split(raw, "\n") {
		switch {
		case strings.HasPrefix(ln, "+++ "):
			p := strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(ln, "+++ ")), "b/")
			if p != "" && p != "/dev/null" {
				ef.Name = filepath.ToSlash(p)
				ef.Lang = langFromFilename(p)
			}
		case strings.HasPrefix(ln, "@@"):
			ef.Unified = append(ef.Unified, diffLine{Kind: 'h', Text: ln})
		case strings.HasPrefix(ln, "+"):
			ef.Added++
			ef.Unified = append(ef.Unified, diffLine{NewNo: newNo, Kind: '+', Text: ln[1:]})
			newNo++
		case strings.HasPrefix(ln, "-"):
			ef.Removed++
			ef.Unified = append(ef.Unified, diffLine{OldNo: oldNo, Kind: '-', Text: ln[1:]})
			oldNo++
		default:
			if strings.HasPrefix(ln, "--- ") || strings.HasPrefix(ln, "diff --git ") {
				continue
			}
			body := strings.TrimPrefix(ln, " ")
			ef.Unified = append(ef.Unified, diffLine{OldNo: oldNo, NewNo: newNo, Kind: ' ', Text: body})
			oldNo++
			newNo++
		}
	}
	ef.Split = buildSplitDiffRows(ef.Unified)
	return []EditorFile{ef}
}

var symbolNameRe = regexp.MustCompile(`(?m)^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?(?:abstract\s+)?(?:class|interface|type|function|func|def|struct|enum)\s+([A-Za-z_][A-Za-z0-9_]*)`)

func inferNameFromCode(code, ext string) string {
	if m := symbolNameRe.FindStringSubmatch(code); len(m) == 2 {
		return m[1] + "." + ext
	}
	return "code." + ext
}

// BuildEditorFilesFromCodeBlocks converts assistant fenced code blocks into IDE
// file tabs, grouping multiple blocks from the same file path together and
// avoiding generic "snippet-N" names when a real symbol/path can be inferred.
func BuildEditorFilesFromCodeBlocks(blocks []CodeBlock) []EditorFile {
	if len(blocks) == 0 {
		return nil
	}
	var out []EditorFile
	idxByName := map[string]int{}
	for _, b := range blocks {
		if b.Lang == "diff" || b.Lang == "patch" {
			if parsed := BuildEditorFilesFromDiff(b.Code); len(parsed) > 0 {
				out = append(out, parsed...)
				continue
			}
		}
		ext := extFromLang(b.Lang)
		name := strings.TrimSpace(b.File)
		if name == "" {
			name = inferNameFromCode(b.Code, ext)
		}
		if pos, exists := idxByName[name]; exists {
			out[pos].Raw = strings.TrimRight(out[pos].Raw, "\n") + "\n\n" + b.Code
			continue
		}
		idxByName[name] = len(out)
		out = append(out, EditorFile{
			Name: name,
			Lang: b.Lang,
			Raw:  b.Code,
		})
	}
	return out
}

// buildSplitDiffRows pairs consecutive '-' and '+' runs side-by-side (WebStorm diff style).
func buildSplitDiffRows(unified []diffLine) []splitDiffRow {
	var rows []splitDiffRow
	for i := 0; i < len(unified); {
		d := unified[i]
		if d.Kind == 'h' {
			rows = append(rows, splitDiffRow{OldKind: 'h', OldText: d.Text, NewKind: 'h', NewText: d.Text})
			i++
			continue
		}
		if d.Kind == ' ' {
			rows = append(rows, splitDiffRow{OldNo: d.OldNo, OldKind: ' ', OldText: d.Text, NewNo: d.NewNo, NewKind: ' ', NewText: d.Text})
			i++
			continue
		}
		var dels, adds []diffLine
		for i < len(unified) && unified[i].Kind == '-' {
			dels = append(dels, unified[i])
			i++
		}
		for i < len(unified) && unified[i].Kind == '+' {
			adds = append(adds, unified[i])
			i++
		}
		n := maxInt(len(dels), len(adds))
		for k := 0; k < n; k++ {
			var r splitDiffRow
			if k < len(dels) {
				r.OldNo = dels[k].OldNo
				r.OldKind = '-'
				r.OldText = dels[k].Text
			}
			if k < len(adds) {
				r.NewNo = adds[k].NewNo
				r.NewKind = '+'
				r.NewText = adds[k].Text
			}
			rows = append(rows, r)
		}
	}
	return rows
}

// HandleKey handles keyboard navigation inside the IDE code & diff modal.
// Returns "", "close", "copy", "apply", or "reject".
func (e *CodeEditorModal) HandleKey(msg tea.KeyPressMsg) string {
	if msg.String() == "G" || msg.Key().Text == "G" {
		e.Scroll = 1 << 20 // clamped during Render
		return ""
	}
	key := strings.ToLower(msg.String())
	text := strings.ToLower(msg.Key().Text)
	switch key {
	case "esc", "q":
		return "close"
	case "tab":
		e.FocusFiles = !e.FocusFiles
	case "left", "h":
		if len(e.Files) > 0 && !e.FocusFiles {
			return ""
		}
		e.FocusFiles = false
	case "right", "l":
		if len(e.Files) > 1 {
			e.FocusFiles = true
		}
	case "v":
		e.CycleViewMode()
	case "c":
		return "copy"
	case "a":
		if e.HasPatch {
			return "apply"
		}
	case "r":
		if e.HasPatch {
			return "reject"
		}
	case "[":
		if len(e.Files) > 0 && e.Selected > 0 {
			e.Selected--
			e.Scroll = 0
		}
	case "]":
		if e.Selected < len(e.Files)-1 {
			e.Selected++
			e.Scroll = 0
		}
	case "up", "k":
		if e.FocusFiles && len(e.Files) > 1 {
			if e.Selected > 0 {
				e.Selected--
				e.Scroll = 0
			}
		} else if e.Scroll > 0 {
			e.Scroll--
		}
	case "down", "j":
		if e.FocusFiles && len(e.Files) > 1 {
			if e.Selected < len(e.Files)-1 {
				e.Selected++
				e.Scroll = 0
			}
		} else {
			e.Scroll++
		}
	case "pgup":
		e.Scroll = maxInt(e.Scroll-12, 0)
	case "pgdown":
		e.Scroll += 12
	case "home", "g":
		e.Scroll = 0
	case "end", "G":
		e.Scroll = 1 << 20 // clamped during Render
	default:
		if len(text) == 1 && text[0] >= '1' && text[0] <= '9' {
			idx := int(text[0] - '1')
			if idx < len(e.Files) {
				e.Selected = idx
				e.Scroll = 0
			}
		}
	}
	return ""
}

// CycleViewMode rotates unified -> split -> code (or stays code when no diff exists).
func (e *CodeEditorModal) CycleViewMode() {
	f := e.ActiveFile()
	if f == nil || !f.IsDiff {
		e.ViewMode = "code"
		return
	}
	switch e.ViewMode {
	case "unified":
		e.ViewMode = "split"
	case "split":
		e.ViewMode = "code"
	default:
		e.ViewMode = "unified"
	}
	e.Scroll = 0
}

// Render draws the big 88%-screen IDE pane:
// - In Diff view (unified/split): VS Code-style horizontal file tabs on top + full-width rounded dark diff pane.
// - In Code view: rounded dark code pane on the left + Files sidebar on the right.
func (e *CodeEditorModal) Render(width, height int, theme string) (string, editorHitMap) {
	if width < 48 {
		width = 48
	}
	if height < 10 {
		height = 10
	}
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)

	f := e.ActiveFile()
	mode := e.ViewMode
	if f == nil || !f.IsDiff {
		mode = "code"
	}
	isDiffMode := mode == "unified" || mode == "split"

	// Give diff mode 100% width with horizontal VS Code-style file tabs on top!
	sideW := 0
	if !isDiffMode {
		sideW = width * 24 / 100
		if sideW < 22 {
			sideW = 22
		}
		if sideW > 32 {
			sideW = 32
		}
	}
	codeOuterW := width
	if sideW > 0 {
		codeOuterW = width - sideW - 3
		if codeOuterW < 28 {
			codeOuterW = width
			sideW = 0
		}
	}
	// Rounded dark code frame eats 2 border cols + 2 padding spaces each side (4) = 6 cols,
	// plus top border (1) + top pad (1) + bottom pad (1) + bottom border (1) = 4 rows.
	codeInnerW := maxInt(codeOuterW-6, 16)
	bodyH := maxInt(height-4, 6) // top header (1) + rule (1) + footer rule (1) + footer (1)
	codeInnerH := maxInt(bodyH-4, 2)

	ruleHex, tabBG, addBG, delBG, hunkBG := "#22332b", "#172620", "#102b1e", "#2d1519", "#16211d"
	codeBG := "#070b09"
	frameHex := "#24362e"
	addFG, delFG, hunkFG := "#6ee7b7", "#fda4af", "#7dd3fc"
	if theme == "light" {
		ruleHex, tabBG, addBG, delBG, hunkBG = "#d1dce5", "#e2e8f0", "#dcfce7", "#fee2e2", "#e0f2fe"
		codeBG = "#f8fafc"
		frameHex = "#cbd5e1"
		addFG, delFG, hunkFG = "#166534", "#991b1b", "#0369a1"
	}
	mk := func(fg, bg string, bold bool) lipgloss.Style {
		s := lipgloss.NewStyle()
		if !useColor {
			return s
		}
		if fg != "" {
			s = s.Foreground(lipgloss.Color(fg))
		}
		if bg != "" {
			s = s.Background(lipgloss.Color(bg))
		}
		if bold {
			s = s.Bold(true)
		}
		return s
	}
	ruleSt := mk(ruleHex, "", false)
	frameSt := mk(frameHex, codeBG, false)
	mutedSt := mk(pal.Muted, "", false)
	activeSt := mk(pal.Primary, "", true)
	textSt := mk(pal.Text, codeBG, false)
	codeNumSt := mk(pal.Muted, codeBG, false)
	darkPadSt := mk("", codeBG, false)

	var hits editorHitMap
	hits.tabY = 0
	hits.fileRows = map[int]int{}
	hits.dirRows = map[int]string{}

	// Right-aligned view chips.
	chip := func(label string, on bool) string {
		if on {
			return mk(pal.Primary, tabBG, true).Render(" " + label + " ")
		}
		return mk(pal.Muted, "", false).Render(" " + label + " ")
	}
	uniChip := chip("Unified", mode == "unified")
	splitChip := chip("Split", mode == "split")
	codeChip := chip("Code", mode == "code")
	chipsStr := codeChip
	if f != nil && f.IsDiff {
		chipsStr = uniChip + " " + splitChip + " " + codeChip
	}
	chipsW := lipgloss.Width(chipsStr)

	// Left header: horizontal VS Code-style file tabs in Diff mode, active file label in Code mode.
	var leftHdr string
	if isDiffMode && len(e.Files) > 0 {
		maxTabsW := maxInt(codeOuterW-chipsW-2, 16)
		curX := 0
		for i, item := range e.Files {
			badge := ""
			if item.IsDiff {
				badge = fmt.Sprintf(" +%d-%d", item.Added, item.Removed)
			}
			lbl := " " + filepath.Base(item.Name) + badge + " "
			if i == e.Selected {
				lbl = " ▸ " + filepath.Base(item.Name) + badge + " "
			}
			if curX+lipgloss.Width(lbl) > maxTabsW {
				break
			}
			rendered := mk(pal.Muted, "", false).Render(lbl)
			if i == e.Selected {
				rendered = mk(pal.Primary, tabBG, true).Render(lbl)
			}
			if i > 0 {
				sep := ruleSt.Render("│")
				leftHdr += sep
				curX += lipgloss.Width(sep)
			}
			hits.topTabs = append(hits.topTabs, topTabHit{x1: curX, x2: curX + lipgloss.Width(lbl), idx: i})
			leftHdr += rendered
			curX += lipgloss.Width(lbl)
		}
	} else {
		tabLabel := "no files yet"
		statsTxt := ""
		if f != nil {
			tabLabel = f.Name
			if f.IsDiff {
				statsTxt = fmt.Sprintf(" +%d -%d", f.Added, f.Removed)
			} else if f.Lang != "" {
				statsTxt = "  " + f.Lang
			}
		}
		liveBadge := ""
		if e.Live {
			liveBadge = " ● LIVE"
		}
		maxTab := maxInt(codeOuterW-chipsW-lipglossWidth(statsTxt)-lipglossWidth(liveBadge)-3, 8)
		leftHdr = activeSt.Render(truncate("◆ "+tabLabel, maxTab))
		if liveBadge != "" {
			leftHdr += mk(pal.Warning, "", true).Render(liveBadge)
		}
		if statsTxt != "" {
			leftHdr += mutedSt.Render(statsTxt)
		}
	}
	gap := maxInt(codeOuterW-lipgloss.Width(leftHdr)-chipsW, 1)
	if f != nil && f.IsDiff {
		x := lipgloss.Width(leftHdr) + gap
		hits.uniX1, hits.uniX2 = x, x+lipgloss.Width(uniChip)
		x += lipgloss.Width(uniChip) + 1
		hits.splitX1, hits.splitX2 = x, x+lipgloss.Width(splitChip)
		x += lipgloss.Width(splitChip) + 1
		hits.codeX1, hits.codeX2 = x, x+lipgloss.Width(codeChip)
	} else {
		x := lipgloss.Width(leftHdr) + gap
		hits.codeX1, hits.codeX2 = x, x+lipgloss.Width(codeChip)
	}
	codeHeader := leftHdr + strings.Repeat(" ", gap) + chipsStr

	// Render code/diff lines inside codeInnerW.
	var docLines []string
	if f == nil {
		docLines = []string{mutedSt.Render("No code or diff blocks yet — ask ContextOS to edit or show code.")}
	} else {
		switch mode {
		case "split":
			paneW := maxInt((codeInnerW-3)/2, 12)
			for _, r := range f.Split {
				left := renderSplitHalf(r.OldNo, r.OldKind, r.OldText, paneW, useColor, addFG, addBG, delFG, delBG, hunkFG, hunkBG, pal.Muted, pal.Text)
				right := renderSplitHalf(r.NewNo, r.NewKind, r.NewText, paneW, useColor, addFG, addBG, delFG, delBG, hunkFG, hunkBG, pal.Muted, pal.Text)
				docLines = append(docLines, left+ruleSt.Render(" │ ")+right)
			}
		case "unified":
			for _, d := range f.Unified {
				if d.Kind == 'h' {
					txt := padRight(truncate(" "+d.Text, codeInnerW), codeInnerW)
					docLines = append(docLines, mk(hunkFG, hunkBG, false).Render(txt))
					continue
				}
				oldS, newS := "   ", "   "
				if d.OldNo > 0 {
					oldS = fmt.Sprintf("%3d", d.OldNo)
				}
				if d.NewNo > 0 {
					newS = fmt.Sprintf("%3d", d.NewNo)
				}
				prefix := fmt.Sprintf("%s %s %c ", oldS, newS, d.Kind)
				body := truncate(d.Text, maxInt(codeInnerW-len(prefix), 8))
				line := padRight(prefix+body, codeInnerW)
				switch d.Kind {
				case '+':
					docLines = append(docLines, mk(addFG, addBG, false).Render(line))
				case '-':
					docLines = append(docLines, mk(delFG, delBG, false).Render(line))
				default:
					docLines = append(docLines, textSt.Render(line))
				}
			}
		default:
			rawLines := strings.Split(strings.ReplaceAll(f.Raw, "\r\n", "\n"), "\n")
			avail := maxInt(codeInnerW-7, 8) // "   1 │ " = 7 cols
			highlighted := rawLines
			if useColor && f.Raw != "" {
				if r2, err := getMarkdownRenderer(avail); err == nil {
					fenced := "```" + f.Lang + "\n" + strings.TrimRight(f.Raw, "\n") + "\n```"
					if out, rerr := r2.Render(fenced); rerr == nil {
						var clean []string
						for _, cl := range strings.Split(strings.Trim(out, "\n"), "\n") {
							clean = append(clean, strings.TrimPrefix(cl, "  "))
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
			}
			const darkBGSeq = "\x1b[48;2;7;11;9m"
			for i, ln := range highlighted {
				num := fmt.Sprintf("%4d │ ", i+1)
				body := ln
				if lipgloss.Width(body) > avail {
					body = truncate(stripANSI(body), avail)
				}
				pad := maxInt(avail-lipgloss.Width(body), 0)
				if useColor && theme != "light" {
					body = darkBGSeq + strings.ReplaceAll(strings.ReplaceAll(body, "\x1b[0m", "\x1b[0m"+darkBGSeq), "\x1b[m", "\x1b[m"+darkBGSeq)
				}
				docLines = append(docLines, codeNumSt.Render(num)+body+darkPadSt.Render(strings.Repeat(" ", pad)))
			}
		}
	}

	maxOff := maxInt(len(docLines)-codeInnerH, 0)
	if e.Scroll > maxOff {
		e.Scroll = maxOff
	}
	if e.Scroll < 0 {
		e.Scroll = 0
	}
	end := minInt(e.Scroll+codeInnerH, len(docLines))
	visibleCode := docLines[e.Scroll:end]

	// Wrap visible code rows in a rounded dark box with generous breathing margin/padding.
	innerBoxW := codeOuterW - 2 // left + right rounded frame borders
	padBlankRow := frameSt.Render("│") + darkPadSt.Render(strings.Repeat(" ", innerBoxW)) + frameSt.Render("│")
	framedCode := make([]string, 0, bodyH)
	framedCode = append(framedCode, frameSt.Render("╭"+strings.Repeat("─", innerBoxW)+"╮"))
	framedCode = append(framedCode, padBlankRow)
	for i := 0; i < codeInnerH; i++ {
		ln := ""
		if i < len(visibleCode) {
			ln = visibleCode[i]
		}
		vis := lipgloss.Width(ln)
		rPad := maxInt(codeInnerW-vis, 0)
		framedCode = append(framedCode, frameSt.Render("│")+darkPadSt.Render("  ")+ln+darkPadSt.Render(strings.Repeat(" ", rPad+2))+frameSt.Render("│"))
	}
	framedCode = append(framedCode, padBlankRow)
	framedCode = append(framedCode, frameSt.Render("╰"+strings.Repeat("─", innerBoxW)+"╯"))

	// Right hierarchical folder explorer (shown in Code mode only; Diff mode uses horizontal top tabs).
	var sideRows []string
	sideHdr := fmt.Sprintf("Explorer (%d)", len(e.Files))
	if sideW > 0 {
		hits.fileX1 = codeOuterW + 3
		hits.fileX2 = width
		treeRows := buildEditorTreeRows(e.Files, e.CollapsedDirs)
		// Scroll tree to keep selected file visible when many folders/files exist.
		selRow := 0
		for i, tr := range treeRows {
			if !tr.isDir && tr.fileIdx == e.Selected {
				selRow = i
				break
			}
		}
		sideStart := 0
		if selRow >= bodyH {
			sideStart = selRow - bodyH + 1
		}
		for i := sideStart; i < len(treeRows) && len(sideRows) < bodyH; i++ {
			tr := treeRows[i]
			rowY := 2 + len(sideRows)
			indent := strings.Repeat("  ", tr.depth)
			if tr.isDir {
				hits.dirRows[rowY] = tr.dirPath
				chev := "▾ "
				if e.CollapsedDirs[tr.dirPath] {
					chev = "▸ "
				}
				txt := truncate(indent+chev+tr.name, sideW)
				sideRows = append(sideRows, mk(pal.Text, "", true).Render(padRight(txt, sideW)))
				continue
			}
			hits.fileRows[rowY] = tr.fileIdx
			item := e.Files[tr.fileIdx]
			badge := fileLangBadge(item.Name)
			ptr := "  "
			if tr.fileIdx == e.Selected {
				ptr = "▸ "
			}
			prefix := indent + ptr
			badgeStr := ""
			if badge != "" {
				badgeStr = badge + " "
			}
			maxName := maxInt(sideW-lipgloss.Width(prefix)-lipgloss.Width(badgeStr)-1, 6)
			nameTxt := truncate(tr.name, maxName)
			fullPlain := prefix + badgeStr + nameTxt
			padded := padRight(fullPlain, sideW)
			if tr.fileIdx == e.Selected {
				if e.FocusFiles {
					sideRows = append(sideRows, mk(pal.Primary, tabBG, true).Render(padded))
				} else {
					sideRows = append(sideRows, activeSt.Render(padded))
				}
			} else {
				iconCol := "#60a5fa"
				switch badge {
				case "GO":
					iconCol = "#38bdf8"
				case "PY":
					iconCol = "#facc15"
				case "JS":
					iconCol = "#fbbf24"
				case "MD":
					iconCol = "#a78bfa"
				}
				rPad := maxInt(sideW-lipgloss.Width(fullPlain), 0)
				sideRows = append(sideRows, mutedSt.Render(prefix)+mk(iconCol, "", true).Render(badgeStr)+mutedSt.Render(nameTxt+strings.Repeat(" ", rPad)))
			}
		}
	}

	var sb strings.Builder
	if sideW > 0 {
		sb.WriteString(padRightWidth(codeHeader, codeOuterW) + ruleSt.Render(" │ ") + activeSt.Render(padRight(truncate(sideHdr, sideW), sideW)) + "\n")
		sb.WriteString(ruleSt.Render(strings.Repeat("─", codeOuterW)+"─┼─"+strings.Repeat("─", sideW)) + "\n")
	} else {
		sb.WriteString(padRightWidth(codeHeader, codeOuterW) + "\n")
		sb.WriteString(ruleSt.Render(strings.Repeat("─", codeOuterW)) + "\n")
	}
	for r := 0; r < bodyH; r++ {
		cLine := ""
		if r < len(framedCode) {
			cLine = framedCode[r]
		}
		if sideW > 0 {
			sLine := ""
			if r < len(sideRows) {
				sLine = sideRows[r]
			}
			sb.WriteString(padRightWidth(cLine, codeOuterW) + ruleSt.Render(" │ ") + padRightWidth(sLine, sideW) + "\n")
		} else {
			sb.WriteString(padRightWidth(cLine, codeOuterW) + "\n")
		}
	}
	sb.WriteString(ruleSt.Render(strings.Repeat("─", width)) + "\n")

	pos := ""
	if len(docLines) > codeInnerH {
		pos = fmt.Sprintf("  · lines %d–%d/%d", e.Scroll+1, end, len(docLines))
	}
	actions := "[v] view · [c] copy · [tab] pane · [[]/[]] file · [↑/↓] scroll"
	if e.HasPatch {
		status := "FAIL"
		if e.PatchPassed {
			status = "PASS"
		}
		actions = fmt.Sprintf("[%s]  [a] apply · [r] reject · [v] view · [c] copy · [[]/[]] file", status)
	}
	sb.WriteString(mutedSt.Render(truncate(actions+pos, width)))
	return sb.String(), hits
}

func fileLangBadge(name string) string {
	switch langFromFilename(name) {
	case "ts", "tsx":
		return "TS"
	case "js", "jsx":
		return "JS"
	case "go":
		return "GO"
	case "py":
		return "PY"
	case "rs":
		return "RS"
	case "md":
		return "MD"
	case "sql":
		return "DB"
	case "json", "yaml", "yml", "toml":
		return "CF"
	default:
		return "·"
	}
}

func buildEditorTreeRows(files []EditorFile, collapsed map[string]bool) []editorTreeRow {
	type treeNode struct {
		name    string
		dirPath string
		isDir   bool
		fileIdx int
		dirs    map[string]*treeNode
		children []*treeNode
	}
	root := &treeNode{isDir: true, dirs: map[string]*treeNode{}}
	for idx, f := range files {
		clean := strings.Trim(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		parts := strings.Split(clean, "/")
		cur := root
		var pathParts []string
		for i, p := range parts {
			if i == len(parts)-1 {
				cur.children = append(cur.children, &treeNode{name: p, isDir: false, fileIdx: idx})
				continue
			}
			pathParts = append(pathParts, p)
			dp := strings.Join(pathParts, "/")
			next, ok := cur.dirs[p]
			if !ok {
				next = &treeNode{name: p, dirPath: dp, isDir: true, dirs: map[string]*treeNode{}}
				cur.dirs[p] = next
				cur.children = append(cur.children, next)
			}
			cur = next
		}
	}
	var rows []editorTreeRow
	var walk func(n *treeNode, depth int)
	walk = func(n *treeNode, depth int) {
		sort.SliceStable(n.children, func(i, j int) bool {
			if n.children[i].isDir != n.children[j].isDir {
				return n.children[i].isDir
			}
			return strings.ToLower(n.children[i].name) < strings.ToLower(n.children[j].name)
		})
		for _, c := range n.children {
			rows = append(rows, editorTreeRow{
				isDir:   c.isDir,
				dirPath: c.dirPath,
				name:    c.name,
				depth:   depth,
				fileIdx: c.fileIdx,
			})
			if c.isDir && (collapsed == nil || !collapsed[c.dirPath]) {
				walk(c, depth+1)
			}
		}
	}
	walk(root, 0)
	return rows
}

func renderSplitHalf(no int, kind byte, text string, w int, useColor bool, addFG, addBG, delFG, delBG, hunkFG, hunkBG, mutedFG, textFG string) string {
	s := lipgloss.NewStyle()
	if kind == 'h' {
		txt := padRight(truncate(text, w), w)
		if !useColor {
			return txt
		}
		return s.Foreground(lipgloss.Color(hunkFG)).Background(lipgloss.Color(hunkBG)).Render(txt)
	}
	num := "    "
	if no > 0 {
		num = fmt.Sprintf("%3d ", no)
	}
	body := truncate(text, maxInt(w-len(num), 4))
	line := padRight(num+body, w)
	if !useColor {
		return line
	}
	switch kind {
	case '+':
		return s.Foreground(lipgloss.Color(addFG)).Background(lipgloss.Color(addBG)).Render(line)
	case '-':
		return s.Foreground(lipgloss.Color(delFG)).Background(lipgloss.Color(delBG)).Render(line)
	case ' ':
		return s.Foreground(lipgloss.Color(textFG)).Render(line)
	default:
		return s.Foreground(lipgloss.Color(mutedFG)).Render(line)
	}
}

func padRightWidth(s string, w int) string {
	vis := lipgloss.Width(s)
	if vis >= w {
		return s
	}
	return s + strings.Repeat(" ", w-vis)
}

func langFromFilename(name string) string {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	switch ext {
	case "ts", "tsx", "js", "jsx", "go", "py", "rs", "java", "kt", "sql", "md", "json", "yaml", "yml", "toml":
		return ext
	default:
		return "txt"
	}
}

func extFromLang(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "typescript", "ts":
		return "ts"
	case "tsx":
		return "tsx"
	case "javascript", "js":
		return "js"
	case "jsx":
		return "jsx"
	case "go", "golang":
		return "go"
	case "python", "py":
		return "py"
	case "rust", "rs":
		return "rs"
	case "sql":
		return "sql"
	case "json":
		return "json"
	case "yaml", "yml":
		return "yml"
	case "bash", "sh", "shell":
		return "sh"
	case "markdown", "md":
		return "md"
	case "diff", "patch":
		return "diff"
	default:
		return "txt"
	}
}
