package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pratapP3453S/contextos/internal/compiler"
	"github.com/pratapP3453S/contextos/internal/wiki"
)

type localSitemap struct {
	Patterns   []string `json:"patterns"`
	Workspaces []struct {
		Path       string   `json:"path"`
		Frameworks []string `json:"frameworks"`
	} `json:"workspaces"`
	RoleMap    map[string]string `json:"role_map"`
	Frameworks []string          `json:"frameworks"`
	Dirs       []struct {
		Path  string `json:"path"`
		Files int    `json:"files"`
	} `json:"dirs"`
	TopSymbols []string `json:"top_symbols"`
}

// isKnowledgeWorthyQuestion filters which AI answers are saved into
// .cos/memory/qa/ so general explanations become reusable offline at 0 tokens.
func isKnowledgeWorthyQuestion(q string) bool {
	l := normalizeCommonTypos(strings.ToLower(strings.TrimSpace(q)))
	if len(l) < 8 || len(l) > 200 {
		return false
	}
	if isComplexCodingRequest(l) {
		return false
	}
	prefixes := []string{"explain", "what is", "what are", "what does", "how does", "how do", "where does", "describe", "tell me about", "summarize", "overview", "flow of", "architecture"}
	for _, p := range prefixes {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	return false
}

// runLocalAnswer acts as ContextOS's zero-token Project Manager using
// .cos/wiki/knowledge.json, saved AI Q&A notes (.cos/memory/qa/), module wikis,
// and real dependency graphs with clean Unicode diagrams.
// Raw packed file lists are returned in rawDetails (collapsed behind Ctrl+O).
func runLocalAnswer(ctx context.Context, repo, query string, budget int) (answer, pill, rawDetails string, err error) {
	q := strings.TrimSpace(query)
	norm := normalizeCommonTypos(strings.ToLower(q))

	// 1. Check previously AI-learned Q&A memory first (0 tokens!).
	if title, body, ok := wiki.FindQANote(repo, q); ok {
		reply := fmt.Sprintf("**%s**\n\n%s\n\n_Answered from saved project knowledge (`.cos/memory/qa/`, 0 AI tokens)._", title, body)
		return reply, "local · learned memory (0 AI tokens)", "Matched saved QA note: " + title, nil
	}

	// 2. Politely hand off tasks that genuinely require AI reasoning/code generation.
	if isComplexCodingRequest(norm) {
		rawHint := ""
		if db, dErr := openDB(repo); dErr == nil {
			if br, bErr := currentBranchOrCreate(ctx, db); bErr == nil {
				if res, rErr := compiler.BuildContext(ctx, db, repo, br.ID, q, budget); rErr == nil {
					var raw strings.Builder
					fmt.Fprintf(&raw, "Pre-packed context ready (%d items · %d tok · %.0f%% saved):\n", len(res.Packed), res.UsedTokens, res.SavedPercent)
					for _, p := range res.Packed {
						fmt.Fprintf(&raw, "- %s (%s, ~%d tok)\n", p.Candidate.DisplayRef, p.IncludeMode, p.Tokens)
					}
					rawHint = raw.String()
				}
			}
			db.Close()
		}
		reply := "This request needs AI code reasoning or generation — it's beyond what local static analysis can solve accurately.\n\n" +
			"- **Add an API key:** run `/ai-provider` (Gemini, Claude, or OpenAI)\n" +
			"- **Or use your editor AI (no key):** run `/mcp` to connect Antigravity, Claude Code, or Cursor\n\n" +
			"_I can still answer project overviews, module flows, callers (`who calls X`), history (`why X`), and diagrams right now. Press `ctrl+o` to inspect packed context._"
		return reply, "local · needs AI key", rawHint, nil
	}

	pk, hasPK := wiki.LoadKnowledge(repo)

	// 3. Project overview / architecture / "what is this about" questions.
	if isProjectOverviewQuery(norm) {
		ans, details := buildProjectOverviewAnswer(repo, pk, hasPK)
		return ans, "local · overview (0 AI tokens)", details, nil
	}

	// 4. How to run / scripts / entrypoints questions.
	if isRunOrEntryQuery(norm) {
		ans, details := buildRunAndEntryAnswer(repo, pk, hasPK)
		return ans, "local · scripts & entrypoints (0 AI tokens)", details, nil
	}

	// 5. Module list / wiki list questions.
	if isModuleListQuery(norm) {
		ans, details := buildModulesAnswer(repo, pk, hasPK)
		return ans, "local · modules (0 AI tokens)", details, nil
	}

	// 6. Recent changes / git history questions.
	if norm == "recent changes" || norm == "latest changes" || norm == "what changed recently" ||
		norm == "last commits" || norm == "git log" {
		txt := recentCommitsText(repo, 10)
		return txt, "local · git history (0 AI tokens)", txt, nil
	}

	// 7. Extract real topic (strips "explain", "what is X about", "flow of", etc.).
	topic := extractLocalTopic(q)
	if topic == "" || isVagueTopic(topic) {
		mods := listKnowledgeModuleNames(repo, pk, hasPK)
		var sb strings.Builder
		sb.WriteString("Which feature or module should I explain? I can map its files, dependencies, diagram, and docs locally (0 AI tokens).\n")
		if len(mods) > 0 {
			sb.WriteString("\n**Modules:** " + strings.Join(limitStrings(mods, 10), ", "))
			sb.WriteString("\n\nTry: `explain " + mods[0] + "` or `what is " + mods[0] + " about`")
		} else {
			sb.WriteString("\nTry: `explain project`, `how to run`, `where is <symbol>`, or `/wiki`")
		}
		sb.WriteString("\n\nFor deep reasoning or code changes, add an AI key with `/ai-provider` or connect `/mcp`.")
		return sb.String(), "local · waiting for topic", "", nil
	}

	// 8. Exact/fuzzy match against structured ProjectKnowledge module card (with diagram!).
	if hasPK {
		if mod, ok := findKnowledgeModule(pk, topic); ok {
			ans, raw := formatModuleKnowledgeAnswer(repo, mod)
			return ans, fmt.Sprintf("local · module:%s (0 AI tokens)", mod.Name), raw, nil
		}
	}

	// 9. Fallback to generated module wiki markdown.
	if modName, modText := findMatchingModuleWiki(repo, topic); modName != "" {
		ans := summarizeMarkdownSection(modText, 12)
		if ans != "" {
			reply := fmt.Sprintf("**%s** (from `.cos/wiki/modules/%s.md`)\n\n%s\n\n_Press `ctrl+o` for full module wiki. Add `/ai-provider` or `/mcp` for AI explanations._",
				modName, modName, ans)
			return reply, fmt.Sprintf("local · wiki:%s (0 AI tokens)", modName), modText, nil
		}
	}

	// 10. Real local index + graph search, keeping chat concise and tucking details behind Ctrl+O.
	db, err := openDB(repo)
	if err != nil {
		return "", "", "", err
	}
	defer db.Close()
	branch, err := currentBranchOrCreate(ctx, db)
	if err != nil {
		return "", "", "", err
	}
	res, err := compiler.BuildContext(ctx, db, repo, branch.ID, topic, budget)
	if err != nil {
		return "", "", "", err
	}
	pill = fmt.Sprintf("context: %d items · %d tok · %.0f%% saved", len(res.Packed), res.UsedTokens, res.SavedPercent)

	var raw strings.Builder
	fmt.Fprintf(&raw, "Topic searched: %s\n", topic)
	for _, p := range res.Packed {
		fmt.Fprintf(&raw, "- %s (%s, ~%d tok)\n", p.Candidate.DisplayRef, p.IncludeMode, p.Tokens)
	}
	if len(res.Anchors) > 0 {
		raw.WriteString("\nKey symbols: " + strings.Join(res.Anchors, ", "))
	}

	if len(res.Packed) == 0 {
		mods := listKnowledgeModuleNames(repo, pk, hasPK)
		var sb strings.Builder
		fmt.Fprintf(&sb, "I don't see **%s** in the local index yet.", topic)
		if len(mods) > 0 {
			sb.WriteString("\n\nKnown modules: " + strings.Join(limitStrings(mods, 10), ", "))
		}
		sb.WriteString("\n\nTry `explain project`, `/find <name>`, or run `/ai-provider` / `/mcp` for AI help.")
		return sb.String(), "local · no match", raw.String(), nil
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Here's what I found locally for **%s**:\n\n", topic)
	seen := map[string]bool{}
	topFiles := make([]string, 0, 5)
	for _, p := range res.Packed {
		ref := p.Candidate.DisplayRef
		if idx := strings.Index(ref, ":"); idx > 0 {
			ref = ref[:idx]
		}
		if ref == "" || seen[ref] {
			continue
		}
		seen[ref] = true
		topFiles = append(topFiles, ref)
		if len(topFiles) >= 5 {
			break
		}
	}
	sb.WriteString("**Key files**\n")
	for _, f := range topFiles {
		sb.WriteString("- `" + f + "`\n")
	}
	if len(res.Anchors) > 0 {
		sb.WriteString("\n**Main symbols:** " + strings.Join(limitStrings(res.Anchors, 5), ", ") + "\n")
	}
	sb.WriteString(fmt.Sprintf("\n_Top %d of %d items shown. Press `ctrl+o` for packed details, or add `/ai-provider` / `/mcp` for deep AI answers._",
		len(topFiles), len(res.Packed)))
	return sb.String(), pill, raw.String(), nil
}

func isComplexCodingRequest(norm string) bool {
	// Skip coding verbs only when clearly asking to build, debug, rewrite, or judge code.
	verbs := []string{
		"fix ", "debug ", "refactor ", "implement ", "write ", "create ", "generate ",
		"build ", "add ", "remove ", "delete ", "update ", "modify ", "change ",
		"optimize ", "review ", "audit ", "compare ", "benchmark ", "migrate ",
		"convert ", "test ", "why is ", "why does ", "not working", "crash", "error ",
	}
	for _, v := range verbs {
		if strings.HasPrefix(norm, v) {
			return true
		}
	}
	for _, phrase := range []string{"bug in ", "fix the ", "is crashing", "throws error", "better approach", "best practice", "should i use"} {
		if strings.Contains(norm, phrase) {
			return true
		}
	}
	return false
}

func normalizeCommonTypos(s string) string {
	words := strings.Fields(s)
	targets := []string{
		"project", "architecture", "feature", "module", "overview",
		"structure", "explain", "summary", "diagram", "dependencies",
		"entrypoint", "scripts", "frameworks", "languages", "about",
	}
	for i, w := range words {
		clean := strings.Trim(w, "?!.,:;\"'`")
		if len(clean) < 4 {
			continue
		}
		for _, t := range targets {
			if clean == t {
				break
			}
			maxDist := 1
			if len(t) >= 7 {
				maxDist = 2
			}
			if editDistance(clean, t) <= maxDist {
				words[i] = t
				break
			}
		}
	}
	return strings.Join(words, " ")
}

func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 {
		return len(rb)
	}
	if len(rb) == 0 {
		return len(ra)
	}
	prev := make([]int, len(rb)+1)
	curr := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		curr[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 0
			if ra[i-1] != rb[j-1] {
				cost = 1
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			curr[j] = m
		}
		copy(prev, curr)
	}
	return prev[len(rb)]
}

func isProjectOverviewQuery(norm string) bool {
	phrases := []string{
		"explain project", "explain this project", "explain the project", "explain repo",
		"what is this project", "what is this repo", "what is this about", "what is this app about",
		"what is the project about", "what is project about", "what does this project do",
		"about this project", "about project", "describe project", "describe this project",
		"summarize project", "summary of project", "project summary", "project structure",
		"folder structure", "directory structure", "repo structure", "architecture",
		"explain architecture", "tech stack", "what stack", "which languages", "what languages",
		"what frameworks", "tell me about this project", "tell me about project",
		"how is this project organized", "how is this organized", "overview",
		"diagram of project", "project diagram", "architecture diagram",
	}
	for _, p := range phrases {
		if norm == p || strings.Contains(norm, p) {
			return true
		}
	}
	return false
}

func isRunOrEntryQuery(norm string) bool {
	phrases := []string{
		"how to run", "how do i run", "how to start", "start project", "run project",
		"scripts", "commands", "entrypoint", "entry point", "where does it start", "main file",
	}
	for _, p := range phrases {
		if norm == p || strings.Contains(norm, p) {
			return true
		}
	}
	return false
}

func isModuleListQuery(norm string) bool {
	return norm == "modules" || norm == "list modules" || norm == "show modules" ||
		norm == "what modules" || norm == "wiki" || norm == "list files" || norm == "features"
}

func isVagueTopic(topic string) bool {
	l := strings.ToLower(strings.TrimSpace(topic))
	switch l {
	case "", "this", "it", "about", "this about", "feature", "this feature", "the feature",
		"code", "this code", "file", "this file", "something", "anything", "everything",
		"project", "repo", "app", "module", "this module":
		return true
	}
	return false
}

func extractLocalTopic(q string) string {
	s := normalizeCommonTypos(strings.TrimSpace(strings.TrimSuffix(q, "?")))
	lower := strings.ToLower(s)
	prefixes := []string{
		"please explain ", "can you explain ", "could you explain ", "explain me ",
		"explain about ", "explain how ", "explain the ", "explain this ", "explain ",
		"tell me about the ", "tell me about this ", "tell me about ",
		"how does the ", "how does this ", "how does ", "how do ",
		"what does the ", "what does this ", "what does ",
		"what is the ", "what is this ", "what is ", "what are ",
		"diagram of the ", "diagram of ", "flow of the ", "flow of ",
		"dependencies of ", "walk me through ", "describe the ", "describe this ", "describe ",
		"show me the ", "show me ", "summarize ",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(lower, p) {
			s = strings.TrimSpace(s[len(p):])
			lower = strings.ToLower(s)
			break
		}
	}
	suffixes := []string{" about", " work", " works", " feature", " module", " flow", " diagram", " in detail", " please"}
	for changed := true; changed; {
		changed = false
		for _, sf := range suffixes {
			if strings.HasSuffix(lower, sf) {
				s = strings.TrimSpace(s[:len(s)-len(sf)])
				lower = strings.ToLower(s)
				changed = true
			}
		}
	}
	return strings.Trim(s, "\"'` .!?")
}

func buildProjectOverviewAnswer(repo string, pk wiki.ProjectKnowledge, hasPK bool) (string, string) {
	sm := loadLocalSitemap(repo)
	name := filepath.Base(repo)
	summary := readFirstReadmeParagraph(repo)
	patterns := sm.Patterns
	frameworks := sm.Frameworks
	if hasPK {
		if pk.Name != "" {
			name = pk.Name
		}
		if pk.Summary != "" {
			summary = pk.Summary
		}
		if len(pk.Patterns) > 0 {
			patterns = pk.Patterns
		}
		if len(pk.Frameworks) > 0 {
			frameworks = pk.Frameworks
		}
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "**%s** — project overview\n", name)
	if summary != "" {
		sb.WriteString("\n" + summary + "\n")
	}
	if len(patterns) > 0 {
		sb.WriteString("\n**Architecture:** " + strings.Join(patterns, ", "))
	}
	if len(frameworks) > 0 {
		sb.WriteString("\n**Tech stack:** " + strings.Join(frameworks, ", "))
	}
	if hasPK && len(pk.Entrypoints) > 0 {
		sb.WriteString("\n**Starts at:** " + strings.Join(limitStrings(pk.Entrypoints, 3), ", "))
	}

	if diag := renderProjectFlowDiagram(pk, hasPK); diag != "" {
		sb.WriteString("\n\n**Flow diagram**\n```text\n" + diag + "\n```")
	}

	mods := listKnowledgeModuleNames(repo, pk, hasPK)
	if len(mods) > 0 {
		sb.WriteString("\n**Modules:** " + strings.Join(limitStrings(mods, 10), ", "))
	}
	if st := wiki.LoadSummaryStatus(repo); st.HasAny && !st.LastAIUpdate.IsZero() {
		fmt.Fprintf(&sb, "\n**AI wiki:** %d/%d modules · last updated %s (via %s)",
			st.Summarized, st.TotalModules, st.LastAIUpdate.Local().Format("2006-01-02 15:04:05"), st.Provider)
	} else {
		sb.WriteString("\n**AI wiki:** " + wiki.FormatWikiStaleness(repo))
	}
	sb.WriteString("\n\n_Ask `explain <module>`, `how to run`, or `/wiki`. Add `/ai-provider` or `/mcp` for deep AI help._")

	var raw strings.Builder
	raw.WriteString("Sources: .cos/wiki/knowledge.json, .cos/sitemap.json, README.md\n")
	if len(sm.RoleMap) > 0 {
		raw.WriteString("Role map:\n")
		keys := make([]string, 0, len(sm.RoleMap))
		for k := range sm.RoleMap {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range limitStrings(keys, 20) {
			fmt.Fprintf(&raw, "  %s -> %s\n", k, sm.RoleMap[k])
		}
	}
	return sb.String(), raw.String()
}

func renderProjectFlowDiagram(pk wiki.ProjectKnowledge, hasPK bool) string {
	if !hasPK {
		return ""
	}
	if len(pk.FlowEdges) > 0 {
		var lines []string
		for i, e := range pk.FlowEdges {
			if i >= 5 {
				break
			}
			lines = append(lines, fmt.Sprintf("  [ %s ] --(%d)--> [ %s ]", shortModLabel(e.From), e.Count, shortModLabel(e.To)))
		}
		return strings.Join(lines, "\n")
	}
	if len(pk.Workspaces) > 1 {
		var boxes []string
		for i, w := range pk.Workspaces {
			if i >= 4 {
				break
			}
			boxes = append(boxes, "[ "+shortModLabel(w.Path)+" ]")
		}
		return "  " + strings.Join(boxes, "   ")
	}
	return ""
}

func formatModuleKnowledgeAnswer(repo string, mod wiki.ModuleKnowledge) (string, string) {
	var sb strings.Builder
	fmt.Fprintf(&sb, "**%s** (%d file(s)", mod.Name, mod.FileCount)
	if len(mod.Roles) > 0 {
		sb.WriteString(" · " + strings.Join(mod.Roles, ", "))
	}
	sb.WriteString(")\n")
	if aiSummary, updated, ok := wiki.LoadModuleSummary(repo, mod.Slug); ok {
		sb.WriteString("\n" + aiSummary + "\n")
		if updated != "" {
			fmt.Fprintf(&sb, "\n_Last AI wiki update: %s_\n", updated)
		}
	} else if strings.TrimSpace(mod.Description) != "" {
		sb.WriteString("\n" + mod.Description + "\n")
	}

	if len(mod.UsedBy) > 0 || len(mod.DependsOn) > 0 {
		in := "entry"
		if len(mod.UsedBy) > 0 {
			in = shortModLabel(mod.UsedBy[0])
			if len(mod.UsedBy) > 1 {
				in += fmt.Sprintf(" +%d", len(mod.UsedBy)-1)
			}
		}
		out := "leaf"
		if len(mod.DependsOn) > 0 {
			out = shortModLabel(mod.DependsOn[0])
			if len(mod.DependsOn) > 1 {
				out += fmt.Sprintf(" +%d", len(mod.DependsOn)-1)
			}
		}
		sb.WriteString(fmt.Sprintf("\n```text\n  [%s] --> [ %s ] --> [%s]\n```\n", in, shortModLabel(mod.Name), out))
	}
	if len(mod.KeyFiles) > 0 {
		sb.WriteString("\n**Key files**\n")
		for _, f := range limitStrings(mod.KeyFiles, 5) {
			sb.WriteString("- `" + f + "`\n")
		}
	}
	if len(mod.TopSymbols) > 0 {
		sb.WriteString("\n**Main symbols:** " + strings.Join(limitStrings(mod.TopSymbols, 5), ", ") + "\n")
	}
	if len(mod.Docs) > 0 {
		sb.WriteString("\n**Docs & ADRs:** " + strings.Join(limitStrings(mod.Docs, 4), ", ") + "\n")
	}
	sb.WriteString("\n_Press `ctrl+o` for full dependency links. Add `/ai-provider` or `/mcp` for line-by-line AI explanations._")

	var raw strings.Builder
	fmt.Fprintf(&raw, "Module: %s (%d files)\n", mod.Name, mod.FileCount)
	if len(mod.UsedBy) > 0 {
		raw.WriteString("Used by: " + strings.Join(mod.UsedBy, ", ") + "\n")
	}
	if len(mod.DependsOn) > 0 {
		raw.WriteString("Depends on: " + strings.Join(mod.DependsOn, ", ") + "\n")
	}
	if len(mod.KeyFiles) > 0 {
		raw.WriteString("Files:\n- " + strings.Join(mod.KeyFiles, "\n- "))
	}
	return sb.String(), raw.String()
}

func buildRunAndEntryAnswer(repo string, pk wiki.ProjectKnowledge, hasPK bool) (string, string) {
	var sb strings.Builder
	sb.WriteString("**Entrypoints & scripts**\n")
	if hasPK && len(pk.Entrypoints) > 0 {
		sb.WriteString("\n**Entry files:** " + strings.Join(limitStrings(pk.Entrypoints, 5), ", "))
	}
	if hasPK && len(pk.Scripts) > 0 {
		sb.WriteString("\n\n**Commands**\n")
		keys := make([]string, 0, len(pk.Scripts))
		for k := range pk.Scripts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range limitStrings(keys, 8) {
			fmt.Fprintf(&sb, "- `%s`: `%s`\n", k, pk.Scripts[k])
		}
	} else {
		sb.WriteString("\nNo `package.json` scripts or `go.mod` detected at repo root — run `/sync` or check `README.md`.")
	}
	return sb.String(), "Loaded from .cos/wiki/knowledge.json"
}

func buildModulesAnswer(repo string, pk wiki.ProjectKnowledge, hasPK bool) (string, string) {
	mods := listKnowledgeModuleNames(repo, pk, hasPK)
	if len(mods) == 0 {
		return "No module wiki pages yet. Run `/sync` to generate `.cos/wiki/modules/`.", ""
	}
	var sb strings.Builder
	sb.WriteString("**Project modules**\n")
	for _, m := range limitStrings(mods, 20) {
		sb.WriteString("- `" + m + "`\n")
	}
	sb.WriteString("\nTry: `explain " + mods[0] + "` or `/wiki " + mods[0] + "`")
	return sb.String(), "Loaded from .cos/wiki/knowledge.json"
}

func listKnowledgeModuleNames(repo string, pk wiki.ProjectKnowledge, hasPK bool) []string {
	var raw []string
	if hasPK && len(pk.Modules) > 0 {
		for _, m := range pk.Modules {
			raw = append(raw, m.Name)
		}
	} else {
		raw = listWikiModules(repo)
	}
	var out []string
	for _, name := range raw {
		l := strings.ToLower(strings.TrimSpace(name))
		if l == "." || l == "" || l == "context" || strings.HasPrefix(l, "context/") || l == "docs" || strings.HasPrefix(l, "docs/") {
			continue
		}
		out = append(out, name)
	}
	return out
}

func findKnowledgeModule(pk wiki.ProjectKnowledge, topic string) (wiki.ModuleKnowledge, bool) {
	lt := strings.ToLower(strings.TrimSpace(topic))
	for _, m := range pk.Modules {
		base := strings.ToLower(filepath.Base(m.Name))
		if strings.EqualFold(m.Name, lt) || base == lt || strings.EqualFold(m.Slug, lt) {
			return m, true
		}
	}
	for _, m := range pk.Modules {
		lm := strings.ToLower(m.Name)
		if strings.Contains(lm, lt) || strings.Contains(lt, strings.ToLower(filepath.Base(m.Name))) {
			return m, true
		}
	}
	return wiki.ModuleKnowledge{}, false
}

func shortModLabel(s string) string {
	b := filepath.Base(filepath.FromSlash(s))
	if b == "." || b == "" {
		return s
	}
	return b
}

func loadLocalSitemap(repo string) localSitemap {
	var sm localSitemap
	data, err := os.ReadFile(filepath.Join(repo, ".cos", "sitemap.json"))
	if err != nil {
		return sm
	}
	_ = json.Unmarshal(data, &sm)
	return sm
}

func readFirstReadmeParagraph(repo string) string {
	for _, name := range []string{"README.md", filepath.Join("context", "README.md")} {
		data, err := os.ReadFile(filepath.Join(repo, name))
		if err != nil {
			continue
		}
		var para []string
		for _, ln := range strings.Split(string(data), "\n") {
			t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(ln), "> "))
			if t == "" {
				if len(para) > 0 {
					break
				}
				continue
			}
			tl := strings.ToLower(t)
			if strings.HasPrefix(t, "#") || strings.HasPrefix(t, "![") || strings.HasPrefix(t, "---") ||
				strings.HasPrefix(t, "```") || strings.HasPrefix(t, "<") || strings.HasPrefix(t, "|") ||
				strings.Contains(tl, "read this file first") || strings.Contains(tl, "read this first") {
				continue
			}
			para = append(para, t)
			if len(strings.Join(para, " ")) > 240 {
				break
			}
		}
		if len(para) > 0 {
			out := strings.Join(para, " ")
			if len(out) > 280 {
				out = out[:277] + "…"
			}
			return out
		}
	}
	return ""
}

func listWikiModules(repo string) []string {
	entries, err := os.ReadDir(filepath.Join(repo, ".cos", "wiki", "modules"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		out = append(out, strings.TrimSuffix(e.Name(), ".md"))
	}
	sort.Strings(out)
	return out
}

func findMatchingModuleWiki(repo, topic string) (string, string) {
	lt := strings.ToLower(strings.TrimSpace(topic))
	mods := listWikiModules(repo)
	for _, m := range mods {
		if strings.EqualFold(m, lt) {
			if data, err := os.ReadFile(filepath.Join(repo, ".cos", "wiki", "modules", m+".md")); err == nil {
				return m, string(data)
			}
		}
	}
	for _, m := range mods {
		lm := strings.ToLower(m)
		if strings.Contains(lm, lt) || strings.Contains(lt, lm) {
			if data, err := os.ReadFile(filepath.Join(repo, ".cos", "wiki", "modules", m+".md")); err == nil {
				return m, string(data)
			}
		}
	}
	return "", ""
}

func summarizeMarkdownSection(md string, maxLines int) string {
	lines := strings.Split(md, "\n")
	var out []string
	for _, ln := range lines {
		t := strings.TrimRight(ln, "\r")
		if strings.TrimSpace(t) == "" && len(out) == 0 {
			continue
		}
		out = append(out, t)
		if len(out) >= maxLines {
			break
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// readWikiPage safely reads `.cos/wiki/<page>` (or `modules/<name>.md`).
func readWikiPage(repo, page string) (string, error) {
	p := strings.TrimSpace(page)
	if p == "" {
		p = "README.md"
	}
	clean := filepath.Clean(filepath.FromSlash(p))
	if strings.Contains(clean, "..") || filepath.IsAbs(clean) {
		return "", fmt.Errorf("invalid wiki page path")
	}
	wikiDir := filepath.Join(repo, ".cos", "wiki")
	candidates := []string{
		filepath.Join(wikiDir, clean),
		filepath.Join(wikiDir, clean+".md"),
		filepath.Join(wikiDir, "modules", clean),
		filepath.Join(wikiDir, "modules", clean+".md"),
	}
	for _, c := range candidates {
		if data, err := os.ReadFile(c); err == nil {
			txt := string(data)
			if len(txt) > 3500 {
				txt = txt[:3500] + "\n\n_(truncated — open file directly for full page)_"
			}
			return txt, nil
		}
	}
	mods := listWikiModules(repo)
	if len(mods) > 0 {
		return "", fmt.Errorf("wiki page %q not found. Available modules: %s", page, strings.Join(limitStrings(mods, 10), ", "))
	}
	return "", fmt.Errorf("wiki page %q not found (run /sync first)", page)
}

func recentCommitsText(repo string, limit int) string {
	if limit <= 0 {
		limit = 10
	}
	cmd := exec.Command("git", "-C", repo, "log", fmt.Sprintf("-n%d", limit), "--oneline")
	out, err := cmd.Output()
	if err != nil {
		return "No Git history found in this repository yet."
	}
	txt := strings.TrimSpace(string(out))
	if txt == "" {
		return "No commits yet."
	}
	return "**Recent commits**\n```text\n" + txt + "\n```"
}

func limitStrings(in []string, max int) []string {
	if len(in) <= max {
		return in
	}
	return in[:max]
}
