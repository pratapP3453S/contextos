package compiler

import "strings"

// ResponseStyleHint returns a concise, deterministic formatting and length
// instruction derived from the user's query (0 tokens, <1us). Shared by both
// the CLI system prompt and MCP cos_context so answers stay crisp by default.
func ResponseStyleHint(query string) string {
	l := strings.ToLower(strings.TrimSpace(query))
	switch {
	case containsAny(l, "one word", "1 word", "single word", "yes or no", "yes/no"):
		return "Reply with ONE word only (or Yes/No). Add at most one tiny clarifier only if strictly required."
	case containsAny(l, "one line", "1 line", "single line", "one sentence", "1 sentence"):
		return "Reply in ONE concise line only. No intro, no trailing fluff."
	case containsAny(l, "short answer", "in short", "brief answer", "tl;dr") || hasWord(l, "short", "shortly", "brief", "briefly", "tldr", "concise"):
		return "Keep the answer short (3-6 lines or tight bullets). Lead with the direct answer and include only crucial details."
	case containsAny(l, "point wise", "point-wise", "pointwise", "bullet", "bullets", "as points", "in points", "step by step", "steps"):
		return "Format as crisp bullet or numbered points (one clear idea per line, no long paragraphs)."
	case containsAny(l, "summary", "summarize", "summarise", "overview", "recap"):
		return "Give a tight summary: 1-line headline followed by 3-6 compact bullets."
	case hasQuestionPrefix(l):
		return "Lead with the direct answer in 1-2 sentences, then short bullets only if extra context actually helps. Default to concise."
	default:
		return "Keep answers concise and scannable by default: lead with the answer, use tight bullets for multi-part explanations, and include only relevant paths/code. A small extra note is fine only when genuinely useful."
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func hasWord(l string, targets ...string) bool {
	fields := strings.FieldsFunc(l, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == ';')
	})
	for _, f := range fields {
		for _, t := range targets {
			if f == t {
				return true
			}
		}
	}
	return false
}

func hasQuestionPrefix(l string) bool {
	for _, p := range []string{"why ", "what ", "when ", "where ", "who ", "which ", "how many ", "how much ", "is ", "are ", "does ", "do ", "can ", "could ", "should ", "will "} {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	return false
}
