package ui

import (
	"sync"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/styles"
)

var (
	mdCacheMu sync.Mutex
	mdCache   = map[int]*glamour.TermRenderer{}
)

func getMarkdownRenderer(wrap int) (*glamour.TermRenderer, error) {
	mdCacheMu.Lock()
	defer mdCacheMu.Unlock()
	if r, ok := mdCache[wrap]; ok {
		return r, nil
	}
	st := styles.DarkStyleConfig
	codeFG := "#7ef7b0"
	codeBG := "#14201b"
	blockFG := "#cbd5e1"
	st.Code.Color = &codeFG
	st.Code.BackgroundColor = &codeBG
	st.CodeBlock.Color = &blockFG
	r, err := glamour.NewTermRenderer(
		glamour.WithStyles(st),
		glamour.WithWordWrap(wrap),
	)
	if err != nil {
		return nil, err
	}
	if len(mdCache) > 12 {
		mdCache = map[int]*glamour.TermRenderer{}
	}
	mdCache[wrap] = r
	return r, nil
}

// RenderMarkdown renders Markdown to terminal text using a cached glamour v2
// renderer with a restrained dark emerald palette.
func RenderMarkdown(md string, width int, color bool) string {
	if !color || md == "" {
		return md
	}
	w := LayoutWidth(width)
	wrap := w - 4
	if wrap < 20 {
		wrap = 20
	}
	renderer, err := getMarkdownRenderer(wrap)
	if err != nil {
		return md
	}
	out, err := renderer.Render(md)
	if err != nil {
		return md
	}
	return out
}
