package ui

import "charm.land/glamour/v2"

// RenderMarkdown renders Markdown to terminal text using glamour v2.
// When color is false or rendering fails, the raw text is returned.
func RenderMarkdown(md string, width int, color bool) string {
	if !color || md == "" {
		return md
	}
	w := LayoutWidth(width)
	style := "dark"
	wrap := w - 4
	if wrap < 20 {
		wrap = 20
	}
	renderer, err := glamour.NewTermRenderer(
		glamour.WithStylePath(style),
		glamour.WithWordWrap(wrap),
	)
	if err != nil {
		return md
	}
	out, err := renderer.Render(md)
	if err != nil {
		return md
	}
	return out
}
