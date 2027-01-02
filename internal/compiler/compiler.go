package compiler

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/store"
)

const maxCachedBranches = 4

type cachedBranchSnapshot struct {
	stamp    store.BranchGraphStamp
	fileRows map[string]store.FileHashRow
	cg       *graph.CodeGraph
	lastUsed int64
}

var (
	branchCacheMu   sync.RWMutex
	branchCache     = map[string]*cachedBranchSnapshot{}
	branchCacheTick int64
)

func loadBranchSnapshot(ctx context.Context, db *store.DB, branchID string) (map[string]store.FileHashRow, *graph.CodeGraph, error) {
	if db.Path == "" {
		fileRows, err := db.ListFileHashes(ctx, branchID)
		if err != nil {
			return nil, nil, err
		}
		gd, err := db.LoadBranchGraph(ctx, branchID)
		if err != nil {
			return nil, nil, err
		}
		return fileRows, graph.Build(gd), nil
	}
	absPath, err := filepath.Abs(db.Path)
	if err != nil {
		absPath = db.Path
	}
	key := absPath + "\x00" + branchID
	stamp, stampErr := db.BranchGraphStamp(ctx, branchID)
	if stampErr == nil {
		branchCacheMu.RLock()
		if entry, ok := branchCache[key]; ok && entry.stamp == stamp {
			fr, cg := entry.fileRows, entry.cg
			branchCacheMu.RUnlock()
			return fr, cg, nil
		}
		branchCacheMu.RUnlock()
	}

	fileRows, err := db.ListFileHashes(ctx, branchID)
	if err != nil {
		return nil, nil, err
	}
	gd, err := db.LoadBranchGraph(ctx, branchID)
	if err != nil {
		return nil, nil, err
	}
	cg := graph.Build(gd)
	if stampErr == nil {
		branchCacheMu.Lock()
		branchCacheTick++
		if _, exists := branchCache[key]; !exists && len(branchCache) >= maxCachedBranches {
			var oldestKey string
			var oldestTick int64
			for k, v := range branchCache {
				if oldestKey == "" || v.lastUsed < oldestTick {
					oldestKey = k
					oldestTick = v.lastUsed
				}
			}
			delete(branchCache, oldestKey)
		}
		branchCache[key] = &cachedBranchSnapshot{
			stamp:    stamp,
			fileRows: fileRows,
			cg:       cg,
			lastUsed: branchCacheTick,
		}
		branchCacheMu.Unlock()
	}
	return fileRows, cg, nil
}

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
	// Conversational fillers that match random comments/docstrings in large repos.
	"explain": true, "shortly": true, "very": true, "just": true, "check": true,
	"tell": true, "show": true, "give": true, "list": true, "work": true,
	"works": true, "working": true, "like": true, "want": true, "need": true,
	"also": true, "then": true, "there": true, "here": true, "some": true,
	"more": true, "actually": true, "basically": true, "help": true, "know": true,
	"did": true, "done": true, "get": true, "got": true, "still": true,
	"but": true, "now": true, "really": true, "maybe": true, "thing": true,
	"things": true, "way": true, "part": true, "case": true, "used": true,
	"have": true, "has": true, "had": true, "been": true, "will": true,
	"would": true, "could": true, "only": true, "so": true, "if": true,
	"as": true, "at": true, "by": true, "not": true, "no": true, "its": true,
}

var followUpLeadWords = map[string]bool{
	"but": true, "and": true, "so": true, "then": true, "also": true,
	"it": true, "this": true, "that": true, "they": true, "those": true,
	"why": true, "how": true, "what": true, "where": true, "which": true,
}

// FollowUpSearchQuery prepends up to 4 keywords from the most recent prior user
// prompt when currentQuery looks like a short follow-up (e.g. "but how is it
// triggering?"), so index search stays anchored to the active topic.
func FollowUpSearchQuery(currentQuery string, priorUserMessages []string) string {
	cur := strings.TrimSpace(currentQuery)
	if cur == "" || len(priorUserMessages) == 0 {
		return cur
	}
	curKws := ExtractKeywords(cur)
	firstWord := ""
	if fields := strings.Fields(strings.ToLower(cur)); len(fields) > 0 {
		firstWord = strings.Trim(fields[0], ".,!?;:\"'()")
	}
	isFollowUp := len(curKws) <= 2 || (followUpLeadWords[firstWord] && len(curKws) <= 4)
	if !isFollowUp {
		return cur
	}
	seen := map[string]bool{}
	for _, k := range curKws {
		seen[k] = true
	}
	var carry []string
	for i := len(priorUserMessages) - 1; i >= 0 && len(carry) < 4; i-- {
		for _, k := range ExtractKeywords(priorUserMessages[i]) {
			if seen[k] {
				continue
			}
			seen[k] = true
			carry = append(carry, k)
			if len(carry) >= 4 {
				break
			}
		}
		if len(carry) > 0 {
			break
		}
	}
	if len(carry) == 0 {
		return cur
	}
	return strings.Join(carry, " ") + " " + cur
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

// BuildOptions controls optional per-chat working memory persistence.
type BuildOptions struct {
	SessionID string // optional CLI conversation_id, MCP session_id, or web chat ID
	Source    string // optional source tag: cli | mcp | bridge (auto-refined from web: prefix)
}

// BuildContext compiles a small prompt for query under budget tokens.
func BuildContext(ctx context.Context, db *store.DB, repoRoot, branchID, query string, budget int) (BuildResult, error) {
	return buildContext(ctx, db, repoRoot, branchID, query, budget, true, BuildOptions{})
}

// BuildContextMap compiles a budgeted briefing + navigation map (file paths, line
// ranges, signatures, roles) without raw code bodies, for MCP agents that have
// their own file-reading tools.
func BuildContextMap(ctx context.Context, db *store.DB, repoRoot, branchID, query string, budget int) (BuildResult, error) {
	return buildContext(ctx, db, repoRoot, branchID, query, budget, false, BuildOptions{})
}

// BuildContextWithOptions compiles context using optional per-chat working memory
// (conversation_state) for state-first follow-up retrieval across 20+ turns.
func BuildContextWithOptions(ctx context.Context, db *store.DB, repoRoot, branchID, query string, budget int, includeCode bool, opts BuildOptions) (BuildResult, error) {
	return buildContext(ctx, db, repoRoot, branchID, query, budget, includeCode, opts)
}

func isShortFollowUp(query string, keywords []string) bool {
	if len(keywords) <= 2 {
		return true
	}
	if fields := strings.Fields(strings.ToLower(strings.TrimSpace(query))); len(fields) > 0 {
		first := strings.Trim(fields[0], ".,!?;:\"'()")
		if followUpLeadWords[first] && len(keywords) <= 4 {
			return true
		}
	}
	return false
}

func buildContext(ctx context.Context, db *store.DB, repoRoot, branchID, query string, budget int, includeCode bool, opts BuildOptions) (BuildResult, error) {
	res := BuildResult{Budget: budget}
	if budget <= 0 {
		budget = 8000
		res.Budget = budget
	}
	keywords := ExtractKeywords(query)
	qLower := strings.ToLower(query)

	// Load per-chat working memory if a session ID is provided.
	sessionID := strings.TrimSpace(opts.SessionID)
	var prevState store.ConversationState
	var hasPrevState bool
	if sessionID != "" {
		if st, ok, serr := db.GetConversationState(ctx, sessionID); serr == nil && ok {
			prevState = st
			hasPrevState = true
		}
	}
	followUp := hasPrevState && isShortFollowUp(query, keywords)
	if followUp && prevState.Topic != "" {
		// Merge topic keywords for memory/FTS lookup without losing current query terms.
		seenKw := map[string]bool{}
		for _, k := range keywords {
			seenKw[k] = true
		}
		for _, tk := range ExtractKeywords(prevState.Topic) {
			if !seenKw[tk] {
				seenKw[tk] = true
				keywords = append(keywords, tk)
			}
		}
	}

	// Load (or reuse validated cached) file rows and branch dependency graph.
	fileRows, cg, err := loadBranchSnapshot(ctx, db, branchID)
	if err != nil {
		return res, err
	}

	anchorSymbols := map[int64]store.SymbolTrieRow{}
	anchorFiles := map[int64]bool{}
	fileIDByPath := fileRows
	for _, f := range fileRows {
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
	// State-first anchoring: on follow-up turns, seed active files from this chat's
	// persistent working set so turn #30 still stays anchored to turn #11.
	if followUp && (prevState.BranchID == "" || prevState.BranchID == branchID) {
		for i, p := range prevState.ActiveFiles {
			if i >= 6 {
				break
			}
			if f, ok := fileIDByPath[p]; ok {
				anchorFiles[f.ID] = true
			}
		}
	}

	weakFTSSymbols := map[int64]store.SymbolTrieRow{}
	for _, kw := range keywords {
		exact, err := db.FindSymbolsExactOnBranch(ctx, branchID, kw)
		if err != nil {
			return res, err
		}
		for _, r := range exact {
			anchorSymbols[r.ID] = r
		}
		prefixed, err := db.SearchSymbolsPrefixOnBranch(ctx, branchID, kw, 5)
		if err != nil {
			return res, err
		}
		for _, r := range prefixed {
			anchorSymbols[r.ID] = r
		}
		// Keep FTS5 hits separate so weak docstring/comment matches never drown out
		// exact/prefix symbol matches or explode into unrelated BFS neighborhoods.
		if len(exact) == 0 && len(prefixed) == 0 {
			if hits, err := db.SearchSymbolsFTSOnBranch(ctx, branchID, kw, 5); err == nil {
				for i, h := range hits {
					if i >= 3 {
						break
					}
					weakFTSSymbols[h.ID] = h.SymbolTrieRow
				}
			}
		}
	}
	// Promote weak FTS hits only when no strong symbol or file anchors matched.
	if len(anchorSymbols) == 0 && len(anchorFiles) == 0 && len(weakFTSSymbols) > 0 {
		for id, r := range weakFTSSymbols {
			anchorSymbols[id] = r
		}
	}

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

	symCache := map[int64][]store.SymbolTrieRow{}
	fileSymbols := func(fid int64) ([]store.SymbolTrieRow, error) {
		if rows, ok := symCache[fid]; ok {
			return rows, nil
		}
		rows, err := db.ListSymbolsForFile(ctx, fid)
		if err != nil {
			return nil, err
		}
		symCache[fid] = rows
		return rows, nil
	}

	indexedFileTokens := func(fid int64) int {
		f, ok := cg.FilesByID[fid]
		if !ok || f.Path == "" {
			return 0
		}
		row, ok := fileRows[f.Path]
		if !ok {
			return 0
		}
		if row.TokenCount > 0 {
			return row.TokenCount
		}
		if row.SizeBytes > 0 {
			return int((row.SizeBytes + 3) / 4)
		}
		return 0
	}

	makeFileCandidate := func(fid int64, prio float64) (ContextCandidate, error) {
		f := cg.FilesByID[fid]
		syms, err := fileSymbols(fid)
		if err != nil {
			return ContextCandidate{}, err
		}
		if includeCode {
			full := readWholeFile(repoRoot, f.Path)
			sig := signatureDigest(syms, fid)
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
			}, nil
		}
		// Map mode: use indexed token counts for the savings baseline without reading raw files.
		addFileTokens(fid, indexedFileTokens(fid))
		digest := fileMapDigest(syms, fid, 25)
		if digest == "" {
			digest = "(no indexed symbols — read file directly if needed)"
		}
		shortDigest := fileMapDigest(syms, fid, 8)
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
		}, nil
	}

	// Anchor symbols (priority 100).
	symKindByID := map[int64]string{}
	for _, s := range anchorSymbols {
		if seenSymbol[s.ID] {
			continue
		}
		seenSymbol[s.ID] = true
		symKindByID[s.ID] = s.Kind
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
		cand, err := makeFileCandidate(fid, 100)
		if err != nil {
			return res, err
		}
		candidates = append(candidates, cand)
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
		cand, err := makeFileCandidate(fid, neighborPriority[fid])
		if err != nil {
			return res, err
		}
		candidates = append(candidates, cand)
	}

	// Contract-first discovery: pull schema/interface/types files living in the
	// same directory as touched anchors or depth-1 neighbors (capped at 4).
	touchedDirs := map[string]bool{}
	for fid := range anchorFiles {
		if f, ok := cg.FilesByID[fid]; ok {
			touchedDirs[filepath.ToSlash(filepath.Dir(f.Path))] = true
		}
	}
	for fid, prio := range neighborPriority {
		if prio >= 75 {
			if f, ok := cg.FilesByID[fid]; ok {
				touchedDirs[filepath.ToSlash(filepath.Dir(f.Path))] = true
			}
		}
	}
	for _, fid := range contractFileIDsForTouchedDirs(cg, touchedDirs, seenFile, 4) {
		seenFile[fid] = true
		cand, err := makeFileCandidate(fid, contractFilePriority)
		if err != nil {
			return res, err
		}
		candidates = append(candidates, cand)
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
					candidates = append(candidates, memoryCandidateWithPriority(n, memoryPriority(n, 65)))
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
		modList := make([]string, 0, len(graphModules))
		for m := range graphModules {
			modList = append(modList, m)
		}
		if modNotes, err := db.ListMemoryForModules(ctx, modList); err == nil {
			for _, n := range modNotes {
				if seenMemory[n.ID] {
					continue
				}
				seenMemory[n.ID] = true
				candidates = append(candidates, memoryCandidateWithPriority(n, memoryPriority(n, 65)))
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
			candidates = append(candidates, memoryCandidateWithPriority(n, memoryPriority(n, 60)))
		}
	}
	// Boost already-matched code candidates touched in working tree or recent commits.
	// Never adds unrelated dirty files and keeps boosts strictly inside each priority tier.
	applyRecencyBoosts(ctx, db, repoRoot, cg, candidates)

	// Fixed PM Briefing (full wiki index, current state, top decisions) is packed
	// first and pinned at the front of the prompt so code can never crowd it out.
	briefingItems, briefingUsed := buildBriefing(repoRoot, budget)
	// MVCC notice: only injected when a background sync is actively running or
	// the indexed snapshot lags HEAD (zero extra tokens in steady state).
	if st := db.GetBranchSyncStatus(ctx, branchID); st.IsSyncingOrBehind() {
		branchName := db.GetBranchName(ctx, branchID)
		if branchName == "" {
			branchName = "current branch"
		}
		idxSHA := st.IndexedSHA
		if len(idxSHA) > 10 {
			idxSHA = idxSHA[:10]
		}
		if idxSHA == "" {
			idxSHA = "initial"
		}
		headSHA := st.HeadSHA
		if len(headSHA) > 10 {
			headSHA = headSHA[:10]
		}
		reason := "snapshot behind HEAD"
		if st.State == "syncing" && !st.Stale {
			reason = "background sync in progress"
		}
		note := fmt.Sprintf("%s on %s (serving snapshot %s; HEAD is %s; usually ~2-5s — run 'cos sync' if still behind).", reason, branchName, idxSHA, headSHA)
		nt := CountTokens(note).Tokens
		briefingItems = append([]PackedItem{{
			Candidate: ContextCandidate{
				ItemKind:   "briefing",
				DisplayRef: "Branch Snapshot Notice",
				FullText:   note,
				FullTokens: nt,
				Priority:   210,
			},
			IncludeMode: "full",
			Text:        note,
			Tokens:      nt,
		}}, briefingItems...)
		briefingUsed += nt
	}
	restBudget := budget - briefingUsed
	if restBudget < 0 {
		restBudget = 0
	}
	// Cross-agent shared memory: compact (<=4 lines, <=120 tok), same-branch,
	// fresh (<48h), and only injected when overlapping current anchor files.
	if len(candidates) > 0 && restBudget > 0 {
		var anchorPaths []string
		seenAP := map[string]bool{}
		for _, c := range candidates {
			if c.FileID == 0 {
				continue
			}
			if f, ok := cg.FilesByID[c.FileID]; ok && f.Path != "" && !seenAP[f.Path] {
				seenAP[f.Path] = true
				anchorPaths = append(anchorPaths, f.Path)
			}
		}
		if shared := buildCrossAgentMemory(ctx, db, branchID, sessionID, anchorPaths, budget); shared != "" {
			stTok := CountTokens(shared).Tokens
			briefingItems = append(briefingItems, PackedItem{
				Candidate: ContextCandidate{
					ItemKind:   "briefing",
					DisplayRef: "Recent Across Agents",
					FullText:   shared,
					FullTokens: stTok,
					Priority:   195,
				},
				IncludeMode: "full",
				Text:        shared,
				Tokens:      stTok,
			})
			briefingUsed += stTok
			restBudget = budget - briefingUsed
			if restBudget < 0 {
				restBudget = 0
			}
		}
		if fresh := buildFreshnessNotice(repoRoot, anchorPaths); fresh != "" {
			ftTok := CountTokens(fresh).Tokens
			briefingItems = append(briefingItems, PackedItem{
				Candidate: ContextCandidate{
					ItemKind:   "briefing",
					DisplayRef: "Context Freshness",
					FullText:   fresh,
					FullTokens: ftTok,
					Priority:   194,
				},
				IncludeMode: "full",
				Text:        fresh,
				Tokens:      ftTok,
			})
			briefingUsed += ftTok
			restBudget = budget - briefingUsed
			if restBudget < 0 {
				restBudget = 0
			}
		}
	}
	rp, rused := packContractFirst(candidates, restBudget, symKindByID, cg)
	packed := make([]PackedItem, 0, len(briefingItems)+len(rp))
	packed = append(packed, briefingItems...)
	packed = append(packed, rp...)
	res.Packed = reorderPacked(packed, cg)
	res.UsedTokens = briefingUsed + rused

	// Persist compact per-chat working memory (zero AI tokens) when SessionID is set.
	if sessionID != "" {
		var nextFiles, nextSyms, nextMem []string
		for _, p := range res.Packed {
			switch p.Candidate.ItemKind {
			case "file":
				if f, ok := cg.FilesByID[p.Candidate.FileID]; ok && f.Path != "" {
					nextFiles = append(nextFiles, f.Path)
				}
			case "symbol":
				if f, ok := cg.FilesByID[p.Candidate.FileID]; ok && f.Path != "" {
					nextFiles = append(nextFiles, f.Path)
				}
				if ref := p.Candidate.DisplayRef; ref != "" {
					nextSyms = append(nextSyms, ref)
				}
			case "memory_note":
				if p.Candidate.MemoryID != "" {
					nextMem = append(nextMem, p.Candidate.MemoryID)
				}
			}
		}
		// Keep prior topic on short follow-ups; refresh it when the user starts a new topic.
		topic := strings.TrimSpace(query)
		if followUp && prevState.Topic != "" {
			topic = prevState.Topic
		}
		if len(nextFiles) > 0 || len(nextSyms) > 0 || len(nextMem) > 0 || topic != "" {
			if followUp && len(nextFiles) == 0 {
				nextFiles = prevState.ActiveFiles
			}
			_ = db.SaveConversationState(ctx, store.ConversationState{
				ConversationID: sessionID,
				Source:         opts.Source,
				BranchID:       branchID,
				Topic:          topic,
				ActiveFiles:    nextFiles,
				ActiveSymbols:  nextSyms,
				ActiveMemory:   nextMem,
			})
		}
	}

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
		if t := indexedFileTokens(fid); t > 0 {
			coreByFile[fid] = t
			addFileTokens(fid, t)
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

	repoBaseline := 0
	for _, t := range baselineByFile {
		repoBaseline += t
	}
	res.RepoBaselineTokens = repoBaseline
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

func memoryPriority(n store.MemoryNote, base float64) float64 {
	if n.NoteKind == "rejected" && base < 70 {
		return 70
	}
	return base
}

func memoryCandidateWithPriority(n store.MemoryNote, prio float64) ContextCandidate {
	title := n.Title
	if n.NoteKind == "rejected" && !strings.HasPrefix(strings.ToUpper(title), "[AVOID]") {
		title = "[AVOID] " + title
	}
	full := "# " + title + "\n\n" + n.Body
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
		sb.WriteString("(no matching indexed code context — no unrelated files were added; refine with a symbol or file name)\n\n")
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
