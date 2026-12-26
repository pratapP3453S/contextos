package compiler

import "strings"

// ShouldReuseCache returns true only when an edited prompt keeps the same
// context keywords/files/mentions and introduces no new attachments.
func ShouldReuseCache(oldQuery, newQuery string, addedAtts int) bool {
	if addedAtts > 0 || strings.TrimSpace(oldQuery) == "" {
		return false
	}
	// Any new @mention requires a fresh context build.
	if hasNewAtMention(oldQuery, newQuery) {
		return false
	}
	oldSet := map[string]bool{}
	for _, kw := range ExtractKeywords(oldQuery) {
		oldSet[kw] = true
	}
	for _, kw := range ExtractKeywords(newQuery) {
		// New file path or identifier shifts context intent -> rebuild locally (0 AI tokens).
		if !oldSet[kw] {
			return false
		}
	}
	return true
}

func hasNewAtMention(oldQuery, newQuery string) bool {
	extract := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, tok := range strings.Fields(s) {
			if strings.HasPrefix(tok, "@") && len(tok) > 1 {
				m[strings.ToLower(tok)] = true
			}
		}
		return m
	}
	oldM := extract(oldQuery)
	for k := range extract(newQuery) {
		if !oldM[k] {
			return true
		}
	}
	return false
}
