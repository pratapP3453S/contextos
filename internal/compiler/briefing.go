package compiler

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	// BriefingTokenTarget caps the PM Briefing block so it briefs a fresh session without crowding out code.
	BriefingTokenTarget = 600
	// BriefingMaxDecisions is the maximum number of decisions included from decisions.md.
	BriefingMaxDecisions = 10
)

// buildBriefing builds the fixed Project Briefing block: full wiki index.md,
// current state (NOW.md when present), and top 10 decisions (ADRs before commit intents).
// It is packed before any code and is never evicted by code candidates.
func buildBriefing(repoRoot string, budget int) ([]PackedItem, int) {
	if budget <= 0 {
		return nil, 0
	}
	// Never let the briefing eat more than half of a small user budget.
	target := BriefingTokenTarget
	if maxHalf := budget / 2; target > maxHalf {
		target = maxHalf
	}

	var items []PackedItem
	used := 0
	addItem := func(ref, text string) {
		text = strings.TrimSpace(text)
		if text == "" {
			return
		}
		tok := CountTokens(text).Tokens
		items = append(items, PackedItem{
			Candidate: ContextCandidate{
				ItemKind:   "briefing",
				DisplayRef: ref,
				FullText:   text,
				FullTokens: tok,
				Priority:   200,
			},
			IncludeMode: "full",
			Text:        text,
			Tokens:      tok,
		})
		used += tok
	}

	wikiDir := filepath.Join(repoRoot, ".cos", "wiki")

	// 1. Full index.md (the map). Never byte-sliced; whole-line guard only fires
	//    if the catalog alone would exceed half the total prompt budget.
	if raw, err := os.ReadFile(filepath.Join(wikiDir, "index.md")); err == nil {
		if idx := cleanWikiText(string(raw)); idx != "" {
			if CountTokens(idx).Tokens > budget/2 {
				idx = fitWholeLines(idx, budget/2)
			}
			addItem("Project Map (.cos/wiki/index.md)", idx)
		}
	}

	rem := target - used
	if rem <= 0 {
		return items, used
	}

	// Pre-read top decisions so NOW.md and decisions share the remaining allowance fairly.
	var bullets []string
	if raw, err := os.ReadFile(filepath.Join(wikiDir, "decisions.md")); err == nil {
		bullets = topDecisionBullets(string(raw), BriefingMaxDecisions)
	}

	// 2. Current project state (NOW.md), present on repos with task handoff tracking.
	if raw, err := os.ReadFile(filepath.Join(wikiDir, "NOW.md")); err == nil {
		if now := cleanWikiText(string(raw)); now != "" {
			nowCap := rem
			if len(bullets) > 0 {
				// Give NOW.md enough room for its ~90-token generated state block
				// while still leaving decisions budget on normal briefings.
				nowCap = rem * 2 / 5
				if nowCap < 100 && rem >= 100 {
					nowCap = min(100, rem/2)
				}
			}
			addItem("Current State (.cos/wiki/NOW.md)", fitWholeLines(now, nowCap))
			rem = target - used
		}
	}

	// 3. Top active decisions (up to 10), compacted to their core statement so
	//    decisions fit alongside the map instead of blowing the token budget.
	if len(bullets) > 0 && rem > 0 {
		var picked []string
		usedLines := 0
		for _, b := range bullets {
			line := "- " + compactDecision(b)
			lt := CountTokens(line).Tokens
			cost := lt
			if len(picked) > 0 {
				cost++ // newline separator
			}
			if usedLines+cost > rem {
				continue
			}
			picked = append(picked, line)
			usedLines += cost
		}
		if len(picked) > 0 {
			addItem("Active Decisions (.cos/wiki/decisions.md)", strings.Join(picked, "\n"))
		}
	}

	return items, used
}

// compactDecision shortens verbose decision entries to their headline; short
// decisions are kept verbatim.
func compactDecision(b string) string {
	b = strings.TrimSpace(b)
	if CountTokens(b).Tokens <= 28 {
		return b
	}
	// Prefer explicit bold decision title when present (generated decisions.md format).
	if s := strings.Index(b, "**"); s >= 0 {
		if e := strings.Index(b[s+2:], "**"); e >= 0 {
			title := strings.TrimSpace(b[s+2 : s+2+e])
			if title != "" {
				return title
			}
		}
	}
	if i := strings.Index(b, " — "); i > 0 {
		b = b[:i]
	}
	r := []rune(b)
	if len(r) <= 90 {
		return b
	}
	cut := string(r[:90])
	if sp := strings.LastIndexByte(cut, ' '); sp > 40 {
		cut = cut[:sp]
	}
	return strings.TrimSpace(cut) + "…"
}

// cleanWikiText strips machine HTML comments and collapses blank-line gaps, leaving Markdown intact.
func cleanWikiText(raw string) string {
	s := strings.ReplaceAll(raw, "\r\n", "\n")
	for {
		start := strings.Index(s, "<!--")
		if start < 0 {
			break
		}
		end := strings.Index(s[start+4:], "-->")
		if end < 0 {
			s = s[:start]
			break
		}
		s = s[:start] + s[start+4+end+3:]
	}
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	blank := false
	for _, ln := range lines {
		t := strings.TrimRight(ln, " \t")
		if strings.TrimSpace(t) == "" {
			if len(out) > 0 && !blank {
				out = append(out, "")
			}
			blank = true
			continue
		}
		blank = false
		out = append(out, t)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// fitWholeLines returns s unchanged if it fits maxTokens, otherwise complete
// leading lines that fit (never cuts mid-line or mid-word).
func fitWholeLines(s string, maxTokens int) string {
	if maxTokens <= 0 {
		return ""
	}
	s = strings.TrimSpace(s)
	if CountTokens(s).Tokens <= maxTokens {
		return s
	}
	var kept []string
	for _, ln := range strings.Split(s, "\n") {
		trial := append(kept, ln)
		if CountTokens(strings.Join(trial, "\n")).Tokens > maxTokens {
			break
		}
		kept = trial
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

// topDecisionBullets extracts up to limit decision bullets from decisions.md,
// putting up to 3 rejected/avoid lessons first, then ADRs, then recent commit intents.
// "Human Context Docs" link lists and placeholder lines are skipped.
func topDecisionBullets(raw string, limit int) []string {
	if limit <= 0 {
		return nil
	}
	type entry struct {
		text string
		rank int // 0 = rejected/avoid, 1 = adr, 2 = other
	}
	var entries []entry
	curRank, skipSec, lastIdx := 2, false, -1
	for _, ln := range strings.Split(cleanWikiText(raw), "\n") {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, ">") {
			continue
		}
		if strings.HasPrefix(t, "#") {
			hl := strings.ToLower(t)
			skipSec = strings.Contains(hl, "human context doc")
			switch {
			case skipSec:
				curRank = 2
			case strings.Contains(hl, "avoid") || strings.Contains(hl, "rejected"):
				curRank = 0
			case strings.Contains(hl, "adr") || strings.Contains(hl, "architecture decision"):
				curRank = 1
			default:
				curRank = 2
			}
			lastIdx = -1
			continue
		}
		if skipSec {
			continue
		}
		if body, ok := bulletBody(ln); ok {
			if strings.HasPrefix(body, "(no decisions") {
				continue
			}
			if curRank == 0 && !strings.HasPrefix(strings.ToUpper(body), "[AVOID]") {
				body = "[AVOID] " + body
			}
			entries = append(entries, entry{text: body, rank: curRank})
			lastIdx = len(entries) - 1
			continue
		}
		// Continuation of a wrapped bullet (indented line).
		if lastIdx >= 0 && (strings.HasPrefix(ln, " ") || strings.HasPrefix(ln, "\t")) {
			entries[lastIdx].text += " " + t
		}
	}

	const maxRejectedInBriefing = 3
	ordered := make([]string, 0, limit)
	for _, rank := range []int{0, 1, 2} {
		count := 0
		for _, e := range entries {
			if e.rank != rank {
				continue
			}
			if rank == 0 && count >= maxRejectedInBriefing {
				break
			}
			ordered = append(ordered, e.text)
			count++
			if len(ordered) >= limit {
				return ordered
			}
		}
	}
	return ordered
}

func bulletBody(ln string) (string, bool) {
	t := strings.TrimLeft(ln, " \t")
	for _, p := range []string{"- ", "* ", "• "} {
		if strings.HasPrefix(t, p) {
			return strings.TrimSpace(t[len(p):]), true
		}
	}
	// Numbered list ("1. ...", "2) ...").
	i := 0
	for i < len(t) && t[i] >= '0' && t[i] <= '9' {
		i++
	}
	if i > 0 && i+1 < len(t) && (t[i] == '.' || t[i] == ')') && t[i+1] == ' ' {
		return strings.TrimSpace(t[i+2:]), true
	}
	return "", false
}
