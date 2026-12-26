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

// RenderHeaderBar draws a minimal, refined top bar (inspired by Linear/Raycast/Zed)
// with zero fake window buttons: crisp brand mark, active thread label, repo/branch,
// optional update notice, and honest active mode badge.
func RenderHeaderBar(width int, info StatusBarInfo, chatTitle, updateTag, theme string) string {
	w := width
	if w <= 0 {
		w = 80
	}
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)

	mark := "◆"
	brand := "cos"
	if useColor {
		mark = styleFor(pal.Primary, true).Bold(true).Render("◆")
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
	sep := styleFor(pal.Border, useColor).Render("  │  ")

	left := mark + " " + brand + sep + styleFor(pal.Muted, useColor).Render(truncate(title, 28))
	if w < 72 {
		left = mark + " " + brand + " · " + truncate(repo, 18) + " (" + truncate(branch, 12) + ")"
	}

	mode := info.ModeText
	if mode == "" {
		mode = "Local · MCP ready"
	}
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
		bg := pal.Highlight
		fg := pal.Primary
		if strings.HasPrefix(strings.ToLower(mode), "local") {
			bg = pal.Surface
			fg = pal.Muted
		}
		modeStyled = lipgloss.NewStyle().
			Foreground(lipgloss.Color(fg)).
			Background(lipgloss.Color(bg)).
			Padding(0, 1).
			Render(mode)
	}
	rightParts = append(rightParts, modeStyled)
	right := strings.Join(rightParts, sep)

	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	var top string
	if gap >= 2 {
		top = left + strings.Repeat(" ", gap) + right
	} else {
		top = truncate(left+"  "+mode, w)
	}
	rule := styleFor(pal.Border, useColor).Render(strings.Repeat("─", w))
	return top + "\n" + rule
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
				return lipgloss.NewStyle().
					Foreground(lipgloss.Color(pal.Text)).
					Background(lipgloss.Color(pal.Surface)).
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

// RenderUserCard wraps every user message in a broad, elevated dark card with a
// thick left emerald accent bar so each turn stands out clearly in the chat.
func RenderUserCard(query string, width int, theme string) string {
	w := width - 2
	if w < 24 {
		w = 24
	}
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)
	if !useColor {
		return "\n▌ " + query + "\n"
	}
	cardBG := pal.Surface
	if theme != "light" {
		cardBG = "#16201b"
	}
	box := lipgloss.NewStyle().
		Width(w).
		Padding(1, 2).
		Border(lipgloss.ThickBorder(), false, false, false, true).
		BorderForeground(lipgloss.Color(pal.Primary)).
		Background(lipgloss.Color(cardBG)).
		Foreground(lipgloss.Color(pal.Text))
	return "\n" + box.Render(query) + "\n"
}

// RenderComposerBox renders a rounded elevated composer card with a static cursor.
func RenderComposerBox(input, modeText, model string, budget, width int, theme string) string {
	return RenderComposerBoxWithCursor(input, modeText, model, budget, width, theme, true)
}

// RenderComposerBoxWithCursor renders a rounded elevated composer card with a
// blinking emerald cursor, placeholder when empty, and honest mode/model footer.
// Callers MUST pass model="" when running in LocalOnly mode so no unconfigured
// default model name is displayed.
func RenderComposerBoxWithCursor(input, modeText, model string, budget, width int, theme string, cursorOn bool) string {
	w := width
	if w < 30 {
		w = 30
	}
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)

	arrow := "❯ "
	if useColor {
		arrow = styleFor(pal.Primary, true).Bold(true).Render("❯ ")
	}
	cursor := " "
	if cursorOn {
		cursor = "▌"
		if useColor {
			cursor = styleFor(pal.Primary, true).Render("▌")
		}
	}
	prompt := input
	if prompt == "" {
		ph := `Ask anything… "explain project" or type / for commands`
		if w < 60 {
			ph = "Ask anything… or type /"
		}
		prompt = cursor + styleFor(pal.Muted, useColor).Render(ph)
	} else {
		prompt = input + cursor
	}
	line1 := arrow + prompt

	bLabel := fmt.Sprintf("budget %dk", budget/1000)
	if budget < 1000 {
		bLabel = fmt.Sprintf("budget %d", budget)
	}
	metaParts := []string{modeText}
	if model != "" && !strings.Contains(modeText, model) {
		metaParts = append(metaParts, model)
	}
	metaParts = append(metaParts, bLabel)
	metaLine := strings.Join(metaParts, "  ·  ")

	if !useColor {
		return fmt.Sprintf("╭%s╮\n│ %s\n│ %s\n╰%s╯",
			strings.Repeat("─", maxInt(w-2, 4)), line1, metaLine, strings.Repeat("─", maxInt(w-2, 4)))
	}

	footer := styleFor(pal.Primary, true).Bold(true).Render(modeText)
	if strings.HasPrefix(strings.ToLower(modeText), "local") {
		footer = styleFor(pal.Muted, true).Bold(true).Render(modeText)
	}
	rest := []string{}
	if model != "" && !strings.Contains(modeText, model) {
		rest = append(rest, model)
	}
	rest = append(rest, bLabel)
	footer += styleFor(pal.Muted, true).Render("  ·  " + strings.Join(rest, "  ·  "))

	box := lipgloss.NewStyle().
		Width(w-2).
		Padding(0, 1).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(pal.Border)).
		Background(lipgloss.Color(pal.Surface))
	return box.Render(line1 + "\n\n" + footer)
}

// RenderContextSidebar draws the right-hand rounded context panel on wide
// terminals (>= 112 cols).
func RenderContextSidebar(width, height int, chatTitle string, usedTok, budget int, savedPct float64, info StatusBarInfo, updateTag, theme string) string {
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)
	inner := width - 4
	if inner < 18 {
		inner = 18
	}
	pct := 0
	if budget > 0 {
		pct = int(float64(usedTok)*100.0/float64(budget) + 0.5)
		if pct > 100 {
			pct = 100
		}
	}
	title := strings.TrimSpace(chatTitle)
	if title == "" {
		title = "Main"
	}

	var lines []string
	lines = append(lines, styleFor(pal.Text, useColor).Bold(true).Render(truncate(title, inner)))
	lines = append(lines, "")
	lines = append(lines, styleFor(pal.Primary, useColor).Bold(true).Render("Context"))
	lines = append(lines, styleFor(pal.Muted, useColor).Render(fmt.Sprintf("%s / %s tok", commaInt(usedTok), commaInt(budget))))
	lines = append(lines, styleFor(pal.Muted, useColor).Render(fmt.Sprintf("%d%% used · %.0f%% saved", pct, savedPct)))
	bar := RenderTokenBar(usedTok, budget, inner)
	if parts := strings.SplitN(bar, " ", 2); len(parts) > 0 {
		if useColor {
			filled := strings.Count(parts[0], "█")
			empty := strings.Count(parts[0], "░")
			lines = append(lines, styleFor(pal.Primary, true).Render(strings.Repeat("█", filled))+
				styleFor(pal.Border, true).Render(strings.Repeat("░", empty)))
		} else {
			lines = append(lines, parts[0])
		}
	}

	lines = append(lines, "")
	lines = append(lines, styleFor(pal.Primary, useColor).Bold(true).Render("Repository"))
	lines = append(lines, styleFor(pal.Muted, useColor).Render(truncate(info.Repo+" ("+info.Branch+")", inner)))
	lines = append(lines, styleFor(pal.Muted, useColor).Render(truncate(info.Languages, inner)))
	lines = append(lines, styleFor(pal.Muted, useColor).Render(fmt.Sprintf("%d files indexed", info.Files)))

	lines = append(lines, "")
	lines = append(lines, styleFor(pal.Primary, useColor).Bold(true).Render("Keys"))
	lines = append(lines, styleFor(pal.Muted, useColor).Render("ctrl+o  details"))
	lines = append(lines, styleFor(pal.Muted, useColor).Render("pgup/dn scroll"))
	lines = append(lines, styleFor(pal.Muted, useColor).Render("ctrl+e  edit prompt"))
	lines = append(lines, styleFor(pal.Muted, useColor).Render("ctrl+v  paste image"))
	lines = append(lines, styleFor(pal.Muted, useColor).Render("ctrl+]  sub-chat"))
	if updateTag != "" {
		lines = append(lines, "")
		lines = append(lines, styleFor(pal.Warning, useColor).Bold(true).Render("/update "+updateTag))
	}

	body := strings.Join(lines, "\n")
	if !useColor {
		return body
	}
	card := lipgloss.NewStyle().
		Width(width-2).
		Height(maxInt(height-2, 4)).
		Padding(1, 1).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(pal.Border)).
		Background(lipgloss.Color(pal.Surface))
	return card.Render(body)
}
