package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/pratapP3453S/contextos/internal/config"
)

func TestThemeAndLayout(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	if ShouldUseColor("auto") {
		t.Fatal("NO_COLOR should disable color")
	}
	if ShouldUseColor("plain") && IsTTY() {
		t.Fatal("plain theme should disable color")
	}
	if LayoutWidth(200) != 120 {
		t.Fatalf("LayoutWidth(200) = %d", LayoutWidth(200))
	}
	if LayoutWidth(0) != 80 {
		t.Fatalf("LayoutWidth(0) = %d", LayoutWidth(0))
	}
	if LayoutWidth(10) != 40 {
		t.Fatalf("LayoutWidth(10) = %d", LayoutWidth(10))
	}
	if Breakpoint(50) != "compact" || Breakpoint(90) != "normal" || Breakpoint(120) != "wide" {
		t.Fatal("breakpoint mismatch")
	}
	if RenderBadge("PASS") != "PASS" {
		t.Fatalf("plain badge = %q", RenderBadge("PASS"))
	}
}

func TestComponentsAndMarkdown(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	info := BannerInfo{Version: "0.1.0-dev", Repo: "contextos", Branch: "main", Languages: "go, ts", Files: 128, Provider: "gemini", Model: "gemini-2.5-flash", Budget: 8000}
	for _, w := range []int{50, 80, 120} {
		banner := RenderBanner(w, info)
		if banner == "" || len(strings.Split(banner, "\n")) < 3 {
			t.Fatalf("banner at width %d empty: %q", w, banner)
		}
		bar := RenderTokenBar(5200, 8000, w)
		if !strings.Contains(bar, "5,200 / 8,000 tokens") {
			t.Fatalf("token bar = %q", bar)
		}
		table := RenderTable([]string{"ID", "Title"}, [][]string{{"abc", "Some long title that needs truncation for a narrow terminal"}}, w)
		if table == "" {
			t.Fatalf("empty table at %d", w)
		}
		for _, line := range strings.Split(table, "\n") {
			if len([]rune(line)) > w+1 {
				t.Errorf("table line exceeds width %d: %q", w, line)
			}
		}
		md := RenderMarkdown("# Title\n\nSome **bold** text and a list:\n- one\n- two\n", w, true)
		if md == "" || !strings.Contains(md, "Title") {
			t.Fatalf("markdown render at %d failed: %q", w, md)
		}
		raw := RenderMarkdown("# plain", w, false)
		if raw != "# plain" {
			t.Fatalf("plain markdown fallback failed: %q", raw)
		}
	}
}

func TestSlashAndAtParsers(t *testing.T) {
	cmd, args, ok := ParseSlash("/budget 4000")
	if !ok || cmd != "budget" || len(args) != 1 || args[0] != "4000" {
		t.Fatalf("ParseSlash = %q %v %v", cmd, args, ok)
	}
	if _, _, ok := ParseSlash("hello"); ok {
		t.Fatal("plain text should not parse as slash")
	}
	start, prefix, ok := AtPrefix("check @auth")
	if !ok || start != 6 || prefix != "auth" {
		t.Fatalf("AtPrefix = %d %q %v", start, prefix, ok)
	}
	if _, _, ok := AtPrefix("mail@example.com"); ok {
		t.Fatal("email should not be an @ token")
	}
}

func press(s string) tea.KeyPressMsg {
	r := []rune(s)
	return tea.KeyPressMsg{Code: r[0], Text: s}
}

func typeString(model tea.Model, s string) tea.Model {
	for _, r := range s {
		model, _ = model.Update(press(string(r)))
	}
	return model
}

func TestShellSlashAndResize(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	asked := ""
	m := NewShellModel(ShellConfig{
		Banner: BannerInfo{Version: "0.1.0-dev", Repo: "demo", Branch: "main", Languages: "go", Files: 3, Provider: "mock", Model: "mock", Budget: 8000},
		Model:  "mock",
		Budget: 8000,
		OnAsk: func(ctx context.Context, query string, onChunk func(string)) (string, string, error) {
			asked = query
			onChunk("part one ")
			onChunk("part two")
			return "part one part two", "conv: c1", nil
		},
		OnCommand: func(ctx context.Context, command string, args []string) (string, error) {
			return "ran " + command, nil
		},
		Complete: func(prefix string) []string {
			if strings.HasPrefix("auth.Validate", prefix) {
				return []string{"auth.Validate"}
			}
			return nil
		},
	})

	// Resize
	var model tea.Model = m
	model, _ = model.Update(tea.WindowSizeMsg{Width: 50, Height: 20})
	model, _ = model.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	// /budget 4000 changes session budget.
	model = typeString(model, "/budget 4000")
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.cfg.Budget != 4000 {
		t.Fatalf("budget after /budget = %d, want 4000", m.cfg.Budget)
	}
	if m.state != "idle" {
		t.Fatalf("state after slash = %q", m.state)
	}

	// /help and /new
	model = typeString(model, "/help")
	_, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	model = typeString(model, "/new")
	_, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.ConvID == "" {
		t.Fatal("/new did not set a conversation ID")
	}

	// Backend slash command
	model = typeString(model, "/status")
	_, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	// @ autocomplete suggestion + Tab.
	model = typeString(model, "@auth")
	if len(m.suggestions) == 0 || m.suggestions[0] != "auth.Validate" {
		t.Fatalf("suggestions = %v", m.suggestions)
	}
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if !strings.Contains(m.input, "@auth.Validate") {
		t.Fatalf("tab did not insert suggestion: %q", m.input)
	}
	m.input = ""

	// Ask prompt via async command: drain chunk and done messages.
	model = typeString(model, "how does auth work")
	_, cmd := model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected async command")
	}
	// Drive commands until idle.
	for i := 0; i < 20 && m.state != "idle"; i++ {
		msg := cmd()
		switch mm := msg.(type) {
		case shellChunkMsg:
			model, cmd = model.Update(mm)
		case shellDoneMsg:
			model, cmd = model.Update(mm)
		case tea.BatchMsg:
			if len(mm) > 0 {
				cmd = mm[len(mm)-1]
				msg2 := cmd()
				if m2, ok := msg2.(tea.Msg); ok {
					model, cmd = model.Update(m2)
				}
			}
		default:
			if msg == nil {
				break
			}
			model, cmd = model.Update(msg)
		}
		if cmd == nil {
			break
		}
	}
	if asked != "how does auth work" {
		t.Fatalf("OnAsk not called with query, asked=%q state=%q", asked, m.state)
	}
	// Ctrl+C twice quits.
	model, _ = model.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	_, quitCmd := model.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if quitCmd == nil {
		t.Fatal("double ctrl+c should return quit command")
	}

	// View never panics at various widths.
	for _, w := range []int{50, 80, 120} {
		m.width = w
		v := m.View()
		if strings.TrimSpace(v.Content) == "" {
			t.Fatalf("empty view at %d", w)
		}
	}
	_ = fmt.Sprint()
}

// TestShellSlashPopupNavigation checks that typing "/" opens the command popup
// and filtering "/bl" selects "/blast".
func TestShellSlashPopupNavigation(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := NewShellModel(ShellConfig{
		Banner: BannerInfo{Version: "0.1.0-dev", Repo: "demo", Branch: "main", Languages: "go", Files: 3, Provider: "mock", Model: "mock", Budget: 8000},
		Model:  "mock",
		Budget: 8000,
	})
	var model tea.Model = m
	model = typeString(model, "/")
	if m.popupMode != "slash" {
		t.Fatalf("popupMode = %q, want slash", m.popupMode)
	}
	if len(m.cmdItems) == 0 {
		t.Fatal("no slash command items")
	}
	// filter
	model = typeString(model, "bl")
	// input now "/bl"
	if !strings.HasPrefix(m.input, "/bl") {
		t.Fatalf("input = %q", m.input)
	}
	if len(m.cmdItems) == 0 || m.cmdItems[0].name != "/blast" {
		t.Fatalf("cmdItems[0] = %v, want /blast", m.cmdItems)
	}
	// navigate down and back up
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	// Tab completes
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if !strings.HasPrefix(m.input, "/blast") {
		t.Fatalf("tab did not complete to /blast: %q", m.input)
	}
	// Enter on exact match submits (no panic)
	m.input = "/help"
	m.clearPopup()
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	_ = model
}

// TestShellHiddenPackedContext asserts raw packed context never reaches View()
// while the muted context pill does.
func TestShellHiddenPackedContext(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	secret := "SECRET_PACKED_CONTEXT_MARKER"
	m := NewShellModel(ShellConfig{
		Banner: BannerInfo{Version: "0.1.0-dev", Repo: "demo", Branch: "main", Languages: "go", Files: 3, Provider: "mock", Model: "mock", Budget: 8000},
		Model:  "mock",
		Budget: 8000,
		OnAsk: func(ctx context.Context, query string, onChunk func(string)) (string, string, error) {
			// packed context (secret) is intentionally NOT returned
			return "visible reply text", "context: 2 items · 100 tok · 50% saved", nil
		},
	})
	var model tea.Model = m
	model = typeString(model, "tell me about auth")
	_, cmd := model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected async command")
	}
	for i := 0; i < 20 && m.state != "idle"; i++ {
		msg := cmd()
		switch mm := msg.(type) {
		case shellChunkMsg:
			model, cmd = model.Update(mm)
		case shellDoneMsg:
			model, cmd = model.Update(mm)
		case tea.BatchMsg:
			if len(mm) > 0 {
				cmd = mm[len(mm)-1]
				msg2 := cmd()
				if m2, ok := msg2.(tea.Msg); ok {
					model, cmd = model.Update(m2)
				}
			}
		default:
			if msg == nil {
				break
			}
			model, cmd = model.Update(msg)
		}
		if cmd == nil {
			break
		}
	}
	v := m.View()
	if !strings.Contains(v.Content, "visible reply text") {
		t.Fatalf("reply missing from view: %q", v.Content)
	}
	if !strings.Contains(v.Content, "context: 2 items") {
		t.Fatalf("context pill missing from view: %q", v.Content)
	}
	if strings.Contains(v.Content, secret) {
		t.Fatalf("secret packed context leaked into view")
	}
}

// TestShellResizeReflow checks View() does not panic at 50/80/120 cols.
func TestShellResizeReflow(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := NewShellModel(ShellConfig{
		Banner: BannerInfo{Version: "0.1.0-dev", Repo: "demo", Branch: "main", Languages: "go", Files: 3, Provider: "mock", Model: "mock", Budget: 8000},
		Model:  "mock",
		Budget: 8000,
	})
	var model tea.Model = m
	for _, w := range []int{50, 80, 120} {
		model, _ = model.Update(tea.WindowSizeMsg{Width: w, Height: 24})
		v := m.View()
		if strings.TrimSpace(v.Content) == "" {
			t.Fatalf("empty view at %d", w)
		}
	}
}

// TestShellPatchReviewKeys checks a/r/d/esc handling in reviewing_patch state.
func TestShellPatchReviewKeys(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := NewShellModel(ShellConfig{
		Banner: BannerInfo{Version: "0.1.0-dev", Repo: "demo", Branch: "main", Languages: "go", Files: 3, Provider: "mock", Model: "mock", Budget: 8000},
		Model:  "mock",
		Budget: 8000,
		OnPatchReview: func(ctx context.Context, diff string) (string, string, bool, error) {
			return "PASS", "PASS\ndiff body", true, nil
		},
		OnPatch: func(apply bool) string {
			if apply {
				return "applied"
			}
			return "rejected"
		},
	})
	// Force into reviewing_patch state with a pending patch via startPatchReview
	m.startPatchReview("```diff\n--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-a\n+b\n```")
	if m.state != "reviewing_patch" {
		t.Fatalf("state = %q, want reviewing_patch", m.state)
	}
	// toggle diff
	var model tea.Model = m
	model, _ = model.Update(press("d"))
	if !m.showFullDiff {
		// toggled; either way no panic
	}
	// reject
	model, _ = model.Update(press("r"))
	if m.state != "idle" {
		t.Fatalf("state after r = %q", m.state)
	}
	// re-enter and apply: opens ConfirmModal (default focus Cancel).
	m.startPatchReview("```diff\n--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-a\n+b\n```")
	model, _ = model.Update(press("a"))
	if m.state != "confirm_modal" || m.confirmModal == nil || !m.confirmModal.FocusCancel {
		t.Fatalf("expected confirm_modal with cancel focused, state=%q", m.state)
	}
	// Cancel keeps reviewing_patch.
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.state != "reviewing_patch" {
		t.Fatalf("cancel should return to reviewing_patch, got %q", m.state)
	}
	// Confirm applies and returns to idle.
	model, _ = model.Update(press("a"))
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.state != "idle" {
		t.Fatalf("state after confirmed apply = %q", m.state)
	}
	// esc cancels
	m.startPatchReview("```diff\n--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-a\n+b\n```")
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.state != "idle" {
		t.Fatalf("state after esc = %q", m.state)
	}
}

// TestShellMcpMenuKeys checks 1/2/3/a/esc handling in mcp_menu state.
func TestShellMcpMenuKeys(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := NewShellModel(ShellConfig{
		Banner: BannerInfo{Version: "0.1.0-dev", Repo: "demo", Branch: "main", Languages: "go", Files: 3, Provider: "mock", Model: "mock", Budget: 8000},
		Model:  "mock",
		Budget: 8000,
		OnInstall: func(target string) (string, error) {
			return "installed " + target, nil
		},
		MCPInstalled: func() []string { return []string{"antigravity"} },
	})
	m.state = "mcp_menu"
	var model tea.Model = m
	for _, k := range []string{"1", "2", "3", "a"} {
		model, _ = model.Update(press(k))
		if m.state != "confirm_modal" {
			t.Fatalf("expected confirm_modal after %s, got %q", k, m.state)
		}
		model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyRight})
		model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.mcpMsg == "" {
			t.Fatalf("mcpMsg empty after confirmed %s", k)
		}
	}
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.state != "idle" {
		t.Fatalf("state after esc = %q", m.state)
	}
	// render menu no panic
	m.state = "mcp_menu"
	v := m.View()
	if strings.TrimSpace(v.Content) == "" {
		t.Fatal("empty view in mcp_menu")
	}
}

func TestAnchors(t *testing.T) {
	md := "# Auth Flow\nUse `ValidateToken` and `ParseJWT`.\n## Rate Limit\nSee `limiter`."
	got := ExtractAnchors(md)
	if len(got) < 4 {
		t.Fatalf("expected >=4 anchors, got %v", got)
	}
	if got[0] != "Auth Flow" {
		t.Fatalf("first anchor = %q, want Auth Flow", got[0])
	}
}

func TestProvidersView(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	ks := config.NewMemoryKeyring()
	ps := config.NewProviderStoreAtPath(filepath.Join(t.TempDir(), "providers.json"), ks)
	_ = ps.Add(config.ProviderProfile{Name: "work-gemini", Provider: "gemini", Model: "gemini-2.5-flash", KeySource: "keyring"}, "sk-secret-key-8a2f")
	_ = ps.Add(config.ProviderProfile{Name: "claude-plan", Provider: "anthropic", Model: "claude-sonnet-4-5", Roles: []string{"plan"}, KeySource: "keyring"}, "sk-ant-key-c41d")

	m := NewShellModel(ShellConfig{
		Banner:         BannerInfo{Repo: "demo", Branch: "main", Languages: "go", Files: 3},
		ProvidersStore: ps,
	})
	var model tea.Model = m
	model = typeString(model, "/ai-provider")
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.state != "providers" || len(m.profiles) != 2 {
		t.Fatalf("state=%q profiles=%d", m.state, len(m.profiles))
	}
	out := m.View().Content
	if !strings.Contains(out, "work-gemini") || strings.Contains(out, "sk-secret-key-8a2f") {
		t.Fatalf("providers view unexpected or leaked key:\n%s", out)
	}
	// Move down and set default.
	model, _ = model.Update(press("j"))
	model, _ = model.Update(press("d"))
	// Delete opens confirm modal with Cancel focused by default.
	model, _ = model.Update(press("x"))
	if m.state != "confirm_modal" || m.confirmModal == nil || !m.confirmModal.FocusCancel {
		t.Fatalf("expected confirm modal with cancel focused, state=%q", m.state)
	}
	// Switch focus to Confirm and press Enter.
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(m.profiles) != 1 {
		t.Fatalf("expected 1 profile after delete, got %d", len(m.profiles))
	}
	// Add via inline form with masked key input.
	model, _ = model.Update(press("a"))
	if m.state != "provider_form" || m.providerForm == nil {
		t.Fatalf("expected provider_form, got %q", m.state)
	}
	model = typeString(model, "openai-impl")
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyLeft}) // gemini -> openai
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyTab}) // model
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyTab}) // key source
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyTab}) // secret
	model = typeString(model, "sk-openai-test-9999")
	formOut := m.View().Content
	if strings.Contains(formOut, "sk-openai-test-9999") || !strings.Contains(formOut, "••••") {
		t.Fatalf("API key must be masked in form:\n%s", formOut)
	}
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.state != "providers" || len(m.profiles) != 2 {
		t.Fatalf("expected saved profile, state=%q count=%d msg=%q", m.state, len(m.profiles), m.providersMsg)
	}
	// Ping test callback.
	m.cfg.OnTestProvider = func(ctx context.Context, p config.ProviderProfile) (string, error) {
		return "OK (12ms)", nil
	}
	_, cmd := model.Update(press("t"))
	if cmd == nil {
		t.Fatal("expected test command")
	}
	model, _ = model.Update(cmd())
	if !strings.Contains(m.providersMsg, "OK (12ms)") {
		t.Fatalf("unexpected ping test msg: %q", m.providersMsg)
	}
}

func TestShellUTF8CleanAndWidthGuards(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := NewShellModel(ShellConfig{
		Banner:    BannerInfo{Repo: "demo", Branch: "main", Languages: "go", Files: 3},
		LocalOnly: true,
	})
	out := m.View().Content
	if strings.Contains(out, "Â·") || strings.Contains(out, "â ¯") || strings.Contains(out, "â”") {
		t.Fatalf("mojibake found in view:\n%s", out)
	}
	if !strings.Contains(out, "❯") || !strings.Contains(out, "·") {
		t.Fatalf("expected clean UTF-8 glyphs in view:\n%s", out)
	}

	// RenderBanner top/bottom lines must have identical visible width.
	b := RenderBanner(80, BannerInfo{Version: "0.1.0", Repo: "demo", Branch: "main", Languages: "go", Files: 3, Provider: "gemini", Model: "flash", Budget: 8000})
	blines := strings.Split(b, "\n")
	if len([]rune(blines[0])) != len([]rune(blines[len(blines)-1])) {
		t.Fatalf("banner border width mismatch: top=%d bottom=%d\n%s", len([]rune(blines[0])), len([]rune(blines[len(blines)-1])), b)
	}

	// LanesView at minimum wide width (115) must not overflow width.
	lm := NewLanesModel(
		LanePane{Title: "left-model", Content: "alpha\nbeta"},
		LanePane{Title: "right-model", Content: "alpha\ngamma"},
		"plain",
	)
	for _, w := range []int{115, 130} {
		for _, line := range strings.Split(lm.Render(w), "\n") {
			if len([]rune(line)) > w {
				t.Errorf("lanes line exceeds width %d (%d): %q", w, len([]rune(line)), line)
			}
		}
	}

	// Tree picker navigation skips connector lines.
	m.cfg.LoadGraph = func() []*GraphNode {
		return []*GraphNode{{
			ID: "root1", Title: "Root",
			Children: []*GraphNode{{ID: "child1", Title: "Child", Anchor: "a"}},
		}}
	}
	m.reloadTree()
	var model tea.Model = m
	m.state = "tree_picker"
	model, _ = model.Update(press("j"))
	if m.treeLines[m.treeSelected].ConvID != "child1" {
		t.Fatalf("expected selection to skip connector and land on child1, got %+v", m.treeLines[m.treeSelected])
	}
}

func TestHorizontalSplitAndDrafts(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := NewShellModel(ShellConfig{
		Banner: BannerInfo{Repo: "demo", Branch: "main", Languages: "go", Files: 3},
	})
	var model tea.Model = m
	m.transcript = append(m.transcript, "Main context message")
	model = typeString(model, "half typed")
	// Open sub-chat via Ctrl+].
	model, _ = model.Update(tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
	if len(m.parentStack) != 1 || m.input != "" {
		t.Fatalf("expected sub-chat with empty input, stack=%v input=%q", m.parentStack, m.input)
	}
	m.transcript = append(m.transcript, "Side chat reply")
	// Wide terminal (120 cols) renders side-by-side split with │ divider.
	m.width = 120
	wide := m.View().Content
	if !strings.Contains(wide, "│") || !strings.Contains(wide, "Main context message") {
		t.Fatalf("expected side-by-side split at 120 cols:\n%s", wide)
	}
	// Narrow terminals (80, 50 cols) render breadcrumb cleanly.
	for _, w := range []int{80, 50} {
		m.width = w
		narrow := m.View().Content
		if !strings.Contains(narrow, "alt+← back") {
			t.Fatalf("expected breadcrumb at %d cols:\n%s", w, narrow)
		}
	}
	// Return to Main via Alt+Left and verify draft preserved.
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt})
	if len(m.parentStack) != 0 || m.input != "half typed" {
		t.Fatalf("expected Main draft 'half typed', got stack=%v input=%q", m.parentStack, m.input)
	}
}

func TestChatGraph(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	subA1 := &GraphNode{ID: "01JQ7D", Title: "Cycle example in Go", Depth: 2, MsgCount: 2, Anchor: "cycle"}
	subA := &GraphNode{ID: "01JQ7B", Title: "What is TarjanSCC?", Depth: 1, MsgCount: 3, Anchor: "TarjanSCC", Children: []*GraphNode{subA1}}
	subB := &GraphNode{ID: "01JQ7C", Title: "Token bucket vs sliding window", Depth: 1, MsgCount: 1, Anchor: "Redis"}
	root := &GraphNode{ID: "01JQ7A", Title: "Add rate limiting to invoices", Depth: 0, MsgCount: 6, Children: []*GraphNode{subA, subB}}

	rendered := RenderGraphView([]*GraphNode{root}, 80, "plain")
	if !strings.Contains(rendered, `|\`) || !strings.Contains(rendered, "|/") {
		t.Fatalf("expected git-style connectors:\n%s", rendered)
	}

	// Narrow width truncation <= 50 runes.
	narrow := RenderGraphView([]*GraphNode{root}, 50, "plain")
	for _, line := range strings.Split(strings.TrimRight(narrow, "\n"), "\n") {
		if len([]rune(line)) > 50 {
			t.Errorf("graph line exceeds 50 cols (%d): %q", len([]rune(line)), line)
		}
	}

	// Cycle guard must terminate cleanly.
	a := &GraphNode{ID: "cyc-a", Title: "A"}
	b := &GraphNode{ID: "cyc-b", Title: "B"}
	a.Children = []*GraphNode{b}
	b.Children = []*GraphNode{a}
	lines := BuildChatGraphLines([]*GraphNode{a}, 80, "cyc-a")
	if len(lines) == 0 || len(lines) > 10 {
		t.Fatalf("cycle guard produced unexpected line count: %d", len(lines))
	}
}

func TestLanesView(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	left := LanePane{Title: "claude-plan", Content: "line one\nleft variant\nline three"}
	right := LanePane{Title: "openai-review", Content: "line one\nright variant\nline three"}
	lm := NewLanesModel(left, right, "plain")

	// Wide >= 115 cols shows 3 panes and connectors.
	wide := lm.Render(130)
	if !strings.Contains(wide, "Left · claude-plan") || !strings.Contains(wide, "Right · openai-review") || !strings.Contains(wide, "»") || !strings.Contains(wide, "«") {
		t.Fatalf("expected 3-pane connectors at 130 cols:\n%s", wide)
	}
	// Narrow < 115 cols shows tabbed fallback without overflow.
	for _, w := range []int{90, 55} {
		tabbed := lm.Render(w)
		if !strings.Contains(tabbed, "1 Left") || !strings.Contains(tabbed, "2 Result") {
			t.Fatalf("expected tabbed view at %d cols:\n%s", w, tabbed)
		}
	}

	// Hunk picking: 1=left, 2=right, x=skip, m=auto-merge.
	lm.Focused = 1
	lm.ApplyChoice("right")
	if !strings.Contains(lm.CenterContent(), "right variant") {
		t.Fatalf("expected right variant in center: %q", lm.CenterContent())
	}
	lm.ApplyChoice("left")
	if !strings.Contains(lm.CenterContent(), "left variant") {
		t.Fatalf("expected left variant in center: %q", lm.CenterContent())
	}
	lm.ApplyChoice("skip")
	if strings.Contains(lm.CenterContent(), "left variant") || strings.Contains(lm.CenterContent(), "right variant") {
		t.Fatalf("expected hunk skipped: %q", lm.CenterContent())
	}
	lm.ApplyChoice("auto")
	if !strings.Contains(lm.CenterContent(), "left variant") {
		t.Fatalf("expected auto-merge restored: %q", lm.CenterContent())
	}
}

func TestEngineDrawer(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	d := NewEngineDrawer()
	if d.Expanded {
		t.Fatal("drawer must start collapsed")
	}
	d.Active = true
	d.Emit(EngineEvent{Stage: "search", Status: "done", Label: "Reading AST", Detail: "internal/auth/jwt.go", ElapsedMs: 120})
	d.ReasoningSummary = "• Reuse existing Redis limiter"

	collapsed := d.Render(80, "plain")
	if !strings.Contains(collapsed, "Reading AST") || !strings.Contains(collapsed, "ctrl+o") {
		t.Fatalf("unexpected collapsed drawer: %q", collapsed)
	}
	if strings.Contains(collapsed, "Reasoning summary") {
		t.Fatalf("collapsed drawer should hide reasoning summary: %q", collapsed)
	}

	// Expand via Toggle / Ctrl+O.
	d.Toggle()
	for _, w := range []int{50, 80, 120} {
		exp := d.Render(w, "plain")
		if !strings.Contains(exp, "Engine Pipeline") || !strings.Contains(exp, "Redis limiter") {
			t.Fatalf("expanded drawer missing content at %d cols:\n%s", w, exp)
		}
	}

	// Cap ring buffer at 100 events.
	for i := 0; i < 250; i++ {
		d.Emit(EngineEvent{Stage: "scan", Status: "done", Label: fmt.Sprintf("evt-%d", i)})
	}
	if len(d.Events) > MaxDrawerEvents {
		t.Fatalf("event buffer exceeded cap: %d > %d", len(d.Events), MaxDrawerEvents)
	}
}

func TestInFlightEditAndAttachments(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	dir := t.TempDir()
	docPath := filepath.Join(dir, "spec.md")
	if err := os.WriteFile(docPath, []byte("# Spec\nRate limit 10/s\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := NewShellModel(ShellConfig{
		RepoRoot: dir,
		Banner:   BannerInfo{Repo: "demo", Branch: "main", Languages: "go", Files: 1},
		Theme:    "plain",
	})

	// Attach & detach via slash commands.
	m.input = "/attach " + docPath
	m.handleSlash(m.input)
	if len(m.attachments) != 1 || m.attachments[0].Name != "spec.md" {
		t.Fatalf("expected attached spec.md, got %+v", m.attachments)
	}
	if !strings.Contains(m.View().Content, "doc: spec.md") {
		t.Fatalf("expected attachment chip in view:\n%s", m.View().Content)
	}

	// Simulate an early in-flight cancel -> default replace mode with cached context reuse.
	cancelled := false
	m.lastTurn = &InFlightTurn{Query: "add rate limit", UserMsgID: "msg-1", Streamed: "Sure, ", Attachments: m.attachments}
	m.cancelAsk = func() { cancelled = true }
	m.streaming = "Sure, "
	m.state = "streaming"

	m.beginPromptEdit()
	if !cancelled {
		t.Fatal("expected cancelAsk to be called")
	}
	if m.editState == nil || m.editState.Mode != "replace" || m.input != "add rate limit" {
		t.Fatalf("expected replace edit mode restoring prompt, got state=%+v input=%q", m.editState, m.input)
	}
	meta := m.activeMeta()
	if !meta.ReuseContext || meta.ParentMsgID != "msg-1" || meta.AmendDraft != "" || len(meta.Attachments) != 1 {
		t.Fatalf("bad replace meta: %+v", meta)
	}

	// Toggle replace -> amend.
	m.input = m.editState.Toggle(m.input)
	if m.editState.Mode != "amend" || m.input != "" {
		t.Fatalf("expected amend mode with empty delta input, got mode=%q input=%q", m.editState.Mode, m.input)
	}
	meta2 := m.activeMeta()
	if meta2.AmendDraft == "" || !meta2.ReuseContext {
		t.Fatalf("expected delta AmendDraft set: %+v", meta2)
	}

	// Large streamed draft defaults directly to amend.
	longTurn := InFlightTurn{Query: "q", Streamed: strings.Repeat("x", AmendCharThreshold+10)}
	st := NewPromptEditState(longTurn)
	if st.Mode != "amend" {
		t.Fatalf("expected amend mode for long draft, got %q", st.Mode)
	}

	// Detach removes chip.
	m.handleSlash("/detach")
	if len(m.attachments) != 0 {
		t.Fatalf("expected 0 attachments after detach, got %d", len(m.attachments))
	}
}

func TestBracketedPasteIntoAPIKeyAndComposer(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := NewShellModel(ShellConfig{
		Banner: BannerInfo{Repo: "demo", Branch: "main", Languages: "go", Files: 1},
		Theme:  "plain",
	})
	var model tea.Model = m

	// Paste into main composer.
	model, _ = model.Update(tea.PasteMsg{Content: "explain apps/dms"})
	if m.input != "explain apps/dms" {
		t.Fatalf("composer paste failed: got %q", m.input)
	}

	// Paste into /ai-provider Secret API key field (strips CR/LF & whitespace).
	m.state = "provider_form"
	m.providerForm = newProviderForm(nil)
	m.providerForm.Field = 4
	m.providerForm.KeySource = "keyring"
	model, _ = model.Update(tea.PasteMsg{Content: "  sk-or-v1-abc123\r\n"})
	if m.providerForm.Secret != "sk-or-v1-abc123" {
		t.Fatalf("API key paste failed: got %q", m.providerForm.Secret)
	}

	// Paste into Settings edit buffer.
	m.state = "settings_modal"
	sm := NewSettingsModal(config.Default(), StatusBarInfo{Repo: "demo"}, nil, "auto")
	sm.Editing = true
	m.settingsModal = sm
	model, _ = model.Update(tea.PasteMsg{Content: "Pratap\r\n"})
	if m.settingsModal.EditBuf != "Pratap" {
		t.Fatalf("settings paste failed: got %q", m.settingsModal.EditBuf)
	}

	// Paste into Commit modal edit buffer.
	m.state = "commit_modal"
	cm := NewCommitModal(nil, "", "")
	cm.EditField = "message"
	m.commitModal = cm
	model, _ = model.Update(tea.PasteMsg{Content: "fix: paste support\n"})
	if m.commitModal.EditBuf != "fix: paste support" {
		t.Fatalf("commit paste failed: got %q", m.commitModal.EditBuf)
	}
}

func TestSyncActiveProviderStateLive(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	ks := config.NewMemoryKeyring()
	ps := config.NewProviderStoreAtPath(filepath.Join(t.TempDir(), "providers.json"), ks)
	m := NewShellModel(ShellConfig{
		Banner:         BannerInfo{Repo: "demo", Branch: "main", Languages: "go", Files: 1},
		Theme:          "plain",
		LocalOnly:      true,
		Provider:       "gemini",
		Model:          "gemini-2.5-flash",
		ProvidersStore: ps,
	})
	// Local mode must NOT display unconfigured default model name in composer.
	if strings.Contains(m.View().Content, "gemini-2.5-flash") {
		t.Fatalf("local mode leaked unconfigured default model:\n%s", m.View().Content)
	}
	// Adding openrouter switches live state immediately.
	if err := ps.Add(config.ProviderProfile{Name: "or-free", Provider: "openrouter", Model: "openrouter/free", KeySource: "keyring"}, "sk-or-123456"); err != nil {
		t.Fatal(err)
	}
	m.reloadProfiles()
	m.syncActiveProviderState()
	if m.cfg.LocalOnly || m.cfg.Provider != "openrouter" || m.cfg.Model != "openrouter/free" {
		t.Fatalf("expected live openrouter active, got local=%v prov=%q model=%q", m.cfg.LocalOnly, m.cfg.Provider, m.cfg.Model)
	}
	// Deleting the only profile flips straight back to LocalOnly.
	_ = ps.Delete("or-free")
	m.reloadProfiles()
	m.syncActiveProviderState()
	if !m.cfg.LocalOnly {
		t.Fatal("expected LocalOnly=true after deleting last provider")
	}
}
