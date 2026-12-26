package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// BannerInfo is shown in the compact startup banner.
type BannerInfo struct {
	Version   string
	Repo      string
	Branch    string
	Languages string
	Files     int
	Provider  string
	Model     string
	Budget    int
}

// RenderBanner renders a minimal rounded box, wrapping on narrow widths.
func RenderBanner(width int, info BannerInfo) string {
	w := LayoutWidth(width)
	if w > 0 && width < w {
		w = width
	}
	inner := w - 4
	if inner < 10 {
		inner = 10
	}
	line1 := fmt.Sprintf("repo: %s (%s) · %s · %d files", info.Repo, info.Branch, info.Languages, info.Files)
	line2 := fmt.Sprintf("ai:   %s / %s · budget %dk", info.Provider, info.Model, info.Budget/1000)
	if info.Budget < 1000 {
		line2 = fmt.Sprintf("ai:   %s / %s · budget %d", info.Provider, info.Model, info.Budget)
	}
	title := " cos " + info.Version + " "
	lines := []string{}
	for _, l := range []string{line1, line2} {
		for _, wrapped := range wrapText(l, inner) {
			lines = append(lines, wrapped)
		}
	}
	topFill := w - 3 - lipglossWidth(title)
	if topFill < 0 {
		topFill = 0
	}
	var sb strings.Builder
	sb.WriteString("╭─" + title + strings.Repeat("─", topFill) + "╮\n")
	for _, l := range lines {
		sb.WriteString("│ " + padRight(truncate(l, inner), inner) + " │\n")
	}
	sb.WriteString("╰" + strings.Repeat("─", w-2) + "╯")
	return sb.String()
}

// RenderTokenBar renders a slim usage bar.
func RenderTokenBar(used, budget, width int) string {
	if budget <= 0 {
		budget = 1
	}
	segments := 10
	if width > 0 && width < 50 && segments > 6 {
		segments = 6
	}
	ratio := float64(used) / float64(budget)
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	filled := int(ratio*float64(segments) + 0.5)
	if filled > segments {
		filled = segments
	}
	bar := strings.Repeat("█", filled) + strings.Repeat("░", segments-filled)
	return fmt.Sprintf("%s %s / %s tokens", bar, commaInt(used), commaInt(budget))
}

// RenderBadge renders a status badge (plain when color is off).
func RenderBadge(status string) string {
	s := strings.ToUpper(strings.TrimSpace(status))
	color := ShouldUseColor("auto")
	if !color {
		return s
	}
	pal := PaletteFor("dark")
	hex := pal.Muted
	switch s {
	case "PASS", "OK", "APPLIED":
		hex = pal.Success
	case "WARN":
		hex = pal.Warning
	case "FAIL", "REJECTED":
		hex = pal.Error
	}
	return styleFor(hex, color).Bold(true).Render(s)
}

// RenderTable renders a minimal responsive table with auto-truncation.
func RenderTable(headers []string, rows [][]string, width int) string {
	w := LayoutWidth(width)
	n := len(headers)
	if n == 0 {
		return ""
	}
	widths := make([]int, n)
	for i, h := range headers {
		widths[i] = lipglossWidth(h)
	}
	for _, r := range rows {
		for i := 0; i < n && i < len(r); i++ {
			if l := lipglossWidth(r[i]); l > widths[i] {
				widths[i] = l
			}
		}
	}
	// Total width with separators (3 chars per separator).
	total := func() int {
		t := 0
		for _, cw := range widths {
			t += cw
		}
		return t + 3*(n-1)
	}
	for total() > w {
		// Shrink the widest column by one.
		idx := 0
		for i := range widths {
			if widths[i] > widths[idx] {
				idx = i
			}
		}
		if widths[idx] <= 3 {
			break
		}
		widths[idx]--
	}
	formatRow := func(cells []string) string {
		parts := make([]string, n)
		for i := 0; i < n; i++ {
			cell := ""
			if i < len(cells) {
				cell = cells[i]
			}
			parts[i] = padRight(truncate(cell, widths[i]), widths[i])
		}
		return strings.TrimRight(strings.Join(parts, " | "), " ")
	}
	var sb strings.Builder
	sb.WriteString(formatRow(headers) + "\n")
	ruleLen := total()
	if ruleLen > w {
		ruleLen = w
	}
	sb.WriteString(strings.Repeat("─", ruleLen))
	for _, r := range rows {
		sb.WriteString("\n" + formatRow(r))
	}
	return sb.String()
}

// StatusBarInfo is the data shown in the 1-2 line top status bar.
type StatusBarInfo struct {
	Repo      string
	Branch    string
	Languages string
	Files     int
	ModeText  string
}

// RenderStatusBar renders the minimal top status bar: one text line plus a
// hairline. It reflows to two text lines below 72 columns.
func RenderStatusBar(width int, info StatusBarInfo) string {
	w := width
	if w <= 0 {
		w = 80
	}
	repo := info.Repo
	if repo == "" {
		repo = "repo"
	}
	branch := info.Branch
	if branch == "" {
		branch = "local"
	}
	langs := info.Languages
	if langs == "" {
		langs = "none"
	}
	mode := info.ModeText
	if mode == "" {
		mode = "Local · MCP ready"
	}
	main := fmt.Sprintf("cos · %s (%s) · %s · %d files", repo, branch, langs, info.Files)
	var lines []string
	if w < 72 {
		for _, l := range wrapText(main, w) {
			lines = append(lines, l)
		}
		for _, l := range wrapText(mode, w) {
			lines = append(lines, l)
		}
	} else {
		lines = append(lines, truncate(main+" · "+mode, w))
	}
	lines = append(lines, strings.Repeat("─", w))
	return strings.Join(lines, "\n")
}

// RenderContextPill renders the muted context pill shown above an AI reply.
func RenderContextPill(text string, theme string, width int) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	if width > 0 {
		text = truncate(text, width)
	}
	pal := PaletteFor(theme)
	return styleFor(pal.Muted, ShouldUseColor(theme)).Render(text)
}

// RenderPopup renders a floating rounded selection menu directly above the
// composer box for @ files/symbols. Shows at most 8 rows with a full-width
// highlighted active row.
func RenderPopup(title string, items []string, selected int, width int, theme string) string {
	rows := make([]popupRow, len(items))
	for i, it := range items {
		rows[i] = popupRow{name: it}
	}
	return renderPopupRows(title, rows, selected, width, theme)
}

type popupRow struct {
	name string
	desc string
}

// RenderSlashPopup renders an OpenCode-style two-column command menu with a
// full-width emerald highlight bar on the active row.
func RenderSlashPopup(title string, cmds []slashCommand, selected int, width int, theme string) string {
	rows := make([]popupRow, len(cmds))
	for i, c := range cmds {
		rows[i] = popupRow{name: c.name, desc: c.desc}
	}
	return renderPopupRows(title, rows, selected, width, theme)
}

func renderPopupRows(title string, items []popupRow, selected int, width int, theme string) string {
	if len(items) == 0 {
		return ""
	}
	const maxRows = 8
	if selected < 0 {
		selected = 0
	}
	if selected >= len(items) {
		selected = len(items) - 1
	}
	start := 0
	if selected >= maxRows {
		start = selected - maxRows + 1
	}
	end := start + maxRows
	if end > len(items) {
		end = len(items)
	}
	rows := items[start:end]
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)

	boxW := width
	if boxW < 36 {
		boxW = 36
	}
	inner := boxW - 4
	nameCol := 18
	if inner < 40 {
		nameCol = 14
	}
	hasDesc := false
	for _, r := range rows {
		if r.desc != "" {
			hasDesc = true
			break
		}
	}

	var renderedRows []string
	for i, r := range rows {
		idx := start + i
		isActive := idx == selected
		var line string
		if hasDesc {
			descW := inner - nameCol - 3
			if descW < 8 {
				descW = 8
			}
			left := padRight(truncate(r.name, nameCol), nameCol)
			right := padRight(truncate(r.desc, descW), descW)
			if isActive && useColor {
				line = lipgloss.NewStyle().
					Width(inner).
					Background(lipgloss.Color(pal.Primary)).
					Foreground(lipgloss.Color("#04150a")).
					Bold(true).
					Render(" " + left + " " + right)
			} else if isActive {
				line = "▸ " + left + " " + right
			} else if useColor {
				line = " " + styleFor(pal.Text, true).Render(left) + " " + styleFor(pal.Muted, true).Render(right)
			} else {
				line = "  " + left + " " + right
			}
		} else {
			txt := padRight(truncate(r.name, inner-2), inner-2)
			if isActive && useColor {
				line = lipgloss.NewStyle().
					Width(inner).
					Background(lipgloss.Color(pal.Primary)).
					Foreground(lipgloss.Color("#04150a")).
					Bold(true).
					Render(" " + txt)
			} else if isActive {
				line = "▸ " + txt
			} else {
				line = "  " + txt
			}
		}
		renderedRows = append(renderedRows, line)
	}

	body := strings.Join(renderedRows, "\n")
	if !useColor {
		topTitle := " " + truncate(title, boxW-6) + " "
		fill := boxW - 3 - lipglossWidth(topTitle)
		if fill < 0 {
			fill = 0
		}
		var sb strings.Builder
		sb.WriteString("╭─" + topTitle + strings.Repeat("─", fill) + "╮\n")
		for _, ln := range renderedRows {
			sb.WriteString("│ " + padRight(truncate(ln, inner), inner) + " │\n")
		}
		sb.WriteString("╰" + strings.Repeat("─", boxW-2) + "╯")
		return sb.String()
	}

	return lipgloss.NewStyle().
		Width(boxW-2).
		Padding(0, 1).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(pal.Border)).
		Background(lipgloss.Color(pal.Surface)).
		Render(body)
}

func commaInt(n int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	var out []byte
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, c)
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

func wrapText(s string, width int) []string {
	if width <= 0 {
		return []string{s}
	}
	if lipglossWidth(s) <= width {
		return []string{s}
	}
	words := strings.Fields(s)
	var lines []string
	cur := ""
	for _, wd := range words {
		if cur == "" {
			cur = wd
			continue
		}
		if lipglossWidth(cur)+1+lipglossWidth(wd) <= width {
			cur += " " + wd
		} else {
			lines = append(lines, cur)
			cur = wd
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

func truncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= width {
		return s
	}
	if width <= 1 {
		return string(runes[:width])
	}
	return string(runes[:width-1]) + "…"
}

func padRight(s string, width int) string {
	l := lipglossWidth(s)
	if l >= width {
		return s
	}
	return s + strings.Repeat(" ", width-l)
}

// lipglossWidth is a small helper that counts visible runes.
func lipglossWidth(s string) int {
	return len([]rune(s))
}
