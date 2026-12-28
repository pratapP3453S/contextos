package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// COSLogoPixels is the 18x18 pixel grid sampled from the official ContextOS
// rounded graphite & glowing-emerald C-cube logo. Rendered with ANSI half-blocks
// (▀) so terminals show a crisp, true-color icon.
var COSLogoPixels = [18][18]string{
	{"", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", ""},
	{"", "", "", "", "", "", "", "", "#3a4345", "#364041", "", "", "", "", "", "", "", ""},
	{"", "", "", "", "", "", "#424b4d", "#394244", "#323c3e", "#2d3739", "#2d3638", "#2f3739", "", "", "", "", "", ""},
	{"", "", "", "", "#4b5355", "#424b4d", "#3a4446", "#374142", "#30403e", "#2c3c3a", "#2a3435", "#262f31", "#252f31", "#293333", "", "", "", ""},
	{"", "", "", "#4b5355", "#41494c", "#3e474a", "#3b4948", "#1aea8c", "#18e788", "#2ae688", "#25e78b", "#253533", "#212a2c", "#1e2627", "#22282b", "", "", ""},
	{"", "", "#464f51", "#535e5f", "#4b5557", "#22e288", "#1fe285", "#2ce98e", "#101d1b", "#101c1a", "#28e98f", "#26e287", "#24e58a", "#222d2d", "#263232", "#1e2628", "", ""},
	{"", "", "#2c3135", "#2f3639", "#25e78b", "#1ae584", "#0d1716", "#101819", "#151f1e", "#141f1e", "#152120", "#1a2a27", "#21ea8c", "#26e388", "#14191c", "#141a1c", "", ""},
	{"", "", "#2a2e32", "#262b2f", "#21e287", "#40ca8a", "#101617", "", "", "", "", "#202d2c", "#213a33", "#21e388", "#13191b", "#171d1f", "", ""},
	{"", "", "#272c2f", "#23282c", "#22e289", "#3cc586", "#121b1b", "", "", "", "", "", "#213e34", "#1de88a", "", "", "", ""},
	{"", "", "#23282c", "#1f2428", "#21e185", "#3ec687", "#14211f", "", "", "", "", "", "#17201f", "#151f1e", "", "", "", ""},
	{"", "", "#1e2628", "#192123", "#23e288", "#3dc687", "#192524", "", "", "", "", "#243231", "#131c1c", "#131d1c", "#192324", "#212c2b", "", ""},
	{"", "", "#1a2023", "#161b1e", "#20e485", "#1ce88b", "#162622", "#1d2928", "#273433", "#2d3c3c", "#2d3c3c", "#2e413f", "#1fe487", "#299863", "#182222", "#16201f", "", ""},
	{"", "", "#191d21", "#13171b", "#141b1d", "#24e489", "#28e78a", "#20eb8e", "#253333", "#293838", "#21eb90", "#1ce889", "#1ee485", "#131e1d", "#131c1c", "#172220", "", ""},
	{"", "", "", "#171b1e", "#13171b", "#141b1b", "#182826", "#18e98a", "#24e387", "#1de589", "#14ec89", "#142320", "#0f1718", "#121b1a", "#16201f", "", "", ""},
	{"", "", "", "", "#1a2223", "#161f1f", "#151f1f", "#182322", "#243734", "#1a2a27", "#0b1212", "#0e1316", "#111a1b", "#172220", "", "", "", ""},
	{"", "", "", "", "", "", "#1b2625", "#1a2524", "#212d2c", "#121919", "#0d1112", "#13191b", "", "", "", "", "", ""},
	{"", "", "", "", "", "", "", "", "#232f2e", "#151c1c", "", "", "", "", "", "", "", ""},
	{"", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", ""},
}

// COSLogoLines is the plain monochrome fallback when color is disabled.
var COSLogoLines = []string{
	"   ▄████████▄   ",
	"  ███▀▀▀▀▀▀███  ",
	"  ██        ▀▀  ",
	"  ██            ",
	"  ██        ▄▄  ",
	"  ███▄▄▄▄▄▄███  ",
	"   ▀████████▀   ",
}

// RenderLogo renders the true-color half-block C-cube icon (or plain fallback).
func RenderLogo(theme string) string {
	if !ShouldUseColor(theme) {
		return strings.Join(COSLogoLines, "\n")
	}
	var out []string
	for y := 0; y < 18; y += 2 {
		var row strings.Builder
		for x := 0; x < 18; x++ {
			top := COSLogoPixels[y][x]
			bot := COSLogoPixels[y+1][x]
			switch {
			case top == "" && bot == "":
				row.WriteByte(' ')
			case top != "" && bot == "":
				row.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(top)).Render("▀"))
			case top == "" && bot != "":
				row.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(bot)).Render("▄"))
			default:
				row.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(top)).Background(lipgloss.Color(bot)).Render("▀"))
			}
		}
		out = append(out, row.String())
	}
	if len(out) > 2 && strings.TrimSpace(out[0]) == "" {
		out = out[1:]
	}
	return strings.Join(out, "\n")
}

// RenderHeaderBar draws a minimal, refined top bar without the sidebar toggle.
func RenderHeaderBar(width int, info StatusBarInfo, chatTitle, updateTag, theme string) string {
	bar, _, _ := RenderHeaderBarWithToggle(width, info, chatTitle, updateTag, theme, false, false)
	return bar
}

// RenderHeaderBarWithToggle draws the top bar plus an optional clickable
// right-sidebar open/close pill on row 0, returning its horizontal hit range.
func RenderHeaderBarWithToggle(width int, info StatusBarInfo, chatTitle, updateTag, theme string, showToggle, sidebarOpen bool) (string, int, int) {
	w := width
	if w <= 0 {
		w = 80
	}
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)

	pillBG := pal.Highlight
	softBG := pal.Surface
	if theme == "light" {
		pillBG = "#d1fae5"
		softBG = "#eef2f7"
	}
	pill := func(bgHex, fg, txt string, bold bool) string {
		st := lipgloss.NewStyle().Background(lipgloss.Color(bgHex)).Foreground(lipgloss.Color(fg))
		if bold {
			st = st.Bold(true)
		}
		return st.Render(" " + txt + " ")
	}

	mark := "C"
	brand := "cos"
	if useColor {
		mark = lipgloss.NewStyle().Background(lipgloss.Color(pillBG)).Foreground(lipgloss.Color(pal.Primary)).Bold(true).Render(" C ")
		brand = styleFor(pal.Text, true).Bold(true).Render("cos")
	}
	repo := info.Repo
	if repo == "" {
		repo = "repo"
	}
	branch := info.Branch
	if branch == "" {
		branch = "local"
	}
	title := strings.TrimSpace(chatTitle)
	if title == "" {
		title = "Main"
	}
	sep := styleFor(pal.Border, useColor).Render(" │ ")

	titlePill := "● " + truncate(title, 28)
	if useColor {
		titlePill = lipgloss.NewStyle().Background(lipgloss.Color(pillBG)).Foreground(lipgloss.Color(pal.Primary)).Bold(true).Render(" ● ") +
			lipgloss.NewStyle().Background(lipgloss.Color(pillBG)).Foreground(lipgloss.Color(pal.Text)).Bold(true).Render(truncate(title, 28)+" ")
	}
	left := mark + brand + sep + titlePill
	if w < 72 {
		left = mark + " " + brand + " · " + truncate(repo, 18) + " (" + truncate(branch, 12) + ")"
	}

	mode := info.ModeText
	if mode == "" {
		mode = "Local · MCP ready"
	}
	isLocal := strings.HasPrefix(strings.ToLower(mode), "local")
	rightParts := []string{}
	if updateTag != "" {
		badge := "↑ /update " + updateTag
		if useColor {
			badge = styleFor(pal.Warning, true).Bold(true).Render(badge)
		}
		rightParts = append(rightParts, badge)
	}
	if w >= 72 {
		repoBadge := fmt.Sprintf("%s (%s) · %d files", repo, branch, info.Files)
		rightParts = append(rightParts, styleFor(pal.Muted, useColor).Render(repoBadge))
	}
	modeStyled := mode
	if useColor {
		if isLocal {
			modeStyled = pill(softBG, pal.Muted, "● "+mode, false)
		} else {
			modeStyled = pill(pillBG, pal.Primary, "● "+mode, true)
		}
	}
	rightParts = append(rightParts, modeStyled)

	togglePill := ""
	if showToggle {
		lbl := " ▸ panel "
		tBG, tFG := "#18221e", pal.Muted
		if !sidebarOpen {
			lbl = " ◂ panel "
			tBG, tFG = "#143325", pal.Primary
		}
		if theme == "light" {
			tBG = "#e2e8f0"
			if !sidebarOpen {
				tBG = "#d1fae5"
			}
		}
		if useColor {
			togglePill = lipgloss.NewStyle().
				Foreground(lipgloss.Color(tFG)).
				Background(lipgloss.Color(tBG)).
				Render(lbl)
		} else {
			togglePill = "[panel]"
		}
		rightParts = append(rightParts, togglePill)
	}
	right := strings.Join(rightParts, sep)

	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	var top string
	btnX1, btnX2 := 0, 0
	if gap >= 2 {
		top = left + strings.Repeat(" ", gap) + right
		if togglePill != "" {
			btnW := lipgloss.Width(togglePill)
			btnX2 = lipgloss.Width(top)
			btnX1 = btnX2 - btnW
		}
	} else {
		top = truncate(left+"  "+mode, w)
	}
	rule := styleFor(pal.Border, useColor).Render(strings.Repeat("─", w))
	return top + "\n" + rule, btnX1, btnX2
}

// RenderScrollbar draws a 1-column clickable vertical scrollbar with ▲ top and
// ▼ bottom buttons, proportional thumb, and subtle track.
func RenderScrollbar(height, yOffset, totalLines int, focused bool, theme string) string {
	if height <= 0 {
		return ""
	}
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)
	scrollable := totalLines > height
	atTop := yOffset <= 0
	atBot := !scrollable || yOffset >= totalLines-height

	trackHex := "#182a22"
	thumbHex := "#248f5f"
	dimHex := "#2d3c35"
	if focused {
		thumbHex = pal.Primary
	}
	if theme == "light" {
		trackHex = "#e2e8f0"
		thumbHex = "#059669"
		dimHex = "#cbd5e1"
	}
	topFG, botFG := pal.Primary, pal.Primary
	if atTop {
		topFG = dimHex
	}
	if atBot {
		botFG = dimHex
	}

	if height < 3 {
		rows := make([]string, height)
		for i := range rows {
			rows[i] = styleFor(trackHex, useColor).Render("│")
		}
		return strings.Join(rows, "\n")
	}

	trackH := height - 2
	thumbStart, thumbLen := 0, 0
	if scrollable && trackH > 0 {
		thumbLen = int(float64(trackH)*float64(height)/float64(totalLines) + 0.5)
		if thumbLen < 1 {
			thumbLen = 1
		}
		if thumbLen > trackH {
			thumbLen = trackH
		}
		maxOff := totalLines - height
		if maxOff > 0 && trackH > thumbLen {
			thumbStart = int(float64(yOffset)*float64(trackH-thumbLen)/float64(maxOff) + 0.5)
		}
	}

	rows := make([]string, 0, height)
	rows = append(rows, styleFor(topFG, useColor).Render("▲"))
	for i := 0; i < trackH; i++ {
		if scrollable && i >= thumbStart && i < thumbStart+thumbLen {
			rows = append(rows, styleFor(thumbHex, useColor).Render("┃"))
		} else {
			rows = append(rows, styleFor(trackHex, useColor).Render("│"))
		}
	}
	rows = append(rows, styleFor(botFG, useColor).Render("▼"))
	return strings.Join(rows, "\n")
}

// RenderDrawerHandle draws a 1-column centered vertical drawer tab (› to close
// when open, ‹ to open when closed) with generous 3-row click bounds.
func RenderDrawerHandle(height int, sidebarOpen bool, theme string) (string, int, int) {
	if height < 3 {
		return "", 0, 0
	}
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)
	mid := height / 2
	glyph := "‹"
	if sidebarOpen {
		glyph = "›"
	}
	stemHex := "#1f332b"
	tabBG := "#123326"
	if theme == "light" {
		stemHex = "#059669"
		tabBG = "#d1fae5"
	}
	rows := make([]string, height)
	for i := 0; i < height; i++ {
		switch i {
		case mid - 1:
			rows[i] = styleFor(stemHex, useColor).Render("╷")
		case mid:
			if useColor {
				rows[i] = lipgloss.NewStyle().Foreground(lipgloss.Color(pal.Primary)).Background(lipgloss.Color(tabBG)).Bold(true).Render(glyph)
			} else {
				rows[i] = glyph
			}
		case mid + 1:
			rows[i] = styleFor(stemHex, useColor).Render("╵")
		default:
			rows[i] = " "
		}
	}
	return strings.Join(rows, "\n"), mid - 1, mid + 1
}

// RenderWelcomeScreen draws a calm, elevated launch view with the C-cube pixel
// logo beside repo metadata, update banner, and Quick Start pills.
func RenderWelcomeScreen(width, height int, info BannerInfo, modeText, updateTag, theme string) string {
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)

	version := info.Version
	if version == "" {
		version = "dev"
	}
	modeLine := modeText
	if modeLine == "" {
		modeLine = "Local · MCP ready"
	}

	title := "ContextOS " + version
	if useColor {
		title = styleFor(pal.Text, true).Bold(true).Render("ContextOS") +
			styleFor(pal.Muted, true).Render("  "+version)
	}
	repoLine := fmt.Sprintf("%s (%s) · %s · %d files", info.Repo, info.Branch, info.Languages, info.Files)
	metaLines := []string{
		"",
		title,
		styleFor(pal.Primary, useColor).Render(modeLine),
		styleFor(pal.Muted, useColor).Render(truncate(repoLine, maxInt(width-26, 20))),
	}
	if updateTag != "" {
		upd := fmt.Sprintf("/update to install %s", updateTag)
		if useColor {
			upd = styleFor(pal.Warning, true).Bold(true).Render("/update") +
				styleFor(pal.Muted, true).Render(" to install "+updateTag)
		}
		metaLines = append(metaLines, "", upd)
	}

	logo := RenderLogo(theme)
	var hero string
	if width >= 62 {
		hero = lipgloss.JoinHorizontal(lipgloss.Center, logo, "    ", strings.Join(metaLines, "\n"))
	} else {
		hero = strings.Join(append([]string{logo}, metaLines...), "\n")
	}

	blocks := []string{hero}
	if width >= 54 {
		chips := "Try: explain project  ·  /wiki  ·  /ai-provider  ·  /mcp  ·  /help"
		if useColor {
			chip := func(s string) string {
				bg := "#12261e"
				if theme == "light" {
					bg = "#e2f5ec"
				}
				return lipgloss.NewStyle().
					Foreground(lipgloss.Color(pal.Text)).
					Background(lipgloss.Color(bg)).
					Padding(0, 1).
					Render(s)
			}
			chips = strings.Join([]string{chip("explain project"), chip("/wiki"), chip("/ai-provider"), chip("/mcp"), chip("/help")}, "  ")
		}
		blocks = append(blocks, "", styleFor(pal.Muted, useColor).Render("Quick start"), chips)
		if strings.HasPrefix(strings.ToLower(modeLine), "local") {
			blocks = append(blocks, "", styleFor(pal.Muted, useColor).Render("No AI key configured — local answers run at 0 tokens. Add one via /ai-provider or connect /mcp."))
		}
	}

	content := strings.Join(blocks, "\n")
	if height < 10 {
		return content
	}
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, content)
}

// RenderMiniCOSAvatar draws a 5x3 rounded true-color C-cube profile icon
// matching the official ContextOS logo.
func RenderMiniCOSAvatar(theme string) []string {
	if !ShouldUseColor(theme) {
		return []string{"[cos]", "     ", "     "}
	}
	grid := [6][5]string{
		{"", "#3a4446", "#3a4446", "#3a4446", ""},
		{"#3a4446", "#1aea8c", "#1aea8c", "#1aea8c", "#253533"},
		{"#2c3135", "#1aea8c", "#101819", "#101819", "#1e2628"},
		{"#2c3135", "#1aea8c", "#101819", "#101819", "#1e2628"},
		{"#252f31", "#1aea8c", "#1aea8c", "#1aea8c", "#1e2628"},
		{"", "#1a2223", "#1a2223", "#1a2223", ""},
	}
	out := make([]string, 0, 3)
	for y := 0; y < 6; y += 2 {
		var row strings.Builder
		for x := 0; x < 5; x++ {
			top, bot := grid[y][x], grid[y+1][x]
			switch {
			case top == "" && bot == "":
				row.WriteByte(' ')
			case top != "" && bot == "":
				row.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(top)).Render("▀"))
			case top == "" && bot != "":
				row.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(bot)).Render("▄"))
			default:
				row.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(top)).Background(lipgloss.Color(bot)).Render("▀"))
			}
		}
		out = append(out, row.String())
	}
	return out
}

// RenderMiniUserAvatar draws a matching 5x3 rounded profile badge using the
// user's initial (or "U" when unset).
func RenderMiniUserAvatar(userName, theme string) []string {
	initial := "U"
	if t := strings.TrimSpace(userName); t != "" {
		r := []rune(strings.ToUpper(t))
		initial = string(r[0])
	}
	if !ShouldUseColor(theme) {
		return []string{"╭───╮", "│ " + initial + " │", "╰───╯"}
	}
	pal := PaletteFor(theme)
	bg := lipgloss.Color("#12261e")
	border := lipgloss.Color("#245c44")
	if theme == "light" {
		bg = lipgloss.Color("#e2f5ec")
		border = lipgloss.Color("#94c9b2")
	}
	bSt := lipgloss.NewStyle().Foreground(border).Background(bg)
	iSt := lipgloss.NewStyle().Foreground(lipgloss.Color(pal.Text)).Background(bg).Bold(true)
	sp := lipgloss.NewStyle().Background(bg).Render(" ")
	return []string{
		bSt.Render("╭───╮"),
		bSt.Render("│") + sp + iSt.Render(initial) + sp + bSt.Render("│"),
		bSt.Render("╰───╯"),
	}
}

// AssistantMarkdownWidth returns the safe inner wrap width for Markdown rendered
// inside RenderAssistantBubble so code blocks never overflow the 3D card border.
func AssistantMarkdownWidth(width int) int {
	maxBubble := maxInt(width*92/100, 32)
	if maxBubble > width-8 {
		maxBubble = width - 8
	}
	w := maxBubble - 6 // border (2) + horizontal padding (2) + safety (2)
	if w < 24 {
		w = 24
	}
	return w
}

// RenderUserCard keeps compatibility with callers that don't pass a user name.
func RenderUserCard(query string, width int, theme string) string {
	return RenderUserBubble(query, "", width, theme)
}

// RenderUserBubble draws a right-aligned WhatsApp-style 3D elevated chat bubble
// with uniform emerald-tinted surface, drop shadow, and user profile avatar.
func RenderUserBubble(query, userName string, width int, theme string) string {
	if width <= 0 {
		width = 80
	}
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)
	trimmed := strings.TrimRight(query, "\r\n")
	if !useColor {
		return "    [you] " + trimmed + " ⋮"
	}

	const avatarW = 5
	const gapW = 1
	const menuW = 2 // " ⋮"
	maxBubbleW := maxInt(width*68/100, 22)
	if limit := width - avatarW - gapW - menuW - 2; maxBubbleW > limit {
		maxBubbleW = maxInt(limit, 14)
	}
	maxTextW := maxInt(maxBubbleW-4, 10)

	var lines []string
	textW := 0
	for _, part := range strings.Split(trimmed, "\n") {
		if lipgloss.Width(part) <= maxTextW {
			lines = append(lines, part)
			if lw := lipgloss.Width(part); lw > textW {
				textW = lw
			}
			continue
		}
		wrapped := lipgloss.NewStyle().Width(maxTextW).Render(part)
		for _, wl := range strings.Split(wrapped, "\n") {
			cl := strings.TrimRight(wl, " ")
			lines = append(lines, cl)
			if lw := lipgloss.Width(cl); lw > textW {
				textW = lw
			}
		}
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	if textW < 4 {
		textW = 4
	}
	innerW := textW + 2 // 1-space padding each side
	bubbleW := innerW + 2

	cardBG := lipgloss.Color("#123326")
	borderHex := "#2a7f5c"
	if theme == "light" {
		cardBG = lipgloss.Color("#dcf5e9")
		borderHex = "#6fbf9b"
	}
	onCard := func(fg string) lipgloss.Style {
		s := lipgloss.NewStyle().Background(cardBG)
		if fg != "" {
			s = s.Foreground(lipgloss.Color(fg))
		}
		return s
	}
	bSt := onCard(borderHex)

	bRows := make([]string, 0, len(lines)+2)
	bRows = append(bRows, bSt.Render("╭"+strings.Repeat("─", innerW)+"╮"))
	for _, ln := range lines {
		pad := textW - lipgloss.Width(ln)
		row := bSt.Render("│") + onCard("").Render(" ") + onCard(pal.Text).Render(ln) + onCard("").Render(strings.Repeat(" ", pad+1)) + bSt.Render("│")
		bRows = append(bRows, row)
	}
	bRows = append(bRows, bSt.Render("╰"+strings.Repeat("─", innerW)+"╯"))

	avatar := RenderMiniUserAvatar(userName, theme)
	totalW := bubbleW + gapW + avatarW + menuW
	leftPad := maxInt(width-totalW, 0)
	padStr := strings.Repeat(" ", leftPad)

	avTop := maxInt((len(bRows)-len(avatar))/2, 0)
	menuRow := avTop + len(avatar)/2
	menuGlyph := styleFor(pal.Muted, true).Render(" ⋮")
	var out []string
	for i, br := range bRows {
		av := strings.Repeat(" ", avatarW)
		if i >= avTop && i-avTop < len(avatar) {
			av = avatar[i-avTop]
		}
		mg := strings.Repeat(" ", menuW)
		if i == menuRow {
			mg = menuGlyph
		}
		out = append(out, padStr+br+strings.Repeat(" ", gapW)+av+mg)
	}
	return strings.Join(out, "\n")
}

// RenderAssistantBubble draws a left-aligned 3D rounded ContextOS chat card with
// the official miniature C-cube logo on the left, subtle integrated header pill,
// and drop shadow bevel. Inner markdown lines keep clean terminal background so
// glamour syntax highlighting never shows jagged gray reset patches.
func RenderAssistantBubble(body, meta string, width int, theme string) string {
	if width <= 0 {
		width = 80
	}
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return ""
	}
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)
	if !useColor {
		hdr := "[cos]"
		if meta != "" {
			hdr += " · " + meta
		}
		return hdr + "\n" + trimmed
	}

	const avatarW = 5
	const gapW = 2
	maxBubbleW := maxInt(width*92/100, 32)
	if limit := width - avatarW - gapW - 2; maxBubbleW > limit {
		maxBubbleW = maxInt(limit, 24)
	}
	maxTextW := maxInt(maxBubbleW-4, 16)

	var lines []string
	// Integrated header row inside the bubble ("● cos · context: ...")
	hdrTxt := styleFor(pal.Primary, true).Bold(true).Render("● cos")
	if m := strings.TrimSpace(meta); m != "" {
		hdrTxt += styleFor(pal.Muted, true).Render("  ·  " + truncate(m, maxInt(maxTextW-8, 10)))
	}
	textW := lipgloss.Width(hdrTxt)
	for _, raw := range strings.Split(trimmed, "\n") {
		if lipgloss.Width(raw) <= maxTextW {
			lines = append(lines, raw)
			if lw := lipgloss.Width(raw); lw > textW {
				textW = lw
			}
			continue
		}
		// Soft-wrap wide plain lines without disturbing ANSI codes.
		wrapped := lipgloss.NewStyle().Width(maxTextW).Render(raw)
		for _, wl := range strings.Split(wrapped, "\n") {
			cl := strings.TrimRight(wl, " ")
			lines = append(lines, cl)
			if lw := lipgloss.Width(cl); lw > textW {
				textW = lw
			}
		}
	}
	if textW > maxTextW {
		textW = maxTextW
	}
	innerW := textW + 2

	borderHex := "#1f332b"
	if theme == "light" {
		borderHex = "#cbd5e1"
	}
	bSt := lipgloss.NewStyle().Foreground(lipgloss.Color(borderHex))

	bRows := make([]string, 0, len(lines)+3)
	bRows = append(bRows, bSt.Render("╭"+strings.Repeat("─", innerW)+"╮"))
	ideChip := ""
	if strings.Contains(trimmed, "⧉ copy #") {
		chipBG, chipFG := "#163326", "#7ef7b0"
		if theme == "light" {
			chipBG, chipFG = "#d1fae5", "#047857"
		}
		ideChip = lipgloss.NewStyle().Background(lipgloss.Color(chipBG)).Foreground(lipgloss.Color(chipFG)).Bold(true).Render(" ⧉ view ide ")
	}
	if ideChip != "" && lipgloss.Width(hdrTxt)+lipgloss.Width(ideChip)+2 <= textW {
		hdrGap := maxInt(textW-lipgloss.Width(hdrTxt)-lipgloss.Width(ideChip), 1)
		bRows = append(bRows, bSt.Render("│")+" "+hdrTxt+strings.Repeat(" ", hdrGap)+ideChip+" "+bSt.Render("│"))
	} else {
		hdrPad := maxInt(textW-lipgloss.Width(hdrTxt), 0)
		bRows = append(bRows, bSt.Render("│")+" "+hdrTxt+strings.Repeat(" ", hdrPad+1)+bSt.Render("│"))
	}
	for _, ln := range lines {
		vis := lipgloss.Width(ln)
		if vis > textW {
			ln = truncate(ln, textW)
			vis = lipgloss.Width(ln)
		}
		pad := maxInt(textW-vis, 0)
		bRows = append(bRows, bSt.Render("│")+" "+ln+strings.Repeat(" ", pad+1)+bSt.Render("│"))
	}
	bRows = append(bRows, bSt.Render("╰"+strings.Repeat("─", innerW)+"╯"))

	avatar := RenderMiniCOSAvatar(theme)
	var out []string
	for i, br := range bRows {
		av := strings.Repeat(" ", avatarW)
		if i < len(avatar) {
			av = avatar[i]
		}
		out = append(out, av+strings.Repeat(" ", gapW)+br)
	}
	return strings.Join(out, "\n")
}

// RenderComposerBox renders a rounded elevated composer card with a static cursor.
func RenderComposerBox(input, modeText, model string, budget, width int, theme string) string {
	return RenderComposerBoxWithCursor(input, modeText, model, budget, width, theme, true)
}

// RenderComposerBoxWithCursor renders a rounded elevated composer card with a
// uniform surface background (no ANSI reset patches behind text spans), focus
// border, hairline divider, blinking emerald cursor, and balanced split status bar.
// Callers MUST pass model="" when running in LocalOnly mode so no unconfigured
// default model name is displayed.
func RenderComposerBoxWithCursor(input, modeText, model string, budget, width int, theme string, cursorOn bool) string {
	return RenderComposerBoxFocused(input, modeText, model, budget, width, theme, cursorOn, true)
}

// RenderComposerBoxFocused renders a 3D floating rounded composer card with
// uniform surface background, drop shadow, mode & keycap pills, hairline
// divider, blinking emerald cursor, and unmistakably distinct focus states.
func RenderComposerBoxFocused(input, modeText, model string, budget, width int, theme string, cursorOn, focused bool) string {
	w := width
	if w < 30 {
		w = 30
	}
	boxW := w
	innerW := maxInt(boxW-4, 24) // inside borders + 1-cell horizontal padding each side
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)

	bLabel := fmt.Sprintf("%dk budget", budget/1000)
	if budget < 1000 {
		bLabel = fmt.Sprintf("%d budget", budget)
	}
	isLocal := strings.HasPrefix(strings.ToLower(modeText), "local")
	leftLabel := modeText
	if !isLocal && model != "" {
		leftLabel = model
	} else if !isLocal {
		leftLabel = strings.TrimSpace(strings.TrimPrefix(modeText, "AI:"))
	}

	if !useColor {
		arrow := "❯ "
		cursor := " "
		if cursorOn {
			cursor = "▌"
		}
		prompt := input
		if prompt == "" {
			ph := `Ask anything, or type / for commands…`
			if innerW < 44 {
				ph = "Ask anything… or /"
			}
			prompt = cursor + ph
		} else {
			prompt = input + cursor
		}
		meta := leftLabel + " · " + bLabel
		rule := strings.Repeat("─", innerW+2)
		row := func(s string) string {
			return "│ " + padRight(truncate(s, innerW), innerW) + " │"
		}
		return strings.Join([]string{
			"╭" + rule + "╮",
			row(arrow + prompt),
			"├" + rule + "┤",
			row(meta),
			"╰" + rule + "╯",
		}, "\n")
	}

	surf := lipgloss.Color(pal.Surface)
	borderHex := pal.Border
	ruleHex := "#1a2c24"
	pillBG := "#123326"
	keyBG := "#16251f"
	if theme == "light" {
		ruleHex = "#dde4ec"
		pillBG = "#d1fae5"
		keyBG = "#e2e8f0"
	}
	if isLocal {
		if theme == "light" {
			pillBG = "#e2e8f0"
		} else {
			pillBG = "#16211d"
		}
	}
	if focused {
		if theme == "light" {
			borderHex = "#059669"
		} else {
			borderHex = "#2a8f5f"
		}
	}
	onSurf := func(fg string) lipgloss.Style {
		s := lipgloss.NewStyle().Background(surf)
		if fg != "" {
			s = s.Foreground(lipgloss.Color(fg))
		}
		return s
	}
	padLine := func(content string) string {
		vis := lipgloss.Width(content)
		if vis < innerW {
			return content + onSurf("").Render(strings.Repeat(" ", innerW-vis))
		}
		return content
	}

	arrowColor := pal.Muted
	if focused {
		arrowColor = pal.Primary
	}
	arrow := onSurf(arrowColor).Bold(true).Render("❯") + onSurf("").Render(" ")
	cursor := onSurf("").Render(" ")
	if cursorOn && focused {
		cursor = onSurf(pal.Primary).Render("▌")
	}

	var inputLines []string
	if input == "" {
		ph := "Ask anything, or type / for commands…"
		if innerW < 44 {
			ph = "Ask anything… or /"
		}
		inputLines = []string{padLine(arrow + cursor + onSurf("").Render(" ") + onSurf(pal.Muted).Render(truncate(ph, maxInt(innerW-5, 10))))}
	} else {
		wrapW := maxInt(innerW-3, 12)
		var rawLines []string
		for _, part := range strings.Split(input, "\n") {
			if lipgloss.Width(part) <= wrapW {
				rawLines = append(rawLines, part)
				continue
			}
			wrapped := lipgloss.NewStyle().Width(wrapW).Render(part)
			wLines := strings.Split(wrapped, "\n")
			for j := range wLines {
				if j < len(wLines)-1 {
					wLines[j] = strings.TrimRight(wLines[j], " ")
				}
			}
			if trailing := len(part) - len(strings.TrimRight(part, " ")); trailing > 0 {
				wLines[len(wLines)-1] = strings.TrimRight(wLines[len(wLines)-1], " ") + strings.Repeat(" ", trailing)
			} else {
				wLines[len(wLines)-1] = strings.TrimRight(wLines[len(wLines)-1], " ")
			}
			rawLines = append(rawLines, wLines...)
		}
		for i, ln := range rawLines {
			prefix := arrow
			if i > 0 {
				prefix = onSurf("").Render("  ")
			}
			line := prefix + onSurf(pal.Text).Render(ln)
			if i == len(rawLines)-1 {
				line += cursor
			}
			inputLines = append(inputLines, padLine(line))
		}
	}

	divider := onSurf(ruleHex).Render(strings.Repeat("─", innerW))

	dotChar, dotFG, nameFG := "●", pal.Primary, pal.Text
	if isLocal {
		dotChar, dotFG, nameFG = "○", pal.Muted, pal.Muted
	}
	modelPill := lipgloss.NewStyle().Background(lipgloss.Color(pillBG)).Foreground(lipgloss.Color(dotFG)).Bold(true).Render(" "+dotChar+" ") +
		lipgloss.NewStyle().Background(lipgloss.Color(pillBG)).Foreground(lipgloss.Color(nameFG)).Bold(true).Render(truncate(leftLabel, maxInt(innerW/2, 16))+" ")
	statusLeft := modelPill + onSurf(pal.Muted).Render("  "+bLabel)
	if !focused {
		statusLeft += onSurf(pal.Muted).Render("  ·  reading chat")
	}

	keycap := func(lbl string) string {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(pal.Muted)).Background(lipgloss.Color(keyBG)).Render(" " + lbl + " ")
	}
	statusRight := ""
	if innerW >= 68 {
		statusRight = keycap("enter ↵") + onSurf("").Render(" ") + keycap("/ cmds") + onSurf("").Render(" ") + keycap("@ files")
	}
	gap := innerW - lipgloss.Width(statusLeft) - lipgloss.Width(statusRight)
	statusLine := statusLeft
	if statusRight != "" && gap >= 2 {
		statusLine = statusLeft + onSurf("").Render(strings.Repeat(" ", gap)) + statusRight
	} else {
		statusLine = padLine(statusLeft)
	}

	bSt := onSurf(borderHex)
	rows := make([]string, 0, len(inputLines)+4)
	rows = append(rows, bSt.Render("╭"+strings.Repeat("─", innerW+2)+"╮"))
	for _, il := range inputLines {
		rows = append(rows, bSt.Render("│")+onSurf("").Render(" ")+il+onSurf("").Render(" ")+bSt.Render("│"))
	}
	rows = append(rows, bSt.Render("│")+onSurf("").Render(" ")+divider+onSurf("").Render(" ")+bSt.Render("│"))
	rows = append(rows, bSt.Render("│")+onSurf("").Render(" ")+statusLine+onSurf("").Render(" ")+bSt.Render("│"))
	rows = append(rows, bSt.Render("╰"+strings.Repeat("─", innerW+2)+"╯"))
	return strings.Join(rows, "\n")
}

// SidebarKnowledge holds cached wiki, memory, and MCP status for the sidebar.
type SidebarKnowledge struct {
	WikiReady   bool
	WikiSummary string
	ADRs        int
	Intents     int
	MCPHosts    []string
}

// SidebarState carries real live telemetry for the right-hand ContextOS panel.
type SidebarState struct {
	ChatTitle  string
	Model      string
	UsedTok    int
	Budget     int
	SavedPct   float64
	Info       StatusBarInfo
	Version    string
	UpdateTag  string
	Theme      string
	State      string // idle | thinking | streaming | ...
	Spinner    string
	ElapsedSec float64
	Events     []EngineEvent
	Files      []ContextFileEntry
	TotalFiles int
	MCPCount   int
	Knowledge  SidebarKnowledge
}

// RenderContextSidebar keeps compatibility with callers passing static metrics.
func RenderContextSidebar(width, height int, chatTitle string, usedTok, budget int, savedPct float64, info StatusBarInfo, updateTag, theme string) string {
	return RenderLiveSidebar(width, height, SidebarState{
		ChatTitle: chatTitle,
		UsedTok:   usedTok,
		Budget:    budget,
		SavedPct:  savedPct,
		Info:      info,
		UpdateTag: updateTag,
		Theme:     theme,
		State:     "idle",
	})
}

// RenderLiveSidebar draws soft stacked macOS-style rounded cards for the
// right-hand ContextOS panel (Main, Activity, Knowledge) with pill badges,
// hairline dividers, live pipeline animations, and exact width control.
func RenderLiveSidebar(width, height int, st SidebarState) string {
	pal := PaletteFor(st.Theme)
	useColor := ShouldUseColor(st.Theme)
	origHeight := height
	if width < 24 {
		width = 24
	}
	boxW := width
	inner := boxW - 4
	if inner < 18 {
		inner = 18
	}
	pct := 0
	if st.Budget > 0 {
		pct = int(float64(st.UsedTok)*100.0/float64(st.Budget) + 0.5)
		if pct > 100 {
			pct = 100
		}
	}
	title := strings.TrimSpace(st.ChatTitle)
	if title == "" {
		title = "Main"
	}
	isLocal := strings.TrimSpace(st.Info.ModeText) == "" || strings.HasPrefix(strings.ToLower(st.Info.ModeText), "local")
	isBusy := st.State == "thinking" || st.State == "streaming"
	spin := st.Spinner
	if spin == "" {
		spin = "◐"
	}

	if !useColor {
		lines := []string{
			title,
			"Context: " + fmt.Sprintf("%d/%d (%d%%)", st.UsedTok, st.Budget, pct),
			fmt.Sprintf("Saved: %.0f%%", st.SavedPct),
			fmt.Sprintf("Files: %d packed", st.TotalFiles),
			fmt.Sprintf("%s (%s)", st.Info.Repo, st.Info.Branch),
		}
		if v := strings.TrimSpace(st.Version); v != "" {
			if !strings.HasPrefix(strings.ToLower(v), "v") {
				v = "v" + v
			}
			lines = append(lines, "cos "+v)
		}
		return strings.Join(lines, "\n")
	}

	surf := lipgloss.Color(pal.Surface)
	borderHex := "#1f332b"
	ruleHex := "#182a22"
	pillBG := "#123326"
	barTrack := "#182a22"
	if isLocal {
		pillBG = "#16211d"
	}
	if st.Theme == "light" {
		borderHex = "#cbd5e1"
		ruleHex = "#e2e8f0"
		barTrack = "#e2e8f0"
		pillBG = "#d1fae5"
		if isLocal {
			pillBG = "#e2e8f0"
		}
	}
	onSurf := func(fg string) lipgloss.Style {
		s := lipgloss.NewStyle().Background(surf)
		if fg != "" {
			s = s.Foreground(lipgloss.Color(fg))
		}
		return s
	}
	padLine := func(content string) string {
		vis := lipgloss.Width(content)
		if vis < inner {
			return content + onSurf("").Render(strings.Repeat(" ", inner-vis))
		}
		return content
	}
	splitRow := func(left, right string) string {
		gap := inner - lipgloss.Width(left) - lipgloss.Width(right)
		if gap < 1 {
			return padLine(left)
		}
		return left + onSurf("").Render(strings.Repeat(" ", gap)) + right
	}
	divider := onSurf(ruleHex).Render(strings.Repeat("─", inner))
	blank := onSurf("").Render(strings.Repeat(" ", inner))
	section := func(label string) string {
		return padLine(onSurf(pal.Text).Bold(true).Render(label))
	}
	fmtDur := func(ms int64) string {
		if ms <= 0 {
			return ""
		}
		if ms >= 1000 {
			return fmt.Sprintf("%.1fs", float64(ms)/1000.0)
		}
		return fmt.Sprintf("%dms", ms)
	}

	bSt := lipgloss.NewStyle().Foreground(lipgloss.Color(borderHex)).Background(surf)
	mkCard := func(rows []string) []string {
		out := make([]string, 0, len(rows)+2)
		out = append(out, bSt.Render("╭"+strings.Repeat("─", inner+2)+"╮"))
		for _, r := range rows {
			out = append(out, bSt.Render("│")+onSurf("").Render(" ")+r+onSurf("").Render(" ")+bSt.Render("│"))
		}
		out = append(out, bSt.Render("╰"+strings.Repeat("─", inner+2)+"╯"))
		return out
	}

	// ---- Card 1: conversation + live context meter ----
	modeBadge := lipgloss.NewStyle().Background(lipgloss.Color(pillBG)).Foreground(lipgloss.Color(pal.Primary)).Bold(true).Render(" ● AI ")
	if isLocal {
		modeBadge = lipgloss.NewStyle().Background(lipgloss.Color(pillBG)).Foreground(lipgloss.Color(pal.Muted)).Bold(true).Render(" ○ Local ")
	}
	titleTxt := onSurf(pal.Primary).Bold(true).Render("● ") +
		onSurf(pal.Text).Bold(true).Render(truncate(title, maxInt(inner-lipgloss.Width(modeBadge)-3, 6)))

	filled := 0
	if st.Budget > 0 {
		filled = int(float64(st.UsedTok)*float64(inner)/float64(st.Budget) + 0.5)
	}
	if st.UsedTok > 0 && filled == 0 {
		filled = 1
	}
	if filled > inner {
		filled = inner
	}
	bar := onSurf(pal.Primary).Render(strings.Repeat("━", filled)) +
		onSurf(barTrack).Render(strings.Repeat("─", inner-filled))
	pctColor := pal.Primary
	if pct >= 85 {
		pctColor = pal.Warning
	}
	modelTxt := strings.TrimSpace(st.Model)
	if isLocal || modelTxt == "" {
		modelTxt = "no key · local mode"
	}
	mainRows := []string{
		splitRow(titleTxt, modeBadge),
		padLine(onSurf(pal.Muted).Render(truncate(modelTxt, inner))),
		section("Context"),
		splitRow(
			onSurf(pal.Text).Render(commaInt(st.UsedTok))+onSurf(pal.Muted).Render(" / "+commaInt(st.Budget)+" tok"),
			onSurf(pctColor).Bold(true).Render(fmt.Sprintf("%d%%", pct)),
		),
		bar,
	}
	if st.UsedTok > 0 {
		mainRows = append(mainRows, padLine(onSurf(pal.Muted).Render(fmt.Sprintf("%.0f%% smaller vs core files", st.SavedPct))))
	}

	// ---- Card 2: live Activity ----
	stageOrder := []string{}
	stageMap := map[string]EngineEvent{}
	for _, e := range st.Events {
		k := strings.ToLower(e.Stage)
		if k == "files" || k == "" {
			continue
		}
		if _, exists := stageMap[k]; !exists {
			stageOrder = append(stageOrder, k)
		}
		stageMap[k] = e
	}
	var actRows []string
	if isBusy || len(stageOrder) > 0 {
		actRows = append(actRows, section("Activity"))
		if len(stageOrder) == 0 {
			actRows = append(actRows, padLine(onSurf(pal.Primary).Render(spin)+" "+onSurf(pal.Text).Render("Preparing context…")))
		} else {
			shown := stageOrder
			if len(shown) > 4 {
				shown = shown[len(shown)-4:]
			}
			for _, k := range shown {
				ev := stageMap[k]
				icon := onSurf(pal.Success).Render("✓")
				labelColor := pal.Muted
				dur := fmtDur(ev.ElapsedMs)
				switch ev.Status {
				case "running":
					icon = onSurf(pal.Primary).Render(spin)
					labelColor = pal.Text
					if isBusy && st.ElapsedSec > 0 {
						dur = fmt.Sprintf("%.1fs", st.ElapsedSec)
					}
				case "error":
					icon = onSurf(pal.Error).Render("✗")
					labelColor = pal.Error
				case "warn":
					icon = onSurf(pal.Warning).Render("!")
				}
				name := k
				switch k {
				case "search":
					name = "Search index"
				case "pack":
					name = "Pack context"
				case "enhance":
					name = "Sharpen query"
				case "wiki":
					name = "Update wiki"
				case "plan":
					name = "Plan"
				case "impl":
					if isBusy && st.State == "streaming" {
						name = "Streaming AI"
					} else if ev.Status == "running" {
						name = "Waiting AI"
					} else {
						name = "AI response"
					}
				case "review":
					name = "Review"
				}
				right := onSurf(pal.Muted).Render(dur)
				maxN := maxInt(inner-lipgloss.Width(right)-3, 8)
				left := icon + onSurf("").Render(" ") + onSurf(labelColor).Render(truncate(name, maxN))
				actRows = append(actRows, splitRow(left, right))
			}
		}
	}
	if isBusy || len(st.Files) > 0 {
		fileHdr := "Files"
		if st.TotalFiles > 0 {
			fileHdr = fmt.Sprintf("Files (%d)", st.TotalFiles)
		}
		actRows = append(actRows, blank, section(fileHdr))
		implDone := false
		if ev, ok := stageMap["impl"]; ok && ev.Status == "done" {
			implDone = true
		}
		if len(st.Files) == 0 {
			actRows = append(actRows, padLine(onSurf(pal.Primary).Render(spin)+" "+onSurf(pal.Muted).Render("Scanning graph…")))
		} else {
			maxShow := 5
			for i, f := range st.Files {
				if i >= maxShow {
					break
				}
				short := shortContextFile(f.Path, inner-6)
				modeTag := f.Mode
				tagFG := pal.Primary
				tagBG := "#143325"
				if st.Theme == "light" {
					tagBG = "#d1fae5"
				}
				if modeTag == "sig" || modeTag == "doc" {
					tagFG = pal.Muted
					tagBG = "#1b2420"
					if st.Theme == "light" {
						tagBG = "#e2e8f0"
					}
				}
				prefix := ""
				if isBusy && !implDone && i == 0 {
					prefix = onSurf(pal.Primary).Render(spin) + onSurf("").Render(" ")
				}
				right := lipgloss.NewStyle().Foreground(lipgloss.Color(tagFG)).Background(lipgloss.Color(tagBG)).Render(" " + modeTag + " ")
				left := prefix + onSurf(pal.Muted).Render(truncate(short, maxInt(inner-lipgloss.Width(right)-lipgloss.Width(prefix)-2, 8)))
				actRows = append(actRows, splitRow(left, right))
			}
			if st.TotalFiles > maxShow {
				actRows = append(actRows, padLine(onSurf(pal.Muted).Render(fmt.Sprintf("+%d more packed", st.TotalFiles-maxShow))))
			}
		}
	}

	// ---- Card 3: Knowledge ----
	kvRow := func(dotColor, key, val string) string {
		prefix := onSurf(dotColor).Render("● ") + onSurf(pal.Muted).Render(padRight(key, 7))
		maxV := maxInt(inner-lipgloss.Width(prefix), 6)
		return padLine(prefix + onSurf(pal.Text).Render(truncate(val, maxV)))
	}
	wikiDot := pal.Warning
	wikiVal := st.Knowledge.WikiSummary
	if st.Knowledge.WikiReady {
		wikiDot = pal.Primary
	}
	if wikiVal == "" {
		wikiVal = "pending · /wiki-build"
	}
	memDot := pal.Muted
	memVal := "none yet"
	if st.Knowledge.ADRs > 0 || st.Knowledge.Intents > 0 {
		memDot = pal.Primary
		memVal = fmt.Sprintf("%d ADRs · %d why", st.Knowledge.ADRs, st.Knowledge.Intents)
	}
	mcpDot := pal.Muted
	mcpVal := "none · /mcp"
	if len(st.Knowledge.MCPHosts) > 0 {
		mcpDot = pal.Primary
		mcpVal = shortMCPHosts(st.Knowledge.MCPHosts)
	} else if st.MCPCount > 0 {
		mcpDot = pal.Primary
		mcpVal = fmt.Sprintf("%d connected", st.MCPCount)
	}
	knowRows := []string{
		section("Knowledge"),
		kvRow(wikiDot, "Wiki", wikiVal),
		kvRow(memDot, "Memory", memVal),
		kvRow(mcpDot, "MCP", mcpVal),
		kvRow(pal.Primary, "Index", fmt.Sprintf("%d files", st.Info.Files)),
	}

	// ---- Pack cards into the available height ----
	budget := height
	if budget <= 0 {
		budget = 1 << 20
	}
	var out []string
	appendCard := func(rows []string, force bool) {
		if len(rows) == 0 {
			return
		}
		card := mkCard(rows)
		rem := budget - len(out)
		if len(card) > rem {
			if !force {
				return
			}
			if rem >= 3 {
				rows = rows[:rem-2]
				card = mkCard(rows)
				out = append(out, card...)
			}
			return
		}
		out = append(out, card...)
	}
	appendCard(mainRows, true)
	appendCard(actRows, false)
	appendCard(knowRows, false)

	// Footer version line.
	ver := strings.TrimSpace(st.Version)
	if ver == "" {
		ver = "dev"
	} else {
		ver = "v" + strings.TrimPrefix(ver, "v")
	}
	ftr := splitRow(
		onSurf(pal.Primary).Render("● ")+onSurf(pal.Muted).Render("cos "+ver),
		onSurf(pal.Muted).Render("ctrl+b"),
	)
	if st.UpdateTag != "" {
		ftr = padLine(onSurf(pal.Warning).Bold(true).Render("↑ /update " + st.UpdateTag))
	}
	if origHeight > 0 && len(out) < budget {
		for len(out) < budget-1 {
			out = append(out, "")
		}
		out = append(out, ftr)
	} else if len(out)+1 <= budget {
		out = append(out, ftr)
	}
	_ = divider
	return strings.Join(out, "\n")
}

// RenderSystemDivider draws a sleek centered horizontal rule for non-chat
// slash/system command events (like /sync, /wiki-build, /copy, /model).
func RenderSystemDivider(label, detail string, width int, theme string) string {
	if width < 24 {
		width = 24
	}
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)
	ruleSt := styleFor(pal.Border, useColor)
	labelSt := styleFor(pal.Primary, useColor).Bold(true)
	mutedSt := styleFor(pal.Muted, useColor)

	hdr := "● " + strings.TrimSpace(label)
	trimmedDetail := strings.TrimSpace(detail)
	singleLineDetail := trimmedDetail != "" && !strings.Contains(trimmedDetail, "\n") && lipgloss.Width(hdr)+lipgloss.Width(trimmedDetail)+10 <= width
	if singleLineDetail {
		hdr = hdr + " · " + trimmedDetail
	}
	center := " " + truncate(hdr, maxInt(width-8, 12)) + " "
	rem := width - lipgloss.Width(center)
	if rem < 4 {
		rem = 4
	}
	leftDash := rem / 2
	rightDash := rem - leftDash
	out := ruleSt.Render(strings.Repeat("─", leftDash)) + labelSt.Render(center) + ruleSt.Render(strings.Repeat("─", rightDash))
	if trimmedDetail != "" && !singleLineDetail {
		var body []string
		for _, ln := range strings.Split(trimmedDetail, "\n") {
			t := strings.TrimSpace(ln)
			if t == "" {
				continue
			}
			for _, wln := range wrapText(t, maxInt(width-4, 16)) {
				body = append(body, mutedSt.Render("  "+wln))
			}
		}
		if len(body) > 0 {
			out += "\n" + strings.Join(body, "\n")
		}
	}
	return out
}

func shortContextFile(rel string, maxW int) string {
	p := strings.ReplaceAll(rel, "\\", "/")
	if lipgloss.Width(p) <= maxW {
		return p
	}
	parts := strings.Split(p, "/")
	if len(parts) >= 2 {
		short := parts[len(parts)-2] + "/" + parts[len(parts)-1]
		if lipgloss.Width(short) <= maxW {
			return short
		}
		return parts[len(parts)-1]
	}
	return p
}

func shortMCPHosts(hosts []string) string {
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		l := strings.ToLower(strings.TrimSpace(h))
		switch l {
		case "antigravity":
			out = append(out, "agy")
		case "":
		default:
			out = append(out, l)
		}
	}
	return strings.Join(out, ", ")
}
