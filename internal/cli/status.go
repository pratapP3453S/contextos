package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/git"
	"github.com/pratapP3453S/contextos/internal/mcpserver"
	"github.com/pratapP3453S/contextos/internal/parser"
	"github.com/pratapP3453S/contextos/internal/store"
	"github.com/pratapP3453S/contextos/internal/ui"
	"github.com/pratapP3453S/contextos/internal/wiki"
	"github.com/spf13/cobra"
)

// StatusInfo is the data shown by `cos status`.
type StatusInfo struct {
	Repo              string   `json:"repo"`
	Branch            string   `json:"branch"`
	HeadSHA           string   `json:"head_sha"`
	DirtyFiles        int      `json:"dirty_files"`
	Files             int      `json:"files"`
	Symbols           int      `json:"symbols"`
	Edges             int      `json:"edges"`
	Frameworks        []string `json:"frameworks"`
	ADRs              int      `json:"adrs"`
	AvoidLessons      int      `json:"avoid_lessons"`
	CommitIntents     int      `json:"commit_intents"`
	Conversations     int      `json:"conversations"`
	SyncStatus        string   `json:"sync_status"`
	WikiStale         int      `json:"wiki_stale"`
	Provider          string   `json:"provider"`
	Model             string   `json:"model"`
	APIKeyStatus      string   `json:"api_key_status"`
	TokenBudget        int      `json:"token_budget"`
	OrchestratorMode   string   `json:"orchestrator_mode"`
	OrchestratorEffort string   `json:"orchestrator_effort"`
	WeeklyTokensSaved  int      `json:"weekly_tokens_saved"`
	WeeklySavingsPct  float64  `json:"weekly_savings_pct"`
	WeeklyQueries     int      `json:"weekly_queries"`
	MCPConfigs        []string `json:"mcp_configs"`
	Skills            []string `json:"skills"`
	RuleFiles         []string `json:"rule_files"`
	Version           string   `json:"version"`
}

func newStatusCmd() *cobra.Command {
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show repository, context and AI health",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := resolveRepo()
			if err != nil {
				return err
			}
			_, err = RunStatus(cmd.Context(), repo, jsonOut, os.Stdout)
			return err
		},
	}
	cmd.Flags().BoolVar(&jsonOut, "json", false, "print JSON output")
	return cmd
}

// RunStatus collects and renders the one-screen health card.
func RunStatus(ctx context.Context, repo string, jsonOut bool, out io.Writer) (StatusInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if out == nil {
		out = os.Stdout
	}
	info := StatusInfo{Repo: filepath.Base(repo), Frameworks: []string{}}
	db, err := store.Open(filepath.Join(repo, ".cos", "index.db"))
	if err != nil {
		return info, err
	}
	defer db.Close()

	branch, err := currentBranchOrCreate(ctx, db)
	if err != nil {
		return info, err
	}
	info.Branch = branch.Name
	info.HeadSHA = branch.HeadSHA
	info.Files, _ = db.CountFiles(ctx, branch.ID)
	info.Symbols, _ = db.CountSymbols(ctx, branch.ID)
	info.Edges, _ = db.CountEdges(ctx, branch.ID)
	info.ADRs, _ = db.CountMemoryNotes(ctx, "adr")
	info.AvoidLessons, _ = db.CountMemoryNotes(ctx, "rejected")
	info.CommitIntents, _ = db.CountMemoryNotes(ctx, "commit_intent")
	convs, _ := db.ListConversations(ctx, 10000)
	info.Conversations = len(convs)
	info.Version = Version
	st := db.GetBranchSyncStatus(ctx, branch.ID)
	if st.IsSyncingOrBehind() {
		info.SyncStatus = "syncing / behind HEAD"
	} else {
		info.SyncStatus = "up to date"
	}
	info.WikiStale = len(wiki.StaleModules(repo, 0))
	if ws, err := db.GetWeeklyTokenSavings(ctx, 0); err == nil {
		info.WeeklyTokensSaved = ws.SavedTokens
		info.WeeklySavingsPct = ws.SavedPct
		info.WeeklyQueries = ws.Queries
	}

	info.Frameworks = parser.DetectFrameworks(repo)
	if info.Frameworks == nil {
		info.Frameworks = []string{}
	}

	cfg, err := config.Load(filepath.Join(repo, ".cos"))
	if err != nil {
		cfg = config.Default()
	}
	info.Provider = cfg.Provider
	info.Model = cfg.Model
	info.TokenBudget = cfg.TokenBudget
	info.OrchestratorMode = cfg.OrchestratorMode
	info.OrchestratorEffort = cfg.OrchestratorEffort
	envVar := apiKeyEnvForProvider(cfg.Provider)
	info.APIKeyStatus = "missing"
	if envVar == "" {
		info.APIKeyStatus = "none"
	} else if os.Getenv(envVar) != "" {
		info.APIKeyStatus = "set"
	}
	if info.APIKeyStatus != "set" {
		if ps, psErr := config.NewProviderStore(nil); psErr == nil {
			if profiles, lErr := ps.List(); lErr == nil {
				for _, p := range profiles {
					if sec, sErr := config.ResolveSecret(p, nil); sErr == nil && sec != "" {
						info.APIKeyStatus = "set"
						info.Provider = p.Provider
						if p.Model != "" {
							info.Model = p.Model
						}
						break
					}
				}
			}
		}
	}

	langs := summarizeLanguages(ctx, db, branch.ID)
	var latestUsed int
	if len(convs) > 0 {
		latestUsed = int(convs[0].TotalInTokens + convs[0].TotalOutTokens)
	}

	if _, err := git.Open(repo); err == nil {
		if files, err := git.ListChangedFiles(repo); err == nil {
			info.DirtyFiles = len(files)
		}
	}

	info.MCPConfigs = mcpserver.DetectInstalled(repo)
	if info.MCPConfigs == nil {
		info.MCPConfigs = []string{}
	}
	info.Skills = detectInstalledSkills()
	if info.Skills == nil {
		info.Skills = []string{}
	}
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		if _, err := os.Stat(filepath.Join(repo, name)); err == nil {
			info.RuleFiles = append(info.RuleFiles, name)
		}
	}
	if info.RuleFiles == nil {
		info.RuleFiles = []string{}
	}

	if jsonOut {
		b, err := json.MarshalIndent(info, "", "  ")
		if err != nil {
			return info, err
		}
		fmt.Fprintln(out, string(b))
		return info, nil
	}

	banner := ui.BannerInfo{
		Version: Version, Repo: info.Repo, Branch: info.Branch,
		Languages: langs, Files: info.Files,
		Provider: info.Provider, Model: info.Model, Budget: info.TokenBudget,
	}
	fmt.Fprintln(out, ui.RenderBanner(80, banner))
	fw := "none"
	if len(info.Frameworks) > 0 {
		fw = strings.Join(info.Frameworks, ", ")
	}
	wikiLabel := "current"
	if info.WikiStale > 0 {
		wikiLabel = fmt.Sprintf("%d stale module(s)", info.WikiStale)
	}
	skillsLabel := "none (run 'cos skill install --global')"
	if len(info.Skills) > 0 {
		skillsLabel = strings.Join(info.Skills, ", ")
	}
	savingsLabel := "no packed queries logged yet (last 7d)"
	if info.WeeklyTokensSaved > 0 {
		savingsLabel = fmt.Sprintf("~%d tokens saved (%.0f%% across %d queries, last 7d)", info.WeeklyTokensSaved, info.WeeklySavingsPct, info.WeeklyQueries)
	}
	rows := [][]string{
		{"Version", info.Version},
		{"Branch / HEAD", info.Branch + " / " + shortSHA(info.HeadSHA)},
		{"Sync", info.SyncStatus},
		{"Dirty files", fmt.Sprintf("%d", info.DirtyFiles)},
		{"Indexed", fmt.Sprintf("files=%d symbols=%d edges=%d", info.Files, info.Symbols, info.Edges)},
		{"Wiki", wikiLabel},
		{"Frameworks", fw},
		{"Memory", fmt.Sprintf("adrs=%d avoid=%d commit_intents=%d", info.ADRs, info.AvoidLessons, info.CommitIntents)},
		{"Conversations", fmt.Sprintf("%d", info.Conversations)},
		{"Savings", savingsLabel},
		{"AI", fmt.Sprintf("%s / %s · key %s", info.Provider, info.Model, ui.RenderBadge(strings.ToUpper(info.APIKeyStatus)))},
		{"Orchestrator", fmt.Sprintf("mode=%s · effort=%s", info.OrchestratorMode, info.OrchestratorEffort)},
		{"Token budget", fmt.Sprintf("%d", info.TokenBudget)},
		{"MCP configs", func() string { if len(info.MCPConfigs) == 0 { return "none" }; return strings.Join(info.MCPConfigs, ", ") }()},
		{"Skills", skillsLabel},
		{"Rule files", func() string { if len(info.RuleFiles) == 0 { return "none" }; return strings.Join(info.RuleFiles, ", ") }()},
	}
	fmt.Fprintln(out, ui.RenderTable([]string{"Field", "Value"}, rows, 80))
	fmt.Fprintln(out, ui.RenderTokenBar(latestUsed, info.TokenBudget, 80))
	fmt.Fprintln(out, "Updated:", time.Now().Format("2006-01-02 15:04"))
	return info, nil
}

func summarizeLanguages(ctx context.Context, db *store.DB, branchID string) string {
	rows, err := db.ListFileHashes(ctx, branchID)
	if err != nil || len(rows) == 0 {
		return "multi"
	}
	seen := map[string]int{}
	for _, r := range rows {
		if r.Language != "" {
			seen[r.Language]++
		}
	}
	var names []string
	for k := range seen {
		names = append(names, k)
	}
	if len(names) == 0 {
		return "multi"
	}
	// deterministic order by count desc, then name asc
	for i := 0; i < len(names); i++ {
		for j := i + 1; j < len(names); j++ {
			if seen[names[j]] > seen[names[i]] || (seen[names[j]] == seen[names[i]] && names[j] < names[i]) {
				names[i], names[j] = names[j], names[i]
			}
		}
	}
	if len(names) > 4 {
		names = names[:4]
	}
	return strings.Join(names, ", ")
}

func detectInstalledSkills() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	var out []string
	for _, k := range knownSkillRoots {
		cosPath := filepath.Join(home, k.root, "skills", "cos", "SKILL.md")
		webPath := filepath.Join(home, k.root, "skills", "cos-web", "SKILL.md")
		if _, err1 := os.Stat(cosPath); err1 == nil {
			if _, err2 := os.Stat(webPath); err2 == nil {
				out = append(out, k.label)
			}
		}
	}
	return out
}
