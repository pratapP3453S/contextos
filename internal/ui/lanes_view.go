package ui

import (
	"fmt"
	"strings"

	"github.com/pratapP3453S/contextos/internal/orchestrator"
)

// LanePane holds one lane's title, content and status.
type LanePane struct {
	Title   string
	Content string
	Status  string
}

// LaneHunk tracks one comparable line/block across Left and Right lanes.
type LaneHunk struct {
	Index    int
	Left     string
	Right    string
	Choice   string // auto | left | right | skip
	Conflict bool
}

// LanesModel holds interactive state for the WebStorm-inspired 3-pane merge view.
type LanesModel struct {
	Left      LanePane
	Right     LanePane
	Hunks     []LaneHunk
	Focused   int
	ActiveTab int // 0=left, 1=center(result), 2=right (used below 115 cols)
	Verified  string
	Theme     string
}

// NewLanesModel builds block hunks by LCS-aligning Left and Right lane lines.
func NewLanesModel(left, right LanePane, theme string) *LanesModel {
	blocks := orchestrator.AlignLaneBlocks(left.Content, right.Content)
	hunks := make([]LaneHunk, 0, len(blocks))
	for i, b := range blocks {
		conflict := b.Left != b.Right && strings.TrimSpace(b.Left) != "" && strings.TrimSpace(b.Right) != ""
		hunks = append(hunks, LaneHunk{
			Index:    i,
			Left:     b.Left,
			Right:    b.Right,
			Choice:   "auto",
			Conflict: conflict,
		})
	}
	return &LanesModel{
		Left:      left,
		Right:     right,
		Hunks:     hunks,
		ActiveTab: 1,
		Theme:     theme,
	}
}

// ApplyChoice updates the focused hunk: "left", "right", "skip", or "auto".
func (lm *LanesModel) ApplyChoice(choice string) {
	if choice == "auto" {
		for i := range lm.Hunks {
			lm.Hunks[i].Choice = "auto"
		}
		return
	}
	if lm.Focused < 0 || lm.Focused >= len(lm.Hunks) {
		return
	}
	lm.Hunks[lm.Focused].Choice = choice
}

func hunkCenterText(h LaneHunk) string {
	switch h.Choice {
	case "left":
		return h.Left
	case "right":
		return h.Right
	case "skip":
		return ""
	default:
		if strings.TrimSpace(h.Left) == "" && h.Right != "" {
			return h.Right
		}
		return h.Left
	}
}

// CenterContent returns the current merged Center Result text.
func (lm *LanesModel) CenterContent() string {
	var out []string
	for _, h := range lm.Hunks {
		if txt := hunkCenterText(h); txt != "" {
			out = append(out, txt)
		}
	}
	return strings.Join(out, "\n")
}

// ConflictCount returns how many unresolved conflicts remain.
func (lm *LanesModel) ConflictCount() int {
	n := 0
	for _, h := range lm.Hunks {
		if h.Conflict && h.Choice == "auto" {
			n++
		}
	}
	return n
}

// Render renders the 3-pane merge screen (>= 115 cols) or tabbed pane (< 115 cols).
func (lm *LanesModel) Render(width int) string {
	if width <= 0 {
		width = 80
	}
	color := ShouldUseColor(lm.Theme)
	pal := PaletteFor(lm.Theme)
	toolbar := truncate("Orchestrator Lanes · [1] take left · [2] take right · [x] skip · [m] auto-merge · [v] verify · [a] apply · [esc] back", width)

	if width < 115 {
		tabs := []string{"1 Left", "2 Result ★", "3 Right"}
		for i := range tabs {
			if i == lm.ActiveTab {
				tabs[i] = "[" + tabs[i] + "]"
			} else {
				tabs[i] = " " + tabs[i] + " "
			}
		}
		var body string
		switch lm.ActiveTab {
		case 0:
			body = lm.Left.Content
		case 2:
			body = lm.Right.Content
		default:
			body = lm.CenterContent()
		}
		var sb strings.Builder
		sb.WriteString(toolbar + "\n")
		sb.WriteString(strings.Join(tabs, "  ") + "\n")
		for _, line := range strings.Split(body, "\n") {
			sb.WriteString(truncate(line, width) + "\n")
		}
		return strings.TrimRight(sb.String(), "\n")
	}

	// Wide >= 115 cols: 3 columns with colored/ASCII flow connectors (» / « / ×).
	// Total width = 3*(colW+2) + 2*3 = 3*colW + 12.
	colW := (width - 12) / 3
	if colW < 28 {
		colW = 28
	}
	innerTitle := colW - 4
	if innerTitle < 6 {
		innerTitle = 6
	}
	leftHeader := truncate("Left · "+lm.Left.Title, innerTitle)
	centerTitle := "Center · Merged Result"
	if lm.Verified != "" {
		centerTitle += " [" + lm.Verified + "]"
	}
	centerHeader := truncate(centerTitle, innerTitle)
	rightHeader := truncate("Right · "+lm.Right.Title, innerTitle)

	var sb strings.Builder
	sb.WriteString(toolbar + "\n")
	sb.WriteString(
		styleFor(pal.Primary, color).Render("╭─ "+padRight(leftHeader, innerTitle)+" ─╮") + "   " +
			styleFor(pal.Success, color).Render("╭─ "+padRight(centerHeader, innerTitle)+" ─╮") + "   " +
			styleFor(pal.Warning, color).Render("╭─ "+padRight(rightHeader, innerTitle)+" ─╮") + "\n",
	)
	for i, h := range lm.Hunks {
		mark := " "
		if i == lm.Focused {
			mark = "▸"
		}
		lConn := " » "
		rConn := " « "
		centerText := hunkCenterText(h)
		switch h.Choice {
		case "right":
			lConn = "   "
			rConn = " « "
		case "skip":
			lConn = " × "
			rConn = " × "
			centerText = "(skipped)"
		default:
			if h.Conflict && !color {
				centerText = "[!] " + centerText
			}
		}
		lLines := strings.Split(h.Left, "\n")
		cLines := strings.Split(centerText, "\n")
		rLines := strings.Split(h.Right, "\n")
		rows := len(lLines)
		if len(cLines) > rows {
			rows = len(cLines)
		}
		if len(rLines) > rows {
			rows = len(rLines)
		}
		lPrefix := fmt.Sprintf("%s%d ", mark, i+1)
		nPrefix := fmt.Sprintf("%d ", i+1)
		for r := 0; r < rows; r++ {
			lt, ct, rt := "", "", ""
			if r < len(lLines) {
				lt = lLines[r]
			}
			if r < len(cLines) {
				ct = cLines[r]
			}
			if r < len(rLines) {
				rt = rLines[r]
			}
			lp, np := strings.Repeat(" ", len(lPrefix)), strings.Repeat(" ", len(nPrefix))
			if r == 0 {
				lp, np = lPrefix, nPrefix
			}
			lCell := padRight(truncate(lp+lt, colW), colW)
			cCell := padRight(truncate(np+ct, colW), colW)
			rCell := padRight(truncate(np+rt, colW), colW)
			sb.WriteString("│" + lCell + "│" + lConn + "│" + cCell + "│" + rConn + "│" + rCell + "│\n")
		}
	}
	sb.WriteString("╰" + strings.Repeat("─", colW) + "╯   ╰" + strings.Repeat("─", colW) + "╯   ╰" + strings.Repeat("─", colW) + "╯")
	return sb.String()
}

// RenderLanesView is a stateless convenience wrapper used by CLI/tests.
func RenderLanesView(left, right, center LanePane, width int, theme string) string {
	lm := NewLanesModel(left, right, theme)
	if center.Content != "" && len(lm.Hunks) == 0 {
		lm.Hunks = []LaneHunk{{Index: 0, Left: center.Content}}
	}
	return lm.Render(width)
}
