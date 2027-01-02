package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pratapP3453S/contextos/internal/mcpserver"
	"github.com/pratapP3453S/contextos/internal/wiki"
)

// ViewNote is a compact decision, commit intent, or [AVOID] lesson attached to a module or repo.
type ViewNote struct {
	Kind       string `json:"kind"` // adr | rejected | commit_intent | other
	Title      string `json:"title"`
	Body       string `json:"body,omitempty"`
	TargetPath string `json:"target_path,omitempty"`
}

// ViewModule is one node in the visual project overview.
type ViewModule struct {
	Name         string     `json:"name"`
	Slug         string     `json:"slug"`
	Description  string     `json:"description,omitempty"`
	Summary      string     `json:"summary,omitempty"`
	SummaryDate  string     `json:"summary_date,omitempty"`
	HasAISummary bool       `json:"has_ai_summary"`
	FileCount    int        `json:"file_count"`
	KeyFiles     []string   `json:"key_files,omitempty"`
	Roles        []string   `json:"roles,omitempty"`
	TopSymbols   []string   `json:"top_symbols,omitempty"`
	DependsOn    []string   `json:"depends_on,omitempty"`
	UsedBy       []string   `json:"used_by,omitempty"`
	Notes        []ViewNote `json:"notes,omitempty"`
	AvoidCount   int        `json:"avoid_count"`
}

// ViewEdge is a real AST/import dependency edge between two modules.
type ViewEdge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Count int    `json:"count"`
}

// ViewSnapshot is the complete zero-token visual overview payload.
type ViewSnapshot struct {
	Repo          string       `json:"repo"`
	Version       string       `json:"version"`
	Branch        string       `json:"branch"`
	HeadSHA       string       `json:"head_sha"`
	SyncStatus    string       `json:"sync_status"`
	Summary       string       `json:"summary,omitempty"`
	Frameworks    []string     `json:"frameworks,omitempty"`
	Patterns      []string     `json:"patterns,omitempty"`
	TotalFiles    int          `json:"total_files"`
	TotalSymbols  int          `json:"total_symbols"`
	TotalEdges    int          `json:"total_edges"`
	EnrichedCount int          `json:"enriched_count"`
	WikiStale     int          `json:"wiki_stale"`
	ADRs          int          `json:"adrs"`
	AvoidLessons  int          `json:"avoid_lessons"`
	CommitIntents int          `json:"commit_intents"`
	Conversations     int      `json:"conversations"`
	WeeklyTokensSaved int      `json:"weekly_tokens_saved"`
	WeeklySavingsPct  float64  `json:"weekly_savings_pct"`
	WeeklyQueries     int      `json:"weekly_queries"`
	MCPConfigs        []string `json:"mcp_configs,omitempty"`
	Skills        []string     `json:"skills,omitempty"`
	HasWiki       bool         `json:"has_wiki"`
	Modules       []ViewModule `json:"modules"`
	Edges         []ViewEdge   `json:"edges"`
	Notes         []ViewNote   `json:"notes,omitempty"`
	TreeFiles     []string     `json:"tree_files,omitempty"`
	History       []ViewCommit `json:"history,omitempty"`
	GitGraph      string       `json:"git_graph,omitempty"`
	Tables        []ViewTable   `json:"tables,omitempty"`
	ERMermaid     string        `json:"er_mermaid,omitempty"`
	Flows         []ViewFlow    `json:"flows,omitempty"`
	APILinks      []ViewAPILink `json:"api_links,omitempty"`
	APIMermaid    string        `json:"api_mermaid,omitempty"`
	Mermaid       string        `json:"mermaid"`
	GeneratedAt   string       `json:"generated_at"`
}

// BuildViewSnapshot builds the visual overview snapshot strictly from .cos/ (0 AI tokens).
func BuildViewSnapshot(ctx context.Context, repo string) (ViewSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	snap := ViewSnapshot{
		Repo:        filepath.Base(repo),
		Modules:     []ViewModule{},
		Edges:       []ViewEdge{},
		GeneratedAt: time.Now().Format("2006-01-02 15:04"),
	}

	db, err := openDB(repo)
	if err != nil {
		return snap, err
	}
	defer db.Close()

	branch, err := currentBranchOrCreate(ctx, db)
	if err != nil {
		return snap, err
	}
	snap.Branch = branch.Name
	snap.HeadSHA = branch.HeadSHA
	snap.TotalFiles, _ = db.CountFiles(ctx, branch.ID)
	snap.TotalSymbols, _ = db.CountSymbols(ctx, branch.ID)
	snap.TotalEdges, _ = db.CountEdges(ctx, branch.ID)
	snap.Version = Version
	if st := db.GetBranchSyncStatus(ctx, branch.ID); st.IsSyncingOrBehind() {
		snap.SyncStatus = "syncing / behind HEAD"
	} else {
		snap.SyncStatus = "up to date"
	}
	snap.WikiStale = len(wiki.StaleModules(repo, 0))
	snap.ADRs, _ = db.CountMemoryNotes(ctx, "adr")
	snap.AvoidLessons, _ = db.CountMemoryNotes(ctx, "rejected")
	snap.CommitIntents, _ = db.CountMemoryNotes(ctx, "commit_intent")
	if convs, err := db.ListConversations(ctx, 10000); err == nil {
		snap.Conversations = len(convs)
	}
	if ws, err := db.GetWeeklyTokenSavings(ctx, 0); err == nil {
		snap.WeeklyTokensSaved = ws.SavedTokens
		snap.WeeklySavingsPct = ws.SavedPct
		snap.WeeklyQueries = ws.Queries
	}
	snap.MCPConfigs = mcpserver.DetectInstalled(repo)
	snap.Skills = detectInstalledSkills()

	if rows, err := db.ListFileHashes(ctx, branch.ID); err == nil {
		for _, r := range rows {
			snap.TreeFiles = append(snap.TreeFiles, filepath.ToSlash(r.Path))
		}
		sort.Strings(snap.TreeFiles)
	}

	rawNotes, _ := db.ListMemoryNotes(ctx, 200)
	for _, n := range rawNotes {
		body := strings.TrimSpace(n.Body)
		if len(body) > 280 {
			body = body[:277] + "..."
		}
		snap.Notes = append(snap.Notes, ViewNote{
			Kind:       n.NoteKind,
			Title:      n.Title,
			Body:       body,
			TargetPath: filepath.ToSlash(n.TargetPath),
		})
	}

	pk, hasPK := wiki.LoadKnowledge(repo)
	snap.HasWiki = hasPK
	if hasPK {
		if pk.Name != "" {
			snap.Repo = pk.Name
		}
		snap.Summary = pk.Summary
		snap.Frameworks = pk.Frameworks
		snap.Patterns = pk.Patterns

		for _, m := range pk.Modules {
			vm := ViewModule{
				Name:        m.Name,
				Slug:        m.Slug,
				Description: m.Description,
				FileCount:   m.FileCount,
				KeyFiles:    m.KeyFiles,
				Roles:       m.Roles,
				TopSymbols:  m.TopSymbols,
				DependsOn:   m.DependsOn,
				UsedBy:      m.UsedBy,
			}
			if body, updated, ok := wiki.LoadModuleSummary(repo, m.Slug); ok && strings.TrimSpace(body) != "" {
				vm.Summary = strings.TrimSpace(body)
				vm.SummaryDate = updated
				vm.HasAISummary = true
				snap.EnrichedCount++
			}
			for _, note := range snap.Notes {
				if noteMatchesModule(note.TargetPath, m.Name) {
					vm.Notes = append(vm.Notes, note)
					if note.Kind == "rejected" {
						vm.AvoidCount++
					}
				}
			}
			snap.Modules = append(snap.Modules, vm)
		}
		for _, e := range pk.FlowEdges {
			if e.From != "" && e.To != "" && e.From != e.To {
				snap.Edges = append(snap.Edges, ViewEdge{From: e.From, To: e.To, Count: e.Count})
			}
		}
	}

	// Fallback if knowledge.json is missing (e.g. brand-new minimal index).
	if len(snap.Modules) == 0 && len(snap.TreeFiles) > 0 {
		counts := map[string][]string{}
		for _, p := range snap.TreeFiles {
			mod := "."
			if idx := strings.IndexByte(p, '/'); idx > 0 {
				mod = p[:idx]
			}
			counts[mod] = append(counts[mod], p)
		}
		var names []string
		for k := range counts {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, name := range names {
			files := counts[name]
			if len(files) > 8 {
				files = files[:8]
			}
			slug := strings.NewReplacer("/", "-", ".", "root", " ", "-").Replace(strings.ToLower(name))
			snap.Modules = append(snap.Modules, ViewModule{
				Name:      name,
				Slug:      slug,
				FileCount: len(counts[name]),
				KeyFiles:  files,
			})
		}
	}

	snap.Mermaid = buildMermaidDiagram(snap.Modules, snap.Edges)
	snap.History, snap.GitGraph = loadViewHistory(ctx, repo, db, 60)
	snap.Tables, snap.ERMermaid = loadViewSchema(repo, snap.TreeFiles)
	snap.Flows = loadViewFlows(ctx, db, branch.ID)
	snap.APILinks, snap.APIMermaid = loadViewAPILinks(repo, snap.TreeFiles)
	return snap, nil
}

func noteMatchesModule(targetPath, modName string) bool {
	tp := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(targetPath)), "./")
	mn := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(modName)), "./")
	if tp == "" {
		return false
	}
	if mn == "." || mn == "" {
		return !strings.Contains(tp, "/")
	}
	return tp == mn || strings.HasPrefix(tp, mn+"/")
}

func buildMermaidDiagram(mods []ViewModule, edges []ViewEdge) string {
	var sb strings.Builder
	sb.WriteString("flowchart LR\n")
	ids := map[string]string{}
	for i, m := range mods {
		id := fmt.Sprintf("m%d", i)
		ids[m.Name] = id
		label := fmt.Sprintf("%s (%d files)", m.Name, m.FileCount)
		label = strings.ReplaceAll(label, `"`, "'")
		sb.WriteString(fmt.Sprintf("  %s[\"%s\"]\n", id, label))
	}
	for _, e := range edges {
		from, ok1 := ids[e.From]
		to, ok2 := ids[e.To]
		if !ok1 || !ok2 {
			continue
		}
		if e.Count > 1 {
			sb.WriteString(fmt.Sprintf("  %s -->|%d| %s\n", from, e.Count, to))
		} else {
			sb.WriteString(fmt.Sprintf("  %s --> %s\n", from, to))
		}
	}
	return sb.String()
}

func writeExportHTML(path string, snap ViewSnapshot) error {
	html := renderViewHTML(snap)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(html), 0o644)
}
