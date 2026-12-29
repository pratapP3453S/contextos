package wiki

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pratapP3453S/contextos/internal/store"
)

// Summarizer generates one concise plain-English summary for a module.
// Keeping this as a function type avoids importing internal/llm into wiki.
type Summarizer func(ctx context.Context, system, prompt string) (string, error)

// EnrichOptions controls incremental AI wiki enrichment.
type EnrichOptions struct {
	Force        bool
	MaxModules   int               // 0 defaults to 5
	OnlyModules  []string          // optional module names, slugs, or touched file paths
	CommitSHA    string            // optional commit SHA recorded with updated summaries
	DiffByModule map[string]string // optional git diff per module/path for delta-only updates
	OnProgress   func(done, max int, module string)
}

// EnrichStats summarizes one AI enrichment pass.
type EnrichStats struct {
	Updated   int
	Skipped   int
	CacheHits int
	Total     int
	At        time.Time
}

type summaryState struct {
	LastAIUpdate    string            `json:"last_ai_update"`
	BootstrappedAt  string            `json:"bootstrapped_at,omitempty"`
	BootstrapSource string            `json:"bootstrap_source,omitempty"`
	Provider        string            `json:"provider"`
	Model           string            `json:"model,omitempty"`
	Hashes          map[string]string `json:"hashes"`
}

// SummaryStatus reports freshness of AI-written summaries for staleness notices.
type SummaryStatus struct {
	HasAny          bool
	Bootstrapped    bool
	BootstrapSource string
	LastAIUpdate    time.Time
	Provider        string
	Model           string
	Summarized      int
	TotalModules    int
}

// NeedsBootstrap returns true until either the first AI provider or MCP has
// written the core LLM Wiki architecture.md page. Checking the page marker
// directly ensures fresh clones skip re-bootstrapping even if .state.json is absent.
func NeedsBootstrap(repoRoot string) bool {
	return !isAIPage(filepath.Join(repoRoot, ".cos", "wiki", "architecture.md"))
}

// StaleModules returns modules whose structural hash is missing or differs
// from both local .state.json and team-shared summaries.json. Passing limit>0
// caps results so callers can pace AI updates without hitting rate limits.
func StaleModules(repoRoot string, limit int) []ModuleKnowledge {
	pk, ok := LoadKnowledge(repoRoot)
	if !ok || len(pk.Modules) == 0 {
		return nil
	}
	st := loadSummaryState(repoRoot)
	var stale []ModuleKnowledge
	for _, m := range pk.Modules {
		hash := moduleStructuralHash(m)
		if st.Hashes[m.Slug] == hash {
			continue
		}
		if _, found := LookupSharedSummary(repoRoot, m.Slug, hash); found {
			continue
		}
		stale = append(stale, m)
		if limit > 0 && len(stale) >= limit {
			break
		}
	}
	return stale
}

// BootstrapInstructions returns a concise directive for MCP clients when the
// repository's LLM Wiki has not been bootstrapped yet.
func BootstrapInstructions(repoRoot string) string {
	return "\n\n---\n## One-Time LLM Wiki Bootstrap Needed\n" +
		"This repository only has structural `.cos/wiki/` maps so far. To build durable AI-ready context (like Karpathy's LLM Wiki / `context/README.md`), please:\n" +
		"1. Read `knowledge.json`, `dependencies.md`, `decisions.md`, and `file-map.md` via `cos_wiki`.\n" +
		"2. Call `cos_save_wiki_page` for `architecture.md` (system boundaries, stack, request/data flows) and `conventions.md` (layering, naming, error/test patterns).\n" +
		"3. Call `cos_save_wiki_summary` for up to 5 core modules (purpose, key flows, intent, connections).\n" +
		"Once `architecture.md` is saved, this bootstrap notice disappears automatically.\n"
}

func summariesDir(repoRoot string) string {
	return filepath.Join(repoRoot, ".cos", "wiki", "summaries")
}

func statePath(repoRoot string) string {
	return filepath.Join(summariesDir(repoRoot), ".state.json")
}

func loadSummaryState(repoRoot string) summaryState {
	var st summaryState
	data, err := os.ReadFile(statePath(repoRoot))
	if err != nil {
		st.Hashes = map[string]string{}
		return st
	}
	_ = json.Unmarshal(data, &st)
	if st.Hashes == nil {
		st.Hashes = map[string]string{}
	}
	return st
}

func saveSummaryState(repoRoot string, st summaryState) error {
	if err := os.MkdirAll(summariesDir(repoRoot), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(statePath(repoRoot), b, 0o644)
}

func moduleStructuralHash(m ModuleKnowledge) string {
	payload := strings.Join([]string{
		m.Name,
		strings.Join(m.Roles, ","),
		strings.Join(m.KeyFiles, ","),
		strings.Join(m.TopSymbols, ","),
		strings.Join(m.DependsOn, ","),
		strings.Join(m.UsedBy, ","),
		strings.Join(m.Docs, ","),
	}, "\n")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:8])
}

// LoadSummaryStatus returns the last AI update time and coverage count.
func LoadSummaryStatus(repoRoot string) SummaryStatus {
	st := loadSummaryState(repoRoot)
	var out SummaryStatus
	out.Provider = st.Provider
	out.Model = st.Model
	out.Bootstrapped = isAIPage(filepath.Join(repoRoot, ".cos", "wiki", "architecture.md"))
	out.BootstrapSource = st.BootstrapSource
	if st.LastAIUpdate != "" {
		if t, err := time.Parse(time.RFC3339, st.LastAIUpdate); err == nil {
			out.LastAIUpdate = t
			out.HasAny = true
		}
	}
	if entries, err := os.ReadDir(summariesDir(repoRoot)); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") && !strings.HasPrefix(e.Name(), "_") {
				out.Summarized++
				out.HasAny = true
			}
		}
	}
	if pk, ok := LoadKnowledge(repoRoot); ok {
		out.TotalModules = len(pk.Modules)
	}
	return out
}

// FormatWikiStaleness returns a clear human notice when AI isn't available to
// refresh .cos/wiki/summaries/.
func FormatWikiStaleness(repoRoot string) string {
	st := LoadSummaryStatus(repoRoot)
	if !st.HasAny || st.LastAIUpdate.IsZero() {
		return fmt.Sprintf("AI not available — no AI wiki summaries yet (0/%d modules). Structural .cos/wiki/ is up to date. Add a key via /ai-provider or connect /mcp, then run /wiki-build.", st.TotalModules)
	}
	via := ""
	if st.Provider != "" {
		via = ", via " + st.Provider
	}
	return fmt.Sprintf("AI not available — wiki AI summaries last updated %s (%d/%d modules%s). Add a key via /ai-provider or connect /mcp to refresh.",
		st.LastAIUpdate.Local().Format("2006-01-02 15:04:05"), st.Summarized, st.TotalModules, via)
}

// LoadModuleSummary reads the AI-written summary for a module slug (stripping
// the HTML metadata comment header for clean chat display).
func LoadModuleSummary(repoRoot, slug string) (body, updated string, ok bool) {
	clean := safeSlug(slug)
	raw, err := os.ReadFile(filepath.Join(summariesDir(repoRoot), clean+".md"))
	if err != nil {
		return "", "", false
	}
	txt := strings.TrimSpace(string(raw))
	if strings.HasPrefix(txt, "<!--") {
		if nl := strings.IndexByte(txt, '\n'); nl >= 0 {
			meta := txt[:nl]
			if i := strings.Index(meta, "updated="); i >= 0 {
				rest := meta[i+len("updated="):]
				if sp := strings.IndexByte(rest, ' '); sp >= 0 {
					updated = rest[:sp]
				} else {
					updated = strings.TrimSpace(strings.TrimSuffix(rest, "-->"))
				}
				if t, terr := time.Parse(time.RFC3339, updated); terr == nil {
					updated = t.Local().Format("2006-01-02 15:04:05")
				}
			}
			txt = strings.TrimSpace(txt[nl+1:])
		}
	}
	return txt, updated, txt != ""
}

// SaveModuleSummary saves one concise module summary (used by both EnrichWiki
// and the MCP cos_save_wiki_summary tool), updates state & _overview.md, and
// indexes it into memory_notes + memory_fts (note_kind = "wiki_summary").
func SaveModuleSummary(ctx context.Context, db *store.DB, repoRoot, module, body, provider, model string) (string, error) {
	return SaveModuleSummaryAtCommit(ctx, db, repoRoot, module, body, provider, model, "")
}

// SaveModuleSummaryAtCommit is like SaveModuleSummary but also records commitSHA
// in the team-shared .cos/wiki/summaries.json cache for commit-scoped isolation.
func SaveModuleSummaryAtCommit(ctx context.Context, db *store.DB, repoRoot, module, body, provider, model, commitSHA string) (string, error) {
	mod := strings.TrimSpace(module)
	text := strings.TrimSpace(body)
	if mod == "" || text == "" {
		return "", fmt.Errorf("module and summary body are required")
	}
	if len(text) > 1200 {
		text = text[:1197] + "…"
	}
	pk, hasPK := LoadKnowledge(repoRoot)
	var matched *ModuleKnowledge
	if hasPK {
		for i := range pk.Modules {
			m := &pk.Modules[i]
			if strings.EqualFold(m.Name, mod) || strings.EqualFold(m.Slug, mod) ||
				strings.EqualFold(filepath.Base(m.Name), mod) {
				matched = m
				break
			}
		}
	}
	name := mod
	slug := safeSlug(mod)
	hash := ""
	if matched != nil {
		name = matched.Name
		slug = matched.Slug
		hash = moduleStructuralHash(*matched)
	}

	now := time.Now().UTC()
	ts := now.Format(time.RFC3339)
	if provider == "" {
		provider = "unknown"
	}
	relPath := filepath.ToSlash(filepath.Join(".cos", "wiki", "summaries", slug+".md"))
	absPath := filepath.Join(repoRoot, filepath.FromSlash(relPath))
	content := fmt.Sprintf("<!-- cos:ai-summary hash=%s updated=%s provider=%s -->\n# %s\n\n%s\n", hash, ts, provider, name, text)
	if _, err := writeIfChanged(absPath, content); err != nil {
		return "", err
	}

	st := loadSummaryState(repoRoot)
	st.LastAIUpdate = ts
	st.Provider = provider
	if model != "" {
		st.Model = model
	}
	if hash != "" {
		st.Hashes[slug] = hash
	}
	_ = saveSummaryState(repoRoot, st)

	if hash != "" {
		_ = SaveSharedSummaryEntry(repoRoot, SharedSummaryEntry{
			Module:      name,
			Slug:        slug,
			ContentHash: hash,
			CommitSHA:   commitSHA,
			Summary:     text,
			Provider:    provider,
			Model:       model,
			UpdatedAt:   ts,
		})
	}

	if hasPK {
		_ = rebuildOverviewSummary(repoRoot, pk, st)
	}
	RefreshWikiIndex(repoRoot)
	_ = AppendWikiLog(repoRoot, "summary", fmt.Sprintf("%s (via %s)", name, provider))

	if db != nil {
		ms := now.UnixMilli()
		_, err := db.UpsertMemoryNote(ctx, store.MemoryNote{
			NoteKind:   "wiki_summary",
			Title:      "Module Summary: " + name,
			Body:       text,
			FilePath:   relPath,
			TargetPath: name,
			Source:     "ai_wiki",
			Status:     "active",
			CreatedAt:  ms,
			UpdatedAt:  ms,
		})
		if err != nil {
			return relPath, err
		}
	}
	return relPath, nil
}

// SaveWikiPage saves an AI/MCP-authored core or concept page inside .cos/wiki/
// (allowlist: architecture.md, conventions.md, decisions.md, concepts/<slug>.md),
// indexes it into memory_fts, updates log.md + index.md, and marks bootstrap done
// once architecture.md is saved.
func SaveWikiPage(ctx context.Context, db *store.DB, repoRoot, relPage, body, provider, model string) (string, error) {
	page := strings.TrimSpace(filepath.ToSlash(relPage))
	text := strings.TrimSpace(body)
	if page == "" || text == "" {
		return "", fmt.Errorf("page and content are required")
	}
	if strings.Contains(page, "..") || strings.Contains(page, `\`) || strings.HasPrefix(page, "/") {
		return "", fmt.Errorf("invalid wiki page path: %q", relPage)
	}
	switch {
	case page == "architecture.md" || page == "conventions.md" || page == "decisions.md":
	case strings.HasPrefix(page, "concepts/") && strings.HasSuffix(page, ".md"):
		base := strings.TrimSuffix(strings.TrimPrefix(page, "concepts/"), ".md")
		if base == "" || strings.Contains(base, "/") {
			return "", fmt.Errorf("invalid concept page path: %q", relPage)
		}
		page = "concepts/" + safeSlug(base) + ".md"
	default:
		return "", fmt.Errorf("unsupported wiki page %q (allowed: architecture.md, conventions.md, decisions.md, concepts/<name>.md)", relPage)
	}
	if len(text) > 12*1024 {
		text = text[:12*1024] + "\n... [trimmed]"
	}
	if provider == "" {
		provider = "unknown"
	}
	now := time.Now().UTC()
	ts := now.Format(time.RFC3339)
	relPath := filepath.ToSlash(filepath.Join(".cos", "wiki", page))
	absPath := filepath.Join(repoRoot, filepath.FromSlash(relPath))
	content := fmt.Sprintf("<!-- cos:ai-page updated=%s provider=%s -->\n%s\n", ts, provider, text)
	if _, err := writeIfChanged(absPath, content); err != nil {
		return "", err
	}

	st := loadSummaryState(repoRoot)
	st.LastAIUpdate = ts
	st.Provider = provider
	if model != "" {
		st.Model = model
	}
	if page == "architecture.md" && st.BootstrappedAt == "" {
		st.BootstrappedAt = ts
		st.BootstrapSource = provider
	}
	_ = saveSummaryState(repoRoot, st)

	RefreshWikiIndex(repoRoot)
	_ = AppendWikiLog(repoRoot, "page", fmt.Sprintf("%s (via %s)", page, provider))

	if db != nil {
		ms := now.UnixMilli()
		_, err := db.UpsertMemoryNote(ctx, store.MemoryNote{
			NoteKind:   "wiki_page",
			Title:      "Wiki: " + page,
			Body:       text,
			FilePath:   relPath,
			TargetPath: page,
			Source:     "ai_wiki",
			Status:     "active",
			CreatedAt:  ms,
			UpdatedAt:  ms,
		})
		if err != nil {
			return relPath, err
		}
	}
	return relPath, nil
}

// BootstrapWiki runs a ONE-TIME full LLM Wiki synthesis (architecture.md,
// conventions.md, plus top core module summaries) when NeedsBootstrap is true.
// On subsequent calls it simply delegates to incremental EnrichWiki (0 tokens on
// unchanged modules).
func BootstrapWiki(ctx context.Context, db *store.DB, repoRoot, provider, model string, summarize Summarizer, opts EnrichOptions) (EnrichStats, error) {
	var stats EnrichStats
	if summarize == nil {
		return stats, fmt.Errorf("no AI summarizer configured")
	}
	if !opts.Force && !NeedsBootstrap(repoRoot) {
		return EnrichWiki(ctx, db, repoRoot, provider, model, summarize, opts)
	}
	pk, ok := LoadKnowledge(repoRoot)
	if !ok || len(pk.Modules) == 0 {
		return stats, fmt.Errorf("no project knowledge found — run cos sync first")
	}
	var notes []store.MemoryNote
	if db != nil {
		notes, _ = db.ListMemoryNotes(ctx, 100)
	}
	wikiDir := filepath.Join(repoRoot, ".cos", "wiki")
	depsRaw, _ := os.ReadFile(filepath.Join(wikiDir, "dependencies.md"))
	fileMapRaw, _ := os.ReadFile(filepath.Join(wikiDir, "file-map.md"))
	sys := "You are ContextOS bootstrapping a retrieval-optimized LLM Wiki (modeled on context/README.md and Karpathy's LLM Wiki). Be concise, structured, and factual. Capture intent and flows, never invent features."

	corePages := []struct {
		page   string
		prompt string
	}{
		{"architecture.md", buildArchitecturePrompt(pk, string(depsRaw), notes)},
		{"conventions.md", buildConventionsPrompt(pk, string(fileMapRaw), notes)},
	}
	for i, cp := range corePages {
		if ctx.Err() != nil {
			break
		}
		if !opts.Force && isAIPage(filepath.Join(wikiDir, cp.page)) {
			continue
		}
		if opts.OnProgress != nil {
			opts.OnProgress(i+1, len(corePages)+maxIntOr(opts.MaxModules, 5), cp.page)
		}
		reply, err := summarize(ctx, sys, cp.prompt)
		if err != nil {
			if stats.Updated == 0 {
				return stats, err
			}
			break
		}
		if strings.TrimSpace(reply) == "" {
			continue
		}
		if _, err := SaveWikiPage(ctx, db, repoRoot, cp.page, reply, provider, model); err != nil {
			return stats, err
		}
		stats.Updated++
	}

	// Prioritize core modules by reverse dependencies + size for first-time summary coverage.
	maxMods := opts.MaxModules
	if maxMods <= 0 {
		maxMods = 5
	}
	if len(opts.OnlyModules) == 0 {
		ranked := append([]ModuleKnowledge(nil), pk.Modules...)
		sort.Slice(ranked, func(i, j int) bool {
			si := len(ranked[i].UsedBy)*2 + ranked[i].FileCount
			sj := len(ranked[j].UsedBy)*2 + ranked[j].FileCount
			return si > sj
		})
		var top []string
		for _, m := range ranked {
			if isMetaModuleName(m.Name) {
				continue
			}
			top = append(top, m.Name)
			if len(top) >= maxMods {
				break
			}
		}
		opts.OnlyModules = top
	}
	opts.MaxModules = maxMods
	sub, err := EnrichWiki(ctx, db, repoRoot, provider, model, summarize, opts)
	stats.Updated += sub.Updated
	stats.Skipped = sub.Skipped
	stats.Total = sub.Total
	stats.At = sub.At

	st := loadSummaryState(repoRoot)
	if st.BootstrappedAt == "" && isAIPage(filepath.Join(wikiDir, "architecture.md")) {
		st.BootstrappedAt = time.Now().UTC().Format(time.RFC3339)
		st.BootstrapSource = provider
		_ = saveSummaryState(repoRoot, st)
	}
	_ = AppendWikiLog(repoRoot, "bootstrap", fmt.Sprintf("updated=%d via %s (%s)", stats.Updated, provider, model))
	return stats, err
}

func maxIntOr(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}

// EnrichWiki incrementally generates plain-English AI summaries ONLY for
// modules whose structural hash changed (0 tokens spent on unchanged modules).
func EnrichWiki(ctx context.Context, db *store.DB, repoRoot, provider, model string, summarize Summarizer, opts EnrichOptions) (EnrichStats, error) {
	var stats EnrichStats
	if summarize == nil {
		return stats, fmt.Errorf("no AI summarizer configured")
	}
	pk, ok := LoadKnowledge(repoRoot)
	if !ok || len(pk.Modules) == 0 {
		return stats, fmt.Errorf("no project knowledge found — run cos sync first")
	}
	var notes []store.MemoryNote
	if db != nil {
		notes, _ = db.ListMemoryNotes(ctx, 100)
	}
	maxMods := opts.MaxModules
	if maxMods <= 0 {
		maxMods = 5
	}
	st := loadSummaryState(repoRoot)
	stats.Total = len(pk.Modules)

	sys := "You are ContextOS maintaining a concise retrieval-optimized repository wiki. Output 3-5 tight bullets (~80-120 words max) covering only: intent, entrypoints, dependencies, and gotchas. No fluff, no invented facts."
	for _, m := range pk.Modules {
		if ctx.Err() != nil {
			break
		}
		if isMetaModuleName(m.Name) {
			stats.Skipped++
			continue
		}
		if len(opts.OnlyModules) > 0 && !matchesOnlyFilter(m, opts.OnlyModules) {
			stats.Skipped++
			continue
		}
		h := moduleStructuralHash(m)
		sumPath := filepath.Join(summariesDir(repoRoot), m.Slug+".md")
		if !opts.Force && st.Hashes[m.Slug] == h {
			if _, err := os.Stat(sumPath); err == nil {
				stats.Skipped++
				continue
			}
		}
		// Team-shared cache hit: reuse matching content_hash summary with 0 AI tokens.
		if !opts.Force {
			if cached, ok := LookupSharedSummary(repoRoot, m.Slug, h); ok {
				if _, err := SaveModuleSummaryAtCommit(ctx, db, repoRoot, m.Name, cached.Summary, cached.Provider, cached.Model, cached.CommitSHA); err == nil {
					st = loadSummaryState(repoRoot)
					stats.CacheHits++
					stats.Skipped++
					continue
				}
			}
		}
		if stats.Updated >= maxMods {
			stats.Skipped++
			continue
		}

		if opts.OnProgress != nil {
			opts.OnProgress(stats.Updated+1, maxMods, m.Name)
		}
		var prompt string
		if diff := lookupModuleDiff(m, opts.DiffByModule); diff != "" {
			if prev, _, ok := LoadModuleSummary(repoRoot, m.Slug); ok {
				prompt = buildModuleDeltaPrompt(pk, m, prev, diff)
			}
		}
		if prompt == "" {
			prompt = buildModuleSummaryPrompt(pk, m, notes)
		}
		reply, err := summarize(ctx, sys, prompt)
		if err != nil {
			if stats.Updated == 0 {
				return stats, err
			}
			break
		}
		reply = strings.TrimSpace(reply)
		if reply == "" {
			stats.Skipped++
			continue
		}
		if _, err := SaveModuleSummaryAtCommit(ctx, db, repoRoot, m.Name, reply, provider, model, opts.CommitSHA); err != nil {
			return stats, err
		}
		st = loadSummaryState(repoRoot)
		stats.Updated++
	}
	if st.LastAIUpdate != "" {
		if t, err := time.Parse(time.RFC3339, st.LastAIUpdate); err == nil {
			stats.At = t
		}
	}
	return stats, nil
}

func lookupModuleDiff(m ModuleKnowledge, diffs map[string]string) string {
	if len(diffs) == 0 {
		return ""
	}
	if d := strings.TrimSpace(diffs[m.Slug]); d != "" {
		return d
	}
	if d := strings.TrimSpace(diffs[m.Name]); d != "" {
		return d
	}
	return ""
}

func buildModuleDeltaPrompt(pk ProjectKnowledge, m ModuleKnowledge, prevSummary, diff string) string {
	if len(diff) > 2500 {
		diff = diff[:2497] + "\n…"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Project: %s\nModule: %s (%d files)\n\n", pk.Name, m.Name, m.FileCount)
	sb.WriteString("Previous summary:\n")
	sb.WriteString(strings.TrimSpace(prevSummary))
	sb.WriteString("\n\nRecent diff (update ONLY what changed; 3-5 tight bullets, ~80-120 words max: intent, entrypoints, dependencies, gotchas):\n```diff\n")
	sb.WriteString(diff)
	sb.WriteString("\n```\n")
	return sb.String()
}

func buildModuleSummaryPrompt(pk ProjectKnowledge, m ModuleKnowledge, notes []store.MemoryNote) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Project: %s\n", pk.Name)
	if len(pk.Patterns) > 0 {
		fmt.Fprintf(&sb, "Architecture: %s\n", strings.Join(pk.Patterns, ", "))
	}
	if len(pk.Frameworks) > 0 {
		fmt.Fprintf(&sb, "Frameworks: %s\n", strings.Join(pk.Frameworks, ", "))
	}
	fmt.Fprintf(&sb, "\nModule: %s (%d files)\n", m.Name, m.FileCount)
	if m.Description != "" {
		fmt.Fprintf(&sb, "Existing doc excerpt: %s\n", m.Description)
	}
	if len(m.Roles) > 0 {
		fmt.Fprintf(&sb, "Roles: %s\n", strings.Join(m.Roles, ", "))
	}
	if len(m.KeyFiles) > 0 {
		fmt.Fprintf(&sb, "Key files: %s\n", strings.Join(m.KeyFiles, ", "))
	}
	if len(m.TopSymbols) > 0 {
		fmt.Fprintf(&sb, "Key symbols: %s\n", strings.Join(m.TopSymbols, ", "))
	}
	if len(m.UsedBy) > 0 {
		fmt.Fprintf(&sb, "Used by: %s\n", strings.Join(m.UsedBy, ", "))
	}
	if len(m.DependsOn) > 0 {
		fmt.Fprintf(&sb, "Depends on: %s\n", strings.Join(m.DependsOn, ", "))
	}
	var intents []string
	ml := strings.ToLower(m.Name)
	mb := strings.ToLower(filepath.Base(filepath.FromSlash(m.Name)))
	for _, n := range notes {
		if n.NoteKind != "adr" && n.NoteKind != "commit_intent" && n.NoteKind != "wiki_doc" {
			continue
		}
		tl := strings.ToLower(n.TargetPath)
		if tl != "" && (strings.Contains(tl, ml) || strings.Contains(tl, mb)) {
			intents = append(intents, fmt.Sprintf("[%s] %s: %s", n.NoteKind, n.Title, oneLineWikiText(n.Body, 140)))
			if len(intents) >= 4 {
				break
			}
		}
	}
	if len(intents) > 0 {
		sb.WriteString("Known intent / decisions / docs:\n- " + strings.Join(intents, "\n- ") + "\n")
	}
	sb.WriteString("\nWrite a compact Markdown summary (under 140 words) with:\n- 1-2 sentence **Purpose** explaining what this module does for the product.\n- Short **Key Flows / Responsibilities** bullets (2-4 items).\n- **Intent / Design Notes** (1 line from decisions/commits if available).\n- **Connections** (what calls it / what it calls, 1 line).\nOnly state facts supported above; flag unknowns briefly.")
	return sb.String()
}

func buildArchitecturePrompt(pk ProjectKnowledge, depsMD string, notes []store.MemoryNote) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Project: %s (%d files)\n", pk.Name, pk.TotalFiles)
	if pk.Summary != "" {
		fmt.Fprintf(&sb, "Summary: %s\n", pk.Summary)
	}
	if len(pk.Patterns) > 0 {
		fmt.Fprintf(&sb, "Patterns: %s\n", strings.Join(pk.Patterns, ", "))
	}
	if len(pk.Frameworks) > 0 {
		fmt.Fprintf(&sb, "Frameworks: %s\n", strings.Join(pk.Frameworks, ", "))
	}
	if len(pk.Workspaces) > 0 {
		sb.WriteString("Workspaces: ")
		for i, w := range pk.Workspaces {
			if i > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(w.Path)
			if len(w.Frameworks) > 0 {
				sb.WriteString(" (" + strings.Join(w.Frameworks, "/") + ")")
			}
		}
		sb.WriteString("\n")
	}
	if len(pk.Entrypoints) > 0 {
		fmt.Fprintf(&sb, "Entrypoints: %s\n", strings.Join(pk.Entrypoints, ", "))
	}
	sb.WriteString("\nTop Modules:\n")
	for i, m := range pk.Modules {
		if i >= 18 || isMetaModuleName(m.Name) {
			continue
		}
		fmt.Fprintf(&sb, "- %s (%d files, roles=%s, usedBy=%s, dependsOn=%s)\n",
			m.Name, m.FileCount, strings.Join(m.Roles, "/"), strings.Join(m.UsedBy, ","), strings.Join(m.DependsOn, ","))
	}
	if len(depsMD) > 1500 {
		depsMD = depsMD[:1500] + "\n...[trimmed]"
	}
	if strings.TrimSpace(depsMD) != "" {
		sb.WriteString("\nDependency snapshot:\n" + depsMD + "\n")
	}
	appendRecentIntents(&sb, notes, 6)
	sb.WriteString("\nWrite `# Architecture Overview` in crisp Markdown (<260 words): System Shape, Module Boundaries (table or bullets), Request/Data Flow, and Key Decisions/Intent. Facts only — mark unknowns briefly.")
	return sb.String()
}

func buildConventionsPrompt(pk ProjectKnowledge, fileMapMD string, notes []store.MemoryNote) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Project: %s\n", pk.Name)
	if len(pk.Patterns) > 0 {
		fmt.Fprintf(&sb, "Patterns: %s\n", strings.Join(pk.Patterns, ", "))
	}
	if len(pk.Frameworks) > 0 {
		fmt.Fprintf(&sb, "Frameworks: %s\n", strings.Join(pk.Frameworks, ", "))
	}
	if len(pk.Scripts) > 0 {
		sb.WriteString("Scripts:\n")
		keys := make([]string, 0, len(pk.Scripts))
		for k := range pk.Scripts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for i, k := range keys {
			if i >= 12 {
				break
			}
			fmt.Fprintf(&sb, "- %s: `%s`\n", k, pk.Scripts[k])
		}
	}
	if len(fileMapMD) > 1500 {
		fileMapMD = fileMapMD[:1500] + "\n...[trimmed]"
	}
	if strings.TrimSpace(fileMapMD) != "" {
		sb.WriteString("\nFile map snapshot:\n" + fileMapMD + "\n")
	}
	appendRecentIntents(&sb, notes, 5)
	sb.WriteString("\nWrite `# Engineering Conventions` in crisp Markdown (<220 words): Directory & Layering Rules, Naming Patterns, Build/Test Commands, and Safety/Boundary Rules. Facts only — no invented conventions.")
	return sb.String()
}

func appendRecentIntents(sb *strings.Builder, notes []store.MemoryNote, limit int) {
	var lines []string
	for _, n := range notes {
		if n.NoteKind != "adr" && n.NoteKind != "commit_intent" {
			continue
		}
		lines = append(lines, fmt.Sprintf("[%s] %s: %s", n.NoteKind, n.Title, oneLineWikiText(n.Body, 140)))
		if len(lines) >= limit {
			break
		}
	}
	if len(lines) > 0 {
		sb.WriteString("\nRecent ADRs & commit intents:\n- " + strings.Join(lines, "\n- ") + "\n")
	}
}

// LintReport captures deterministic health checks on .cos/wiki/ (Karpathy lint pass).
type LintReport struct {
	Bootstrapped    bool
	MissingPages    []string
	StaleSummaries  []string
	OrphanSummaries []string
}

// LintWiki runs a fast zero-token audit of .cos/wiki/.
func LintWiki(repoRoot string) LintReport {
	wikiDir := filepath.Join(repoRoot, ".cos", "wiki")
	rep := LintReport{Bootstrapped: !NeedsBootstrap(repoRoot)}

	for _, name := range []string{"README.md", "index.md", "log.md", "decisions.md", "file-map.md", "dependencies.md"} {
		if _, err := os.Stat(filepath.Join(wikiDir, name)); err != nil {
			rep.MissingPages = append(rep.MissingPages, name)
		}
	}
	for _, name := range []string{"architecture.md", "conventions.md"} {
		if !isAIPage(filepath.Join(wikiDir, name)) {
			rep.MissingPages = append(rep.MissingPages, name+" (pending AI/MCP bootstrap)")
		}
	}

	pk, hasPK := LoadKnowledge(repoRoot)
	st := loadSummaryState(repoRoot)
	validSlugs := map[string]bool{}
	if hasPK {
		for _, m := range pk.Modules {
			if isMetaModuleName(m.Name) {
				continue
			}
			validSlugs[m.Slug] = true
			sumPath := filepath.Join(summariesDir(repoRoot), m.Slug+".md")
			if _, err := os.Stat(sumPath); err == nil {
				if st.Hashes[m.Slug] != moduleStructuralHash(m) {
					rep.StaleSummaries = append(rep.StaleSummaries, m.Name)
				}
			}
		}
	}
	if entries, err := os.ReadDir(summariesDir(repoRoot)); err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") || strings.HasPrefix(e.Name(), "_") {
				continue
			}
			slug := strings.TrimSuffix(e.Name(), ".md")
			if hasPK && !validSlugs[slug] {
				rep.OrphanSummaries = append(rep.OrphanSummaries, e.Name())
			}
		}
	}
	sort.Strings(rep.StaleSummaries)
	sort.Strings(rep.OrphanSummaries)
	return rep
}

// PruneWiki deletes orphan summaries/*.md whose modules no longer exist in
// knowledge.json and removes stale keys from .state.json. Safe no-op if
// knowledge.json is missing or empty.
func PruneWiki(repoRoot string) ([]string, error) {
	pk, hasPK := LoadKnowledge(repoRoot)
	if !hasPK || len(pk.Modules) == 0 {
		return nil, nil
	}
	validSlugs := map[string]bool{}
	validShardHashes := map[string]string{}
	for _, m := range pk.Modules {
		validShardHashes[m.Slug] = moduleStructuralHash(m)
		if isMetaModuleName(m.Name) {
			continue
		}
		validSlugs[m.Slug] = true
	}
	if len(validSlugs) == 0 && len(validShardHashes) == 0 {
		return nil, nil
	}
	var removed []string
	sumDir := summariesDir(repoRoot)
	if entries, err := os.ReadDir(sumDir); err == nil {
		for _, e := range entries {
			if e.IsDir() || strings.HasPrefix(e.Name(), "_") {
				continue
			}
			full := filepath.Join(sumDir, e.Name())
			if strings.HasSuffix(e.Name(), ".md") {
				slug := strings.TrimSuffix(e.Name(), ".md")
				if !validSlugs[slug] {
					if err := os.Remove(full); err == nil {
						removed = append(removed, e.Name())
					}
				}
				continue
			}
			if strings.HasSuffix(e.Name(), ".json") {
				sh, ok := readSharedShard(full)
				if !ok {
					// Corrupted or conflicted cache shard — remove so sync/enrich can regenerate cleanly.
					if err := os.Remove(full); err == nil {
						removed = append(removed, e.Name())
					}
					continue
				}
				curHash, exists := validShardHashes[sh.Slug]
				if !exists || (curHash != "" && sh.ContentHash != "" && sh.ContentHash != curHash) {
					if err := os.Remove(full); err == nil {
						removed = append(removed, e.Name())
					}
				}
			}
		}
	}
	st := loadSummaryState(repoRoot)
	stateDirty := false
	for slug := range st.Hashes {
		if !validSlugs[slug] {
			delete(st.Hashes, slug)
			stateDirty = true
		}
	}
	if stateDirty {
		_ = saveSummaryState(repoRoot, st)
	}
	if len(removed) > 0 {
		sort.Strings(removed)
		RefreshWikiIndex(repoRoot)
		_ = AppendWikiLog(repoRoot, "prune", "removed orphan summaries: "+strings.Join(removed, ", "))
	}
	return removed, nil
}

// Format renders a compact terminal summary of LintReport.
func (r LintReport) Format() string {
	var sb strings.Builder
	state := "pending first AI/MCP bootstrap"
	if r.Bootstrapped {
		state = "bootstrapped"
	}
	fmt.Fprintf(&sb, "Wiki lint: %s\n", state)
	if len(r.MissingPages) == 0 && len(r.StaleSummaries) == 0 && len(r.OrphanSummaries) == 0 {
		sb.WriteString("No issues found.\n")
		return strings.TrimRight(sb.String(), "\n")
	}
	if len(r.MissingPages) > 0 {
		sb.WriteString("Missing/pending pages: " + strings.Join(r.MissingPages, ", ") + "\n")
	}
	if len(r.StaleSummaries) > 0 {
		sb.WriteString("Stale summaries (hash changed): " + strings.Join(r.StaleSummaries, ", ") + "\n")
	}
	if len(r.OrphanSummaries) > 0 {
		sb.WriteString("Orphan summaries (module removed): " + strings.Join(r.OrphanSummaries, ", ") + "\n")
	}
	return strings.TrimRight(sb.String(), "\n")
}

func rebuildOverviewSummary(repoRoot string, pk ProjectKnowledge, st summaryState) error {
	var sb strings.Builder
	sb.WriteString("<!-- cos:ai-overview -->\n")
	fmt.Fprintf(&sb, "# %s — Repository Knowledge Overview\n\n", pk.Name)
	if pk.Summary != "" {
		sb.WriteString(pk.Summary + "\n\n")
	}
	if len(pk.Patterns) > 0 || len(pk.Frameworks) > 0 {
		fmt.Fprintf(&sb, "**Architecture:** %s  ·  **Stack:** %s\n\n",
			strings.Join(pk.Patterns, ", "), strings.Join(pk.Frameworks, ", "))
	}
	sb.WriteString("## Domain Quick Reference\n\n")
	sb.WriteString("| Module | Role | Key File | Key Symbol | Summary |\n")
	sb.WriteString("| :--- | :--- | :--- | :--- | :--- |\n")
	mods := append([]ModuleKnowledge(nil), pk.Modules...)
	sort.Slice(mods, func(i, j int) bool { return mods[i].Name < mods[j].Name })
	for _, m := range mods {
		if isMetaModuleName(m.Name) {
			continue
		}
		role := "module"
		if len(m.Roles) > 0 {
			role = m.Roles[0]
		}
		kf := "—"
		if len(m.KeyFiles) > 0 {
			kf = "`" + m.KeyFiles[0] + "`"
		}
		ks := "—"
		if len(m.TopSymbols) > 0 {
			ks = "`" + m.TopSymbols[0] + "`"
		}
		oneLine := m.Description
		if s, _, ok := LoadModuleSummary(repoRoot, m.Slug); ok {
			oneLine = firstSentence(s)
		}
		if oneLine == "" {
			oneLine = "_(pending AI summary)_"
		}
		oneLine = strings.ReplaceAll(strings.ReplaceAll(oneLine, "|", "/"), "\n", " ")
		if len(oneLine) > 100 {
			oneLine = oneLine[:97] + "…"
		}
		fmt.Fprintf(&sb, "| [%s](%s.md) | %s | %s | %s | %s |\n", m.Name, m.Slug, role, kf, ks, oneLine)
	}
	if st.LastAIUpdate != "" {
		fmt.Fprintf(&sb, "\n_Last AI update: %s (via %s)_\n", st.LastAIUpdate, st.Provider)
	}
	_, err := writeIfChanged(filepath.Join(summariesDir(repoRoot), "_overview.md"), sb.String())
	return err
}

func firstSentence(md string) string {
	for _, ln := range strings.Split(md, "\n") {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "<!--") || strings.HasPrefix(t, "-") {
			continue
		}
		t = strings.ReplaceAll(t, "**Purpose:**", "")
		t = strings.ReplaceAll(t, "**Purpose**:", "")
		t = strings.TrimSpace(t)
		if i := strings.Index(t, ". "); i > 0 {
			return t[:i+1]
		}
		return t
	}
	return ""
}

func isMetaModuleName(name string) bool {
	l := strings.ToLower(strings.TrimSpace(name))
	return l == "." || l == "" || l == "context" || strings.HasPrefix(l, "context/") ||
		l == "docs" || strings.HasPrefix(l, "docs/")
}

func matchesOnlyFilter(m ModuleKnowledge, filters []string) bool {
	mn := strings.ToLower(m.Name)
	ms := strings.ToLower(m.Slug)
	mb := strings.ToLower(filepath.Base(filepath.FromSlash(m.Name)))
	for _, f := range filters {
		fl := strings.ToLower(filepath.ToSlash(strings.TrimSpace(f)))
		if fl == "" {
			continue
		}
		if fl == mn || fl == ms || fl == mb || strings.HasPrefix(fl, mn+"/") || strings.Contains(fl, "/"+mb+"/") {
			return true
		}
	}
	return false
}
