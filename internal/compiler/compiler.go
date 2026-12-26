package compiler

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/parser"
	"github.com/pratapP3453S/contextos/internal/store"
)

// BuildResult is the output of context compilation.
type BuildResult struct {
	Prompt         string
	Packed         []PackedItem
	UsedTokens     int
	Budget         int
	BaselineTokens int
	SavedPercent   float64
	Anchors        []string
}

var stopWords = map[string]bool{
	"the": true, "and": true, "for": true, "how": true, "does": true, "what": true,
	"why": true, "with": true, "this": true, "that": true, "from": true, "into": true,
	"are": true, "was": true, "can": true, "you": true, "please": true, "make": true,
	"add": true, "fix": true, "use": true, "using": true, "about": true, "to": true,
	"of": true, "in": true, "on": true, "is": true, "it": true, "a": true, "an": true,
	"or": true, "be": true, "do": true, "we": true, "me": true, "my": true, "i": true,
	"should": true, "when": true, "where": true, "which": true, "all": true,
}

// ExtractKeywords returns lowercase query tokens, dropping stop words.
func ExtractKeywords(query string) []string {
	fields := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '/')
	})
	seen := map[string]bool{}
	var out []string
	for _, f := range fields {
		f = strings.Trim(f, "./")
		if len(f) < 2 || stopWords[f] || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}

// BuildContext compiles a small prompt for query under budget tokens.
func BuildContext(ctx context.Context, db *store.DB, repoRoot, branchID, query string, budget int) (BuildResult, error) {
	res := BuildResult{Budget: budget}
	if budget <= 0 {
		budget = 8000
		res.Budget = budget
	}
	keywords := ExtractKeywords(query)
	qLower := strings.ToLower(query)

	// Load files and symbols.
	fileRows, err := db.ListFileHashes(ctx, branchID)
	if err != nil {
		return res, err
	}
	symRows, err := db.LoadSymbolsForTrie(ctx, branchID)
	if err != nil {
		return res, err
	}
	trie := parser.NewSymbolTrie()
	trie.ReplaceAll(symRows)

	anchorSymbols := map[int64]store.SymbolTrieRow{}
	anchorFiles := map[int64]bool{}
	fileIDByPath := map[string]store.FileHashRow{}
	for _, f := range fileRows {
		fileIDByPath[f.Path] = f
		fl := strings.ToLower(f.Path)
		if qLower != "" && strings.Contains(qLower, fl) && strings.Contains(f.Path, ".") {
			anchorFiles[f.ID] = true
		}
		for _, kw := range keywords {
			if fl == kw || strings.HasSuffix(fl, "/"+kw) || strings.ToLower(filepath.Base(f.Path)) == kw {
				anchorFiles[f.ID] = true
			}
		}
	}

	for _, kw := range keywords {
		for _, r := range trie.GetExact(kw) {
			anchorSymbols[r.ID] = r
		}
		for _, r := range trie.SearchPrefix(kw, 5) {
			anchorSymbols[r.ID] = r
		}
		hits, err := db.SearchSymbolsFTS(ctx, kw, 10)
		if err == nil {
			for _, h := range hits {
				anchorSymbols[h.ID] = h.SymbolTrieRow
			}
		}
	}

	// Build graph for BFS expansion.
	gd, err := db.LoadBranchGraph(ctx, branchID)
	if err != nil {
		return res, err
	}
	cg := graph.Build(gd)
	if len(anchorSymbols) == 0 && len(anchorFiles) == 0 {
		// Fallback: all files if query has no keyword match at all.
		for _, f := range fileRows {
			anchorFiles[f.ID] = true
			if len(anchorFiles) >= 5 {
				break
			}
		}
	}
	// Files of anchor symbols are also anchors for BFS.
	for _, s := range anchorSymbols {
		anchorFiles[s.FileID] = true
	}

	var candidates []ContextCandidate
	seenSymbol := map[int64]bool{}
	seenFile := map[int64]bool{}
	baselineByFile := map[int64]int{}
	addFileTokens := func(fid int64, fullTokens int) {
		if existing, ok := baselineByFile[fid]; !ok || fullTokens > existing {
			baselineByFile[fid] = fullTokens
		}
	}

	// Anchor symbols (priority 100).
	for _, s := range anchorSymbols {
		if seenSymbol[s.ID] {
			continue
		}
		seenSymbol[s.ID] = true
		full := readSymbolLines(repoRoot, s)
		sig := strings.TrimSpace(s.Signature)
		if s.Docstring != "" {
			sig = sig + "\n" + s.Docstring
		}
		if strings.TrimSpace(full) == "" {
			full = sig
		}
		ft := CountTokens(full).Tokens
		st := CountTokens(sig).Tokens
		candidates = append(candidates, ContextCandidate{
			ItemKind:      "symbol",
			FileID:        s.FileID,
			SymbolID:      s.ID,
			DisplayRef:    fmt.Sprintf("%s:%s", s.FilePath, s.QualifiedName),
			FullText:      full,
			SignatureText: sig,
			FullTokens:    ft,
			SigTokens:     st,
			Priority:      100,
		})
		res.Anchors = append(res.Anchors, s.QualifiedName)
	}

	// Anchor files with no anchor symbols (priority 100).
	for fid := range anchorFiles {
		if seenFile[fid] {
			continue
		}
		hasSym := false
		for _, s := range anchorSymbols {
			if s.FileID == fid {
				hasSym = true
				break
			}
		}
		if hasSym {
			continue
		}
		f, ok := cg.FilesByID[fid]
		if !ok {
			continue
		}
		seenFile[fid] = true
		full := readWholeFile(repoRoot, f.Path)
		sig := signatureDigest(symRows, fid)
		if sig == "" {
			sig = full
		}
		ft := CountTokens(full).Tokens
		addFileTokens(fid, ft)
		candidates = append(candidates, ContextCandidate{
			ItemKind:      "file",
			FileID:        fid,
			DisplayRef:    f.Path,
			FullText:      full,
			SignatureText: sig,
			FullTokens:    ft,
			SigTokens:     CountTokens(sig).Tokens,
			Priority:      100,
		})
		res.Anchors = append(res.Anchors, f.Path)
	}

	// BFS expansion: callers/importers and dependencies.
	neighborPriority := map[int64]float64{}
	anchorFileIDs := make([]int64, 0, len(anchorFiles))
	for fid := range anchorFiles {
		anchorFileIDs = append(anchorFileIDs, fid)
	}
	sort.Slice(anchorFileIDs, func(i, j int) bool { return anchorFileIDs[i] < anchorFileIDs[j] })
	for _, fid := range anchorFileIDs {
		for _, n := range cg.BlastRadius(fid, 2) {
			p := 30.0
			if n.Depth == 1 {
				p = 75.0
			}
			if cur, ok := neighborPriority[n.FileID]; !ok || p > cur {
				neighborPriority[n.FileID] = p
			}
		}
		for _, n := range cg.Dependencies(fid, 2) {
			p := 30.0
			if n.Depth == 1 {
				p = 75.0
			}
			if cur, ok := neighborPriority[n.FileID]; !ok || p > cur {
				neighborPriority[n.FileID] = p
			}
		}
	}
	neighborIDs := make([]int64, 0, len(neighborPriority))
	for fid := range neighborPriority {
		neighborIDs = append(neighborIDs, fid)
	}
	sort.Slice(neighborIDs, func(i, j int) bool {
		if neighborPriority[neighborIDs[i]] != neighborPriority[neighborIDs[j]] {
			return neighborPriority[neighborIDs[i]] > neighborPriority[neighborIDs[j]]
		}
		return neighborIDs[i] < neighborIDs[j]
	})
	for _, fid := range neighborIDs {
		if seenFile[fid] || anchorFiles[fid] {
			continue
		}
		f, ok := cg.FilesByID[fid]
		if !ok {
			continue
		}
		seenFile[fid] = true
		full := readWholeFile(repoRoot, f.Path)
		sig := signatureDigest(symRows, fid)
		if sig == "" {
			sig = full
		}
		ft := CountTokens(full).Tokens
		addFileTokens(fid, ft)
		candidates = append(candidates, ContextCandidate{
			ItemKind:      "file",
			FileID:        fid,
			DisplayRef:    f.Path,
			FullText:      full,
			SignatureText: sig,
			FullTokens:    ft,
			SigTokens:     CountTokens(sig).Tokens,
			Priority:      neighborPriority[fid],
		})
	}

	// Knowledge-graph-guided memory & LLM wiki injection:
	// 1. Direct anchor file & graph-linked module notes/ADRs/human wiki docs (priority 65).
	// 2. FTS5 keyword matches across all memory & context/ wiki docs (priority 60).
	// 3. Compact .cos/wiki/README.md router summary (priority 55, capped at ~800 chars).
	seenMemory := map[string]bool{}
	graphModules := map[string]bool{}
	addGraphModule := func(relPath string) {
		dir := "."
		if i := strings.LastIndex(relPath, "/"); i >= 0 {
			dir = relPath[:i]
		}
		base := filepath.Base(dir)
		if base != "." && base != "" && base != "src" && base != "internal" {
			graphModules[strings.ToLower(base)] = true
		}
	}
	for fid := range anchorFiles {
		if f, ok := cg.FilesByID[fid]; ok {
			addGraphModule(f.Path)
			notes, err := db.ListMemoryForPath(ctx, f.Path)
			if err == nil {
				for _, n := range notes {
					if seenMemory[n.ID] {
						continue
					}
					seenMemory[n.ID] = true
					candidates = append(candidates, memoryCandidateWithPriority(n, 65))
				}
			}
		}
	}
	// Pull module-level human context/ docs & ADRs for depth-1 graph neighbors
	// even if the user didn't literally type the neighbor module's name!
	for fid, prio := range neighborPriority {
		if prio >= 75 {
			if f, ok := cg.FilesByID[fid]; ok {
				addGraphModule(f.Path)
			}
		}
	}
	if len(graphModules) > 0 {
		if allNotes, err := db.ListMemoryNotes(ctx, 100); err == nil {
			for _, n := range allNotes {
				if seenMemory[n.ID] || n.TargetPath == "" {
					continue
				}
				tl := strings.ToLower(n.TargetPath)
				if graphModules[tl] || graphModules[strings.ToLower(filepath.Base(tl))] {
					seenMemory[n.ID] = true
					candidates = append(candidates, memoryCandidateWithPriority(n, 65))
				}
			}
		}
	}
	memQueries := []string{strings.Join(keywords, " ")}
	if memQueries[0] == "" {
		memQueries[0] = query
	}
	for _, mq := range memQueries {
		notes, err := db.SearchMemoryFTS(ctx, mq, 3)
		if err != nil {
			continue
		}
		for _, n := range notes {
			if seenMemory[n.ID] {
				continue
			}
			seenMemory[n.ID] = true
			candidates = append(candidates, memoryCandidateWithPriority(n, 60))
		}
	}
	// Inject a compact LLM Wiki router overview when budget allows.
	if raw, err := os.ReadFile(filepath.Join(repoRoot, ".cos", "wiki", "README.md")); err == nil {
		summary := strings.TrimSpace(string(raw))
		if len(summary) > 800 {
			summary = summary[:800] + "\n... [see .cos/wiki/README.md]"
		}
		if summary != "" {
			ft := CountTokens(summary).Tokens
			candidates = append(candidates, ContextCandidate{
				ItemKind:      "memory_note",
				DisplayRef:    ".cos/wiki/README.md",
				FullText:      summary,
				SignatureText: summary,
				FullTokens:    ft,
				SigTokens:     ft,
				Priority:      55,
			})
		}
	}

	packed, used := PackGreedy(candidates, budget)
	res.Packed = reorderPacked(packed, cg)
	res.UsedTokens = used

	baseline := 0
	for _, t := range baselineByFile {
		baseline += t
	}
	res.BaselineTokens = baseline
	if baseline > 0 {
		saved := (1 - float64(used)/float64(baseline)) * 100
		if saved < 0 {
			saved = 0
		}
		if used > 0 && saved >= 99.5 {
			saved = 99.0
		}
		res.SavedPercent = saved
	}

	res.Prompt = buildPrompt(query, res.Packed)
	return res, nil
}

func memoryCandidateWithPriority(n store.MemoryNote, prio float64) ContextCandidate {
	full := "# " + n.Title + "\n\n" + n.Body
	// Keep a compact summary fallback so a large wiki doc never crowds out code!
	sig := full
	if len(sig) > 600 {
		sig = sig[:600] + "\n... [see " + n.FilePath + "]"
	}
	return ContextCandidate{
		ItemKind:      "memory_note",
		MemoryID:      n.ID,
		DisplayRef:    n.FilePath,
		FullText:      full,
		SignatureText: sig,
		FullTokens:    CountTokens(full).Tokens,
		SigTokens:     CountTokens(sig).Tokens,
		Priority:      prio,
	}
}

func reorderPacked(packed []PackedItem, cg *graph.CodeGraph) []PackedItem {
	var fileIDs []int64
	seen := map[int64]bool{}
	for _, p := range packed {
		fid := p.Candidate.FileID
		if fid != 0 && !seen[fid] {
			seen[fid] = true
			fileIDs = append(fileIDs, fid)
		}
	}
	order := cg.TopoOrder(fileIDs)
	rank := map[int64]int{}
	for i, fid := range order {
		rank[fid] = i
	}
	out := make([]PackedItem, len(packed))
	copy(out, packed)
	sort.SliceStable(out, func(i, j int) bool {
		fi, fj := out[i].Candidate.FileID, out[j].Candidate.FileID
		if fi == 0 && fj == 0 {
			return false
		}
		if fi == 0 {
			return false // memory notes after code
		}
		if fj == 0 {
			return true
		}
		return rank[fi] < rank[fj]
	})
	return out
}

func buildPrompt(query string, packed []PackedItem) string {
	var sb strings.Builder
	sb.WriteString("## Task\n")
	sb.WriteString(strings.TrimSpace(query))
	sb.WriteString("\n\n## Context\n")
	codeCount := 0
	for _, p := range packed {
		if p.Candidate.ItemKind == "memory_note" {
			continue
		}
		codeCount++
		fmt.Fprintf(&sb, "### %s (%s, ~%d tokens)\n", p.Candidate.DisplayRef, p.IncludeMode, p.Tokens)
		sb.WriteString("```\n")
		sb.WriteString(strings.TrimRight(p.Text, "\n"))
		sb.WriteString("\n```\n\n")
	}
	if codeCount == 0 {
		sb.WriteString("(no matching code context)\n\n")
	}
	sb.WriteString("## Team Decisions\n")
	memCount := 0
	for _, p := range packed {
		if p.Candidate.ItemKind != "memory_note" {
			continue
		}
		memCount++
		fmt.Fprintf(&sb, "### %s\n%s\n\n", p.Candidate.DisplayRef, strings.TrimSpace(p.Text))
	}
	if memCount == 0 {
		sb.WriteString("(none)\n\n")
	}
	sb.WriteString("## Output Format\n")
	sb.WriteString("Give a short explanation. If code changes are needed, return a unified diff inside a ```diff code block.\n")
	return sb.String()
}

func readWholeFile(repoRoot, relPath string) string {
	b, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(relPath)))
	if err != nil {
		return ""
	}
	return string(b)
}

func readSymbolLines(repoRoot string, s store.SymbolTrieRow) string {
	b, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(s.FilePath)))
	if err != nil {
		return strings.TrimSpace(s.Signature + "\n" + s.Docstring)
	}
	lines := strings.Split(string(b), "\n")
	start := s.StartLine - 1
	end := s.EndLine
	if start < 0 {
		start = 0
	}
	if end > len(lines) {
		end = len(lines)
	}
	if start >= len(lines) || start >= end {
		return strings.TrimSpace(s.Signature + "\n" + s.Docstring)
	}
	return strings.Join(lines[start:end], "\n")
}

func signatureDigest(rows []store.SymbolTrieRow, fileID int64) string {
	var parts []string
	for _, r := range rows {
		if r.FileID != fileID {
			continue
		}
		line := r.Signature
		if r.Docstring != "" {
			line += " // " + strings.Split(r.Docstring, "\n")[0]
		}
		parts = append(parts, line)
		if len(parts) >= 30 {
			break
		}
	}
	return strings.Join(parts, "\n")
}
