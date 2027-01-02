package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/pratapP3453S/contextos/skills"
	"github.com/spf13/cobra"
)

type skillRoot struct {
	label string
	root  string // relative to $HOME; skills go in <root>/skills/
}

var knownSkillRoots = []skillRoot{
	{label: "Claude Code", root: ".claude"},
	{label: "Antigravity CLI (agy)", root: filepath.Join(".gemini", "antigravity-cli")},
	{label: "Antigravity Desktop", root: filepath.Join(".gemini", "antigravity")},
	{label: "Codex CLI", root: ".codex"},
	{label: "Cursor", root: ".cursor"},
}

func newSkillCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skill",
		Short: "Install ContextOS slash-command skills (/cos and /cos-web)",
	}
	cmd.AddCommand(newSkillInstallCmd())
	return cmd
}

func newSkillInstallCmd() *cobra.Command {
	var global bool
	var dir string
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Install /cos and /cos-web SKILL.md files into detected AI tool folders",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !global && dir == "" {
				global = true
			}
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			return runSkillInstall(home, dir, cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVar(&global, "global", false, "install into all detected user-level AI tool skill folders")
	cmd.Flags().StringVar(&dir, "dir", "", "install directly into a custom skills folder")
	return cmd
}

func detectedSkillTargets(home string) []struct{ label, dir string } {
	var targets []struct{ label, dir string }
	for _, k := range knownSkillRoots {
		rootPath := filepath.Join(home, k.root)
		if st, err := os.Stat(rootPath); err == nil && st.IsDir() {
			targets = append(targets, struct{ label, dir string }{k.label, filepath.Join(rootPath, "skills")})
		}
	}
	return targets
}

func missingSkillTargets(home string) []string {
	var labels []string
	for _, t := range detectedSkillTargets(home) {
		for _, name := range []string{"cos", "cos-web", "cos-orchestrator"} {
			if _, err := os.Stat(filepath.Join(t.dir, name, "SKILL.md")); err != nil {
				labels = append(labels, t.label)
				break
			}
		}
	}
	return labels
}

func runSkillInstall(home, customDir string, out io.Writer) error {
	var targets []struct {
		label string
		dir   string
	}
	if customDir != "" {
		abs, err := filepath.Abs(customDir)
		if err != nil {
			return err
		}
		targets = append(targets, struct{ label, dir string }{"custom", abs})
	} else {
		targets = detectedSkillTargets(home)
	}

	if len(targets) == 0 {
		fmt.Fprintln(out, "No supported AI tool folders detected (~/.claude, ~/.gemini/antigravity-cli, ~/.gemini/antigravity, ~/.codex, ~/.cursor).")
		fmt.Fprintln(out, "Pass a custom path instead: cos skill install --dir <path-to-skills-folder>")
		return nil
	}

	files := []struct {
		name string
		data []byte
	}{
		{name: "cos", data: skills.CosSkill},
		{name: "cos-web", data: skills.CosWebSkill},
		{name: "cos-orchestrator", data: skills.CosOrchestratorSkill},
	}

	for _, t := range targets {
		for _, f := range files {
			dst := filepath.Join(t.dir, f.name, "SKILL.md")
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(dst, f.data, 0o644); err != nil {
				return err
			}
			fmt.Fprintf(out, "Installed %s (%s)\n", dst, t.label)
		}
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Restart / reload your AI CLI or IDE to pick up /cos, /cos-web, and /cos-orchestrator.")
	return nil
}
