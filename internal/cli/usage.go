package cli

import (
	"context"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/pratapP3453S/contextos/internal/store"
)

// RunUsageStats builds a clean usage & stats report from local SQLite data.
// If extCLI is specified (allowlisted: claude, gemini, codex), it runs only that
// CLI's safe read-only version/status command with a 5s timeout (never scrapes tokens).
func RunUsageStats(ctx context.Context, repo, extCLI string) (string, error) {
	if extCLI = strings.ToLower(strings.TrimSpace(extCLI)); extCLI != "" {
		return runExternalCLIUsage(ctx, extCLI)
	}
	db, err := openDB(repo)
	if err != nil {
		return "", err
	}
	defer db.Close()

	branch, err := currentBranchOrCreate(ctx, db)
	if err != nil {
		return "", err
	}
	files, _ := db.CountFiles(ctx, branch.ID)
	syms, _ := db.CountSymbols(ctx, branch.ID)
	edges, _ := db.CountEdges(ctx, branch.ID)
	adrs, _ := db.CountMemoryNotes(ctx, "adr")
	wikiDocs, _ := db.CountMemoryNotes(ctx, "wiki_doc")
	intents, _ := db.CountMemoryNotes(ctx, "commit_intent")
	convs, _ := db.ListConversations(ctx, 1000)

	var totalIn, totalOut int64
	var localConvs int
	byModel := map[string][2]int64{}
	for _, c := range convs {
		if c.Provider == "local" || c.Model == "local" {
			localConvs++
			continue
		}
		totalIn += c.TotalInTokens
		totalOut += c.TotalOutTokens
		k := c.Model
		if k == "" {
			k = c.Provider
		}
		if k == "" {
			k = "unknown"
		}
		cur := byModel[k]
		cur[0] += c.TotalInTokens
		cur[1] += c.TotalOutTokens
		byModel[k] = cur
	}

	var sb strings.Builder
	sb.WriteString("ContextOS Usage & Stats\n")
	fmt.Fprintf(&sb, "  Branch:        %s\n", branch.Name)
	fmt.Fprintf(&sb, "  Indexed:       %d files · %d symbols · %d edges\n", files, syms, edges)
	fmt.Fprintf(&sb, "  Memory:        %d ADRs · %d intents · %d wiki docs\n", adrs, intents, wikiDocs)
	fmt.Fprintf(&sb, "  Conversations: %d (%d zero-token local)\n", len(convs), localConvs)
	fmt.Fprintf(&sb, "  API billed:    in=%d · out=%d · total=%d (exact provider counts)\n", totalIn, totalOut, totalIn+totalOut)
	if len(byModel) > 0 {
		sb.WriteString("  By model:\n")
		models := make([]string, 0, len(byModel))
		for m := range byModel {
			models = append(models, m)
		}
		sort.Strings(models)
		for _, m := range models {
			u := byModel[m]
			fmt.Fprintf(&sb, "    - %-24s in=%d out=%d\n", m, u[0], u[1])
		}
	}
	sb.WriteString("\nExternal CLIs installed (safe read-only check):\n")
	found := false
	for _, bin := range []string{"agy", "claude", "gemini", "codex", "cursor"} {
		if _, err := exec.LookPath(bin); err == nil {
			fmt.Fprintf(&sb, "  • %s (try /ext %s help)\n", bin, bin)
			found = true
		}
	}
	if !found {
		sb.WriteString("  (none detected on PATH)\n")
	}
	return strings.TrimRight(sb.String(), "\n"), nil
}

// runExternalCLIUsage delegates to the allowlisted RunExtCLI bridge.
func runExternalCLIUsage(ctx context.Context, name string) (string, error) {
	if _, ok := extCLIs[name]; ok {
		return RunExtCLI(ctx, []string{name, "version"})
	}
	if name == "gemini" {
		path, err := exec.LookPath("gemini")
		if err != nil {
			return "gemini CLI not found on PATH.", nil
		}
		tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		out, err := exec.CommandContext(tctx, path, "--version").CombinedOutput()
		if err != nil {
			return fmt.Sprintf("gemini check failed: %v", err), nil
		}
		return fmt.Sprintf("gemini (%s)\nNote: external CLIs manage their own private billing/quota.", strings.TrimSpace(string(out))), nil
	}
	return "", fmt.Errorf("unsupported CLI %q (supported: agy, claude, cursor, codex, gemini)", name)
}

// ensure store import stays explicit if extended later.
var _ = store.SchemaVersion
