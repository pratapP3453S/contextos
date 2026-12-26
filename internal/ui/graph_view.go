package ui

import (
	"fmt"
	"strings"
)

// GraphNode is one conversation node in the branch graph view.
type GraphNode struct {
	ID       string
	ParentID string
	Title    string
	Depth    int
	MsgCount int
	Anchor   string
	Model    string
	Tokens   int64
	Children []*GraphNode
}

// GraphLine is one rendered row of the chat branch graph.
type GraphLine struct {
	ConvID string
	Plain  string
	Text   string
}

// BuildChatGraphLines produces git log --oneline --graph style lines with
// deterministic column rails, width truncation, and a cycle guard (depth <= 32).
func BuildChatGraphLines(roots []*GraphNode, width int, activeID string) []GraphLine {
	if width <= 0 {
		width = 80
	}
	var out []GraphLine
	visited := map[string]bool{}

	shortID := func(id string) string {
		if len(id) > 6 {
			return id[:6]
		}
		return id
	}

	var walk func(n *GraphNode, prefix string, isLast bool, depth int)
	walk = func(n *GraphNode, prefix string, isLast bool, depth int) {
		if n == nil || depth > 32 || visited[n.ID] {
			return
		}
		visited[n.ID] = true

		marker := "*"
		if n.ID == activeID && activeID != "" {
			marker = "▸"
		}
		rail := prefix + marker + " "
		if depth == 0 {
			rail = marker + " "
		}

		badge := "(main)"
		if n.Anchor != "" {
			badge = "[" + n.Anchor + "]"
		} else if depth > 0 {
			badge = "[sub]"
		}

		meta := fmt.Sprintf("%dm", n.MsgCount)
		if n.Model != "" {
			meta += " · " + n.Model
		}
		if n.Tokens > 0 {
			meta += fmt.Sprintf(" · %dt", n.Tokens)
		}

		lead := fmt.Sprintf("%s%s %s ", rail, shortID(n.ID), badge)
		tail := " · " + meta
		titleBudget := width - lipglossWidth(lead) - lipglossWidth(tail)
		var line string
		if titleBudget < 6 {
			line = truncate(lead+n.Title, width)
		} else {
			line = lead + truncate(n.Title, titleBudget) + tail
			line = truncate(line, width)
		}
		out = append(out, GraphLine{ConvID: n.ID, Plain: line, Text: line})

		if len(n.Children) > 0 {
			connPrefix := prefix
			out = append(out, GraphLine{
				Plain: truncate(connPrefix+`|\`, width),
				Text:  truncate(connPrefix+`|\`, width),
			})
			childPrefix := prefix + "| "
			for i, c := range n.Children {
				last := i == len(n.Children)-1
				walk(c, childPrefix, last, depth+1)
				if !last {
					out = append(out, GraphLine{
						Plain: truncate(childPrefix+"|", width),
						Text:  truncate(childPrefix+"|", width),
					})
				}
			}
			out = append(out, GraphLine{
				Plain: truncate(prefix+"|/", width),
				Text:  truncate(prefix+"|/", width),
			})
		}
	}

	for _, r := range roots {
		walk(r, "", true, 0)
	}
	return out
}

// RenderGraphView renders the conversation branch graph respecting theme and width.
func RenderGraphView(roots []*GraphNode, width int, theme string) string {
	lines := BuildChatGraphLines(roots, width, "")
	if len(lines) == 0 {
		return "(no conversations)\n"
	}
	color := ShouldUseColor(theme)
	laneColors := []string{"#818cf8", "#2dd4bf", "#fbbf24", "#fb7185"}
	var sb strings.Builder
	for i, l := range lines {
		if color && (strings.Contains(l.Plain, `|\`) || strings.Contains(l.Plain, "|/")) {
			sb.WriteString(styleFor(laneColors[i%len(laneColors)], true).Render(l.Plain) + "\n")
		} else {
			sb.WriteString(l.Plain + "\n")
		}
	}
	return sb.String()
}
