package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// PaneState caches per-conversation scroll position and unsent draft text so
// switching between Main, child, grandchild and sibling panes loses nothing.
type PaneState struct {
	ScrollOffset int
	DraftInput   string
}

// HorizontalState holds the data needed to render a horizontal split or
// single-pane breadcrumb view for nested sub-chats.
type HorizontalState struct {
	Columns       []string
	Active        int
	Width         int
	Height        int
	Scroll        int
	Depth         int
	Breadcrumbs   []string
	ParentTitle   string
	ParentBody    string
	ParentEntries []chatEntry
	ChildTitle    string
	ChildBody     string
	ChildEntries  []chatEntry
	UserName      string
	Theme         string
}

// NewHorizontalState creates an empty horizontal state.
func NewHorizontalState(width int) HorizontalState {
	return HorizontalState{Width: width}
}

// horizontalBtnHit stores clickable button X bounds on the breadcrumb bar (row y=2).
type horizontalBtnHit struct {
	y       int
	backX1  int
	backX2  int
	mainX1  int
	mainX2  int
	newX1   int
	newX2   int
}

// RenderBreadcrumb renders the navigation path for nested sub-chats.
func RenderBreadcrumb(crumbs []string, width int, theme string) string {
	bar, _ := renderBreadcrumbBar(crumbs, width, theme)
	return bar
}

func renderBreadcrumbBar(crumbs []string, width int, theme string) (string, horizontalBtnHit) {
	var hit horizontalBtnHit
	if len(crumbs) == 0 {
		return "", hit
	}
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)

	btn := func(label string, primary bool) string {
		if !useColor {
			return "[" + label + "]"
		}
		bg, fg := "#192420", pal.Text
		if primary {
			bg, fg = "#163326", pal.Primary
		}
		if theme == "light" {
			bg, fg = "#e2e8f0", pal.Text
			if primary {
				bg, fg = "#d1fae5", "#047857"
			}
		}
		return lipgloss.NewStyle().Background(lipgloss.Color(bg)).Foreground(lipgloss.Color(fg)).Bold(primary).Render(" " + label + " ")
	}

	backBtn := btn("alt+← back", true)
	mainBtn := btn("⌂ main", false)
	newBtn := btn("+ sub-chat", false)
	btns := backBtn + " " + mainBtn + " " + newBtn
	btnsW := lipgloss.Width(btns)

	pathTxt := strings.Join(crumbs, "  ›  ")
	maxPath := maxInt(width-btnsW-4, 10)
	left := styleFor(pal.Muted, useColor).Render(" " + truncate(pathTxt, maxPath))
	gap := maxInt(width-lipgloss.Width(left)-btnsW-1, 1)
	x := lipgloss.Width(left) + gap
	hit.backX1, hit.backX2 = x, x+lipgloss.Width(backBtn)
	x += lipgloss.Width(backBtn) + 1
	hit.mainX1, hit.mainX2 = x, x+lipgloss.Width(mainBtn)
	x += lipgloss.Width(mainBtn) + 1
	hit.newX1, hit.newX2 = x, x+lipgloss.Width(newBtn)

	return left + strings.Repeat(" ", gap) + btns, hit
}

// RenderSideChatMarker renders clickable pill chips for side-chats attached to
// the current conversation. Clicking a chip navigates to that sub-chat.
func RenderSideChatMarker(children []string, width int, theme string) string {
	if len(children) == 0 {
		return ""
	}
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)
	parts := make([]string, 0, len(children))
	for i, c := range children {
		txt := fmt.Sprintf("[%d] %s", i+1, truncate(strings.TrimSpace(c), 24))
		if useColor {
			txt = lipgloss.NewStyle().
				Foreground(lipgloss.Color(pal.Primary)).
				Background(lipgloss.Color(pal.Highlight)).
				Bold(true).
				Render(txt)
		}
		parts = append(parts, txt)
	}
	head := fmt.Sprintf("↳ %d side chat(s): ", len(children))
	label := head + strings.Join(parts, " · ")
	if !useColor {
		return truncate(label, width)
	}
	return styleFor(pal.Muted, true).Render(head) + strings.Join(parts, styleFor(pal.Muted, true).Render(" · "))
}

// renderPaneEntries renders raw chat entries as clean WhatsApp-style 3D bubbles
// sized specifically for paneW (never slices ANSI escapes).
func renderPaneEntries(entries []chatEntry, fallbackBody, userName string, paneW int, theme string) []string {
	var blocks []string
	if len(entries) > 0 {
		useColor := ShouldUseColor(theme)
		mdW := AssistantMarkdownWidth(paneW)
		for _, e := range entries {
			switch e.kind {
			case "user":
				if b := RenderUserBubble(e.text, userName, paneW, theme); b != "" {
					blocks = append(blocks, b)
				}
			case "system":
				if b := RenderSystemDivider(e.text, e.meta, paneW, theme); b != "" {
					blocks = append(blocks, b)
				}
			case "assistant":
				rendered, _ := RenderMarkdownWithCode(e.text, mdW, useColor, 1)
				rendered = strings.TrimSpace(rendered)
				if rendered != "" {
					blocks = append(blocks, RenderAssistantBubble(rendered, e.meta, paneW, theme))
				}
			}
		}
	} else if strings.TrimSpace(fallbackBody) != "" {
		clean := stripANSI(fallbackBody)
		for _, l := range wrapText(clean, maxInt(paneW-2, 16)) {
			blocks = append(blocks, l)
		}
	}
	if len(blocks) == 0 {
		return nil
	}
	return strings.Split(strings.Join(blocks, "\n\n"), "\n")
}

// RenderHorizontal renders a clean 2-column card split on wide terminals (>= 110 cols)
// and a single-pane card view on narrower terminals, with clickable navigation buttons.
func RenderHorizontal(state HorizontalState) string {
	out, _ := renderHorizontalWithHits(state)
	return out
}

func renderHorizontalWithHits(state HorizontalState) (string, horizontalBtnHit) {
	var hit horizontalBtnHit
	w := state.Width
	if w <= 0 {
		w = 80
	}
	// Backwards-compatible summary list when only Columns are supplied.
	if state.ParentBody == "" && state.ChildBody == "" && len(state.ParentEntries) == 0 && len(state.ChildEntries) == 0 && len(state.Columns) > 0 {
		var sb strings.Builder
		for i, c := range state.Columns {
			mark := " "
			if i == state.Active {
				mark = ">"
			}
			sb.WriteString(fmt.Sprintf("%s [%d] %s\n", mark, i+1, truncate(c, w-8)))
		}
		return sb.String(), hit
	}

	pal := PaletteFor(state.Theme)
	color := ShouldUseColor(state.Theme)
	mutedSt := styleFor(pal.Muted, color)

	var parts []string
	if len(state.Breadcrumbs) > 0 {
		bar, h := renderBreadcrumbBar(state.Breadcrumbs, w, state.Theme)
		hit = h
		parts = append(parts, bar)
	}

	availH := state.Height - len(parts)
	if availH < 4 {
		availH = 4
	}
	cut := func(lines []string, rows int) []string {
		if len(lines) <= rows {
			return lines
		}
		off := state.Scroll
		maxOff := len(lines) - rows
		if off < 0 {
			off = 0
		}
		if off > maxOff {
			off = maxOff
		}
		end := len(lines) - off
		start := end - rows
		return lines[start:end]
	}
	cardBorder := pal.Border
	activeBorder := "#2a8f5f"
	if state.Theme == "light" {
		activeBorder = "#059669"
	}
	borderSt := func(active bool) lipgloss.Style {
		if active {
			return styleFor(activeBorder, color)
		}
		return styleFor(cardBorder, color)
	}
	renderCard := func(title, titleColor string, active bool, body []string, pw, rows int) []string {
		if pw < 12 {
			pw = 12
		}
		bSt := borderSt(active)
		plainTitle := truncate(title, maxInt(pw-5, 4))
		tw := lipglossWidth(plainTitle)
		fill := maxInt(pw-5-tw, 0)
		top := bSt.Render("╭─ ") + styleFor(titleColor, color).Bold(true).Render(plainTitle) + bSt.Render(" "+strings.Repeat("─", fill)+"╮")
		if !color {
			top = "╭─ " + plainTitle + " " + strings.Repeat("─", fill) + "╮"
		}
		out := make([]string, 0, rows+2)
		out = append(out, top)
		inner := pw - 4
		for i := 0; i < rows; i++ {
			ln := ""
			if i < len(body) {
				ln = body[i]
			}
			out = append(out, bSt.Render("│")+" "+padRightWidth(ln, inner)+" "+bSt.Render("│"))
		}
		out = append(out, bSt.Render("╰"+strings.Repeat("─", pw-2)+"╯"))
		return out
	}
	joinCards := func(left, right []string) []string {
		n := maxInt(len(left), len(right))
		blankL := strings.Repeat(" ", lipglossWidth(stripANSI(left[0])))
		out := make([]string, 0, n)
		for i := 0; i < n; i++ {
			l, r := blankL, ""
			if i < len(left) {
				l = left[i]
			}
			if i < len(right) {
				r = right[i]
			}
			out = append(out, l+" "+r)
		}
		return out
	}

	if w >= 110 {
		gapW := 1
		leftW := (w - gapW) * 46 / 100
		rightW := (w - gapW) - leftW
		if leftW < 34 {
			leftW = 34
		}
		if rightW < 34 {
			rightW = 34
		}

		parentTitle := strings.TrimSpace(state.ParentTitle)
		if parentTitle == "" {
			parentTitle = "Main"
		}
		childTitle := strings.TrimSpace(state.ChildTitle)
		if childTitle == "" {
			childTitle = "side chat"
		}

		rows := availH - 2
		if state.Height <= 0 {
			lp := renderPaneEntries(state.ParentEntries, state.ParentBody, state.UserName, leftW-4, state.Theme)
			rp := renderPaneEntries(state.ChildEntries, state.ChildBody, state.UserName, rightW-4, state.Theme)
			rows = maxInt(len(lp), len(rp))
			if rows < 4 {
				rows = 4
			}
		}
		if rows < 4 {
			rows = 4
		}
		leftBody := cut(renderPaneEntries(state.ParentEntries, state.ParentBody, state.UserName, leftW-4, state.Theme), rows)
		rightBody := cut(renderPaneEntries(state.ChildEntries, state.ChildBody, state.UserName, rightW-4, state.Theme), rows)
		if len(rightBody) == 0 {
			rightBody = []string{mutedSt.Render("  Ask a follow-up question below to start this side chat.")}
		}
		leftCard := renderCard("◆ "+parentTitle+" (parent)", pal.Muted, false, leftBody, leftW, rows)
		rightCard := renderCard(fmt.Sprintf("◆ L%d · %s (active)", maxInt(state.Depth, 1), childTitle), pal.Primary, true, rightBody, rightW, rows)
		parts = append(parts, strings.Join(joinCards(leftCard, rightCard), "\n"))
		return strings.Join(parts, "\n"), hit
	}

	// Narrow terminal (< 110 cols): single-pane active child with clickable breadcrumb.
	title := fmt.Sprintf("◆ L%d · %s", maxInt(state.Depth, 1), state.ChildTitle)
	if strings.TrimSpace(state.ChildTitle) == "" {
		title = fmt.Sprintf("◆ L%d · side chat", maxInt(state.Depth, 1))
	}
	rows := availH - 2
	if state.Height <= 0 {
		rows = maxInt(len(renderPaneEntries(state.ChildEntries, state.ChildBody, state.UserName, w-4, state.Theme)), 4)
	}
	if rows < 4 {
		rows = 4
	}
	childLines := cut(renderPaneEntries(state.ChildEntries, state.ChildBody, state.UserName, w-4, state.Theme), rows)
	if len(childLines) == 0 {
		childLines = []string{mutedSt.Render("  Ask a follow-up question below to start this side chat.")}
	}
	card := renderCard(title, pal.Primary, true, childLines, w, rows)
	parts = append(parts, strings.Join(card, "\n"))
	return strings.Join(parts, "\n"), hit
}

// TreeDropdownRow is one visible row in the collapsible Conversations dropdown.
type TreeDropdownRow struct {
	ConvID   string
	Title    string
	Depth    int
	HasKids  bool
	Expanded bool
	KidCount int
	Model    string
	Tokens   int64
	Age      string
	IsLast   bool
}

// BuildTreeDropdownRows flattens GraphNodes into clean collapsible dropdown rows
// (zero ugly ASCII |\ |/ diagonal connectors).
func BuildTreeDropdownRows(nodes []*GraphNode, collapsed map[string]bool) []TreeDropdownRow {
	var rows []TreeDropdownRow
	var walk func(n *GraphNode, depth int, isLast bool)
	walk = func(n *GraphNode, depth int, isLast bool) {
		if n == nil {
			return
		}
		title := strings.TrimSpace(n.Title)
		if title == "" {
			if depth == 0 {
				title = "Main conversation"
			} else {
				title = "side chat"
			}
		}
		exp := len(n.Children) > 0 && (collapsed == nil || !collapsed[n.ID])
		rows = append(rows, TreeDropdownRow{
			ConvID:   n.ID,
			Title:    title,
			Depth:    depth,
			HasKids:  len(n.Children) > 0,
			Expanded: exp,
			KidCount: len(n.Children),
			Model:    n.Model,
			Tokens:   n.Tokens,
			IsLast:   isLast,
		})
		if exp {
			for i, ch := range n.Children {
				walk(ch, depth+1, i == len(n.Children)-1)
			}
		}
	}
	for i, root := range nodes {
		walk(root, 0, i == len(nodes)-1)
	}
	return rows
}

// RenderTreeDropdown renders the sleek collapsible, scrollable Conversations modal.
func RenderTreeDropdown(rows []TreeDropdownRow, activeID string, selected int, width int, theme string, maxVis int) string {
	w := LayoutWidth(width)
	if maxVis <= 0 {
		maxVis = 16
	}
	pal := PaletteFor(theme)
	color := ShouldUseColor(theme)
	rule := styleFor(pal.Border, color)
	muted := styleFor(pal.Muted, color)
	active := styleFor(pal.Primary, color).Bold(true)

	var sb strings.Builder
	sb.WriteString(active.Render("Conversations") + muted.Render(fmt.Sprintf("  (%d)", len(rows))) + "\n")
	sb.WriteString(rule.Render(strings.Repeat("─", minInt(w, 84))) + "\n")

	if len(rows) == 0 {
		sb.WriteString(muted.Render("  (no conversations yet)") + "\n")
		return sb.String()
	}

	if selected < 0 {
		selected = 0
	}
	if selected >= len(rows) {
		selected = len(rows) - 1
	}
	start := 0
	if selected >= maxVis {
		start = selected - maxVis + 1
	}
	end := minInt(start+maxVis, len(rows))

	for i := start; i < end; i++ {
		r := rows[i]
		ptr := "  "
		if i == selected {
			ptr = "▸ "
		}
		indent := ""
		if r.Depth > 0 {
			branch := "├─ "
			if r.IsLast {
				branch = "└─ "
			}
			indent = strings.Repeat("  ", minInt(r.Depth-1, 4)) + branch
		}
		chev := ""
		if r.HasKids {
			if r.Expanded {
				chev = "▾ "
			} else {
				chev = "▸ "
			}
		}
		meta := ""
		if r.HasKids {
			meta += fmt.Sprintf("  %d side", r.KidCount)
		}
		if r.Model != "" {
			meta += " · " + r.Model
		}
		if r.Tokens > 0 {
			meta += fmt.Sprintf(" · %dt", r.Tokens)
		}
		if r.ConvID == activeID {
			meta += " · current"
		}
		maxTitle := maxInt(w-lipglossWidth(ptr+indent+chev+meta)-2, 12)
		line := ptr + indent + chev + truncate(r.Title, maxTitle)
		if i == selected {
			bg := "#172b22"
			if theme == "light" {
				bg = "#d1fae5"
			}
			if color {
				st := lipgloss.NewStyle().Background(lipgloss.Color(bg)).Foreground(lipgloss.Color(pal.Primary)).Bold(true)
				sb.WriteString(st.Render(padRight(truncate(line+meta, w), w)) + "\n")
			} else {
				sb.WriteString(truncate(line+meta, w) + "\n")
			}
		} else {
			sb.WriteString(line + muted.Render(truncate(meta, maxInt(w-lipglossWidth(line), 0))) + "\n")
		}
	}

	foot := "↑/↓ or wheel scroll · ←/→ fold · enter open · x delete · esc close"
	if len(rows) > maxVis {
		foot = fmt.Sprintf("showing %d–%d of %d  ·  %s", start+1, end, len(rows), foot)
	}
	sb.WriteString("\n" + muted.Render(truncate(foot, w)))
	return sb.String()
}

// RenderTreePicker keeps backwards compatibility by delegating to RenderTreeDropdown.
func RenderTreePicker(nodes []*GraphNode, activeID string, selected int, width int, theme string) string {
	return RenderTreeDropdown(BuildTreeDropdownRows(nodes, nil), activeID, selected, width, theme, 16)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
