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

// ContextFileEntry records one real file read/packed for the live right sidebar.
type ContextFileEntry struct {
	Path   string
	Mode   string // full | sig | doc
	Tokens int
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
	Files            []ContextFileEntry
	TotalFiles       int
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
	d.Files = nil
	d.TotalFiles = 0
	d.byteUsed = 0
	d.Output = ""
	d.Summary = ""
	d.ReasoningSummary = ""
	d.Active = true
}

// Emit appends a real event, enforcing MaxEvents and MaxBytes caps.
func (d *EngineDrawer) Emit(e EngineEvent) {
	if e.Stage == "files" {
		var parsed []ContextFileEntry
		for _, ln := range strings.Split(e.Detail, "\n") {
			parts := strings.SplitN(strings.TrimSpace(ln), "|", 3)
			if len(parts) < 2 || parts[0] == "" {
				continue
			}
			tok := 0
			if len(parts) == 3 {
				fmt.Sscanf(parts[2], "%d", &tok)
			}
			parsed = append(parsed, ContextFileEntry{Path: parts[0], Mode: parts[1], Tokens: tok})
		}
		if len(parsed) > 0 {
			d.Files = parsed
			d.TotalFiles = e.Tokens
			if d.TotalFiles < len(parsed) {
				d.TotalFiles = len(parsed)
			}
		}
		return
	}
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
			hint := "ctrl+o details"
			if width < 60 {
				hint = "ctrl+o"
			}
			line := " ▸ " + d.Summary + "  ·  " + hint
			return muted.Render(truncate(line, width))
		}
		if d.Output != "" {
			clean := d.Output
			for _, pfx := range []string{"impl · ", "search · ", "pack · ", "verify · ", "wiki · ", "plan · ", "review · ", "enhance · "} {
				if strings.HasPrefix(strings.ToLower(clean), pfx) {
					clean = strings.TrimSpace(clean[len(pfx):])
					break
				}
			}
			line := " ▸ " + clean + "  ·  ctrl+o details"
			return muted.Render(truncate(line, width))
		}
		return ""
	}

	var sb strings.Builder
	title := "▾ Engine Pipeline"
	if d.Summary != "" {
		title += " (" + d.Summary + ")"
	}
	hint := "(ctrl+o to collapse)"
	hdrW := maxInt(width-lipglossWidth(hint)-1, 10)
	headerLeft := truncate(title, hdrW)
	hdrGap := maxInt(width-lipglossWidth(headerLeft)-lipglossWidth(hint), 1)
	header := headerLeft + strings.Repeat(" ", hdrGap) + hint
	sb.WriteString(styleFor(pal.Primary, color).Bold(true).Render(padRight(header, width)) + "\n")

	if len(d.Events) == 0 {
		sb.WriteString(muted.Render(padRight("  (no engine events recorded yet)", width)) + "\n")
	} else {
		// Deduplicate by stage keeping the latest event so finished steps never stay spinning.
		stageOrder := make([]string, 0, len(d.Events))
		latestByStage := map[string]EngineEvent{}
		for _, e := range d.Events {
			k := strings.ToLower(strings.TrimSpace(e.Stage))
			if k == "" {
				k = e.Label
			}
			if _, seen := latestByStage[k]; !seen {
				stageOrder = append(stageOrder, k)
			}
			latestByStage[k] = e
		}
		for _, k := range stageOrder {
			e := latestByStage[k]
			status := e.Status
			if !d.Active && status == "running" {
				status = "done"
			}
			dotHex := pal.Primary
			glyph := "●"
			switch status {
			case "running":
				dotHex = "#22e5a0"
				glyph = StageSpinner(e.Stage, int(time.Now().UnixMilli()/140))
			case "warn":
				dotHex = pal.Warning
			case "error":
				dotHex = pal.Error
			}
			verb := StageVerb(e.Stage, status)
			text := e.Label
			if text == "" {
				text = verb
			}
			if e.Tokens > 0 {
				text += fmt.Sprintf(" · %d tok", e.Tokens)
			}
			timing := ""
			if e.ElapsedMs > 0 {
				timing = fmt.Sprintf(" · %.2fs", float64(e.ElapsedMs)/1000.0)
			}
			verbPart := styleFor(pal.Text, color).Bold(true).Render(verb)
			if !color {
				verbPart = verb
			}
			summary := truncate(strings.TrimSpace(text+timing), maxInt(width-lipglossWidth(verb)-6, 10))
			row := fmt.Sprintf("  %s %s(%s)", styleFor(dotHex, color).Render(glyph), verbPart, summary)
			if e.Stage == "search" || e.Stage == "pack" || e.Stage == "impl" || e.Stage == "wiki" {
				row = fmt.Sprintf("  %s %s %s", styleFor(dotHex, color).Render(glyph), verbPart, muted.Render(summary))
			}
			sb.WriteString(padRightWidth(row, width) + "\n")
			if strings.TrimSpace(e.Detail) != "" {
				sb.WriteString(muted.Render(padRight(truncate("    └ "+e.Detail, width), width)) + "\n")
			}
		}
	}

	if len(d.Files) > 0 {
		for i, f := range d.Files {
			if i >= 6 {
				if d.TotalFiles > i {
					sb.WriteString(muted.Render(fmt.Sprintf("    └ +%d more packed files", d.TotalFiles-i)) + "\n")
				}
				break
			}
			short := shortContextFile(f.Path, maxInt(width-22, 16))
			modeTxt := f.Mode
			if f.Tokens > 0 {
				modeTxt += fmt.Sprintf(" · %d tok", f.Tokens)
			}
			sb.WriteString(styleFor(pal.Primary, color).Render("  ● ") +
				styleFor(pal.Text, color).Render(truncate("Read("+short+")", maxInt(width-6, 12))) + "\n")
			sb.WriteString(muted.Render(truncate("    └ "+modeTxt, width)) + "\n")
		}
	}

	if strings.TrimSpace(d.ReasoningSummary) != "" {
		ruleW := maxInt(width-2, 10)
		sb.WriteString(muted.Render("  "+strings.Repeat("─", ruleW)) + "\n")
		sb.WriteString(muted.Render("  Reasoning summary:") + "\n")
		for _, line := range strings.Split(strings.TrimSpace(d.ReasoningSummary), "\n") {
			for _, wrapped := range wrapText(strings.TrimSpace(line), maxInt(width-4, 12)) {
				sb.WriteString("  " + wrapped + "\n")
			}
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}
