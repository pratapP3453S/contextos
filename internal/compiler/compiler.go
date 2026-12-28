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
	Prompt             string
	Packed             []PackedItem
	UsedTokens         int
	Budget             int
	BaselineTokens     int // full raw tokens of core anchor files (realistic grep-first baseline)
	RepoBaselineTokens int // raw tokens of all candidate files considered before packing
	TouchedFiles       int // number of unique core anchor files used for BaselineTokens
	SavedPercent       float64
	Anchors            []string
	GrepHits           []GrepHit
}

// FormatSavings renders a credible, grep-first comparison between packed tokens
// and the full raw tokens of the core anchor files a normal AI would open.
func FormatSavings(used, baseline, coreFiles int, savedPct float64) string {
	fmtTok := func(n int) string {
		if n >= 1000 {
			return fmt.Sprintf("%.1fk", float64(n)/1000.0)
		}
		return fmt.Sprintf("%d", n)
	}
	if baseline > 0 && coreFiles > 0 && used < baseline {
		return fmt.Sprintf("%d vs %s est. (%d core · %.0f%% smaller)", used, fmtTok(baseline), coreFiles, savedPct)
	}
	if coreFiles > 0 {
		return fmt.Sprintf("%d tok (%d core files)", used, coreFiles)
	}
	return fmt.Sprintf("%d tok", used)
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
	return buildContext(ctx, db, repoRoot, branchID, query, budget, true)
}

// BuildContextMap compiles a budgeted briefing + navigation map (file paths, line
// ranges, signatures, roles) without raw code bodies, for MCP agents that have
// their own file-reading tools.
func BuildContextMap(ctx context.Context, db *store.DB, repoRoot, branchID, query string, budget int) (BuildResult, error) {
	return buildContext(ctx, db, repoRoot, branchID, query, budget, false)
}

func buildContext(ctx context.Context, db *store.DB, repoRoot, branchID, query string, budget int, includeCode bool) (BuildResult, error) {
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
		hits, err := db.SearchSymbolsFTSOnBranch(ctx, branchID, kw, 10)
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
	// Smart grep fallback: run ONLY when the query has exact literal patterns
	// (quoted text, ENV_VAR, error code, dotted config key) OR when AST/FTS5 missed completely.
	litTerms := DetectLiteralTerms(query)
	if len(litTerms) > 0 || (len(anchorSymbols) == 0 && len(anchorFiles) == 0) {
		grepTerms := litTerms
		if len(grepTerms) == 0 {
			for _, kw := range keywords {
				if len(kw) >= 3 {
					grepTerms = append(grepTerms, kw)
				}
				if len(grepTerms) >= 3 {
					break
				}
			}
		}
		if hits := SmartGrep(ctx, repoRoot, grepTerms, 10); len(hits) > 0 {
			res.GrepHits = hits
			for _, h := range hits {
				if f, ok := fileIDByPath[h.Path]; ok {
					anchorFiles[f.ID] = true
				}
			}
		}
	}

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

	makeFileCandidate := func(fid int64, prio float64) ContextCandidate {
		f := cg.FilesByID[fid]
		if includeCode {
			full := readWholeFile(repoRoot, f.Path)
			sig := signatureDigest(symRows, fid)
			if sig == "" {
				sig = full
			}
			ft := CountTokens(full).Tokens
			addFileTokens(fid, ft)
			return ContextCandidate{
				ItemKind:      "file",
				FileID:        fid,
				DisplayRef:    f.Path,
				FullText:      full,
				SignatureText: sig,
				FullTokens:    ft,
				SigTokens:     CountTokens(sig).Tokens,
				Priority:      prio,
			}
		}
		// Map mode: raw bytes are counted only for the local savings baseline and
		// never placed in prompt candidates.
		addFileTokens(fid, CountTokens(readWholeFile(repoRoot, f.Path)).Tokens)
		digest := fileMapDigest(symRows, fid, 25)
		if digest == "" {
			digest = "(no indexed symbols — read file directly if needed)"
		}
		shortDigest := fileMapDigest(symRows, fid, 8)
		if shortDigest == "" {
			shortDigest = digest
		}
		return ContextCandidate{
			ItemKind:      "file",
			FileID:        fid,
			DisplayRef:    f.Path,
			FullText:      digest,
			SignatureText: shortDigest,
			FullTokens:    CountTokens(digest).Tokens,
			SigTokens:     CountTokens(shortDigest).Tokens,
			Priority:      prio,
		}
	}

	// Anchor symbols (priority 100).
	for _, s := range anchorSymbols {
		if seenSymbol[s.ID] {
			continue
		}
		seenSymbol[s.ID] = true
		var cand ContextCandidate
		if includeCode {
			full := readSymbolLines(repoRoot, s)
			sig := strings.TrimSpace(s.Signature)
			if s.Docstring != "" {
				sig = sig + "\n" + s.Docstring
			}
			if strings.TrimSpace(full) == "" {
				full = sig
			}
			cand = ContextCandidate{
				ItemKind:      "symbol",
				FileID:        s.FileID,
				SymbolID:      s.ID,
				DisplayRef:    fmt.Sprintf("%s:%s", s.FilePath, s.QualifiedName),
				FullText:      full,
				SignatureText: sig,
				FullTokens:    CountTokens(full).Tokens,
				SigTokens:     CountTokens(sig).Tokens,
				Priority:      100,
			}
		} else {
			ref, text, shortSig := symbolMapEntry(s)
			cand = ContextCandidate{
				ItemKind:      "symbol",
				FileID:        s.FileID,
				SymbolID:      s.ID,
				DisplayRef:    ref,
				FullText:      text,
				SignatureText: shortSig,
				FullTokens:    CountTokens(text).Tokens,
				SigTokens:     CountTokens(shortSig).Tokens,
				Priority:      100,
			}
		}
		candidates = append(candidates, cand)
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
		candidates = append(candidates, makeFileCandidate(fid, 100))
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
		if _, ok := cg.FilesByID[fid]; !ok {
			continue
		}
		seenFile[fid] = true
		candidates = append(candidates, makeFileCandidate(fid, neighborPriority[fid]))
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
	// Fixed PM Briefing (full wiki index, current state, top decisions) is packed
	// first and pinned at the front of the prompt so code can never crowd it out.
	briefingItems, briefingUsed := buildBriefing(repoRoot, budget)
	restBudget := budget - briefingUsed
	if restBudget < 0 {
		restBudget = 0
	}
	rp, rused := PackGreedy(candidates, restBudget)
	packed := make([]PackedItem, 0, len(briefingItems)+len(rp))
	packed = append(packed, briefingItems...)
	packed = append(packed, rp...)
	res.Packed = reorderPacked(packed, cg)
	res.UsedTokens = briefingUsed + rused

	repoBaseline := 0
	for _, t := range baselineByFile {
		repoBaseline += t
	}
	res.RepoBaselineTokens = repoBaseline

	// Realistic grep-first baseline: count full raw tokens ONLY for the core
	// anchor files (Priority >= 100, capped at top 6), matching what a smart AI
	// actually opens after grepping rather than claiming it reads all 44 files.
	coreByFile := map[int64]int{}
	addCoreFile := func(fid int64) {
		if fid == 0 || len(coreByFile) >= 6 {
			return
		}
		if _, ok := coreByFile[fid]; ok {
			return
		}
		if t, ok := baselineByFile[fid]; ok && t > 0 {
			coreByFile[fid] = t
			return
		}
		if f, ok := cg.FilesByID[fid]; ok && f.Path != "" {
			if raw, rerr := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(f.Path))); rerr == nil {
				coreByFile[fid] = CountTokens(string(raw)).Tokens
			}
		}
	}
	for _, p := range res.Packed {
		if p.Candidate.ItemKind != "briefing" && p.Candidate.Priority >= 100 {
			addCoreFile(p.Candidate.FileID)
		}
	}
	if len(coreByFile) == 0 {
		for _, p := range res.Packed {
			if p.Candidate.ItemKind != "briefing" && p.IncludeMode == "full" {
				addCoreFile(p.Candidate.FileID)
			}
		}
	}
	if !includeCode {
		// Exact budget guard over the rendered map (briefing headers, code map,
		// grep lines and next-step footer all counted). Never drops briefing.
		grepN := min(8, len(res.GrepHits))
		for {
			res.Prompt = renderMapPrompt(query, res.Packed, res.GrepHits[:grepN])
			if CountTokens(res.Prompt).Tokens <= budget {
				break
			}
			drop := -1
			for i := len(res.Packed) - 1; i >= 0; i-- {
				if res.Packed[i].Candidate.ItemKind != "briefing" {
					drop = i
					break
				}
			}
			if drop >= 0 {
				res.Packed = append(res.Packed[:drop], res.Packed[drop+1:]...)
				continue
			}
			if grepN > 0 {
				grepN--
				continue
			}
			break
		}
		res.UsedTokens = CountTokens(res.Prompt).Tokens
	}

	baseline := 0
	for _, t := range coreByFile {
		baseline += t
	}
	if baseline == 0 {
		baseline = res.UsedTokens
	}
	res.TouchedFiles = len(coreByFile)
	res.BaselineTokens = baseline
	if baseline > 0 && res.UsedTokens < baseline {
		saved := (1 - float64(res.UsedTokens)/float64(baseline)) * 100
		if saved > 99.0 {
			saved = 99.0
		}
		res.SavedPercent = saved
	} else {
		res.SavedPercent = 0
	}

	if includeCode {
		res.Prompt = buildPrompt(query, res.Packed)
		if len(res.GrepHits) > 0 {
			var gb strings.Builder
			gb.WriteString("\n\n## Exact Text Matches (grep fallback)\n")
			for i, h := range res.GrepHits {
				if i >= 8 {
					break
				}
				fmt.Fprintf(&gb, "- `%s:%d`: %s\n", h.Path, h.Line, h.Snippet)
			}
			res.Prompt += gb.String()
		}
	}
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
		bi, bj := out[i].Candidate.ItemKind == "briefing", out[j].Candidate.ItemKind == "briefing"
		if bi != bj {
			return bi // PM briefing always first
		}
		if bi && bj {
			return false // keep briefing item order (index, NOW, decisions)
		}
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

func writeTaskAndBriefing(sb *strings.Builder, query string, packed []PackedItem) {
	sb.WriteString("## Task\n")
	sb.WriteString(strings.TrimSpace(query))
	briefCount := 0
	for _, p := range packed {
		if p.Candidate.ItemKind != "briefing" {
			continue
		}
		if briefCount == 0 {
			sb.WriteString("\n\n## Project Briefing\n")
			sb.WriteString("Persistent project map, current state, and active decisions. Open linked `.cos/wiki/` pages (via `cos_wiki` or file read) only when relevant to the task.\n")
		}
		briefCount++
		fmt.Fprintf(sb, "\n### %s\n%s\n", p.Candidate.DisplayRef, strings.TrimSpace(p.Text))
	}
}

func buildPrompt(query string, packed []PackedItem) string {
	var sb strings.Builder
	writeTaskAndBriefing(&sb, query, packed)
	sb.WriteString("\n\n## Context\n")
	codeCount := 0
	for _, p := range packed {
		if p.Candidate.ItemKind == "memory_note" || p.Candidate.ItemKind == "briefing" {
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
