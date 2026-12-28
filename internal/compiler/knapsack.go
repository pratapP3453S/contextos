package compiler

import "sort"

// ContextCandidate is one item that may be packed into the prompt.
type ContextCandidate struct {
	ItemKind      string // file | symbol | memory_note | briefing | git_diff
	FileID        int64
	SymbolID      int64
	MemoryID      string
	DisplayRef    string
	FullText      string
	SignatureText string
	FullTokens    int
	SigTokens     int
	Priority      float64
}

// PackedItem is a candidate that was packed into the prompt.
type PackedItem struct {
	Candidate   ContextCandidate
	IncludeMode string // full | signature
	Text        string
	Tokens      int
}

// PackGreedy packs candidates into budget tokens, reserving a small header
// allowance. Highest priority items are packed first; items that do not fit in
// full are pruned to their signature when possible. The returned used token
// count includes the reserved header allowance and never exceeds budget.
func PackGreedy(candidates []ContextCandidate, budget int) ([]PackedItem, int) {
	if budget <= 0 {
		return nil, 0
	}
	reserve := budget / 10
	if reserve > 250 {
		reserve = 250
	}
	used := reserve

	sorted := make([]ContextCandidate, len(candidates))
	copy(sorted, candidates)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Priority != sorted[j].Priority {
			return sorted[i].Priority > sorted[j].Priority
		}
		if sorted[i].FullTokens != sorted[j].FullTokens {
			return sorted[i].FullTokens < sorted[j].FullTokens
		}
		return sorted[i].DisplayRef < sorted[j].DisplayRef
	})

	var packed []PackedItem
	remaining := budget - reserve
	for _, c := range sorted {
		if c.FullTokens > 0 && c.FullTokens <= remaining {
			packed = append(packed, PackedItem{Candidate: c, IncludeMode: "full", Text: c.FullText, Tokens: c.FullTokens})
			remaining -= c.FullTokens
			used += c.FullTokens
			continue
		}
		if c.SigTokens > 0 && c.SigTokens <= remaining {
			packed = append(packed, PackedItem{Candidate: c, IncludeMode: "signature", Text: c.SignatureText, Tokens: c.SigTokens})
			remaining -= c.SigTokens
			used += c.SigTokens
		}
	}
	return packed, used
}
