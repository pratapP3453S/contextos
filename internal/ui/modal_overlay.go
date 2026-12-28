package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// modalBounds records the exact screen coordinates of the active floating modal
// and its clickable [✕ esc] / [ Cancel ] controls.
type modalBounds struct {
	active   bool
	x, y     int
	w, h     int
	closeX1  int
	closeX2  int
	closeY   int
	cancelX1 int
	cancelX2 int
	cancelY  int
}

func (b modalBounds) hitCloseOrCancel(mx, my int) bool {
	if !b.active {
		return false
	}
	if my == b.closeY && mx >= b.closeX1 && mx < b.closeX2 {
		return true
	}
	if my == b.cancelY && mx >= b.cancelX1 && mx < b.cancelX2 {
		return true
	}
	return false
}

func (b modalBounds) hitOutside(mx, my int) bool {
	if !b.active {
		return false
	}
	return mx < b.x || mx >= b.x+b.w || my < b.y || my >= b.y+b.h
}

func modalTitleForState(state string) string {
	switch state {
	case "mcp_menu":
		return "MCP Server Setup"
	case "providers":
		return "AI Providers"
	case "provider_form":
		return "Provider Profile"
	case "tree_picker":
		return "Conversations"
	case "graph_view":
		return "Chat Branch Graph"
	case "lanes_view":
		return "Parallel Lanes"
	case "commit_modal":
		return "Smart Commit"
	case "settings_modal":
		return "Settings"
	case "confirm_modal":
		return "Confirm Action"
	case "choice_modal":
		return "Select Options"
	case "help_modal":
		return "ContextOS Help & Shortcuts"
	case "code_editor":
		return "Code & Diff Editor"
	default:
		return "ContextOS"
	}
}

func isLargeModal(state string) bool {
	switch state {
	case "settings_modal", "help_modal", "providers", "provider_form",
		"tree_picker", "graph_view", "lanes_view", "commit_modal":
		return true
	}
	return false
}

func isXLModal(state string) bool {
	return state == "code_editor"
}

// RenderModalOverlay keeps adaptive sizing for compact dialogs.
func RenderModalOverlay(base, title, content string, termW, termH int, theme string) (string, modalBounds) {
	return RenderModalOverlaySized(base, title, content, termW, termH, theme, false)
}

// RenderModalOverlayXL renders an ~80%-screen modal (used by the IDE code & diff editor).
func RenderModalOverlayXL(base, title, content string, termW, termH int, theme string) (string, modalBounds) {
	return renderModalOverlayMode(base, title, content, termW, termH, theme, "xl")
}

// RenderModalOverlaySized composites a floating 3D rounded modal card with clickable
// [✕ esc] and [ Cancel ] controls centered over a dimmed frosted backdrop of base.
// When large is true, width and height stay fixed so switching tabs never jumps.
func RenderModalOverlaySized(base, title, content string, termW, termH int, theme string, large bool) (string, modalBounds) {
	mode := "auto"
	if large {
		mode = "large"
	}
	return renderModalOverlayMode(base, title, content, termW, termH, theme, mode)
}

func renderModalOverlayMode(base, title, content string, termW, termH int, theme string, mode string) (string, modalBounds) {
	if termW <= 0 {
		termW = 80
	}
	if termH <= 0 {
		termH = 24
	}
	useColor := ShouldUseColor(theme)
	pal := PaletteFor(theme)

	// Normalize base screen into exactly termH dimmed plain-rune rows.
	rawBase := strings.Split(strings.ReplaceAll(base, "\r\n", "\n"), "\n")
	baseRunes := make([][]rune, termH)
	for i := 0; i < termH; i++ {
		var r []rune
		if i < len(rawBase) {
			r = []rune(stripANSI(rawBase[i]))
		}
		if len(r) < termW {
			pad := make([]rune, termW-len(r))
			for j := range pad {
				pad[j] = ' '
			}
			r = append(r, pad...)
		} else if len(r) > termW {
			r = r[:termW]
		}
		baseRunes[i] = r
	}

	// Build modal inner lines and cap height so dimmed backdrop shows on all sides.
	maxInnerW := maxInt(termW-10, 32)
	if maxInnerW > 106 {
		maxInnerW = 106
	}
	maxBodyH := maxInt(termH-9, 3) // leaves >= 2 backdrop rows top/bottom + modal chrome
	if mode == "large" {
		if maxInnerW > 96 {
			maxInnerW = 96
		}
		if maxBodyH > 26 {
			maxBodyH = 26
		}
	} else if mode == "xl" {
		maxInnerW = maxInt(termW*88/100-4, minInt(termW-4, 48))
		maxBodyH = maxInt(termH*88/100-6, minInt(termH-6, 12))
	}
	rawLines := strings.Split(strings.TrimRight(strings.ReplaceAll(content, "\r\n", "\n"), "\n"), "\n")
	contentW := lipgloss.Width(title) + 18
	if mode == "large" || mode == "xl" {
		contentW = maxInnerW
	}
	var lines []string
	for _, ln := range rawLines {
		lw := lipgloss.Width(ln)
		if lw > maxInnerW {
			wrapped := lipgloss.NewStyle().Width(maxInnerW).Render(ln)
			for _, wl := range strings.Split(wrapped, "\n") {
				cl := strings.TrimRight(wl, " ")
				lines = append(lines, cl)
				if cw := lipgloss.Width(cl); cw > contentW {
					contentW = cw
				}
			}
			continue
		}
		lines = append(lines, ln)
		if lw > contentW {
			contentW = lw
		}
	}
	if contentW > maxInnerW {
		contentW = maxInnerW
	}
	if contentW < 36 && termW >= 44 {
		contentW = 36
	}

	if len(lines) > maxBodyH {
		lines = append(lines[:maxBodyH-1], styleFor(pal.Muted, useColor).Render("… (use ↑/↓ or pgup/pgdn to scroll)"))
	} else if (mode == "large" || mode == "xl") && len(lines) < maxBodyH {
		for len(lines) < maxBodyH {
			lines = append(lines, "")
		}
	}

	innerW := contentW + 2 // 1-space horizontal padding each side
	boxW := innerW + 2     // rounded borders

	surfHex := "#0e1a15"
	bgSeq := "\x1b[48;2;14;26;21m"
	borderHex := "#1f332b"
	ruleHex := "#182a22"
	chipBG := "#16251f"
	dimHex := "#38433f"
	if theme == "light" {
		surfHex = "#ffffff"
		bgSeq = "\x1b[48;2;255;255;255m"
		borderHex = "#cbd5e1"
		ruleHex = "#dbe4ea"
		chipBG = "#e2e8f0"
		dimHex = "#cbd5e1"
	}
	if !useColor {
		bgSeq = ""
	}

	surf := lipgloss.Color(surfHex)
	onSurf := func(fg string) lipgloss.Style {
		s := lipgloss.NewStyle().Background(surf)
		if fg != "" {
			s = s.Foreground(lipgloss.Color(fg))
		}
		return s
	}
	bSt := onSurf(borderHex)
	dimSt := lipgloss.NewStyle().Foreground(lipgloss.Color(dimHex))
	if !useColor {
		bSt = lipgloss.NewStyle()
		dimSt = lipgloss.NewStyle()
		onSurf = func(string) lipgloss.Style { return lipgloss.NewStyle() }
	}

	closeLbl := " ✕ esc "
	cancelLbl := " Cancel "
	closeChip := lipgloss.NewStyle().Foreground(lipgloss.Color(pal.Text)).Background(lipgloss.Color(chipBG)).Render(closeLbl)
	cancelChip := lipgloss.NewStyle().Foreground(lipgloss.Color(pal.Text)).Background(lipgloss.Color(chipBG)).Render(cancelLbl)
	if !useColor {
		closeLbl = "[x esc]"
		cancelLbl = "[Cancel]"
		closeChip = closeLbl
		cancelChip = cancelLbl
	}

	titleLeft := onSurf(pal.Primary).Bold(true).Render("● ") + onSurf(pal.Text).Bold(true).Render(truncate(title, maxInt(contentW-12, 10)))
	hdrGap := maxInt(contentW-lipgloss.Width(titleLeft)-lipgloss.Width(closeChip), 1)
	hdrLine := titleLeft + onSurf("").Render(strings.Repeat(" ", hdrGap)) + closeChip

	ftrLeft := onSurf(pal.Muted).Render(truncate("esc back · click outside", maxInt(contentW-lipgloss.Width(cancelChip)-2, 8)))
	ftrGap := maxInt(contentW-lipgloss.Width(ftrLeft)-lipgloss.Width(cancelChip), 1)
	ftrLine := ftrLeft + onSurf("").Render(strings.Repeat(" ", ftrGap)) + cancelChip

	divider := onSurf(ruleHex).Render(" " + strings.Repeat("─", contentW) + " ")

	card := make([]string, 0, len(lines)+6)
	card = append(card, bSt.Render("╭"+strings.Repeat("─", innerW)+"╮"))
	card = append(card, bSt.Render("│")+onSurf("").Render(" ")+hdrLine+onSurf("").Render(" ")+bSt.Render("│"))
	card = append(card, bSt.Render("│")+divider+bSt.Render("│"))
	for _, ln := range lines {
		vis := lipgloss.Width(ln)
		if vis > contentW {
			ln = truncate(ln, contentW)
			vis = lipgloss.Width(ln)
		}
		if bgSeq != "" {
			ln = bgSeq + strings.ReplaceAll(strings.ReplaceAll(ln, "\x1b[0m", "\x1b[0m"+bgSeq), "\x1b[m", "\x1b[m"+bgSeq)
		}
		pad := maxInt(contentW-vis, 0)
		card = append(card, bSt.Render("│")+onSurf("").Render(" ")+ln+onSurf("").Render(strings.Repeat(" ", pad+1))+bSt.Render("│"))
	}
	card = append(card, bSt.Render("│")+divider+bSt.Render("│"))
	card = append(card, bSt.Render("│")+onSurf("").Render(" ")+ftrLine+onSurf("").Render(" ")+bSt.Render("│"))
	card = append(card, bSt.Render("╰"+strings.Repeat("─", innerW)+"╯"))

	boxTotalW := boxW
	boxTotalH := len(card)
	startX := maxInt((termW-boxTotalW)/2, 0)
	startY := maxInt((termH-boxTotalH)/2, 0)

	closeX1 := startX + 2 + lipgloss.Width(titleLeft) + hdrGap
	cancelX1 := startX + 2 + lipgloss.Width(ftrLeft) + ftrGap
	bounds := modalBounds{
		active:   true,
		x:        startX,
		y:        startY,
		w:        boxW,
		h:        boxTotalH,
		closeX1:  closeX1,
		closeX2:  closeX1 + lipgloss.Width(closeChip),
		closeY:   startY + 1,
		cancelX1: cancelX1,
		cancelX2: cancelX1 + lipgloss.Width(cancelChip),
		cancelY:  startY + len(lines) + 4,
	}

	out := make([]string, termH)
	for row := 0; row < termH; row++ {
		if row < startY || row >= startY+boxTotalH {
			out[row] = dimSt.Render(string(baseRunes[row]))
			continue
		}
		cardLine := card[row-startY]
		left := ""
		if startX > 0 {
			left = dimSt.Render(string(baseRunes[row][:startX]))
		}
		rightStart := startX + boxTotalW
		right := ""
		if rightStart < termW {
			right = dimSt.Render(string(baseRunes[row][rightStart:]))
		}
		out[row] = left + cardLine + right
	}
	return strings.Join(out, "\n"), bounds
}

// stripANSI removes CSI/OSC escape sequences so the dimmed backdrop renders cleanly.
func stripANSI(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	n := len(s)
	for i := 0; i < n; i++ {
		if s[i] == '\x1b' && i+1 < n {
			next := s[i+1]
			if next == '[' {
				i += 2
				for i < n && (s[i] < 0x40 || s[i] > 0x7e) {
					i++
				}
				continue
			}
			if next == ']' {
				i += 2
				for i < n {
					if s[i] == '\x07' {
						break
					}
					if s[i] == '\x1b' && i+1 < n && s[i+1] == '\\' {
						i++
						break
					}
					i++
				}
				continue
			}
		}
		out.WriteByte(s[i])
	}
	return out.String()
}
