package ui

import (
	"fmt"
	"strings"

	"github.com/pratapP3453S/contextos/internal/attach"
)

// AmendCharThreshold switches the default edit mode from replace (cheaper when
// little text has streamed) to amend (delta-only continuation when substantial
// output already exists).
const AmendCharThreshold = 400

// InFlightTurn remembers the active or most recent sent prompt for Ctrl+E edits.
type InFlightTurn struct {
	Query       string
	UserMsgID   string
	Streamed    string
	Attachments []attach.Attachment
}

// PromptEditState tracks an active Ctrl+E edit session above the composer.
type PromptEditState struct {
	Mode          string // replace | amend
	OriginalQuery string
	PartialDraft  string
	ParentMsgID   string
	DeltaDraft    string
}

// NewPromptEditState picks replace when little output exists, amend otherwise.
func NewPromptEditState(turn InFlightTurn) *PromptEditState {
	mode := "replace"
	if len(strings.TrimSpace(turn.Streamed)) >= AmendCharThreshold {
		mode = "amend"
	}
	return &PromptEditState{
		Mode:          mode,
		OriginalQuery: turn.Query,
		PartialDraft:  turn.Streamed,
		ParentMsgID:   turn.UserMsgID,
	}
}

// Toggle switches between replace and amend, returning the updated composer text.
func (e *PromptEditState) Toggle(currentInput string) string {
	if e.Mode == "replace" {
		e.OriginalQuery = currentInput
		e.Mode = "amend"
		return e.DeltaDraft
	}
	e.DeltaDraft = currentInput
	e.Mode = "replace"
	return e.OriginalQuery
}

// RenderEditBanner shows a compact 1-line mode badge above the composer.
func RenderEditBanner(e *PromptEditState, width int, theme string) string {
	if e == nil {
		return ""
	}
	var text string
	if e.Mode == "amend" {
		text = fmt.Sprintf("✎ Amend mode (delta-only · saves tokens · %d chars kept) · alt+m replace · esc cancel", len(e.PartialDraft))
	} else {
		text = "✎ Edit mode (replace · reuses cached context) · alt+m amend · esc cancel"
	}
	return styleFor(PaletteFor(theme).Warning, ShouldUseColor(theme)).Render(truncate(text, width))
}

// RenderAttachmentChips renders compact attachment chips above the composer.
func RenderAttachmentChips(atts []attach.Attachment, width int, theme string) string {
	if len(atts) == 0 {
		return ""
	}
	line := "📎 " + attach.FormatChips(atts) + "  · /detach"
	return styleFor(PaletteFor(theme).Muted, ShouldUseColor(theme)).Render(truncate(line, width))
}
