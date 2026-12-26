package cli

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

type extCLISpec struct {
	Label    string
	Bin      string
	Commands map[string][]string
}

var extCLIs = map[string]extCLISpec{
	"agy": {
		Label: "Antigravity CLI",
		Bin:   "agy",
		Commands: map[string][]string{
			"version": {"--version"},
			"help":    {"--help"},
			"mcp":     {"mcp", "list"},
			"status":  {"status"},
			"doctor":  {"doctor"},
			"models":  {"models"},
			"usage":   {"usage"},
		},
	},
	"claude": {
		Label: "Claude Code",
		Bin:   "claude",
		Commands: map[string][]string{
			"version": {"--version"},
			"help":    {"--help"},
			"mcp":     {"mcp", "list"},
			"doctor":  {"doctor"},
		},
	},
	"cursor": {
		Label: "Cursor CLI",
		Bin:   "cursor",
		Commands: map[string][]string{
			"version": {"--version"},
			"help":    {"--help"},
			"status":  {"status"},
		},
	},
	"codex": {
		Label: "Codex CLI",
		Bin:   "codex",
		Commands: map[string][]string{
			"version": {"--version"},
			"help":    {"--help"},
			"mcp":     {"mcp", "list"},
			"status":  {"login", "status"},
		},
	},
}

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)

// RunExtCLI lists installed external CLIs or runs one strictly allowlisted
// read-only info command (no shell injection, 5s timeout, ANSI stripped).
func RunExtCLI(ctx context.Context, args []string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(args) == 0 {
		return listExtCLIs(), nil
	}
	cliName := strings.ToLower(strings.TrimSpace(args[0]))
	spec, ok := extCLIs[cliName]
	if !ok {
		return "", fmt.Errorf("unknown CLI %q (supported: agy, claude, cursor, codex)", cliName)
	}
	sub := "version"
	if len(args) >= 2 && strings.TrimSpace(args[1]) != "" {
		sub = strings.ToLower(strings.TrimSpace(args[1]))
	}
	cmdArgs, allowed := spec.Commands[sub]
	if !allowed {
		var names []string
		for k := range spec.Commands {
			names = append(names, k)
		}
		return "", fmt.Errorf("command %q is not allowlisted for %s (allowed: %s)", sub, cliName, strings.Join(names, ", "))
	}
	binPath, err := exec.LookPath(spec.Bin)
	if err != nil {
		return fmt.Sprintf("%s (`%s`) is not installed or not on PATH.", spec.Label, spec.Bin), nil
	}
	tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, runErr := exec.CommandContext(tctx, binPath, cmdArgs...).CombinedOutput()
	text := strings.TrimSpace(ansiRe.ReplaceAllString(string(out), ""))
	if len(text) > 4000 {
		text = text[:4000] + "\n… [truncated]"
	}
	if tctx.Err() == context.DeadlineExceeded {
		return fmt.Sprintf("%s `%s %s` timed out after 5s (may require an interactive terminal).", spec.Label, spec.Bin, strings.Join(cmdArgs, " ")), nil
	}
	if runErr != nil {
		if text != "" {
			return fmt.Sprintf("%s (`%s %s`) exited with note:\n%s\n\nTip: run `%s %s` directly if your version uses an interactive view.",
				spec.Label, spec.Bin, strings.Join(cmdArgs, " "), text, spec.Bin, strings.Join(cmdArgs, " ")), nil
		}
		return fmt.Sprintf("%s (`%s %s`) is not supported in this version. Run `%s --help` to see its commands.",
			spec.Label, spec.Bin, strings.Join(cmdArgs, " "), spec.Bin), nil
	}
	if text == "" {
		text = "(no output)"
	}
	return fmt.Sprintf("%s · `%s %s`\n%s", spec.Label, spec.Bin, strings.Join(cmdArgs, " "), text), nil
}

func listExtCLIs() string {
	var sb strings.Builder
	sb.WriteString("External CLIs (safe read-only bridge):\n")
	for _, name := range []string{"agy", "claude", "cursor", "codex"} {
		spec := extCLIs[name]
		status := "missing"
		if _, err := exec.LookPath(spec.Bin); err == nil {
			status = "installed"
		}
		var cmds []string
		for k := range spec.Commands {
			cmds = append(cmds, k)
		}
		fmt.Fprintf(&sb, "  • %-7s (%s) — %s\n", name, status, strings.Join(cmds, ", "))
	}
	sb.WriteString("\nRun: /ext <cli> <cmd>  (example: /ext claude mcp, /ext agy version)")
	return sb.String()
}
