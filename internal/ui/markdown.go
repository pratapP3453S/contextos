package ui

import (
	"charm.land/glamour/v2"
	"charm.land/glamour/v2/styles"
)

// RenderMarkdown renders Markdown to terminal text using glamour v2 with a
// restrained dark emerald palette (no harsh default red inline code pills).
// When color is false or rendering fails, the raw text is returned.
func RenderMarkdown(md string, width int, color bool) string {
	if !color || md == "" {
		return md
	}
	w := LayoutWidth(width)
	wrap := w - 4
	if wrap < 20 {
		wrap = 20
	}
	st := styles.DarkStyleConfig
	codeFG := "#7ef7b0"
	codeBG := "#14201b"
	blockFG := "#cbd5e1"
	st.Code.Color = &codeFG
	st.Code.BackgroundColor = &codeBG
	st.CodeBlock.Color = &blockFG
	renderer, err := glamour.NewTermRenderer(
		glamour.WithStyles(st),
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
