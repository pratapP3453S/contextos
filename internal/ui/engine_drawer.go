package ui

import (
	"fmt"
	"strings"
	"time"
)

const (
	// MaxDrawerEvents caps the event ring buffer per turn.
	MaxDrawerEvents = 100
	// MaxDrawerBytes caps the serialized detail budget per turn.
	MaxDrawerBytes = 8 * 1024
)

// EngineEvent is one real structured step emitted by the engine pipeline.
type EngineEvent struct {
	Stage     string // scan | search | graph | pack | plan | impl | review | verify
	Status    string // running | done | warn | error
	Label     string
	Detail    string
	Tokens    int
	ElapsedMs int64
	At        time.Time
}

// EngineDrawer stores real pipeline events and toggles between a collapsed
// 1-line live ticker and the full expandable engine/reasoning drawer (Ctrl+O).
type EngineDrawer struct {
	Active           bool
	Expanded         bool
	Summary          string
	ReasoningSummary string
	Output           string
	Events           []EngineEvent
	MaxEvents        int
	MaxBytes         int
	byteUsed         int
}

// NewEngineDrawer creates a collapsed engine drawer with bounded buffers.
func NewEngineDrawer() *EngineDrawer {
	return &EngineDrawer{
		MaxEvents: MaxDrawerEvents,
		MaxBytes:  MaxDrawerBytes,
	}
}

// Reset clears events for a new turn while preserving Expanded preference.
func (d *EngineDrawer) Reset() {
	d.Events = nil
	d.byteUsed = 0
	d.Output = ""
	d.Summary = ""
	d.ReasoningSummary = ""
	d.Active = true
}

// Emit appends a real event, enforcing MaxEvents and MaxBytes caps.
func (d *EngineDrawer) Emit(e EngineEvent) {
	if d.MaxEvents <= 0 {
		d.MaxEvents = MaxDrawerEvents
	}
	if d.MaxBytes <= 0 {
		d.MaxBytes = MaxDrawerBytes
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	if len(e.Detail) > 240 {
		e.Detail = e.Detail[:239] + "…"
	}
	cost := len(e.Stage) + len(e.Status) + len(e.Label) + len(e.Detail) + 32
	d.Events = append(d.Events, e)
	d.byteUsed += cost

	for len(d.Events) > d.MaxEvents || (d.byteUsed > d.MaxBytes && len(d.Events) > 1) {
		old := d.Events[0]
		d.byteUsed -= len(old.Stage) + len(old.Status) + len(old.Label) + len(old.Detail) + 32
		if d.byteUsed < 0 {
			d.byteUsed = 0
		}
		d.Events = d.Events[1:]
	}

	d.Output = e.Label
	if e.Detail != "" {
		d.Output = e.Label + " · " + e.Detail
	}
}

// Toggle flips the expanded state (Ctrl+O / /details).
func (d *EngineDrawer) Toggle() {
	d.Expanded = !d.Expanded
}

// Render renders either the collapsed 1-line ticker/summary or the expanded
// pipeline view with timings and reasoning summary.
func (d *EngineDrawer) Render(width int, theme string) string {
	if width <= 0 {
		width = 80
	}
	pal := PaletteFor(theme)
	color := ShouldUseColor(theme)
	muted := styleFor(pal.Muted, color)

	if !d.Expanded {
		if d.Active {
			label := d.Output
			if label == "" {
				label = "Working"
			}
			hint := "ctrl+o details"
			if width < 60 {
				hint = "ctrl+o"
			}
			line := fmt.Sprintf("◐ %s  · %s", label, hint)
			return muted.Render(truncate(line, width))
		}
		if d.Summary != "" {
			hint := "ctrl+o expand"
			if width < 60 {
				hint = "ctrl+o"
			}
			return muted.Render(truncate("▸ "+d.Summary+" · "+hint, width))
		}
		if d.Output != "" {
			return muted.Render(truncate("▸ "+d.Output+" · ctrl+o expand", width))
		}
		return ""
	}

	var sb strings.Builder
	title := "▾ Engine Pipeline"
	if d.Summary != "" {
		title += " (" + d.Summary + ")"
	}
	header := padRight(truncate(title, width-16), width-16) + "ctrl+o collapse"
	sb.WriteString(styleFor(pal.Primary, color).Bold(true).Render(truncate(header, width)) + "\n")

	if len(d.Events) == 0 {
		sb.WriteString(muted.Render("  (no engine events recorded yet)") + "\n")
	} else {
		for _, e := range d.Events {
			icon := "✓"
			switch e.Status {
			case "running":
				icon = "◐"
			case "warn":
				icon = "!"
			case "error":
				icon = "✗"
			}
			stage := padRight(truncate(e.Stage, 7), 7)
			text := e.Label
			if e.Detail != "" {
				text += " · " + e.Detail
			}
			if e.Tokens > 0 {
				text += fmt.Sprintf(" · %d tok", e.Tokens)
			}
			timing := ""
			if e.ElapsedMs > 0 {
				timing = fmt.Sprintf("%.2fs", float64(e.ElapsedMs)/1000.0)
			}
			avail := width - 14 - lipglossWidth(timing)
			if avail < 12 {
				avail = 12
			}
			row := fmt.Sprintf("  %s %s %s", icon, stage, padRight(truncate(text, avail), avail))
			if timing != "" {
				row += " " + timing
			}
			sb.WriteString(truncate(row, width) + "\n")
		}
	}

	if strings.TrimSpace(d.ReasoningSummary) != "" {
		ruleW := width - 2
		if ruleW < 10 {
			ruleW = 10
		}
		sb.WriteString(muted.Render("  "+strings.Repeat("─", ruleW)) + "\n")
		sb.WriteString(muted.Render("  Reasoning summary:") + "\n")
		for _, line := range strings.Split(strings.TrimSpace(d.ReasoningSummary), "\n") {
			for _, wrapped := range wrapText(strings.TrimSpace(line), width-4) {
				sb.WriteString("  " + wrapped + "\n")
			}
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}
