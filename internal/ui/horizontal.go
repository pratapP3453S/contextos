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
	Columns     []string
	Active      int
	Width       int
	Depth       int
	Breadcrumbs []string
	ParentTitle string
	ParentBody  string
	ChildTitle  string
	ChildBody   string
	Theme       string
}

// NewHorizontalState creates an empty horizontal state.
func NewHorizontalState(width int) HorizontalState {
	return HorizontalState{Width: width}
}

// RenderBreadcrumb renders the navigation path for nested sub-chats.
func RenderBreadcrumb(crumbs []string, width int, theme string) string {
	if len(crumbs) == 0 {
		return ""
	}
	bar := strings.Join(crumbs, "  ›  ") + "    [alt+← back]"
	return styleFor(PaletteFor(theme).Muted, ShouldUseColor(theme)).Render(truncate(bar, width))
}

// RenderSideChatMarker renders the inline marker under a parent message that
// has horizontal side-chats attached.
func RenderSideChatMarker(children []string, width int, theme string) string {
	if len(children) == 0 {
		return ""
	}
	parts := make([]string, 0, len(children))
	for i, c := range children {
		parts = append(parts, fmt.Sprintf("[%d] %s", i+1, c))
	}
	label := fmt.Sprintf("↳ %d side chat(s): %s", len(children), strings.Join(parts, " · "))
	return styleFor(PaletteFor(theme).Muted, ShouldUseColor(theme)).Render(truncate(label, width))
}

// RenderHorizontal renders a true 2-column split on wide terminals (>= 110 cols)
// and a clean single-pane breadcrumb view on narrower terminals (< 110 cols).
func RenderHorizontal(state HorizontalState) string {
	w := state.Width
	if w <= 0 {
		w = 80
	}
	// Backwards-compatible summary list when only Columns are supplied.
	if state.ParentBody == "" && state.ChildBody == "" && len(state.Columns) > 0 {
		var sb strings.Builder
		for i, c := range state.Columns {
			mark := " "
			if i == state.Active {
				mark = ">"
			}
			sb.WriteString(fmt.Sprintf("%s [%d] %s\n", mark, i+1, truncate(c, w-8)))
		}
		return sb.String()
	}

	var parts []string
	if len(state.Breadcrumbs) > 0 {
		parts = append(parts, RenderBreadcrumb(state.Breadcrumbs, w, state.Theme))
	}

	pal := PaletteFor(state.Theme)
	color := ShouldUseColor(state.Theme)

	if w >= 110 {
		leftW := (w - 3) * 42 / 100
		rightW := (w - 3) - leftW
		if leftW < 24 {
			leftW = 24
		}
		if rightW < 30 {
			rightW = 30
		}

		leftTitle := truncate("Main: "+state.ParentTitle, leftW-2)
		rightTitle := truncate(fmt.Sprintf("L%d: %s", maxInt(state.Depth, 1), state.ChildTitle), rightW-2)

		leftLines := []string{styleFor(pal.Muted, color).Bold(true).Render(padRight(leftTitle, leftW))}
		for _, l := range wrapText(state.ParentBody, leftW-2) {
			leftLines = append(leftLines, "▸ "+padRight(truncate(l, leftW-2), leftW-2))
		}
		rightLines := []string{styleFor(pal.Primary, color).Bold(true).Render(padRight(rightTitle, rightW))}
		for _, l := range wrapText(state.ChildBody, rightW-2) {
			rightLines = append(rightLines, padRight(truncate(l, rightW), rightW))
		}

		rows := len(leftLines)
		if len(rightLines) > rows {
			rows = len(rightLines)
		}
		for len(leftLines) < rows {
			leftLines = append(leftLines, strings.Repeat(" ", leftW))
		}
		for len(rightLines) < rows {
			rightLines = append(rightLines, strings.Repeat(" ", rightW))
		}

		divider := styleFor(pal.Border, color).Render(" │ ")
		leftPane := strings.Join(leftLines, "\n")
		rightPane := strings.Join(rightLines, "\n")
		divCol := strings.Repeat(" │ \n", rows-1) + " │ "
		_ = divider
		joined := lipgloss.JoinHorizontal(lipgloss.Top, leftPane, divCol, rightPane)
		parts = append(parts, joined)
		return strings.Join(parts, "\n")
	}

	// Narrow terminal (< 110 cols): single-pane active child with breadcrumb.
	header := fmt.Sprintf("L%d · %s", maxInt(state.Depth, 1), state.ChildTitle)
	parts = append(parts, styleFor(pal.Primary, color).Bold(true).Render(truncate(header, w)))
	for _, l := range wrapText(state.ChildBody, w) {
		parts = append(parts, truncate(l, w))
	}
	return strings.Join(parts, "\n")
}

// RenderTreePicker renders the /threads conversation tree overlay.
func RenderTreePicker(nodes []*GraphNode, activeID string, selected int, width int, theme string) string {
	w := LayoutWidth(width)
	inner := w - 4
	if inner < 20 {
		inner = 20
	}
	pal := PaletteFor(theme)
	color := ShouldUseColor(theme)
	border := styleFor(pal.Border, color)
	muted := styleFor(pal.Muted, color)

	title := "Conversation Tree"
	topFill := w - 4 - lipglossWidth(title)
	if topFill < 0 {
		topFill = 0
	}
	var sb strings.Builder
	sb.WriteString(border.Render("╭─ "+title+" "+strings.Repeat("─", topFill)+"╮") + "\n")

	lines := BuildChatGraphLines(nodes, inner, activeID)
	if len(lines) == 0 {
		sb.WriteString(border.Render("│ ") + muted.Render(padRight("(no conversations yet)", inner)) + border.Render(" │") + "\n")
	} else {
		for i, gl := range lines {
			text := padRight(truncate(gl.Plain, inner), inner)
			if i == selected {
				text = styleFor(pal.Primary, color).Bold(true).Render(text)
			}
			sb.WriteString(border.Render("│ ") + text + border.Render(" │") + "\n")
		}
	}
	sb.WriteString(border.Render("╰"+strings.Repeat("─", w-2)+"╯") + "\n")
	sb.WriteString(muted.Render(truncate("[↑/↓] move · [enter] jump · [x] delete branch · [esc] close", w)))
	return sb.String()
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
