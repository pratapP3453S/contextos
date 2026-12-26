package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pratapP3453S/contextos/internal/attach"
	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/llm"
	"github.com/pratapP3453S/contextos/internal/orchestrator"
	"github.com/pratapP3453S/contextos/internal/verify"
)

// AskMeta passes live session state into Ask/Local callbacks.
type AskMeta struct {
	ConversationID   string
	ParentConvID     string
	ParentMsgID      string
	AnchorExcerpt    string
	Model            string
	Budget           int
	Role             string
	OrchestratorMode string
	Attachments      []attach.Attachment
	AmendDraft       string
	ReuseContext     bool
	OnEvent          func(EngineEvent)
}

// AskResponse carries the optional reasoning summary and conversation ID back
// to the shell without leaking raw packed context into the transcript.
type AskResponse struct {
	ConversationID   string
	UserMessageID    string
	Answer           string
	ContextPill      string
	ReasoningSummary string
	Summary          string
}

// ShellConfig wires the interactive shell to backend functions.
type ShellConfig struct {
	RepoRoot string
	Banner   BannerInfo
	Theme    string
	Model          string
	Provider       string
	Budget         int
	SendGraceMs    int
	SettingsCfg    config.Config
	OnSaveSettings func(config.Config) error
	ListHistory     func() []HistorySummary
	LoadCommitDraft func() ([]CommitFileItem, string, string, error)
	ExecuteCommit   func(files []string, msg, intent string) (string, error)
	RuleFiles       func() []string
	// LocalOnly is true when no API key is configured (env var or keyring profile).
	LocalOnly      bool
	OnAsk          func(ctx context.Context, query string, onChunk func(string)) (answer, footer string, err error)
	OnAskMeta      func(ctx context.Context, query string, meta AskMeta, onChunk func(string)) (AskResponse, error)
	OnLocalAsk     func(ctx context.Context, query string) (brief, footer string, err error)
	OnLocalAskMeta func(ctx context.Context, query string, meta AskMeta) (AskResponse, error)
	OnCommand      func(ctx context.Context, command string, args []string) (string, error)
	Complete       func(prefix string) []string
	OnPatch        func(apply bool) string
	OnPatchApply   func(diff string, apply bool) string
	OnPatchReview  func(ctx context.Context, diff string) (summary string, full string, passed bool, err error)
	OnInstall      func(target string) (string, error)
	MCPInstalled   func() []string
	ProvidersStore *config.ProviderStore
	OnTestProvider func(ctx context.Context, profile config.ProviderProfile) (string, error)
	LoadGraph      func() []*GraphNode
	LoadConv       func(convID string) (transcript []string, reasoning string, events []EngineEvent, ok bool)
	CreateSubChat  func(parentConvID, anchor, title string) (string, error)
	DeleteConvTree func(convID string) error
	RunLanes       func(ctx context.Context, query string) (left, right LanePane, err error)
	VerifyCenter   func(ctx context.Context, content string) string
	ApplyCenter    func(ctx context.Context, content string) string
	CheckUpdate    func(ctx context.Context) (latestTag string, hasUpdate bool)
	OnUpdate       func(ctx context.Context) (string, error)
}

// slashCommand describes one entry in the "/" command popup.
type slashCommand struct {
	name    string
	usage   string
	desc    string
	hasArgs bool
}

var slashCommands = []slashCommand{
	{"/status", "", "Show repository and AI health", false},
	{"/stats", "", "Show ContextOS usage & token stats", false},
	{"/usage", "[agy|claude|cursor|codex]", "Show token usage (or external CLI)", true},
	{"/ext", "[cli] [cmd]", "Run safe read-only info cmd on agy/claude/cursor/codex", true},
	{"/clis", "", "List installed external AI CLIs", false},
	{"/context", "<query>", "Build a local context brief", true},
	{"/find", "<query>", "Search files, symbols and memory", true},
	{"/wiki", "[page]", "Read auto-synced .cos/wiki/ docs", true},
	{"/blast", "<target>", "Show blast radius", true},
	{"/why", "<target>", "Show commit and decision history", true},
	{"/verify", "<diff-file>", "Verify a unified diff file", true},
	{"/commit", "", "Open checkbox commit modal", false},
	{"/save-point", "", "Stage selected files & commit saved intents", false},
	{"/intent", "[note]", "View or add a pending session intent", true},
	{"/push", "", "Smart push", false},
	{"/history", "", "List conversations", false},
	{"/sync", "", "Re-index the repository", false},
	{"/mcp", "", "Connect MCP hosts", false},
	{"/ai-provider", "", "Manage AI provider keys & roles", false},
	{"/orchestrator", "[auto|off]", "Toggle role orchestrator", true},
	{"/branch", "[topic]", "Open a horizontal sub-chat", true},
	{"/open", "<n>", "Open child sub-chat #n", true},
	{"/back", "", "Return to parent chat", false},
	{"/main", "", "Jump back to main chat", false},
	{"/threads", "", "Open conversation tree picker", false},
	{"/graph", "", "Show chat branch graph", false},
	{"/lanes", "<query>", "Open 3-pane parallel lane view", true},
	{"/details", "", "Toggle live engine drawer (Ctrl+O)", false},
	{"/paste", "", "Paste image/file/text from clipboard", false},
	{"/attach", "<path>", "Attach an image, PDF, DOCX, or code file", true},
	{"/detach", "[n]", "Remove last (or #n) attachment", true},
	{"/clear-attachments", "", "Remove all staged attachments", false},
	{"/setup", "", "Configure provider and model", false},
	{"/setting", "", "Open full settings modal", false},
	{"/settings", "", "Open full settings modal", false},
	{"/gitignore", "", "Add local .cos files to .gitignore", false},
	{"/update", "", "Check & install the latest ContextOS release", false},
	{"/doctor", "", "Check environment", false},
	{"/model", "<name>", "Set model", true},
	{"/budget", "<num>", "Set token budget", true},
	{"/new", "", "Start a new conversation", false},
	{"/clear", "", "Clear screen back to welcome view", false},
	{"/help", "", "Show commands", false},
	{"/exit", "", "Quit ContextOS", false},
}

// ShellModel is the Bubble Tea v2 model for the interactive `cos` shell.
type ShellModel struct {
	cfg              ShellConfig
	width            int
	height           int
	input            string
	transcript       []string
	streaming        string
	state            string // idle | thinking | streaming | reviewing_patch | mcp_menu | providers | provider_form | tree_picker | graph_view | lanes_view | confirm_modal
	spinner          spinner.Model
	startTime        time.Time
	suggestions      []string
	chunkCh          chan string
	eventCh          chan EngineEvent
	doneCh           chan shellOutcome
	cancelAsk        context.CancelFunc
	lastCtrlC        time.Time
	pendingPatch     string
	patchSummary     string
	patchFull        string
	patchPassed      bool
	showFullDiff     bool
	quit             bool
	ConvID           string
	vp               viewport.Model
	cmdItems         []slashCommand
	popupMode        string // "", "slash", "at"
	popupSelected    int
	mcpMsg           string
	drawer           *EngineDrawer
	paneStates       map[string]PaneState
	convTranscripts  map[string][]string
	convTitles       map[string]string
	convChildren     map[string][]string
	parentStack      []string
	activeAnchor     string
	orchestratorMode string // auto | off
	profiles         []config.ProviderProfile
	selectedProvider int
	providersMsg     string
	providerForm     *ProviderFormState
	confirmModal     *ConfirmModal
	confirmAction    func()
	confirmCancelTo  string
	choiceModal      *ChoiceModal
	choiceAction     func([]string)
	choiceCancelTo   string
	lanes            *LanesModel
	treeNodes        []*GraphNode
	treeLines        []GraphLine
	treeSelected     int
	attachments      []attach.Attachment
	lastTurn         *InFlightTurn
	editState        *PromptEditState
	settingsModal    *SettingsModal
	commitModal      *CommitModal
	graceQuery       string
	graceStart       time.Time
	graceDuration    time.Duration
	lastUsedTok      int
	lastSavedPct     float64
	updateTag        string
	updating         bool
	cursorVisible    bool
	promptHistory    []string
	promptHistIdx    int
	promptHistDraft  string
}

type sendGraceTickMsg struct{}
type cursorBlinkTickMsg struct{}
type shellUpdateCheckMsg struct {
	latest    string
	hasUpdate bool
}
type shellUpdateDoneMsg struct {
	msg string
	err error
}

type shellOutcome struct {
	convID           string
	userMsgID        string
	answer           string
	footer           string
	summary          string
	reasoningSummary string
	err              error
}

type shellChunkMsg string
type shellEventMsg EngineEvent
type shellDoneMsg shellOutcome
type shellProviderTestMsg struct {
	name string
	msg  string
}

// ParseSlash splits "/cmd args" into command and args.
func ParseSlash(input string) (cmd string, args []string, ok bool) {
	t := strings.TrimSpace(input)
	if !strings.HasPrefix(t, "/") {
		return "", nil, false
	}
	fields := strings.Fields(strings.TrimPrefix(t, "/"))
	if len(fields) == 0 {
		return "", nil, false
	}
	return strings.ToLower(fields[0]), fields[1:], true
}

// AtPrefix returns the @token prefix at the end of input, if any.
func AtPrefix(input string) (start int, prefix string, ok bool) {
	i := strings.LastIndex(input, "@")
	if i < 0 {
		return 0, "", false
	}
	if i > 0 && input[i-1] != ' ' && input[i-1] != '\t' && input[i-1] != '\n' {
		return 0, "", false
	}
	rest := input[i+1:]
	if strings.ContainsAny(rest, " \t\n") {
		return 0, "", false
	}
	return i, rest, true
}

// NewShellModel creates a shell model with defaults.
func NewShellModel(cfg ShellConfig) *ShellModel {
	if cfg.Theme == "" {
		cfg.Theme = "auto"
	}
	sp := spinner.New(spinner.WithSpinner(spinner.Dot))
	vp := viewport.New(viewport.WithWidth(80), viewport.WithHeight(12))
	vp.FillHeight = false
	return &ShellModel{
		cfg:              cfg,
		width:            80,
		height:           24,
		state:            "idle",
		spinner:          sp,
		vp:               vp,
		ConvID:           "main",
		drawer:           NewEngineDrawer(),
		paneStates:       map[string]PaneState{},
		convTranscripts:  map[string][]string{},
		convTitles:       map[string]string{"main": "Main"},
		convChildren:     map[string][]string{},
		orchestratorMode: "auto",
		cursorVisible:    true,
		promptHistIdx:    -1,
	}
}

// Init starts the spinner tick, cursor blink tick, and a silent background release check.
func (m *ShellModel) Init() tea.Cmd {
	cmds := []tea.Cmd{
		m.spinner.Tick,
		tea.Tick(530*time.Millisecond, func(time.Time) tea.Msg { return cursorBlinkTickMsg{} }),
	}
	if m.cfg.CheckUpdate != nil {
		fn := m.cfg.CheckUpdate
		cmds = append(cmds, func() tea.Msg {
			tag, ok := fn(context.Background())
			return shellUpdateCheckMsg{latest: tag, hasUpdate: ok}
		})
	}
	return tea.Batch(cmds...)
}

// Update handles terminal, spinner, async stream/event and key messages.
func (m *ShellModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.refreshViewport(false)
		return m, nil
	case cursorBlinkTickMsg:
		m.cursorVisible = !m.cursorVisible
		return m, tea.Tick(530*time.Millisecond, func(time.Time) tea.Msg { return cursorBlinkTickMsg{} })
	case sendGraceTickMsg:
		if m.state != "send_grace" {
			return m, nil
		}
		if time.Since(m.graceStart) >= m.graceDuration {
			q := m.graceQuery
			m.graceQuery = ""
			m.state = "idle"
			return m, m.dispatchAI(q)
		}
		return m, tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return sendGraceTickMsg{} })
	case spinner.TickMsg:
		if m.state == "thinking" || m.state == "streaming" {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
		return m, nil
	case shellChunkMsg:
		m.state = "streaming"
		m.streaming += string(msg)
		if m.lastTurn != nil {
			m.lastTurn.Streamed = m.streaming
		}
		return m, m.waitAsyncCmd()
	case shellEventMsg:
		if m.drawer != nil {
			m.drawer.Emit(EngineEvent(msg))
		}
		return m, m.waitAsyncCmd()
	case shellUpdateCheckMsg:
		if msg.hasUpdate && msg.latest != "" {
			m.updateTag = msg.latest
		}
		return m, nil
	case shellUpdateDoneMsg:
		m.updating = false
		if msg.err != nil {
			m.transcript = append(m.transcript, "update error: "+msg.err.Error())
		} else {
			m.transcript = append(m.transcript, msg.msg)
			m.updateTag = ""
		}
		m.refreshViewport(true)
		return m, nil
	case shellProviderTestMsg:
		m.providersMsg = fmt.Sprintf("%s: %s", msg.name, msg.msg)
		return m, nil
	case shellDoneMsg:
		m.chunkCh = nil
		m.eventCh = nil
		m.doneCh = nil
		m.cancelAsk = nil
		m.streaming = ""
		m.state = "idle"
		elapsed := time.Since(m.startTime)
		if m.drawer != nil {
			m.drawer.Active = false
			if msg.summary != "" {
				m.drawer.Summary = msg.summary
			} else if msg.err == nil {
				m.drawer.Summary = fmt.Sprintf("Worked %.1fs", elapsed.Seconds())
			}
			if msg.reasoningSummary != "" {
				m.drawer.ReasoningSummary = msg.reasoningSummary
			}
		}
		if msg.userMsgID != "" && m.lastTurn != nil {
			m.lastTurn.UserMsgID = msg.userMsgID
		}
		if msg.convID != "" && (m.ConvID == "" || m.ConvID == "main" || strings.HasPrefix(m.ConvID, "new-")) {
			oldID := m.ConvID
			m.ConvID = msg.convID
			if t := m.convTitles[oldID]; t != "" && m.convTitles[msg.convID] == "" {
				m.convTitles[msg.convID] = t
			}
		}
		if msg.err != nil {
			if msg.err == context.Canceled {
				m.transcript = append(m.transcript, "(cancelled)")
			} else {
				m.transcript = append(m.transcript, "error: "+msg.err.Error())
			}
			m.refreshViewport(true)
			return m, nil
		}
		if strings.TrimSpace(msg.answer) == "" {
			model := m.cfg.Model
			if model == "" {
				model = "model"
			}
			m.appendAssistant(fmt.Sprintf("_No reply text returned by **`%s`** after %.1fs — free/reasoning models sometimes spend all tokens thinking or return empty content. Try asking again or switch model in `/ai-provider`._", model, elapsed.Seconds()), msg.footer)
			m.refreshViewport(true)
			return m, nil
		}
		m.appendAssistant(msg.answer, msg.footer)
		m.startPatchReview(msg.answer)
		m.refreshViewport(true)
		return m, nil
	case tea.PasteMsg:
		m.insertPastedText(msg.Content)
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

// appendAssistant renders the optional muted context pill and the Markdown reply.
// Raw packed prompt text is never added to the transcript.
func (m *ShellModel) appendAssistant(answer, footer string) {
	cw := m.mainContentWidth()
	if strings.TrimSpace(footer) != "" {
		m.parseContextStats(footer)
		m.transcript = append(m.transcript, RenderContextPill(footer, m.cfg.Theme, cw))
	}
	rendered := strings.TrimSpace(RenderMarkdown(answer, cw, ShouldUseColor(m.cfg.Theme)))
	if rendered != "" {
		m.transcript = append(m.transcript, rendered)
	}
}

func (m *ShellModel) parseContextStats(pill string) {
	for _, seg := range strings.Split(pill, "·") {
		s := strings.TrimSpace(seg)
		if strings.HasSuffix(s, " tok") {
			if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(s, " tok"))); err == nil {
				m.lastUsedTok = n
			}
		} else if strings.HasSuffix(s, "% saved") {
			num := strings.TrimSpace(strings.TrimSuffix(s, "% saved"))
			if f, err := strconv.ParseFloat(num, 64); err == nil {
				m.lastSavedPct = f
			}
		}
	}
}

func (m *ShellModel) appendUser(val string) {
	m.transcript = append(m.transcript, RenderUserCard(val, m.mainContentWidth(), m.cfg.Theme))
}

// startPatchReview enters inline patch review when the reply contains a diff.
func (m *ShellModel) startPatchReview(answer string) {
	diff := verify.ExtractDiffFromResponse(answer)
	if diff == "" {
		return
	}
	m.pendingPatch = diff
	m.showFullDiff = true
	m.patchPassed = true
	m.patchSummary = ""
	m.patchFull = ""
	if m.cfg.OnPatchReview != nil {
		short, full, passed, err := m.cfg.OnPatchReview(context.Background(), diff)
		if err != nil {
			m.patchSummary = "verify error: " + err.Error()
			m.patchFull = m.patchSummary
			m.patchPassed = false
		} else {
			m.patchSummary = short
			m.patchFull = full
			m.patchPassed = passed
		}
	} else {
		m.patchSummary = "In-memory verification is not wired in this shell."
		m.patchFull = m.patchSummary
	}
	m.state = "reviewing_patch"
}

func (m *ShellModel) openConfirm(title, message string, danger bool, cancelTo string, onConfirm func()) {
	cm := NewConfirmModal(title, message, danger)
	m.confirmModal = &cm
	m.confirmAction = onConfirm
	m.confirmCancelTo = cancelTo
	m.state = "confirm_modal"
}

func (m *ShellModel) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	text := msg.Key().Text

	// Global drawer toggle works in chat and overlay states (except while typing inside provider form).
	if key == "ctrl+o" && m.state != "provider_form" {
		if m.drawer != nil {
			m.drawer.Toggle()
		}
		m.refreshViewport(false)
		return m, nil
	}

	if m.state == "send_grace" {
		switch key {
		case "ctrl+e":
			m.input = m.graceQuery
			m.graceQuery = ""
			m.state = "idle"
			m.refreshViewport(false)
			return m, nil
		case "enter":
			q := m.graceQuery
			m.graceQuery = ""
			m.state = "idle"
			return m, m.dispatchAI(q)
		case "esc", "ctrl+c":
			m.graceQuery = ""
			m.state = "idle"
			m.transcript = append(m.transcript, "(cancelled before sending)")
			m.refreshViewport(true)
			return m, nil
		}
		return m, nil
	}

	if m.state == "commit_modal" && m.commitModal != nil {
		if key == "ctrl+v" && m.commitModal.EditField != "" {
			if txt := m.readClipboardText(); txt != "" {
				m.insertPastedText(txt)
			} else {
				m.commitModal.ErrMsg = "clipboard is empty or unavailable"
			}
			m.refreshViewport(false)
			return m, nil
		}
		switch m.commitModal.HandleKey(msg) {
		case "close":
			m.commitModal = nil
			m.state = "idle"
		case "confirm":
			files := m.commitModal.SelectedPaths()
			cMsg := m.commitModal.Message
			cIntent := m.commitModal.Intent
			m.openConfirm("Commit Changes", fmt.Sprintf("Stage and commit %d file(s)?\n%s", len(files), cMsg), false, "commit_modal", func() {
				if m.cfg.ExecuteCommit != nil {
					out, err := m.cfg.ExecuteCommit(files, cMsg, cIntent)
					if err != nil {
						m.transcript = append(m.transcript, "commit error: "+err.Error())
					} else {
						m.transcript = append(m.transcript, out)
					}
				} else {
					m.transcript = append(m.transcript, m.runCommand("commit", nil))
				}
				m.commitModal = nil
				m.state = "idle"
				m.refreshViewport(true)
			})
		}
		m.refreshViewport(false)
		return m, nil
	}

	if m.state == "settings_modal" && m.settingsModal != nil {
		if key == "ctrl+v" && m.settingsModal.Editing {
			if txt := m.readClipboardText(); txt != "" {
				m.insertPastedText(txt)
			} else {
				m.settingsModal.ErrMsg = "clipboard is empty or unavailable"
			}
			m.refreshViewport(false)
			return m, nil
		}
		action := m.settingsModal.HandleKey(msg)
		switch {
		case action == "close":
			m.settingsModal = nil
			m.state = "idle"
		case action == "save":
			nc := m.settingsModal.Cfg
			m.cfg.SettingsCfg = nc
			m.cfg.Theme = nc.Theme
			m.cfg.Budget = nc.TokenBudget
			m.cfg.SendGraceMs = nc.SendGraceMs
			if m.cfg.OnSaveSettings != nil {
				if err := m.cfg.OnSaveSettings(nc); err != nil {
					m.settingsModal.ErrMsg = err.Error()
				}
			}
		case action == "open_providers":
			m.reloadProfiles()
			m.providersMsg = ""
			m.state = "providers"
		case action == "orch_toggle":
			m.orchestratorMode = m.settingsModal.OrchMode
		case action == "orch_role_save":
			if m.cfg.ProvidersStore != nil {
				for _, p := range m.settingsModal.Profiles {
					if err := m.cfg.ProvidersStore.SetRoles(p.Name, p.Roles); err != nil {
						m.settingsModal.ErrMsg = err.Error()
						break
					}
				}
				m.reloadProfiles()
			}
		case strings.HasPrefix(action, "jump_chat:"):
			id := strings.TrimPrefix(action, "jump_chat:")
			m.settingsModal = nil
			m.state = "idle"
			m.switchConversation(id)
		case strings.HasPrefix(action, "delete_chat:"):
			id := strings.TrimPrefix(action, "delete_chat:")
			if m.cfg.DeleteConvTree != nil {
				m.openConfirm("Delete Conversation", "Delete conversation "+id+" and linked sub-chats?", true, "settings_modal", func() {
					_ = m.cfg.DeleteConvTree(id)
					if m.settingsModal != nil && m.cfg.ListHistory != nil {
						m.settingsModal.History = m.cfg.ListHistory()
					}
				})
			}
		}
		m.refreshViewport(false)
		return m, nil
	}

	if m.state == "choice_modal" && m.choiceModal != nil {
		selected, done, cancelled := m.choiceModal.HandleKey(msg)
		if done {
			action := m.choiceAction
			back := m.choiceCancelTo
			if back == "" {
				back = "idle"
			}
			m.choiceModal = nil
			m.choiceAction = nil
			m.choiceCancelTo = ""
			m.state = back
			if !cancelled && action != nil {
				action(selected)
			}
		}
		m.refreshViewport(false)
		return m, nil
	}

	if m.state == "confirm_modal" && m.confirmModal != nil {
		confirmed, closed := m.confirmModal.HandleKey(msg)
		if closed {
			action := m.confirmAction
			back := m.confirmCancelTo
			if back == "" {
				back = "idle"
			}
			m.confirmModal = nil
			m.confirmAction = nil
			m.confirmCancelTo = ""
			m.state = back
			if confirmed && action != nil {
				action()
			}
		}
		m.refreshViewport(false)
		return m, nil
	}

	if m.state == "provider_form" && m.providerForm != nil {
		return m.handleProviderFormKey(msg)
	}

	if m.state == "providers" {
		return m.handleProvidersKey(msg)
	}

	if m.state == "idle" && m.popupMode == "" && (key == "pgup" || key == "pgdown") {
		if key == "pgup" {
			m.vp.ScrollUp(maxInt(m.vp.Height()/2, 3))
		} else {
			m.vp.ScrollDown(maxInt(m.vp.Height()/2, 3))
		}
		return m, nil
	}

	if m.state == "tree_picker" || m.state == "graph_view" {
		switch key {
		case "esc":
			m.state = "idle"
		case "up", "k":
			m.moveTreeSelection(-1)
		case "down", "j":
			m.moveTreeSelection(1)
		case "enter":
			if m.treeSelected >= 0 && m.treeSelected < len(m.treeLines) && m.treeLines[m.treeSelected].ConvID != "" {
				m.switchConversation(m.treeLines[m.treeSelected].ConvID)
			}
			m.state = "idle"
			m.refreshViewport(false)
			return m, nil
		case "x":
			if m.treeSelected >= 0 && m.treeSelected < len(m.treeLines) && m.treeLines[m.treeSelected].ConvID != "" && m.cfg.DeleteConvTree != nil {
				targetID := m.treeLines[m.treeSelected].ConvID
				m.openConfirm("Delete Branch", "Delete conversation "+targetID+" and linked sub-chats?", true, m.state, func() {
					_ = m.cfg.DeleteConvTree(targetID)
					m.reloadTree()
					m.state = "idle"
				})
			}
		}
		m.refreshViewport(false)
		return m, nil
	}

	if m.state == "lanes_view" && m.lanes != nil {
		switch key {
		case "esc":
			m.state = "idle"
		case "up", "k":
			if m.lanes.Focused > 0 {
				m.lanes.Focused--
			}
		case "down", "j":
			if m.lanes.Focused < len(m.lanes.Hunks)-1 {
				m.lanes.Focused++
			}
		case "1":
			if m.width < 115 {
				m.lanes.ActiveTab = 0
			} else {
				m.lanes.ApplyChoice("left")
			}
		case "2":
			if m.width < 115 {
				m.lanes.ActiveTab = 1
			} else {
				m.lanes.ApplyChoice("right")
			}
		case "3":
			if m.width < 115 {
				m.lanes.ActiveTab = 2
			}
		case "left":
			if m.lanes.ActiveTab > 0 {
				m.lanes.ActiveTab--
			}
		case "right":
			if m.lanes.ActiveTab < 2 {
				m.lanes.ActiveTab++
			}
		case "x":
			m.lanes.ApplyChoice("skip")
		case "m":
			m.lanes.ApplyChoice("auto")
		case "v":
			if m.cfg.VerifyCenter != nil {
				m.lanes.Verified = m.cfg.VerifyCenter(context.Background(), m.lanes.CenterContent())
			} else {
				m.lanes.Verified = "PASS"
			}
		case "a":
			conflicts := m.lanes.ConflictCount()
			msg := fmt.Sprintf("Apply merged result (%d conflict(s) remaining)?", conflicts)
			m.openConfirm("Apply Merged Result", msg, conflicts > 0, "lanes_view", func() {
				if m.cfg.ApplyCenter != nil {
					m.transcript = append(m.transcript, m.cfg.ApplyCenter(context.Background(), m.lanes.CenterContent()))
				} else {
					m.transcript = append(m.transcript, "Merged result selected.")
				}
				m.state = "idle"
			})
		}
		m.refreshViewport(false)
		return m, nil
	}

	if m.state == "reviewing_patch" {
		switch strings.ToLower(text) {
		case "a":
			if !m.patchPassed {
				m.transcript = append(m.transcript, "Patch failed verification; not applied.")
				m.pendingPatch = ""
				m.state = "idle"
				m.refreshViewport(true)
				return m, nil
			}
			diffCopy := m.pendingPatch
			m.openConfirm("Apply Patch", "Apply verified patch changes to disk?", false, "reviewing_patch", func() {
				if m.cfg.OnPatchApply != nil {
					m.transcript = append(m.transcript, m.cfg.OnPatchApply(diffCopy, true))
				} else if m.cfg.OnPatch != nil {
					m.transcript = append(m.transcript, m.cfg.OnPatch(true))
				} else {
					m.transcript = append(m.transcript, "Apply is not wired in this shell.")
				}
				m.pendingPatch = ""
				m.state = "idle"
				m.refreshViewport(true)
			})
			return m, nil
		case "r":
			if m.cfg.OnPatchApply != nil {
				m.transcript = append(m.transcript, m.cfg.OnPatchApply(m.pendingPatch, false))
			} else if m.cfg.OnPatch != nil {
				m.transcript = append(m.transcript, m.cfg.OnPatch(false))
			} else {
				m.transcript = append(m.transcript, "Patch rejected. Disk was not changed.")
			}
			m.pendingPatch = ""
			m.state = "idle"
			m.refreshViewport(true)
			return m, nil
		case "d":
			m.showFullDiff = !m.showFullDiff
		}
		if key == "esc" {
			m.pendingPatch = ""
			m.state = "idle"
		}
		m.refreshViewport(false)
		return m, nil
	}

	if m.state == "mcp_menu" {
		switch strings.ToLower(text) {
		case "1", "2", "3", "a":
			target := map[string]string{"1": "antigravity", "2": "claude", "3": "cursor", "a": "all"}[strings.ToLower(text)]
			m.openConfirm("Install MCP Config", "Merge ContextOS MCP server into "+target+" config?", false, "mcp_menu", func() {
				if m.cfg.OnInstall == nil {
					m.mcpMsg = "MCP install is not available in this shell."
				} else if out, err := m.cfg.OnInstall(target); err != nil {
					m.mcpMsg = "error: " + err.Error()
				} else {
					m.mcpMsg = strings.TrimSpace(out)
				}
			})
			return m, nil
		}
		if key == "esc" {
			m.state = "idle"
			m.mcpMsg = ""
		}
		m.refreshViewport(false)
		return m, nil
	}

	switch key {
	case "ctrl+c":
		if m.cancelAsk != nil {
			m.cancelAsk()
			m.cancelAsk = nil
			return m, nil
		}
		if time.Since(m.lastCtrlC) < 2*time.Second {
			m.quit = true
			return m, tea.Quit
		}
		m.lastCtrlC = time.Now()
		m.input = ""
		m.clearPopup()
		return m, nil
	case "ctrl+d":
		if m.cancelAsk != nil {
			m.cancelAsk()
		}
		m.quit = true
		return m, tea.Quit
	case "ctrl+]":
		m.openSubChat("side chat")
		m.refreshViewport(false)
		return m, nil
	case "alt+left":
		m.goBackChat()
		m.refreshViewport(false)
		return m, nil
	case "alt+right":
		m.openChildIndex(1)
		m.refreshViewport(false)
		return m, nil
	case "ctrl+g":
		m.goMainChat()
		m.refreshViewport(false)
		return m, nil
	case "ctrl+t":
		m.reloadTree()
		m.state = "tree_picker"
		m.refreshViewport(false)
		return m, nil
	case "ctrl+e":
		m.beginPromptEdit()
		m.refreshViewport(false)
		return m, nil
	case "alt+m":
		if m.editState != nil {
			m.input = m.editState.Toggle(m.input)
			m.clearPopup()
			m.refreshViewport(false)
		}
		return m, nil
	case "ctrl+v":
		m.pasteFromClipboard()
		m.refreshViewport(true)
		return m, nil
	case "esc":
		if m.cancelAsk != nil {
			m.cancelAsk()
			m.cancelAsk = nil
			return m, nil
		}
		if m.editState != nil {
			m.editState = nil
			m.input = ""
			m.clearPopup()
			m.refreshViewport(false)
			return m, nil
		}
		m.input = ""
		m.clearPopup()
		return m, nil
	case "pgup", "pgdown":
		m.vp, _ = m.vp.Update(msg)
		return m, nil
	case "up":
		if m.popupMode != "" {
			m.movePopup(-1)
			return m, nil
		}
		if len(m.promptHistory) > 0 {
			if m.promptHistIdx == -1 {
				m.promptHistDraft = m.input
				m.promptHistIdx = len(m.promptHistory) - 1
			} else if m.promptHistIdx > 0 {
				m.promptHistIdx--
			}
			m.input = m.promptHistory[m.promptHistIdx]
			return m, nil
		}
		m.vp, _ = m.vp.Update(msg)
		return m, nil
	case "down":
		if m.popupMode != "" {
			m.movePopup(1)
			return m, nil
		}
		if m.promptHistIdx >= 0 {
			if m.promptHistIdx < len(m.promptHistory)-1 {
				m.promptHistIdx++
				m.input = m.promptHistory[m.promptHistIdx]
			} else {
				m.promptHistIdx = -1
				m.input = m.promptHistDraft
				m.promptHistDraft = ""
			}
			return m, nil
		}
		m.vp, _ = m.vp.Update(msg)
		return m, nil
	case "tab":
		m.completePopup()
		return m, nil
	case "backspace":
		runes := []rune(m.input)
		if len(runes) > 0 {
			m.input = string(runes[:len(runes)-1])
		}
		m.updatePopup()
		return m, nil
	case "enter":
		if m.popupMode != "" {
			if done := m.acceptPopup(); done {
				return m, m.submit()
			}
			return m, nil
		}
		return m, m.submit()
	default:
		if text != "" {
			m.input += text
			m.updatePopup()
		}
		return m, nil
	}
}

func (m *ShellModel) handleProvidersKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch key {
	case "esc":
		m.state = "idle"
		m.providersMsg = ""
	case "up", "k":
		if m.selectedProvider > 0 {
			m.selectedProvider--
		}
	case "down", "j":
		if m.selectedProvider < len(m.profiles)-1 {
			m.selectedProvider++
		}
	case "a":
		if m.cfg.ProvidersStore == nil {
			m.providersMsg = "error: provider store is unavailable"
		} else {
			m.providerForm = newProviderForm(nil)
			m.state = "provider_form"
		}
	case "e":
		if m.cfg.ProvidersStore != nil && m.selectedProvider < len(m.profiles) {
			p := m.profiles[m.selectedProvider]
			m.providerForm = newProviderForm(&p)
			m.state = "provider_form"
		}
	case "r":
		if m.cfg.ProvidersStore != nil && m.selectedProvider < len(m.profiles) {
			p := m.profiles[m.selectedProvider]
			m.providerForm = newProviderForm(&p)
			m.providerForm.Field = 5
			m.state = "provider_form"
		}
	case "d":
		if m.cfg.ProvidersStore != nil && m.selectedProvider < len(m.profiles) {
			name := m.profiles[m.selectedProvider].Name
			if err := m.cfg.ProvidersStore.SetDefault(name); err != nil {
				m.providersMsg = "error: " + err.Error()
			} else {
				m.reloadProfiles()
				m.syncActiveProviderState()
				m.providersMsg = "Default set to " + name
			}
		}
	case "t":
		if m.selectedProvider < len(m.profiles) {
			prof := m.profiles[m.selectedProvider]
			m.providersMsg = "Testing " + prof.Name + "..."
			return m, m.testProviderCmd(prof)
		}
	case "x":
		if m.cfg.ProvidersStore != nil && m.selectedProvider < len(m.profiles) {
			name := m.profiles[m.selectedProvider].Name
			m.openConfirm("Delete Provider", "Remove "+name+" and its keyring secret?", true, "providers", func() {
				if err := m.cfg.ProvidersStore.Delete(name); err != nil {
					m.providersMsg = "error: " + err.Error()
				} else {
					m.reloadProfiles()
					m.syncActiveProviderState()
					m.providersMsg = "Deleted " + name
				}
			})
		}
	}
	return m, nil
}

func (m *ShellModel) testProviderCmd(prof config.ProviderProfile) tea.Cmd {
	fn := m.cfg.OnTestProvider
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if fn != nil {
			res, err := fn(ctx, prof)
			if err != nil {
				return shellProviderTestMsg{name: prof.Name, msg: "FAIL (" + err.Error() + ")"}
			}
			return shellProviderTestMsg{name: prof.Name, msg: res}
		}
		secret, err := config.ResolveSecret(prof, nil)
		if err != nil || strings.TrimSpace(secret) == "" {
			return shellProviderTestMsg{name: prof.Name, msg: "FAIL (key missing)"}
		}
		prov, err := llm.NewProviderFromProfile(prof, secret)
		if err != nil {
			return shellProviderTestMsg{name: prof.Name, msg: "FAIL (" + err.Error() + ")"}
		}
		start := time.Now()
		_, err = prov.Generate(ctx, llm.Request{
			Model:     prof.Model,
			Messages:  []llm.ChatMessage{{Role: "user", Content: "ping"}},
			MaxTokens: 32,
		})
		if err != nil {
			return shellProviderTestMsg{name: prof.Name, msg: "FAIL (" + err.Error() + ")"}
		}
		return shellProviderTestMsg{name: prof.Name, msg: fmt.Sprintf("OK (%dms)", time.Since(start).Milliseconds())}
	}
}

func (m *ShellModel) handleProviderFormKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.providerForm
	key := msg.String()
	text := msg.Key().Text
	f.ErrMsg = ""

	switch key {
	case "esc":
		m.providerForm = nil
		m.state = "providers"
		return m, nil
	case "up":
		f.Field = (f.Field + 5) % 6
		return m, nil
	case "down", "tab":
		f.Field = (f.Field + 1) % 6
		return m, nil
	case "left":
		if f.Field == 1 {
			f.cycleProvider(-1)
		} else if f.Field == 3 {
			if f.KeySource == "keyring" {
				f.KeySource = "env"
			} else {
				f.KeySource = "keyring"
			}
		}
		return m, nil
	case "right":
		if f.Field == 1 {
			f.cycleProvider(1)
		} else if f.Field == 3 {
			if f.KeySource == "keyring" {
				f.KeySource = "env"
			} else {
				f.KeySource = "keyring"
			}
		}
		return m, nil
	case "enter":
		if m.cfg.ProvidersStore == nil {
			f.ErrMsg = "provider store is unavailable"
			return m, nil
		}
		prof := config.ProviderProfile{
			Name:      strings.TrimSpace(f.Name),
			Provider:  f.Provider,
			Model:     strings.TrimSpace(f.Model),
			Roles:     f.roleList(),
			KeySource: f.KeySource,
			EnvVar:    strings.TrimSpace(f.EnvVar),
		}
		if prof.Model == "" {
			prof.Model = llm.DefaultModel(f.Provider)
		}
		var err error
		if f.EditingName == "" {
			err = m.cfg.ProvidersStore.Add(prof, strings.TrimSpace(f.Secret))
		} else {
			updateSecret := strings.TrimSpace(f.Secret) != ""
			err = m.cfg.ProvidersStore.Update(f.EditingName, prof, strings.TrimSpace(f.Secret), updateSecret)
		}
		if err != nil {
			msg := err.Error()
			if f.KeySource == "keyring" && strings.Contains(strings.ToLower(msg), "keyring") {
				msg += " (switch Key source to env)"
			}
			f.ErrMsg = msg
			return m, nil
		}
		m.reloadProfiles()
		m.syncActiveProviderState()
		m.providersMsg = "Saved " + prof.Name
		m.providerForm = nil
		m.state = "providers"
		return m, nil
	case "ctrl+v":
		if txt := m.readClipboardText(); txt != "" {
			m.insertPastedText(txt)
			return m, nil
		}
		f.ErrMsg = "clipboard is empty or unavailable"
		return m, nil
	case "backspace":
		switch f.Field {
		case 0:
			f.Name = dropLastRune(f.Name)
		case 2:
			f.Model = dropLastRune(f.Model)
		case 4:
			if f.KeySource == "keyring" {
				f.Secret = dropLastRune(f.Secret)
			} else {
				f.EnvVar = dropLastRune(f.EnvVar)
			}
		}
		return m, nil
	default:
		if f.Field == 5 && len(text) == 1 && text[0] >= '1' && text[0] <= '5' {
			idx := int(text[0] - '1')
			if idx >= 0 && idx < len(orchestrator.ValidRoles) {
				r := orchestrator.ValidRoles[idx]
				f.Roles[r] = !f.Roles[r]
			}
			return m, nil
		}
		if text != "" {
			switch f.Field {
			case 0:
				f.Name += text
			case 2:
				f.Model += text
			case 4:
				if f.KeySource == "keyring" {
					f.Secret += text
				} else {
					f.EnvVar += text
				}
			}
		}
		return m, nil
	}
}

func dropLastRune(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return string(r[:len(r)-1])
}

func (m *ShellModel) moveTreeSelection(delta int) {
	if len(m.treeLines) == 0 {
		return
	}
	idx := m.treeSelected
	for step := 0; step < len(m.treeLines); step++ {
		idx = (idx + delta + len(m.treeLines)) % len(m.treeLines)
		if m.treeLines[idx].ConvID != "" {
			m.treeSelected = idx
			return
		}
	}
}

// ----- Popup (slash commands and @ mentions) -----

func fuzzyMatch(name, q string) bool {
	if q == "" {
		return true
	}
	if strings.HasPrefix(name, q) || strings.Contains(name, q) {
		return true
	}
	qi := 0
	for i := 0; i < len(name) && qi < len(q); i++ {
		if name[i] == q[qi] {
			qi++
		}
	}
	return qi == len(q)
}

func (m *ShellModel) clearPopup() {
	m.suggestions = nil
	m.cmdItems = nil
	m.popupMode = ""
	m.popupSelected = 0
}

func (m *ShellModel) updatePopup() {
	m.suggestions = nil
	m.cmdItems = nil
	m.popupMode = ""
	m.popupSelected = 0
	if m.input == "" {
		return
	}
	if strings.HasPrefix(m.input, "/") && !strings.ContainsAny(m.input, " \t\n") {
		q := strings.ToLower(strings.TrimPrefix(m.input, "/"))
		var prefix, fuzzy []slashCommand
		for _, c := range slashCommands {
			name := strings.TrimPrefix(c.name, "/")
			switch {
			case q == "" || strings.HasPrefix(name, q):
				prefix = append(prefix, c)
			case fuzzyMatch(name, q):
				fuzzy = append(fuzzy, c)
			}
		}
		sort.SliceStable(prefix, func(i, j int) bool { return len(prefix[i].name) < len(prefix[j].name) })
		m.cmdItems = append(prefix, fuzzy...)
		if len(m.cmdItems) > 12 {
			m.cmdItems = m.cmdItems[:12]
		}
		if len(m.cmdItems) > 0 {
			m.popupMode = "slash"
		}
		return
	}
	if _, prefix, ok := AtPrefix(m.input); ok && m.cfg.Complete != nil {
		list := m.cfg.Complete(prefix)
		if len(list) > 5 {
			list = list[:5]
		}
		if len(list) > 0 {
			m.suggestions = list
			m.popupMode = "at"
		}
	}
}

func (m *ShellModel) popupLen() int {
	switch m.popupMode {
	case "slash":
		return len(m.cmdItems)
	case "at":
		return len(m.suggestions)
	}
	return 0
}

func (m *ShellModel) movePopup(delta int) {
	n := m.popupLen()
	if n == 0 {
		return
	}
	m.popupSelected = (m.popupSelected + delta + n) % n
}

func slashLabel(c slashCommand) string {
	if c.usage != "" {
		return c.name + " " + c.usage
	}
	return c.name
}

func (m *ShellModel) completePopup() {
	switch m.popupMode {
	case "slash":
		if len(m.cmdItems) == 0 {
			return
		}
		sel := m.cmdItems[m.popupSelected]
		if sel.hasArgs {
			m.input = sel.name + " "
		} else {
			m.input = sel.name
		}
		m.clearPopup()
	case "at":
		if len(m.suggestions) == 0 {
			return
		}
		sel := m.suggestions[m.popupSelected]
		if start, _, ok := AtPrefix(m.input); ok {
			m.input = m.input[:start] + "@" + sel + " "
		}
		m.clearPopup()
	}
}

func (m *ShellModel) acceptPopup() bool {
	switch m.popupMode {
	case "slash":
		if len(m.cmdItems) == 0 {
			return true
		}
		sel := m.cmdItems[m.popupSelected]
		if m.input == sel.name {
			if sel.hasArgs {
				m.input = sel.name + " "
				m.clearPopup()
				return false
			}
			m.clearPopup()
			return true
		}
		if sel.hasArgs {
			m.input = sel.name + " "
		} else {
			m.input = sel.name
		}
		m.clearPopup()
		return false
	case "at":
		m.completePopup()
		return false
	}
	return true
}

func (m *ShellModel) renderActivePopup() string {
	cw := m.mainContentWidth()
	switch m.popupMode {
	case "slash":
		return RenderSlashPopup("commands", m.cmdItems, m.popupSelected, cw, m.cfg.Theme)
	case "at":
		items := make([]string, 0, len(m.suggestions))
		for _, s := range m.suggestions {
			items = append(items, "@"+s)
		}
		return RenderPopup("files & symbols", items, m.popupSelected, cw, m.cfg.Theme)
	}
	return ""
}

// ----- Submit and routing -----

func (m *ShellModel) submit() tea.Cmd {
	val := strings.TrimSpace(m.input)
	m.input = ""
	m.clearPopup()
	if val == "" {
		return nil
	}
	if len(m.promptHistory) == 0 || m.promptHistory[len(m.promptHistory)-1] != val {
		m.promptHistory = append(m.promptHistory, val)
		if len(m.promptHistory) > 50 {
			m.promptHistory = m.promptHistory[len(m.promptHistory)-50:]
		}
	}
	m.promptHistIdx = -1
	m.promptHistDraft = ""
	if strings.HasPrefix(val, "/") {
		return m.handleSlash(val)
	}
	kind, arg := ClassifyInput(val)
	switch kind {
	case IntentGreeting:
		m.appendUser(val)
		m.appendAssistant(m.greetingReply(val), "")
		m.refreshViewport(true)
		return nil
	case IntentStatus:
		m.appendUser(val)
		m.transcript = append(m.transcript, m.runCommand("status", nil))
		m.refreshViewport(true)
		return nil
	case IntentFind:
		if arg == "" {
			m.transcript = append(m.transcript, "Usage: find <query>")
			m.refreshViewport(true)
			return nil
		}
		m.appendUser(val)
		m.transcript = append(m.transcript, m.runCommand("find", []string{arg}))
		m.refreshViewport(true)
		return nil
	case IntentBlast:
		if arg == "" {
			m.transcript = append(m.transcript, "Usage: blast <target>")
			m.refreshViewport(true)
			return nil
		}
		m.appendUser(val)
		m.transcript = append(m.transcript, m.runCommand("blast", []string{arg}))
		m.refreshViewport(true)
		return nil
	case IntentWhy:
		m.appendUser(val)
		if arg == "" {
			m.transcript = append(m.transcript, m.runCommand("why", nil))
		} else {
			m.transcript = append(m.transcript, m.runCommand("why", []string{arg}))
		}
		m.refreshViewport(true)
		return nil
	case IntentGitAction:
		fields := strings.Fields(val)
		action := strings.ToLower(fields[0])
		rest := strings.TrimSpace(val[len(fields[0]):])
		m.appendUser(val)
		if action == "mcp" {
			m.state = "mcp_menu"
			m.mcpMsg = ""
			m.refreshViewport(false)
			return nil
		}
		var args []string
		if rest != "" {
			args = []string{rest}
		}
		m.transcript = append(m.transcript, m.runCommand(action, args))
		m.refreshViewport(true)
		return nil
	default:
		m.appendUser(val)
		if m.cfg.LocalOnly && (m.cfg.OnLocalAskMeta != nil || m.cfg.OnLocalAsk != nil) {
			m.askLocal(val)
			m.refreshViewport(true)
			return nil
		}
		if m.cfg.OnAskMeta == nil && m.cfg.OnAsk == nil {
			if m.cfg.OnLocalAskMeta != nil || m.cfg.OnLocalAsk != nil {
				m.askLocal(val)
			} else {
				m.transcript = append(m.transcript, "(no provider configured) "+val)
			}
			m.refreshViewport(true)
			return nil
		}
		return m.askAI(val)
	}
}

func greetingText() string {
	return "Hi! I am ContextOS. Try 'explain project', 'status', 'where is <symbol>', 'who calls <symbol>', or 'why <file>'. Type / to see all commands."
}

func buildHelpGuide() string {
	type group struct {
		title string
		names []string
	}
	groups := []group{
		{"Explore & Wiki", []string{"/status", "/wiki", "/context", "/find", "/blast", "/why", "/verify", "/sync"}},
		{"Git & Memory", []string{"/commit", "/save-point", "/intent", "/push"}},
		{"AI, MCP & Orchestrator", []string{"/ai-provider", "/orchestrator", "/lanes", "/mcp", "/model", "/budget"}},
		{"Chats & Attachments", []string{"/branch", "/open", "/back", "/main", "/threads", "/graph", "/history", "/new", "/clear", "/paste", "/attach", "/detach", "/clear-attachments"}},
		{"System & External CLIs", []string{"/setting", "/settings", "/setup", "/gitignore", "/update", "/doctor", "/stats", "/usage", "/clis", "/ext", "/details", "/help", "/exit"}},
	}
	byName := map[string]slashCommand{}
	for _, c := range slashCommands {
		byName[c.name] = c
	}
	seen := map[string]bool{}
	var sb strings.Builder
	sb.WriteString("**ContextOS Command Guide**\n")
	sb.WriteString("Ask naturally (no `/` needed): `hii`, `explain project`, `what is this about`, `explain <module>`, `how to run`, `where is <symbol>`, `who calls <file>`, `recent commits`.\n")
	for _, g := range groups {
		sb.WriteString("\n**" + g.title + "**\n")
		for _, n := range g.names {
			if c, ok := byName[n]; ok {
				seen[n] = true
				fmt.Fprintf(&sb, "- `%s` — %s\n", slashLabel(c), c.desc)
			}
		}
	}
	// Guarantee no newly added command is ever omitted from /help.
	var extras []slashCommand
	for _, c := range slashCommands {
		if !seen[c.name] {
			extras = append(extras, c)
		}
	}
	if len(extras) > 0 {
		sb.WriteString("\n**Other**\n")
		for _, c := range extras {
			fmt.Fprintf(&sb, "- `%s` — %s\n", slashLabel(c), c.desc)
		}
	}
	sb.WriteString("\n**Shortcuts:** `ctrl+o` details · `pgup/pgdn` scroll · `ctrl+e` edit · `alt+m` replace/amend · `ctrl+v` paste · `ctrl+]` sub-chat · `alt+←/→` back/child · `ctrl+g` main · `ctrl+t` tree · `ctrl+c` (x2) quit")
	sb.WriteString("\n\n_Tip: run `/help <command>` for details on one command._")
	return sb.String()
}

func (m *ShellModel) greetingReply(val string) string {
	l := strings.ToLower(strings.Trim(strings.TrimSpace(val), "!.?"))
	repo := m.cfg.Banner.Repo
	if repo == "" {
		repo = "your project"
	}
	switch {
	case strings.Contains(l, "thank") || l == "thx" || l == "ty":
		return "Anytime! Ask me anything else about " + repo + " or press / for commands."
	case l == "bye" || l == "goodbye":
		return "See you! Press Ctrl+C twice (or type /exit) to close ContextOS."
	case strings.Contains(l, "how are you") || l == "how r u":
		return fmt.Sprintf("Doing great and ready on **%s** (%s · %d files indexed). What should we look at?", repo, m.cfg.Banner.Branch, m.cfg.Banner.Files)
	case strings.Contains(l, "who are you"):
		return "I'm **ContextOS (`cos`)** — your local-first project memory, code graph, and AI context CLI. Right now I can answer repo questions locally with zero tokens, or connect to your AI via `/ai-provider` or `/mcp`."
	case l == "ok" || l == "okay" || l == "cool" || l == "nice" || l == "great":
		return "Ready whenever you are — try `explain project`, `/wiki`, or type `/` for commands."
	case l == "help" || l == "commands" || strings.Contains(l, "what can you do") || l == "getting started" || l == "start":
		return fmt.Sprintf("**Ready on `%s`** (%s · %d files)\n\n- **Ask naturally:** `explain project`, `explain <module>`, `where is <symbol>`, `who calls <file>`, `recent commits`\n- **Browse docs & memory:** `/wiki`, `/status`, `/why <file>`, `/blast <target>`\n- **Add AI power:** `/ai-provider` (API keys) or `/mcp` (Antigravity / Claude / Cursor)\n- **See everything:** `/help` · Press `ctrl+o` to inspect packed details · `PgUp`/`PgDn` to scroll",
			repo, m.cfg.Banner.Branch, m.cfg.Banner.Files)
	default:
		return fmt.Sprintf("Hey! I'm ready on **%s** (%s · %d files).\n\nTry **`explain project`**, **`where is <symbol>`**, **`/wiki`**, or type **`/`** to browse commands. (Mode: %s)",
			repo, m.cfg.Banner.Branch, m.cfg.Banner.Files, m.modeText())
	}
}

func (m *ShellModel) activeMeta() AskMeta {
	role := ""
	if len(m.parentStack) > 0 {
		role = orchestrator.RoleQuick
	}
	parentID := ""
	if len(m.parentStack) > 0 {
		parentID = m.parentStack[len(m.parentStack)-1]
	}
	meta := AskMeta{
		ConversationID:   m.ConvID,
		ParentConvID:     parentID,
		AnchorExcerpt:    m.activeAnchor,
		Model:            m.cfg.Model,
		Budget:           m.cfg.Budget,
		Role:             role,
		OrchestratorMode: m.orchestratorMode,
	}
	if len(m.attachments) > 0 {
		meta.Attachments = append([]attach.Attachment(nil), m.attachments...)
	}
	if m.editState != nil {
		meta.ParentMsgID = m.editState.ParentMsgID
		meta.ReuseContext = true
		if m.editState.Mode == "amend" {
			meta.AmendDraft = m.editState.PartialDraft
		}
	}
	return meta
}

func (m *ShellModel) beginPromptEdit() {
	if m.lastTurn == nil {
		m.transcript = append(m.transcript, "(no previous prompt to edit)")
		return
	}
	if m.cancelAsk != nil {
		m.lastTurn.Streamed = m.streaming
		m.cancelAsk()
		m.cancelAsk = nil
		m.chunkCh = nil
		m.eventCh = nil
		m.doneCh = nil
		m.streaming = ""
		m.state = "idle"
		if m.drawer != nil {
			m.drawer.Active = false
			m.drawer.Summary = "Cancelled to edit prompt"
		}
	}
	m.editState = NewPromptEditState(*m.lastTurn)
	if len(m.lastTurn.Attachments) > 0 {
		m.attachments = append([]attach.Attachment(nil), m.lastTurn.Attachments...)
	}
	if m.editState.Mode == "replace" {
		m.input = m.editState.OriginalQuery
	} else {
		m.input = ""
	}
	m.clearPopup()
}

func (m *ShellModel) readClipboardText() string {
	cacheDir := filepath.Join(m.cfg.RepoRoot, ".cos", "cache", "attachments")
	if m.cfg.RepoRoot == "" {
		cacheDir = filepath.Join(".cos", "cache", "attachments")
	}
	res, err := attach.ReadClipboard(cacheDir)
	if err != nil {
		return ""
	}
	return res.Text
}

// insertPastedText routes bracketed paste (Ctrl+V / Ctrl+Shift+V / Right-Click
// paste / Shift+Insert) into whichever input field is currently active.
// Single-line fields strip CR/LF so pasted API keys never pick up stray newlines.
func (m *ShellModel) insertPastedText(raw string) {
	if raw == "" {
		return
	}
	singleLine := strings.ReplaceAll(strings.ReplaceAll(raw, "\r", ""), "\n", "")
	switch {
	case m.state == "provider_form" && m.providerForm != nil:
		f := m.providerForm
		val := strings.TrimSpace(singleLine)
		switch f.Field {
		case 0:
			f.Name += val
		case 2:
			f.Model += val
		case 4:
			if f.KeySource == "keyring" {
				f.Secret += val
			} else {
				f.EnvVar += val
			}
		}
	case m.state == "settings_modal" && m.settingsModal != nil && m.settingsModal.Editing:
		m.settingsModal.EditBuf += singleLine
	case m.state == "commit_modal" && m.commitModal != nil && m.commitModal.EditField != "":
		m.commitModal.EditBuf += singleLine
	case m.state == "idle":
		m.input += strings.ReplaceAll(raw, "\r\n", "\n")
		m.updatePopup()
	}
}

func (m *ShellModel) pasteFromClipboard() {
	cacheDir := filepath.Join(m.cfg.RepoRoot, ".cos", "cache", "attachments")
	if m.cfg.RepoRoot == "" {
		cacheDir = filepath.Join(".cos", "cache", "attachments")
	}
	res, err := attach.ReadClipboard(cacheDir)
	if err != nil {
		m.transcript = append(m.transcript, "clipboard: "+err.Error())
		return
	}
	if len(res.Attachments) > 0 {
		m.attachments = append(m.attachments, res.Attachments...)
		m.transcript = append(m.transcript, "attached: "+attach.FormatChips(res.Attachments))
		return
	}
	if res.Text != "" {
		m.input += strings.ReplaceAll(res.Text, "\r\n", "\n")
		m.updatePopup()
		return
	}
	m.transcript = append(m.transcript, "(clipboard is empty)")
}

func (m *ShellModel) attachFile(path string) {
	a, err := attach.FromPath(path)
	if err != nil {
		m.transcript = append(m.transcript, "attach error: "+err.Error())
		return
	}
	m.attachments = append(m.attachments, a)
	m.transcript = append(m.transcript, "attached: "+a.Chip())
}

func (m *ShellModel) askLocal(query string) {
	meta := m.activeMeta()
	if m.drawer != nil {
		m.drawer.Reset()
		meta.OnEvent = func(e EngineEvent) { m.drawer.Emit(e) }
	}
	if m.cfg.OnLocalAskMeta != nil {
		resp, err := m.cfg.OnLocalAskMeta(context.Background(), query, meta)
		if m.drawer != nil {
			m.drawer.Active = false
			m.drawer.Summary = resp.Summary
			if resp.ReasoningSummary != "" {
				m.drawer.ReasoningSummary = resp.ReasoningSummary
			}
		}
		if err != nil {
			m.transcript = append(m.transcript, "error: "+err.Error())
			return
		}
		if resp.ConversationID != "" && (m.ConvID == "" || m.ConvID == "main" || strings.HasPrefix(m.ConvID, "new-")) {
			oldID := m.ConvID
			m.ConvID = resp.ConversationID
			if t := m.convTitles[oldID]; t != "" && m.convTitles[m.ConvID] == "" {
				m.convTitles[m.ConvID] = t
			}
		}
		m.appendAssistant(resp.Answer, resp.ContextPill)
		return
	}
	brief, footer, err := m.cfg.OnLocalAsk(context.Background(), query)
	if m.drawer != nil {
		m.drawer.Active = false
		if footer != "" {
			m.drawer.Summary = footer
		}
	}
	if err != nil {
		m.transcript = append(m.transcript, "error: "+err.Error())
		return
	}
	m.appendAssistant(brief, footer)
}

func (m *ShellModel) askAI(query string) tea.Cmd {
	if m.cfg.SendGraceMs > 0 {
		m.graceQuery = query
		m.graceStart = time.Now()
		m.graceDuration = time.Duration(m.cfg.SendGraceMs) * time.Millisecond
		m.state = "send_grace"
		m.refreshViewport(true)
		return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return sendGraceTickMsg{} })
	}
	return m.dispatchAI(query)
}

func (m *ShellModel) dispatchAI(query string) tea.Cmd {
	ch := make(chan string, 64)
	evCh := make(chan EngineEvent, 64)
	done := make(chan shellOutcome, 1)
	ctx, cancel := context.WithCancel(context.Background())

	m.chunkCh = ch
	m.eventCh = evCh
	m.doneCh = done
	m.cancelAsk = cancel
	m.state = "thinking"
	m.startTime = time.Now()
	m.streaming = ""

	meta := m.activeMeta()
	m.lastTurn = &InFlightTurn{
		Query:       query,
		Attachments: append([]attach.Attachment(nil), m.attachments...),
	}
	m.editState = nil
	m.attachments = nil
	if m.drawer != nil {
		m.drawer.Reset()
		m.drawer.Emit(EngineEvent{Stage: "search", Status: "running", Label: "Searching index", Detail: query})
	}
	meta.OnEvent = func(e EngineEvent) {
		select {
		case evCh <- e:
		default:
		}
	}

	onAskMeta := m.cfg.OnAskMeta
	onAsk := m.cfg.OnAsk
	go func() {
		defer close(ch)
		defer close(evCh)
		if onAskMeta != nil {
			resp, err := onAskMeta(ctx, query, meta, func(c string) { ch <- c })
			done <- shellOutcome{
				convID:           resp.ConversationID,
				userMsgID:        resp.UserMessageID,
				answer:           resp.Answer,
				footer:           resp.ContextPill,
				summary:          resp.Summary,
				reasoningSummary: resp.ReasoningSummary,
				err:              err,
			}
			return
		}
		answer, footer, err := onAsk(ctx, query, func(c string) { ch <- c })
		done <- shellOutcome{answer: answer, footer: footer, err: err}
	}()
	m.refreshViewport(true)
	return tea.Batch(m.spinner.Tick, m.waitAsyncCmd())
}

func (m *ShellModel) runCommand(command string, args []string) string {
	if m.cfg.OnCommand == nil {
		return "Unknown command. Type /help."
	}
	out, err := m.cfg.OnCommand(context.Background(), command, args)
	if err != nil {
		return "error: " + err.Error()
	}
	out = strings.TrimSpace(out)
	if out == "" {
		out = "Done."
	}
	return out
}

func (m *ShellModel) waitAsyncCmd() tea.Cmd {
	ch := m.chunkCh
	evCh := m.eventCh
	done := m.doneCh
	if ch == nil && evCh == nil && done == nil {
		return nil
	}
	return func() tea.Msg {
		for {
			select {
			case e, ok := <-evCh:
				if ok {
					return shellEventMsg(e)
				}
				evCh = nil
			case c, ok := <-ch:
				if ok {
					return shellChunkMsg(c)
				}
				ch = nil
			default:
				if evCh == nil && ch == nil {
					if done == nil {
						return nil
					}
					return shellDoneMsg(<-done)
				}
				select {
				case e, ok := <-evCh:
					if ok {
						return shellEventMsg(e)
					}
					evCh = nil
				case c, ok := <-ch:
					if ok {
						return shellChunkMsg(c)
					}
					ch = nil
				}
			}
		}
	}
}

// ----- Slash commands -----

func (m *ShellModel) handleSlash(val string) tea.Cmd {
	cmd, args, ok := ParseSlash(val)
	if !ok {
		m.transcript = append(m.transcript, "Unknown command. Type /help.")
		m.refreshViewport(true)
		return nil
	}
	switch cmd {
	case "help":
		m.appendUser(val)
		if len(args) > 0 {
			target := "/" + strings.TrimPrefix(strings.ToLower(args[0]), "/")
			for _, c := range slashCommands {
				if c.name == target {
					m.appendAssistant(fmt.Sprintf("**`%s`** — %s", slashLabel(c), c.desc), "")
					m.refreshViewport(true)
					return nil
				}
			}
			m.appendAssistant(fmt.Sprintf("No command named `%s`. Type `/help` to list all commands.", target), "")
			m.refreshViewport(true)
			return nil
		}
		m.appendAssistant(buildHelpGuide(), "")
		m.refreshViewport(true)
		return nil
	case "new":
		m.saveCurrentPane()
		m.parentStack = nil
		m.activeAnchor = ""
		m.ConvID = fmt.Sprintf("new-%d", time.Now().UnixMilli())
		m.convTitles[m.ConvID] = "New chat"
		m.transcript = nil
		m.lastUsedTok = 0
		m.lastSavedPct = 0
		if m.drawer != nil {
			m.drawer.Reset()
			m.drawer.Active = false
		}
		m.refreshViewport(false)
		return nil
	case "clear":
		m.transcript = nil
		m.lastUsedTok = 0
		m.lastSavedPct = 0
		if m.drawer != nil {
			m.drawer.Reset()
			m.drawer.Active = false
		}
		m.refreshViewport(false)
		return nil
	case "setup":
		return m.handleSlash("/setting")
	case "budget":
		m.appendUser(val)
		if len(args) == 0 {
			m.appendAssistant(fmt.Sprintf("Token budget: **`%d`** tokens.\n\nChange with `/budget <number >= 500>` or in `/setting`.", m.cfg.Budget), "")
			m.refreshViewport(true)
			return nil
		}
		var n int
		if _, err := fmt.Sscanf(args[0], "%d", &n); err != nil || n < 500 {
			m.appendAssistant("Usage: `/budget <number >= 500>`", "")
			m.refreshViewport(true)
			return nil
		}
		m.cfg.Budget = n
		m.appendAssistant(fmt.Sprintf("Token budget set to **`%d`** tokens.", n), "")
		m.refreshViewport(true)
		return nil
	case "model":
		m.appendUser(val)
		if len(args) == 0 {
			if m.cfg.LocalOnly {
				m.appendAssistant("No AI model is active right now — ContextOS is running in **Local mode** (no API key configured).\n\n- **Add a free or paid key:** run `/ai-provider` (Gemini, OpenRouter, Groq, Claude, or OpenAI)\n- **Or use your editor AI (no key):** run `/mcp` to connect Antigravity, Claude Code, or Cursor", "")
			} else {
				m.appendAssistant(fmt.Sprintf("Active model: **`%s`** (%s)\n\nSwitch anytime with `/model <name>` or manage profiles in `/ai-provider`.", m.cfg.Model, m.cfg.Provider), "")
			}
			m.refreshViewport(true)
			return nil
		}
		m.cfg.Model = args[0]
		if m.cfg.LocalOnly {
			m.appendAssistant(fmt.Sprintf("Saved default model preference **`%s`**.\n\nNo API key is active yet — add one in `/ai-provider` (or set an env var) to start using this model.", args[0]), "")
		} else {
			m.appendAssistant(fmt.Sprintf("Active model switched to **`%s`**.", args[0]), "")
		}
		m.refreshViewport(true)
		return nil
	case "gitignore":
		opts := []PromptOption{
			{Label: ".cos/index.db*", Value: ".cos/index.db*", Description: "local rebuildable DB & private chats", Selected: true},
			{Label: ".cos/cache/", Value: ".cos/cache/", Description: "temp images, hashes & pending intents", Selected: true},
		}
		cm := NewChoiceModal("Update .gitignore", "Choose which local ContextOS paths to ignore (keeps .cos/memory/ tracked for your team):", opts, true)
		m.choiceModal = &cm
		m.choiceCancelTo = "idle"
		m.choiceAction = func(selected []string) {
			if len(selected) == 0 {
				m.appendAssistant("No `.gitignore` entries selected — nothing changed.", "")
				return
			}
			m.appendAssistant(m.runCommand("gitignore", selected), "")
		}
		m.state = "choice_modal"
		m.refreshViewport(false)
		return nil
	case "exit", "quit":
		if m.cancelAsk != nil {
			m.cancelAsk()
		}
		m.quit = true
		return tea.Quit
	case "mcp":
		m.state = "mcp_menu"
		m.mcpMsg = ""
		m.refreshViewport(false)
		return nil
	case "ai-provider":
		m.reloadProfiles()
		m.providersMsg = ""
		m.state = "providers"
		m.refreshViewport(false)
		return nil
	case "orchestrator":
		if len(args) > 0 {
			mode := strings.ToLower(args[0])
			if mode == "on" || mode == "auto" {
				m.orchestratorMode = "auto"
			} else if mode == "off" || mode == "single" {
				m.orchestratorMode = "off"
			}
		}
		m.reloadProfiles()
		var lines []string
		lines = append(lines, "**Orchestrator mode:** `"+m.orchestratorMode+"`")
		for _, r := range orchestrator.ValidRoles {
			if p, ok := orchestrator.PickProfile(m.profiles, r); ok {
				lines = append(lines, fmt.Sprintf("- **`%s`** → %s (`%s`)", r, p.Name, p.Model))
			} else {
				lines = append(lines, fmt.Sprintf("- **`%s`** → _(local / default)_", r))
			}
		}
		lines = append(lines, "", "_Toggle with `/orchestrator auto|off` or assign roles in `/setting → Orchestrator`._")
		m.appendUser(val)
		m.appendAssistant(strings.Join(lines, "\n"), "")
		m.refreshViewport(true)
		return nil
	case "branch":
		topic := "side chat"
		if len(args) > 0 {
			topic = strings.Join(args, " ")
		}
		m.openSubChat(topic)
		m.refreshViewport(false)
		return nil
	case "open":
		n := 1
		if len(args) > 0 {
			if v, err := strconv.Atoi(args[0]); err == nil && v >= 1 {
				n = v
			}
		}
		m.openChildIndex(n)
		m.refreshViewport(false)
		return nil
	case "back":
		m.goBackChat()
		m.refreshViewport(false)
		return nil
	case "main":
		m.goMainChat()
		m.refreshViewport(false)
		return nil
	case "threads", "history":
		m.reloadTree()
		m.state = "tree_picker"
		m.refreshViewport(false)
		return nil
	case "graph":
		m.reloadTree()
		m.state = "graph_view"
		m.refreshViewport(false)
		return nil
	case "lanes":
		q := strings.Join(args, " ")
		if q == "" {
			m.transcript = append(m.transcript, "Usage: /lanes <query>")
			m.refreshViewport(true)
			return nil
		}
		if m.cfg.RunLanes != nil {
			left, right, err := m.cfg.RunLanes(context.Background(), q)
			if err != nil {
				m.transcript = append(m.transcript, "error: "+err.Error())
				m.refreshViewport(true)
				return nil
			}
			m.lanes = NewLanesModel(left, right, m.cfg.Theme)
		} else {
			m.lanes = NewLanesModel(
				LanePane{Title: "left", Content: q},
				LanePane{Title: "right", Content: q},
				m.cfg.Theme,
			)
		}
		m.state = "lanes_view"
		m.refreshViewport(false)
		return nil
	case "commit", "save-point":
		if m.cfg.LoadCommitDraft != nil {
			files, defMsg, defIntent, err := m.cfg.LoadCommitDraft()
			if err != nil {
				m.transcript = append(m.transcript, "commit error: "+err.Error())
				m.refreshViewport(true)
				return nil
			}
			if len(files) == 0 {
				m.transcript = append(m.transcript, "Nothing to commit — working tree is clean.")
				m.refreshViewport(true)
				return nil
			}
			m.commitModal = NewCommitModal(files, defMsg, defIntent)
			m.state = "commit_modal"
			m.refreshViewport(false)
			return nil
		}
		m.transcript = append(m.transcript, m.runCommand("commit", args))
		m.refreshViewport(true)
		return nil
	case "setting", "settings":
		m.reloadProfiles()
		smCfg := m.cfg.SettingsCfg
		if smCfg.Provider == "" {
			smCfg = config.Default()
		}
		smCfg.Theme = m.cfg.Theme
		smCfg.TokenBudget = m.cfg.Budget
		smCfg.SendGraceMs = m.cfg.SendGraceMs
		sm := NewSettingsModal(smCfg, m.statusBarInfo(), m.profiles, m.orchestratorMode)
		if m.cfg.MCPInstalled != nil {
			sm.MCPHosts = m.cfg.MCPInstalled()
		}
		if m.cfg.RuleFiles != nil {
			sm.RuleFiles = m.cfg.RuleFiles()
		}
		if m.cfg.ListHistory != nil {
			sm.History = m.cfg.ListHistory()
		}
		m.settingsModal = sm
		m.state = "settings_modal"
		m.refreshViewport(false)
		return nil
	case "details":
		if m.drawer != nil {
			m.drawer.Toggle()
		}
		m.refreshViewport(false)
		return nil
	case "paste":
		m.pasteFromClipboard()
		m.refreshViewport(true)
		return nil
	case "attach":
		if len(args) == 0 {
			m.transcript = append(m.transcript, "Usage: /attach <file-path>")
			m.refreshViewport(true)
			return nil
		}
		m.attachFile(strings.Join(args, " "))
		m.refreshViewport(true)
		return nil
	case "detach":
		if len(m.attachments) == 0 {
			m.transcript = append(m.transcript, "No attachments to remove.")
			m.refreshViewport(true)
			return nil
		}
		idx := len(m.attachments) - 1
		if len(args) > 0 {
			if v, err := strconv.Atoi(args[0]); err == nil && v >= 1 && v <= len(m.attachments) {
				idx = v - 1
			}
		}
		removed := m.attachments[idx].Name
		m.attachments = append(m.attachments[:idx], m.attachments[idx+1:]...)
		m.transcript = append(m.transcript, "removed attachment: "+removed)
		m.refreshViewport(true)
		return nil
	case "clear-attachments":
		m.attachments = nil
		m.transcript = append(m.transcript, "Cleared all attachments.")
		m.refreshViewport(true)
		return nil
	case "update":
		if m.updating {
			m.transcript = append(m.transcript, "Update already running…")
			m.refreshViewport(true)
			return nil
		}
		if m.cfg.OnUpdate == nil {
			m.transcript = append(m.transcript, "Run `cos update` from your terminal to install the latest release.")
			m.refreshViewport(true)
			return nil
		}
		m.updating = true
		m.transcript = append(m.transcript, "Checking & downloading latest ContextOS release…")
		m.refreshViewport(true)
		fn := m.cfg.OnUpdate
		return func() tea.Msg {
			msg, err := fn(context.Background())
			return shellUpdateDoneMsg{msg: msg, err: err}
		}
	case "wiki":
		m.appendUser(val)
		ans := m.runCommand("wiki", args)
		m.appendAssistant(ans, "")
		m.refreshViewport(true)
		return nil
	case "context", "find", "blast", "why", "verify":
		if cmd != "why" && len(args) == 0 {
			for _, c := range slashCommands {
				if c.name == "/"+cmd {
					m.transcript = append(m.transcript, fmt.Sprintf("Usage: %s %s", c.name, c.usage))
					m.refreshViewport(true)
					return nil
				}
			}
		}
		m.appendUser(val)
		if cmd == "why" && len(args) == 0 {
			m.appendAssistant(m.runCommand("why", nil), "")
		} else {
			joined := strings.Join(args, " ")
			out := m.runCommand(cmd, []string{joined})
			pill := ""
			if cmd == "context" && strings.HasPrefix(out, "context: ") {
				if nl := strings.IndexByte(out, '\n'); nl >= 0 {
					pill = strings.TrimSpace(out[:nl])
					out = strings.TrimSpace(out[nl+1:])
				}
			}
			m.appendAssistant(out, pill)
		}
		m.refreshViewport(true)
		return nil
	default:
		m.transcript = append(m.transcript, m.runCommand(cmd, args))
		m.refreshViewport(true)
		return nil
	}
}

// ----- View -----

func (m *ShellModel) modeText() string {
	if m.cfg.LocalOnly {
		return "Local · MCP ready"
	}
	if m.cfg.Model != "" {
		return "AI: " + m.cfg.Model
	}
	return "Local · MCP ready"
}

func (m *ShellModel) statusBarInfo() StatusBarInfo {
	return StatusBarInfo{
		Repo:      m.cfg.Banner.Repo,
		Branch:    m.cfg.Banner.Branch,
		Languages: m.cfg.Banner.Languages,
		Files:     m.cfg.Banner.Files,
		ModeText:  m.modeText(),
	}
}

func (m *ShellModel) popupRowCount() int {
	n := m.popupLen()
	if n == 0 {
		return 0
	}
	if n > 6 {
		n = 6
	}
	return n + 2
}

func (m *ShellModel) isOverlayState() bool {
	switch m.state {
	case "providers", "provider_form", "tree_picker", "graph_view", "lanes_view", "confirm_modal", "choice_modal", "mcp_menu", "settings_modal", "commit_modal":
		return true
	}
	return false
}

func (m *ShellModel) showSidebar() bool {
	return m.width >= 112 && !m.isOverlayState() && len(m.parentStack) == 0 && len(m.transcript) > 0
}

func (m *ShellModel) mainContentWidth() int {
	w := m.width
	if w <= 0 {
		w = 80
	}
	if m.showSidebar() {
		return w - 30
	}
	return w
}

func (m *ShellModel) viewportHeight() int {
	h := m.height
	if h <= 0 {
		h = 24
	}
	// Exact chrome height so header and previous messages are never clipped:
	// header (2) + composer rounded box (5) + footer hint (1) + 1 safety row = 9.
	chrome := 9
	if m.drawer != nil {
		if d := m.drawer.Render(m.mainContentWidth(), m.cfg.Theme); d != "" {
			chrome += strings.Count(d, "\n") + 1
		}
	}
	if p := m.renderActivePopup(); p != "" {
		chrome += strings.Count(p, "\n") + 1
	}
	if b := RenderEditBanner(m.editState, m.mainContentWidth(), m.cfg.Theme); b != "" {
		chrome += strings.Count(b, "\n") + 1
	}
	if c := RenderAttachmentChips(m.attachments, m.mainContentWidth(), m.cfg.Theme); c != "" {
		chrome += strings.Count(c, "\n") + 1
	}
	if m.state == "reviewing_patch" {
		chrome += m.reviewLineCount()
	}
	if m.state == "send_grace" {
		chrome += 1
	}
	if m.state == "thinking" || m.state == "streaming" {
		chrome += 1
	}
	avail := h - chrome
	if avail < 3 {
		avail = 3
	}
	return avail
}

func (m *ShellModel) refreshViewport(scrollToBottom bool) {
	cw := m.mainContentWidth()
	m.vp.SetWidth(cw)
	m.vp.SetHeight(m.viewportHeight())
	body := m.transcript
	if children := m.convChildren[m.ConvID]; len(children) > 0 {
		titles := make([]string, 0, len(children))
		for _, cid := range children {
			t := m.convTitles[cid]
			if t == "" {
				t = cid
			}
			titles = append(titles, t)
		}
		body = append(append([]string{}, body...), RenderSideChatMarker(titles, cw, m.cfg.Theme))
	}
	m.vp.SetContent(strings.Join(body, "\n"))
	if scrollToBottom {
		m.vp.GotoBottom()
	}
}

func (m *ShellModel) reviewText() string {
	text := m.patchSummary
	if m.showFullDiff && m.patchFull != "" {
		text = m.patchFull
	}
	status := RenderBadge("FAIL")
	if m.patchPassed {
		status = RenderBadge("PASS")
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Patch verification: %s\n", status)
	if strings.TrimSpace(text) != "" {
		sb.WriteString(strings.TrimRight(text, "\n") + "\n")
	}
	sb.WriteString("[a] Apply  [r] Reject  [d] Toggle diff  [esc] Cancel")
	return sb.String()
}

func (m *ShellModel) reviewLineCount() int {
	n := len(strings.Split(m.reviewText(), "\n")) + 1
	if n > m.height/2 {
		n = m.height / 2
	}
	if n < 3 {
		n = 3
	}
	return n
}

func (m *ShellModel) renderMcpMenu() string {
	pal := PaletteFor(m.cfg.Theme)
	useColor := ShouldUseColor(m.cfg.Theme)
	installed := map[string]bool{}
	if m.cfg.MCPInstalled != nil {
		for _, name := range m.cfg.MCPInstalled() {
			installed[strings.ToLower(strings.TrimSpace(name))] = true
		}
	}
	status := func(name string) string {
		if installed[name] {
			return styleFor(pal.Primary, useColor).Bold(true).Render("● Connected")
		}
		return styleFor(pal.Muted, useColor).Render("○ Not configured")
	}
	lines := []string{
		styleFor(pal.Primary, useColor).Bold(true).Render("MCP Server Setup") + styleFor(pal.Muted, useColor).Render("  ·  0 API key · 8 local tools over stdio"),
		"",
		fmt.Sprintf("  [1] %-14s %-26s %s", "Antigravity", ".agents/mcp_config.json", status("antigravity")),
		fmt.Sprintf("  [2] %-14s %-26s %s", "Claude Code", ".mcp.json", status("claude")),
		fmt.Sprintf("  [3] %-14s %-26s %s", "Cursor", ".cursor/mcp.json", status("cursor")),
		"  [a] Install all 3 hosts safely (merges config, never deletes other servers)",
		"",
		styleFor(pal.Muted, useColor).Render("Tools exposed: cos_context · cos_wiki · cos_status · cos_blast_radius · cos_why · cos_search · cos_verify_patch · cos_save_decision"),
		styleFor(pal.Muted, useColor).Render("After installing: reload/restart your editor so it picks up the ContextOS MCP server."),
		"",
		styleFor(pal.Muted, useColor).Render("Press 1 / 2 / 3 / a to install · esc to go back"),
	}
	if m.mcpMsg != "" {
		msgColor := pal.Primary
		if strings.HasPrefix(strings.ToLower(m.mcpMsg), "error:") {
			msgColor = pal.Error
		}
		lines = append(lines, "")
		for _, ln := range strings.Split(m.mcpMsg, "\n") {
			lines = append(lines, styleFor(msgColor, useColor).Render(ln))
		}
	}
	body := strings.Join(lines, "\n")
	if !useColor {
		return body
	}
	w := m.mainContentWidth() - 2
	if w < 44 {
		w = 44
	}
	return lipgloss.NewStyle().
		Width(w).
		Padding(1, 2).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(pal.Border)).
		Background(lipgloss.Color(pal.Surface)).
		Render(body)
}

// View renders the shell screen inside a clean full-screen terminal view.
func (m *ShellModel) View() tea.View {
	w := m.width
	if w <= 0 {
		w = 80
	}
	sidebar := m.showSidebar()
	cw := m.mainContentWidth()
	chatTitle := m.convTitles[m.ConvID]
	info := m.statusBarInfo()

	var mainParts []string
	if m.isOverlayState() {
		switch m.state {
		case "mcp_menu":
			mainParts = append(mainParts, m.renderMcpMenu())
		case "providers":
			mainParts = append(mainParts, RenderProvidersView(m.profiles, m.selectedProvider, cw, m.cfg.Theme))
			if m.providersMsg != "" {
				mainParts = append(mainParts, m.providersMsg)
			}
		case "provider_form":
			if m.providerForm != nil {
				mainParts = append(mainParts, RenderProviderForm(m.providerForm, cw, m.cfg.Theme))
			}
		case "tree_picker":
			mainParts = append(mainParts, RenderTreePicker(m.treeNodes, m.ConvID, m.treeSelected, cw, m.cfg.Theme))
		case "graph_view":
			mainParts = append(mainParts, RenderGraphView(m.treeNodes, cw, m.cfg.Theme))
		case "lanes_view":
			if m.lanes != nil {
				mainParts = append(mainParts, m.lanes.Render(cw))
			}
		case "commit_modal":
			if m.commitModal != nil {
				mainParts = append(mainParts, m.commitModal.Render(cw, m.cfg.Theme))
			}
		case "settings_modal":
			if m.settingsModal != nil {
				mainParts = append(mainParts, m.settingsModal.Render(cw, m.cfg.Theme))
			}
		case "confirm_modal":
			if m.confirmModal != nil {
				mainParts = append(mainParts, m.confirmModal.Render(cw, m.cfg.Theme))
			}
		case "choice_modal":
			if m.choiceModal != nil {
				mainParts = append(mainParts, m.choiceModal.Render(cw, m.cfg.Theme))
			}
		}
	} else if len(m.parentStack) > 0 {
		crumbs := make([]string, 0, len(m.parentStack)+1)
		for _, id := range m.parentStack {
			t := m.convTitles[id]
			if t == "" {
				t = id
			}
			crumbs = append(crumbs, t)
		}
		curTitle := m.convTitles[m.ConvID]
		if curTitle == "" {
			curTitle = m.ConvID
		}
		crumbs = append(crumbs, curTitle)
		parentID := m.parentStack[len(m.parentStack)-1]
		parentBody := strings.Join(m.convTranscripts[parentID], "\n")
		childBody := strings.Join(m.transcript, "\n")
		mainParts = append(mainParts, RenderHorizontal(HorizontalState{
			Width:       cw,
			Depth:       len(m.parentStack),
			Breadcrumbs: crumbs,
			ParentTitle: m.convTitles[parentID],
			ParentBody:  parentBody,
			ChildTitle:  curTitle,
			ChildBody:   childBody,
			Theme:       m.cfg.Theme,
		}))
	} else if len(m.transcript) == 0 && m.state == "idle" {
		mainParts = append(mainParts, RenderWelcomeScreen(cw, m.viewportHeight(), m.cfg.Banner, m.modeText(), m.updateTag, m.cfg.Theme))
	} else {
		m.vp.SetWidth(cw)
		m.vp.SetHeight(m.viewportHeight())
		if v := m.vp.View(); strings.TrimSpace(v) != "" {
			mainParts = append(mainParts, v)
		}
	}

	if m.state == "reviewing_patch" {
		mainParts = append(mainParts, m.reviewText())
	}

	drawerShown := ""
	if m.drawer != nil {
		// While actively thinking/streaming and collapsed, render the live animated
		// progress line below instead of a static drawer duplicate.
		if m.drawer.Expanded || (m.state != "thinking" && m.state != "streaming") {
			drawerShown = m.drawer.Render(cw, m.cfg.Theme)
			if drawerShown != "" {
				mainParts = append(mainParts, drawerShown)
			}
		}
	}

	if m.state == "send_grace" {
		rem := m.graceDuration - time.Since(m.graceStart)
		if rem < 0 {
			rem = 0
		}
		bar := RenderTokenBar(int(m.graceDuration-rem), int(m.graceDuration), minInt(cw, 40))
		line := fmt.Sprintf("Holding before send · %s · ctrl+e edit · enter send now · esc cancel", bar)
		mainParts = append(mainParts, styleFor(PaletteFor(m.cfg.Theme).Warning, ShouldUseColor(m.cfg.Theme)).Render(truncate(line, cw)))
	}
	if m.state == "thinking" || m.state == "streaming" {
		pal := PaletteFor(m.cfg.Theme)
		useColor := ShouldUseColor(m.cfg.Theme)
		elapsedSec := time.Since(m.startTime).Seconds()
		stage := "Thinking"
		if m.drawer != nil && strings.TrimSpace(m.drawer.Output) != "" {
			stage = m.drawer.Output
		}
		if m.state == "streaming" && m.streaming != "" {
			mainParts = append(mainParts, m.streaming)
			status := fmt.Sprintf("%s Streaming reply · %d chars · %.1fs · ctrl+o details", m.spinner.View(), len([]rune(m.streaming)), elapsedSec)
			mainParts = append(mainParts, styleFor(pal.Primary, useColor).Render(truncate(status, cw)))
		} else {
			waitHint := ""
			if elapsedSec >= 8 {
				waitHint = " · waiting on provider"
			}
			status := fmt.Sprintf("%s %s · %.1fs%s · ctrl+o details · esc cancel", m.spinner.View(), stage, elapsedSec, waitHint)
			mainParts = append(mainParts, styleFor(pal.Primary, useColor).Render(truncate(status, cw)))
		}
	}
	if p := m.renderActivePopup(); p != "" {
		mainParts = append(mainParts, p)
	}
	if b := RenderEditBanner(m.editState, cw, m.cfg.Theme); b != "" {
		mainParts = append(mainParts, b)
	}
	if c := RenderAttachmentChips(m.attachments, cw, m.cfg.Theme); c != "" {
		mainParts = append(mainParts, c)
	}
	composerModel := m.cfg.Model
	if m.cfg.LocalOnly {
		composerModel = ""
	}
	mainParts = append(mainParts, RenderComposerBoxWithCursor(m.input, m.modeText(), composerModel, m.cfg.Budget, cw, m.cfg.Theme, m.cursorVisible))
	hint := "enter send · pgup/pgdn scroll · / cmds · @ files · ctrl+o details · ctrl+e edit · ctrl+c x2 quit"
	if Breakpoint(cw) == "compact" {
		hint = "enter · / · ctrl+o · ctrl+c"
	}
	mainParts = append(mainParts, styleFor(PaletteFor(m.cfg.Theme).Muted, ShouldUseColor(m.cfg.Theme)).Render(hint))

	body := strings.Join(mainParts, "\n")
	if sidebar {
		side := RenderContextSidebar(28, maxInt(m.height-4, 4), chatTitle, m.lastUsedTok, m.cfg.Budget, m.lastSavedPct, info, m.updateTag, m.cfg.Theme)
		left := lipgloss.NewStyle().Width(cw).Render(body)
		body = lipgloss.JoinHorizontal(lipgloss.Top, left, "  ", side)
	}

	header := RenderHeaderBar(w, info, chatTitle, m.updateTag, m.cfg.Theme)
	view := tea.NewView(header + "\n" + body)
	view.AltScreen = true
	view.WindowTitle = "ContextOS · " + info.Repo
	return view
}

func (m *ShellModel) reloadProfiles() {
	if m.cfg.ProvidersStore != nil {
		if list, err := m.cfg.ProvidersStore.List(); err == nil {
			m.profiles = list
		}
	}
	if m.selectedProvider >= len(m.profiles) && len(m.profiles) > 0 {
		m.selectedProvider = len(m.profiles) - 1
	}
	if m.selectedProvider < 0 {
		m.selectedProvider = 0
	}
}

// syncActiveProviderState updates live header/composer mode, provider, and
// model immediately whenever a profile is added, edited, defaulted, or deleted.
func (m *ShellModel) syncActiveProviderState() {
	if len(m.profiles) == 0 {
		m.cfg.LocalOnly = true
		return
	}
	active := m.profiles[0]
	for _, p := range m.profiles {
		if p.IsDefault {
			active = p
			break
		}
	}
	m.cfg.Provider = active.Provider
	if active.Model != "" {
		m.cfg.Model = active.Model
	} else {
		m.cfg.Model = llm.DefaultModel(active.Provider)
	}
	// Flip out of LocalOnly when the active profile uses keyring (stored on save)
	// or when its env var is actually populated.
	if active.KeySource == "env" && active.EnvVar != "" {
		if sec, err := config.ResolveSecret(active, nil); err == nil && strings.TrimSpace(sec) != "" {
			m.cfg.LocalOnly = false
			return
		}
		m.cfg.LocalOnly = true
		return
	}
	m.cfg.LocalOnly = false
}

func (m *ShellModel) reloadTree() {
	if m.cfg.LoadGraph != nil {
		m.treeNodes = m.cfg.LoadGraph()
	} else {
		root := &GraphNode{ID: m.ConvID, Title: m.convTitles[m.ConvID], MsgCount: len(m.transcript)}
		m.treeNodes = []*GraphNode{root}
	}
	m.treeLines = BuildChatGraphLines(m.treeNodes, LayoutWidth(m.width)-4, m.ConvID)
	m.treeSelected = 0
	for i, gl := range m.treeLines {
		if gl.ConvID != "" {
			m.treeSelected = i
			break
		}
	}
}

func (m *ShellModel) saveCurrentPane() {
	if m.ConvID == "" {
		m.ConvID = "main"
	}
	m.paneStates[m.ConvID] = PaneState{
		ScrollOffset: m.vp.YOffset(),
		DraftInput:   m.input,
	}
	cp := make([]string, len(m.transcript))
	copy(cp, m.transcript)
	m.convTranscripts[m.ConvID] = cp
}

func (m *ShellModel) switchConversation(id string) {
	if id == "" || id == m.ConvID {
		return
	}
	m.saveCurrentPane()
	m.ConvID = id
	if tr, ok := m.convTranscripts[id]; ok {
		cp := make([]string, len(tr))
		copy(cp, tr)
		m.transcript = cp
	} else if m.cfg.LoadConv != nil {
		if tr, reasoning, events, ok := m.cfg.LoadConv(id); ok {
			m.transcript = nil
			for _, entry := range tr {
				if strings.HasPrefix(entry, "❯ ") {
					m.appendUser(strings.TrimPrefix(entry, "❯ "))
				} else {
					m.appendAssistant(entry, "")
				}
			}
			if m.drawer != nil {
				m.drawer.Reset()
				m.drawer.Active = false
				m.drawer.ReasoningSummary = reasoning
				for _, e := range events {
					m.drawer.Emit(e)
				}
			}
		} else {
			m.transcript = nil
		}
	} else {
		m.transcript = nil
	}
	if ps, ok := m.paneStates[id]; ok {
		m.input = ps.DraftInput
		m.refreshViewport(false)
		m.vp.SetYOffset(ps.ScrollOffset)
	} else {
		m.input = ""
		m.refreshViewport(false)
	}
}

func (m *ShellModel) openSubChat(topic string) {
	m.saveCurrentPane()
	parentID := m.ConvID
	m.parentStack = append(m.parentStack, parentID)
	var newID string
	if m.cfg.CreateSubChat != nil {
		if id, err := m.cfg.CreateSubChat(parentID, topic, topic); err == nil && id != "" {
			newID = id
		}
	}
	if newID == "" {
		newID = fmt.Sprintf("sub-%d", time.Now().UnixNano())
	}
	m.convChildren[parentID] = append(m.convChildren[parentID], newID)
	m.ConvID = newID
	m.convTitles[newID] = topic
	m.activeAnchor = topic
	m.transcript = nil
	m.input = ""
}

func (m *ShellModel) openChildIndex(oneBased int) {
	children := m.convChildren[m.ConvID]
	if oneBased < 1 || oneBased > len(children) {
		m.transcript = append(m.transcript, "No side chat at index "+strconv.Itoa(oneBased)+".")
		return
	}
	target := children[oneBased-1]
	m.saveCurrentPane()
	m.parentStack = append(m.parentStack, m.ConvID)
	m.activeAnchor = m.convTitles[target]
	m.switchConversation(target)
}

func (m *ShellModel) goBackChat() {
	if len(m.parentStack) == 0 {
		return
	}
	parentID := m.parentStack[len(m.parentStack)-1]
	m.parentStack = m.parentStack[:len(m.parentStack)-1]
	m.activeAnchor = ""
	m.switchConversation(parentID)
}

func (m *ShellModel) goMainChat() {
	if len(m.parentStack) == 0 {
		return
	}
	mainID := m.parentStack[0]
	m.parentStack = nil
	m.activeAnchor = ""
	m.switchConversation(mainID)
}

// RunShell starts the interactive shell. It blocks until exit.
func RunShell(cfg ShellConfig) error {
	if cfg.Theme == "" {
		cfg.Theme = "auto"
	}
	p := tea.NewProgram(NewShellModel(cfg))
	_, err := p.Run()
	return err
}
