package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// Spinner frame banks modeled on popular AI coding CLIs so each engine stage
// feels visibly distinct instead of repeating one static spinner.
var (
	spinnerClaude  = []string{"·", "✢", "✳", "✶", "✻", "✽", "✻", "✶", "✳", "✢"}
	spinnerBraille = []string{"⣾", "⣽", "⣻", "⢿", "⡿", "⣟", "⣯", "⣷"}
	spinnerDiamond = []string{"◇", "◈", "◆", "◈"}
	spinnerBlocks  = []string{"▰▱▱▱", "▰▰▱▱", "▰▰▰▱", "▰▰▰▰", "▱▰▰▰", "▱▱▰▰", "▱▱▱▰"}
	spinnerOrbit   = []string{"◐", "◓", "◑", "◒"}
	spinnerWriting = []string{"✎", "⌨", "✎", "▪"}
)

var activityTips = []string{
	"Tip: press ctrl+o to inspect live engine steps",
	"Tip: press ctrl+b to toggle the right Knowledge sidebar",
	"Tip: run /wiki-build anytime to refresh AI module summaries",
}

// StageSpinner picks a distinct CLI-style animation glyph for the active stage.
func StageSpinner(stage string, frame int) string {
	var seq []string
	switch strings.ToLower(strings.TrimSpace(stage)) {
	case "search", "scan", "graph", "wiki":
		seq = spinnerBraille
	case "pack", "review", "verify":
		seq = spinnerDiamond
	case "bg", "update":
		seq = spinnerBlocks
	case "writing":
		seq = spinnerWriting
	case "streaming", "impl":
		seq = spinnerOrbit
	default:
		seq = spinnerClaude
	}
	if frame < 0 {
		frame = 0
	}
	return seq[frame%len(seq)]
}

// StageVerb turns raw internal stage keys into clean action verbs for expanded traces.
func StageVerb(stage, status string) string {
	switch strings.ToLower(strings.TrimSpace(stage)) {
	case "search", "scan", "graph":
		if status == "running" {
			return "Exploring"
		}
		return "Explored"
	case "pack":
		if status == "running" {
			return "Packing"
		}
		return "Packed"
	case "enhance":
		if status == "running" {
			return "Sharpening"
		}
		return "Sharpened"
	case "plan":
		return "Planned"
	case "impl", "streaming":
		if status == "running" {
			return "Thinking"
		}
		return "Thought"
	case "wiki":
		if status == "running" {
			return "Updating wiki"
		}
		return "Wiki"
	case "review", "verify":
		if status == "running" {
			return "Verifying"
		}
		return "Verified"
	default:
		s := strings.TrimSpace(stage)
		if s == "" {
			return "Step"
		}
		return strings.ToUpper(s[:1]) + s[1:]
	}
}

// renderShimmer sweeps a subtle emerald/cyan highlight wave across text, matching
// modern AI CLI loading bars. Returns plain text when useColor is false.
func renderShimmer(text string, frame int, theme string, useColor bool) string {
	if !useColor || text == "" {
		return text
	}
	runes := []rune(text)
	baseHex, midHex, peakHex := "#768a82", "#5ecfa0", "#22e5a0"
	if theme == "light" {
		baseHex, midHex, peakHex = "#64748b", "#10b981", "#047857"
	}
	baseSt := lipgloss.NewStyle().Foreground(lipgloss.Color(baseHex))
	midSt := lipgloss.NewStyle().Foreground(lipgloss.Color(midHex))
	peakSt := lipgloss.NewStyle().Foreground(lipgloss.Color(peakHex)).Bold(true)

	span := len(runes) + 8
	pos := (frame % span) - 4
	var sb strings.Builder
	for i, r := range runes {
		dist := i - pos
		if dist < 0 {
			dist = -dist
		}
		switch {
		case dist == 0 || dist == 1:
			sb.WriteString(peakSt.Render(string(r)))
		case dist == 2:
			sb.WriteString(midSt.Render(string(r)))
		default:
			sb.WriteString(baseSt.Render(string(r)))
		}
	}
	return sb.String()
}

// formatActivityLabel picks the concise single-line headline for collapsed loading.
func formatActivityLabel(state, stage, fallback string, streamChars int, elapsedSec float64) string {
	if state == "streaming" && streamChars > 0 {
		return fmt.Sprintf("Writing reply · %d chars", streamChars)
	}
	switch strings.ToLower(strings.TrimSpace(stage)) {
	case "search", "scan", "graph":
		return "Scanning code graph…"
	case "pack":
		return "Packing core context…"
	case "enhance":
		return "Sharpening prompt…"
	case "wiki":
		return "Updating LLM wiki…"
	case "review", "verify":
		return "Verifying diff…"
	case "impl":
		if elapsedSec >= 8 {
			return "Waiting on provider (slow response)…"
		}
		return "Waiting on AI response…"
	}
	clean := strings.TrimSpace(fallback)
	if clean == "" {
		return "Working…"
	}
	if elapsedSec >= 8 && !strings.Contains(strings.ToLower(clean), "provider") {
		return clean + " · waiting on provider"
	}
	return clean
}

// nextTypewriterStep chooses a natural human-like rune step that stays silky
// on short replies while catching up quickly on long answers so users never wait.
func nextTypewriterStep(shown, total int) int {
	backlog := total - shown
	if backlog <= 0 {
		return 0
	}
	if backlog <= 24 {
		return minInt(2, backlog)
	}
	if backlog <= 120 {
		return minInt(3, backlog)
	}
	step := backlog / 12
	if step < 4 {
		step = 4
	}
	if step > 48 {
		step = 48
	}
	return minInt(step, backlog)
}
