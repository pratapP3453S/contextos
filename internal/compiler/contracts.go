package compiler

import (
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pratapP3453S/contextos/internal/graph"
)

const (
	// ContractFilePriority sits above depth-1 neighbors (75) and memory (65/70),
	// while staying strictly below explicit query anchors (100).
	contractFilePriority = 85.0
	// Max share of the code token budget reserved for signature-only contracts.
	// Unused budget flows straight back to normal PackGreedy.
	contractBudgetShare = 0.15
)

var contractSymbolKinds = map[string]bool{
	"interface": true,
	"type":      true,
	"struct":    true,
	"enum":      true,
	"trait":     true,
	"protocol":  true,
	"record":    true,
}

var contractBaseNames = map[string]bool{
	"schema.go":     true,
	"schema.sql":    true,
	"schema.prisma": true,
	"schema.gql":    true,
	"schema.ts":     true,
	"types.go":      true,
	"types.ts":      true,
	"models.go":     true,
	"models.py":     true,
	"models.ts":     true,
	"interfaces.go": true,
	"interfaces.ts": true,
	"contracts.go":  true,
	"contracts.ts":  true,
}

var contractSuffixes = []string{
	".d.ts",
	".proto",
	".prisma",
	".graphql",
	".gql",
	"_types.go",
	"_schema.go",
	"_schema.sql",
}

// isContractPath reports whether a repo-relative path is a schema, interface,
// or public-type definition file.
func isContractPath(relPath string) bool {
	low := strings.ToLower(filepath.ToSlash(strings.TrimSpace(relPath)))
	if low == "" {
		return false
	}
	base := path.Base(low)
	if contractBaseNames[base] {
		return true
	}
	for _, suf := range contractSuffixes {
		if strings.HasSuffix(low, suf) {
			return true
		}
	}
	return false
}

// isContractCandidate identifies contract files or contract-kind symbols
// (never briefing/memory items).
func isContractCandidate(c ContextCandidate, symKindByID map[int64]string, cg *graph.CodeGraph) bool {
	if c.ItemKind == "symbol" {
		return contractSymbolKinds[strings.ToLower(symKindByID[c.SymbolID])]
	}
	if c.ItemKind == "file" && cg != nil {
		if f, ok := cg.FilesByID[c.FileID]; ok {
			return isContractPath(f.Path)
		}
	}
	return false
}

// contractFileIDsForTouchedDirs returns up to limit contract/schema file IDs
// living in the same directory as touched anchors or depth-1 neighbors, using
// only the already-cached CodeGraph (zero SQL queries, zero disk reads).
func contractFileIDsForTouchedDirs(cg *graph.CodeGraph, touchedDirs map[string]bool, seenFile map[int64]bool, limit int) []int64 {
	if cg == nil || len(touchedDirs) == 0 || limit <= 0 {
		return nil
	}
	var ids []int64
	for fid, f := range cg.FilesByID {
		if seenFile[fid] || !isContractPath(f.Path) {
			continue
		}
		dir := path.Dir(filepath.ToSlash(f.Path))
		if touchedDirs[dir] {
			ids = append(ids, fid)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if len(ids) > limit {
		ids = ids[:limit]
	}
	return ids
}

// packContractFirst pins non-anchor contract candidates (interfaces, schemas,
// public types) in compact signature mode inside up to 15% of budget before
// normal PackGreedy fills the remaining budget with anchors and helper bodies.
// Anchor contracts (Priority >= 100) stay in the main pass so they can still
// be packed in full when the user explicitly targets them.
func packContractFirst(candidates []ContextCandidate, budget int, symKindByID map[int64]string, cg *graph.CodeGraph) ([]PackedItem, int) {
	if budget <= 0 || len(candidates) == 0 {
		return nil, 0
	}
	contractCap := int(float64(budget) * contractBudgetShare)
	if contractCap <= 0 {
		return PackGreedy(candidates, budget)
	}

	var contracts []ContextCandidate
	var rest []ContextCandidate
	for _, c := range candidates {
		if c.Priority < 100 && isContractCandidate(c, symKindByID, cg) {
			contracts = append(contracts, c)
		} else {
			rest = append(rest, c)
		}
	}
	if len(contracts) == 0 {
		return PackGreedy(candidates, budget)
	}

	sort.SliceStable(contracts, func(i, j int) bool {
		if contracts[i].Priority != contracts[j].Priority {
			return contracts[i].Priority > contracts[j].Priority
		}
		if contracts[i].SigTokens != contracts[j].SigTokens {
			return contracts[i].SigTokens < contracts[j].SigTokens
		}
		return contracts[i].DisplayRef < contracts[j].DisplayRef
	})

	var pinned []PackedItem
	pinnedUsed := 0
	for _, c := range contracts {
		mode := "signature"
		text := c.SignatureText
		tok := c.SigTokens
		if tok <= 0 && c.FullTokens > 0 {
			mode = "full"
			text = c.FullText
			tok = c.FullTokens
		}
		if tok > 0 && pinnedUsed+tok <= contractCap {
			pinned = append(pinned, PackedItem{
				Candidate:   c,
				IncludeMode: mode,
				Text:        text,
				Tokens:      tok,
			})
			pinnedUsed += tok
			continue
		}
		// Did not fit in the reserved contract slice — let normal PackGreedy decide.
		rest = append(rest, c)
	}

	if len(pinned) == 0 {
		return PackGreedy(candidates, budget)
	}
	more, moreUsed := PackGreedy(rest, budget-pinnedUsed)
	out := make([]PackedItem, 0, len(pinned)+len(more))
	out = append(out, pinned...)
	out = append(out, more...)
	return out, pinnedUsed + moreUsed
}
