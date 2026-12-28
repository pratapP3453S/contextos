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
	LoadConv           func(convID string) (transcript []string, reasoning string, events []EngineEvent, ok bool)
	LoadConvUserMsgIDs func(convID string) []string
	CreateSubChat      func(parentConvID, parentMsgID, anchor, title string) (string, error)
	DeleteConvTree     func(convID string) error
	DeleteTurn         func(convID, userMsgID string) error
	LoadMsgInfo        func(userMsgID string) (string, bool)
	RunLanes       func(ctx context.Context, query string) (left, right LanePane, err error)
	VerifyCenter   func(ctx context.Context, content string) string
	ApplyCenter    func(ctx context.Context, content string) string
	CheckUpdate    func(ctx context.Context) (latestTag string, hasUpdate bool)
	OnUpdate       func(ctx context.Context) (string, error)
	OnWikiBuild          func(ctx context.Context, args []string, onProgress func(string)) (string, error)
	LoadSidebarKnowledge func() SidebarKnowledge
	// EnableTypewriter reveals streamed/local replies smoothly with a blinking cursor (enabled in live RunShell).
	EnableTypewriter bool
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
	{"/wiki", "[page|status|build]", "Read wiki, check AI freshness, or enrich summaries", true},
	{"/wiki-build", "[module|all]", "AI-enrich stale .cos/wiki/summaries/", true},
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
	{"/editor", "", "Open 80% IDE code & diff editor", false},
	{"/copy", "[n|all]", "Copy code snippet #n (or last reply) to clipboard", true},
	{"/details", "", "Toggle live engine drawer (Ctrl+O)", false},
	{"/sidebar", "", "Show or hide the right ContextOS sidebar (Ctrl+B)", false},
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

type chatEntry struct {
	kind  string // user | assistant | system
	text  string
	meta  string
	msgID string
	index int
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
	convEntries      map[string][]chatEntry
	rawEntries       []chatEntry
	codeBlocks       []CodeBlock
	lastAssistantRaw string
	copyToast        string
	copyToastAt      time.Time
	lastChatW        int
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
	treeDropRows     []TreeDropdownRow
	treeCollapsed    map[string]bool
	treeSelected     int
	horizScroll      int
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
	bgLabel          string
	bgCmdLabel       string
	bgStage          string
	bgStart          time.Time
	bgCh             chan string
	bgDoneCh         chan shellWikiBuildDoneMsg
	queuedPrompts    []string
	modalRect        modalBounds
	helpScroll       int
	sidebarHidden    bool
	drawerCol        int
	drawerY1         int
	drawerY2         int
	sbCol            int
	sbTopY           int
	sbHeight         int
	knowledge        SidebarKnowledge
	animTick         int
	codeEditor       *CodeEditorModal
	editorHits       editorHitMap
	openEditorY      int
	horizBtnHit      horizontalBtnHit
	promptMenuOpen   bool
	promptMenuX      int
	promptMenuY      int
	promptMenuSel    int
	promptMenuMsgID  string
	promptMenuText   string
	promptMenuRect   modalBounds
	typeTarget       string
	typeShown        int
	typeTicking      bool
	pendingDone      *shellDoneMsg
	cursorVisible    bool
	chatFocused      bool
	promptHistory    []string
	promptHistIdx    int
	promptHistDraft  string
}

type sendGraceTickMsg struct{}
type cursorBlinkTickMsg struct{}
type typewriterTickMsg struct{}
type shellUpdateCheckMsg struct {
	latest    string
	hasUpdate bool
}
type shellUpdateDoneMsg struct {
	msg string
	err error
}
type shellWikiBuildDoneMsg struct {
	text string
}
type shellBgProgressMsg string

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
	vp.SoftWrap = true
	m := &ShellModel{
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
		convEntries:      map[string][]chatEntry{},
		convTitles:       map[string]string{"main": "Main"},
		convChildren:     map[string][]string{},
		orchestratorMode: "auto",
		cursorVisible:    true,
		promptHistIdx:    -1,
	}
	m.refreshSidebarKnowledge()
	return m
}

func (m *ShellModel) refreshSidebarKnowledge() {
	if m.cfg.LoadSidebarKnowledge != nil {
		m.knowledge = m.cfg.LoadSidebarKnowledge()
	} else if m.cfg.MCPInstalled != nil {
		m.knowledge.MCPHosts = m.cfg.MCPInstalled()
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
		m.reRenderTranscript()
		m.refreshViewport(false)
		return m, nil
	case tea.MouseWheelMsg:
		m.handleMouseWheel(msg)
		return m, nil
	case tea.MouseClickMsg:
		m.handleMouseClick(msg)
		return m, nil
	case cursorBlinkTickMsg:
		m.cursorVisible = !m.cursorVisible
		if m.copyToast != "" && time.Since(m.copyToastAt) > 3*time.Second {
			m.copyToast = ""
		}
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
		if m.state == "thinking" || m.state == "streaming" || m.bgLabel != "" || m.updating {
			m.animTick++
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
		return m, nil
	case typewriterTickMsg:
		m.typeTicking = false
		if m.typeTarget == "" {
			return m, nil
		}
		runes := []rune(m.typeTarget)
		step := nextTypewriterStep(m.typeShown, len(runes))
		if step > 0 {
			m.typeShown += step
			m.animTick++
			m.streaming = string(runes[:m.typeShown])
			if m.lastTurn != nil {
				m.lastTurn.Streamed = m.streaming
			}
			m.refreshViewport(!m.chatFocused)
		}
		if m.typeShown < len(runes) {
			m.typeTicking = true
			return m, m.typewriterTickCmd()
		}
		if m.pendingDone != nil {
			done := *m.pendingDone
			m.pendingDone = nil
			m.typeTarget = ""
			m.typeShown = 0
			return m.finalizeTurn(done)
		}
		return m, nil
	case shellChunkMsg:
		if m.cfg.EnableTypewriter {
			m.typeTarget += string(msg)
			if m.state == "code_editor" && m.codeEditor != nil && m.codeEditor.Live {
				m.streaming = m.typeTarget
				m.typeShown = len([]rune(m.typeTarget))
				m.codeEditor.UpdateFromText(m.typeTarget, nil)
				return m, m.waitAsyncCmd()
			}
			m.state = "streaming"
			if !m.typeTicking {
				m.typeTicking = true
				return m, tea.Batch(m.waitAsyncCmd(), m.typewriterTickCmd())
			}
			return m, m.waitAsyncCmd()
		}
		m.streaming += string(msg)
		if m.lastTurn != nil {
			m.lastTurn.Streamed = m.streaming
		}
		if m.state == "code_editor" && m.codeEditor != nil && m.codeEditor.Live {
			m.codeEditor.UpdateFromText(m.streaming, nil)
			return m, m.waitAsyncCmd()
		}
		m.state = "streaming"
		m.refreshViewport(!m.chatFocused)
		return m, m.waitAsyncCmd()
	case shellEventMsg:
		if msg.Stage == "pack" && msg.Tokens > 0 {
			m.lastUsedTok = msg.Tokens
			m.parseContextStats(msg.Detail)
		}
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
	case shellBgProgressMsg:
		m.bgLabel = string(msg)
		if m.drawer != nil {
			m.drawer.Emit(EngineEvent{Stage: "wiki", Status: "running", Label: "Updating wiki", Detail: string(msg)})
		}
		return m, m.waitBgCmd()
	case shellWikiBuildDoneMsg:
		cmdLabel := m.bgCmdLabel
		if cmdLabel == "" {
			cmdLabel = "/wiki-build"
		}
		stage := m.bgStage
		if stage == "" {
			stage = "wiki"
		}
		m.bgLabel = ""
		m.bgCmdLabel = ""
		m.bgStage = ""
		m.bgCh = nil
		m.bgDoneCh = nil
		if m.drawer != nil {
			status := "done"
			label := "Wiki updated"
			if stage == "scan" {
				label = "Sync complete"
			}
			lower := strings.ToLower(msg.text)
			switch {
			case strings.HasPrefix(lower, "error:") || strings.Contains(lower, "authentication failed"):
				status = "error"
				label = cmdLabel + " failed"
			case strings.Contains(lower, "paused") || strings.Contains(lower, "timed out") || strings.Contains(lower, "rate limit"):
				status = "warn"
				label = cmdLabel + " paused"
			}
			m.drawer.Emit(EngineEvent{Stage: stage, Status: status, Label: label, ElapsedMs: time.Since(m.bgStart).Milliseconds()})
		}
		if strings.TrimSpace(msg.text) != "" {
			m.appendSystem(cmdLabel, msg.text)
		}
		m.refreshSidebarKnowledge()
		m.refreshViewport(true)
		return m, nil
	case shellProviderTestMsg:
		m.providersMsg = fmt.Sprintf("%s: %s", msg.name, msg.msg)
		return m, nil
	case shellDoneMsg:
		wasLiveEditor := m.state == "code_editor" && m.codeEditor != nil && m.codeEditor.Live
		if m.cfg.EnableTypewriter && !wasLiveEditor && msg.err == nil && strings.TrimSpace(msg.answer) != "" {
			if len(msg.answer) >= len(m.typeTarget) {
				m.typeTarget = msg.answer
			}
			total := len([]rune(m.typeTarget))
			if m.typeShown < total {
				cp := msg
				m.pendingDone = &cp
				m.chunkCh = nil
				m.eventCh = nil
				m.doneCh = nil
				m.cancelAsk = nil
				m.state = "streaming"
				if !m.typeTicking {
					m.typeTicking = true
					return m, m.typewriterTickCmd()
				}
				return m, nil
			}
		}
		m.typeTarget = ""
		m.typeShown = 0
		m.typeTicking = false
		m.pendingDone = nil
		return m.finalizeTurn(msg)
	case tea.PasteMsg:
		m.insertPastedText(msg.Content)
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

// appendAssistant renders the reply inside a left-aligned 3D ContextOS bubble
// with the miniature C-cube logo and integrated context metadata pill.
func (m *ShellModel) typewriterTickCmd() tea.Cmd {
	return tea.Tick(30*time.Millisecond, func(time.Time) tea.Msg { return typewriterTickMsg{} })
}

func (m *ShellModel) finalizeTurn(msg shellDoneMsg) (tea.Model, tea.Cmd) {
	wasLiveEditor := m.state == "code_editor" && m.codeEditor != nil && m.codeEditor.Live
	m.chunkCh = nil
	m.eventCh = nil
	m.doneCh = nil
	m.refreshSidebarKnowledge()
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
	if msg.userMsgID != "" {
		for i := len(m.rawEntries) - 1; i >= 0; i-- {
			if m.rawEntries[i].kind == "user" && m.rawEntries[i].msgID == "" {
				m.rawEntries[i].msgID = msg.userMsgID
				break
			}
		}
	}
	if msg.convID != "" && (m.ConvID == "" || m.ConvID == "main" || strings.HasPrefix(m.ConvID, "new-") || strings.HasPrefix(m.ConvID, "sub-")) {
		oldID := m.ConvID
		m.ConvID = msg.convID
		if t := m.convTitles[oldID]; t != "" && m.convTitles[msg.convID] == "" {
			m.convTitles[msg.convID] = t
		}
		if len(m.parentStack) > 0 {
			pid := m.parentStack[len(m.parentStack)-1]
			for i, cid := range m.convChildren[pid] {
				if cid == oldID {
					m.convChildren[pid][i] = msg.convID
				}
			}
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
	} else {
		m.appendAssistant(msg.answer, msg.footer)
		m.startPatchReview(msg.answer)
	}
	if wasLiveEditor && m.codeEditor != nil {
		m.codeEditor.Live = false
		if m.pendingPatch != "" {
			m.codeEditor.UpdateFromText(m.pendingPatch, nil)
			m.codeEditor.HasPatch = true
			m.codeEditor.PatchPassed = m.patchPassed
			m.codeEditor.PatchSummary = m.patchSummary
			m.codeEditor.ReturnTo = "reviewing_patch"
		} else {
			m.codeEditor.UpdateFromText(msg.answer, m.codeBlocks)
			m.codeEditor.ReturnTo = "idle"
		}
		m.state = "code_editor"
		m.refreshViewport(false)
		return m, nil
	}
	// Auto-dispatch the next queued prompt cleanly after the turn completes.
	if m.state == "idle" && len(m.queuedPrompts) > 0 {
		next := m.queuedPrompts[0]
		m.queuedPrompts = m.queuedPrompts[1:]
		m.appendUser(next)
		m.refreshViewport(true)
		return m, m.askAI(next)
	}
	m.refreshViewport(true)
	return m, nil
}

// appendSystem records a non-chat command/system event as a centered horizontal
// divider (matching /compact-style UX) rather than a chat bubble.
func (m *ShellModel) appendSystem(label, detail string) {
	cw := m.chatContentWidth()
	lbl := strings.TrimSpace(label)
	if lbl == "" {
		lbl = "system"
	}
	det := strings.TrimSpace(detail)
	idx := len(m.transcript)
	m.transcript = append(m.transcript, RenderSystemDivider(lbl, det, cw, m.cfg.Theme))
	m.rawEntries = append(m.rawEntries, chatEntry{kind: "system", text: lbl, meta: det, index: idx})
	m.lastChatW = cw
}

func (m *ShellModel) appendAssistant(answer, footer string) {
	cw := m.chatContentWidth()
	meta := strings.TrimSpace(footer)
	if meta != "" {
		m.parseContextStats(meta)
	}
	mdW := AssistantMarkdownWidth(cw)
	rendered, blocks := RenderMarkdownWithCode(answer, mdW, ShouldUseColor(m.cfg.Theme), len(m.codeBlocks)+1)
	rendered = strings.TrimSpace(rendered)
	if rendered != "" {
		idx := len(m.transcript)
		m.transcript = append(m.transcript, RenderAssistantBubble(rendered, meta, cw, m.cfg.Theme))
		m.rawEntries = append(m.rawEntries, chatEntry{kind: "assistant", text: answer, meta: meta, index: idx})
		m.codeBlocks = append(m.codeBlocks, blocks...)
		m.lastAssistantRaw = answer
		m.lastChatW = cw
	}
}

func (m *ShellModel) parseContextStats(pill string) {
	for _, seg := range strings.Split(pill, "·") {
		s := strings.TrimSpace(seg)
		switch {
		case strings.HasSuffix(s, " tok"):
			tokPart := strings.TrimSpace(strings.TrimSuffix(s, " tok"))
			if sp := strings.LastIndexByte(tokPart, ' '); sp >= 0 {
				tokPart = tokPart[sp+1:]
			}
			if n, err := strconv.Atoi(tokPart); err == nil {
				m.lastUsedTok = n
			}
		case strings.Contains(s, " vs "):
			left := strings.TrimSpace(strings.SplitN(s, " vs ", 2)[0])
			if sp := strings.LastIndexByte(left, ' '); sp >= 0 {
				left = left[sp+1:]
			}
			if n, err := strconv.Atoi(left); err == nil {
				m.lastUsedTok = n
			}
		case strings.Contains(s, "% smaller"), strings.Contains(s, "% saved"):
			lbl := "% smaller"
			if !strings.Contains(s, lbl) {
				lbl = "% saved"
			}
			num := strings.TrimSpace(strings.SplitN(s, lbl, 2)[0])
			if sp := strings.LastIndexAny(num, " ("); sp >= 0 {
				num = num[sp+1:]
			}
			if f, err := strconv.ParseFloat(num, 64); err == nil {
				m.lastSavedPct = f
			}
		}
	}
}

func (m *ShellModel) appendUser(val string) {
	cw := m.chatContentWidth()
	idx := len(m.transcript)
	m.transcript = append(m.transcript, RenderUserBubble(val, m.cfg.SettingsCfg.UserName, cw, m.cfg.Theme))
	m.rawEntries = append(m.rawEntries, chatEntry{kind: "user", text: val, index: idx})
	m.lastChatW = cw
}

// reRenderTranscript reflows all existing user and assistant bubbles whenever
// chat width changes (sidebar open/close or terminal resize) so space is used cleanly.
func (m *ShellModel) reRenderTranscript() {
	cw := m.chatContentWidth()
	if cw == m.lastChatW || len(m.rawEntries) == 0 {
		m.lastChatW = cw
		return
	}
	mdW := AssistantMarkdownWidth(cw)
	useColor := ShouldUseColor(m.cfg.Theme)
	m.codeBlocks = nil
	for _, e := range m.rawEntries {
		if e.index < 0 || e.index >= len(m.transcript) {
			continue
		}
		switch e.kind {
		case "user":
			m.transcript[e.index] = RenderUserBubble(e.text, m.cfg.SettingsCfg.UserName, cw, m.cfg.Theme)
		case "system":
			m.transcript[e.index] = RenderSystemDivider(e.text, e.meta, cw, m.cfg.Theme)
		case "assistant":
			rendered, blocks := RenderMarkdownWithCode(e.text, mdW, useColor, len(m.codeBlocks)+1)
			rendered = strings.TrimSpace(rendered)
			if rendered != "" {
				m.transcript[e.index] = RenderAssistantBubble(rendered, e.meta, cw, m.cfg.Theme)
				m.codeBlocks = append(m.codeBlocks, blocks...)
			}
		}
	}
	m.lastChatW = cw
}

func (m *ShellModel) copyCodeBlock(arg string) string {
	sel := strings.ToLower(strings.TrimSpace(arg))
	if sel == "all" {
		if strings.TrimSpace(m.lastAssistantRaw) == "" {
			return "Nothing to copy yet."
		}
		if err := attach.WriteClipboard(m.lastAssistantRaw); err != nil {
			return "Copy failed: " + err.Error()
		}
		return fmt.Sprintf("Copied last reply (%d chars) to clipboard.", len(m.lastAssistantRaw))
	}
	if len(m.codeBlocks) == 0 {
		if strings.TrimSpace(m.lastAssistantRaw) == "" {
			return "No code snippets yet — ask a coding question or run `/copy all`."
		}
		if err := attach.WriteClipboard(m.lastAssistantRaw); err != nil {
			return "Copy failed: " + err.Error()
		}
		return "No fenced code block found — copied the full last reply instead."
	}
	idx := len(m.codeBlocks) - 1
	if sel != "" {
		var n int
		if _, err := fmt.Sscanf(sel, "%d", &n); err != nil || n < 1 || n > len(m.codeBlocks) {
			return fmt.Sprintf("Snippet #%s not found (available: #1–#%d, or `/copy all`).", arg, len(m.codeBlocks))
		}
		idx = n - 1
	}
	cb := m.codeBlocks[idx]
	if err := attach.WriteClipboard(cb.Code); err != nil {
		return "Copy failed: " + err.Error()
	}
	lang := cb.Lang
	if lang == "" {
		lang = "code"
	}
	lines := strings.Count(strings.TrimRight(cb.Code, "\n"), "\n") + 1
	msg := fmt.Sprintf("✓ Copied snippet #%d (%s · %d lines) to clipboard", cb.ID, lang, lines)
	m.copyToast = msg
	m.copyToastAt = time.Now()
	return msg
}

func (m *ShellModel) toggleSidebar() {
	m.sidebarHidden = !m.sidebarHidden
	m.reRenderTranscript()
	m.refreshViewport(false)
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
				m.refreshSidebarKnowledge()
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
					m.settingsModal.Notice = ""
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
						if m.settingsModal.HistIdx >= len(m.settingsModal.History) {
							m.settingsModal.HistIdx = maxInt(len(m.settingsModal.History)-1, 0)
						}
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

	if m.promptMenuOpen {
		switch key {
		case "esc":
			m.promptMenuOpen = false
			return m, nil
		case "up", "k":
			if m.promptMenuSel > 0 {
				m.promptMenuSel--
			} else {
				m.promptMenuSel = 3
			}
			return m, nil
		case "down", "j":
			m.promptMenuSel = (m.promptMenuSel + 1) % 4
			return m, nil
		case "enter":
			sel := m.promptMenuSel
			m.executePromptMenuAction(sel)
			return m, nil
		default:
			m.promptMenuOpen = false
		}
	}

	if m.state == "provider_form" && m.providerForm != nil {
		return m.handleProviderFormKey(msg)
	}

	if m.state == "providers" {
		return m.handleProvidersKey(msg)
	}

	if m.state == "idle" || m.state == "thinking" || m.state == "streaming" || m.state == "reviewing_patch" {
		switch key {
		case "pgup":
			if m.popupMode == "" {
				if len(m.parentStack) > 0 {
					m.horizScroll += maxInt(m.viewportHeight()/2, 3)
					return m, nil
				}
				m.scrollChat(-maxInt(m.vp.Height()/2, 3))
				return m, nil
			}
		case "pgdown":
			if m.popupMode == "" {
				if len(m.parentStack) > 0 {
					m.horizScroll = maxInt(m.horizScroll-maxInt(m.viewportHeight()/2, 3), 0)
					return m, nil
				}
				m.scrollChat(maxInt(m.vp.Height()/2, 3))
				return m, nil
			}
		case "ctrl+up", "shift+up", "alt+up":
			if m.popupMode == "" {
				if len(m.parentStack) > 0 {
					m.horizScroll += 3
					return m, nil
				}
				m.scrollChat(-3)
				return m, nil
			}
		case "ctrl+down", "shift+down", "alt+down":
			if m.popupMode == "" {
				if len(m.parentStack) > 0 {
					m.horizScroll = maxInt(m.horizScroll-3, 0)
					return m, nil
				}
				m.scrollChat(3)
				return m, nil
			}
		case "home":
			if m.popupMode == "" && m.input == "" && len(m.parentStack) == 0 {
				m.vp.GotoTop()
				m.chatFocused = !m.vp.AtBottom()
				return m, nil
			}
		case "end":
			if m.popupMode == "" && m.input == "" && len(m.parentStack) == 0 {
				m.vp.GotoBottom()
				m.chatFocused = false
				return m, nil
			}
		}
	}

	if m.state == "tree_picker" || m.state == "graph_view" {
		switch key {
		case "esc":
			m.state = "idle"
		case "up", "k":
			m.moveTreeSelection(-1)
		case "down", "j":
			m.moveTreeSelection(1)
		case "left", "h":
			if m.state == "tree_picker" && len(m.treeDropRows) > 0 {
				row := m.treeDropRows[m.selectedTreeRowIndex()]
				if row.HasKids && row.Expanded {
					if m.treeCollapsed == nil {
						m.treeCollapsed = map[string]bool{}
					}
					m.treeCollapsed[row.ConvID] = true
					m.refreshTreeDropRows()
				}
			}
		case "right", "l":
			if m.state == "tree_picker" && len(m.treeDropRows) > 0 {
				row := m.treeDropRows[m.selectedTreeRowIndex()]
				if row.HasKids && !row.Expanded && m.treeCollapsed != nil {
					delete(m.treeCollapsed, row.ConvID)
					m.refreshTreeDropRows()
				}
			}
		case "enter":
			targetID := m.selectedTreeConvID()
			m.state = "idle"
			if targetID != "" {
				m.switchConversation(targetID)
			}
			m.refreshViewport(false)
			return m, nil
		case "x":
			targetID := m.selectedTreeConvID()
			if targetID != "" && m.cfg.DeleteConvTree != nil {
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

	if m.state == "code_editor" && m.codeEditor != nil {
		switch m.codeEditor.HandleKey(msg) {
		case "close":
			back := m.codeEditor.ReturnTo
			if back == "" {
				back = "idle"
			}
			if back == "streaming" && m.state != "streaming" && m.pendingPatch != "" {
				back = "reviewing_patch"
			} else if back == "streaming" && m.cancelAsk == nil {
				back = "idle"
			}
			m.codeEditor = nil
			m.state = back
		case "copy":
			if txt := m.codeEditor.ActiveCopyText(); txt != "" {
				if err := attach.WriteClipboard(txt); err == nil {
					if f := m.codeEditor.ActiveFile(); f != nil {
						m.copyToast = "✓ Copied " + filepath.Base(f.Name) + " to clipboard"
						m.copyToastAt = time.Now()
					}
				}
			}
		case "apply":
			if !m.patchPassed {
				m.transcript = append(m.transcript, "Patch failed verification; not applied.")
				m.pendingPatch = ""
				m.codeEditor = nil
				m.state = "idle"
				m.refreshViewport(true)
				return m, nil
			}
			diffCopy := m.pendingPatch
			m.openConfirm("Apply Patch", "Apply verified patch changes to disk?", false, "code_editor", func() {
				if m.cfg.OnPatchApply != nil {
					m.transcript = append(m.transcript, m.cfg.OnPatchApply(diffCopy, true))
				} else if m.cfg.OnPatch != nil {
					m.transcript = append(m.transcript, m.cfg.OnPatch(true))
				} else {
					m.transcript = append(m.transcript, "Apply is not wired in this shell.")
				}
				m.pendingPatch = ""
				m.codeEditor = nil
				m.state = "idle"
				m.refreshViewport(true)
			})
			return m, nil
		case "reject":
			if m.cfg.OnPatchApply != nil {
				m.transcript = append(m.transcript, m.cfg.OnPatchApply(m.pendingPatch, false))
			} else if m.cfg.OnPatch != nil {
				m.transcript = append(m.transcript, m.cfg.OnPatch(false))
			} else {
				m.transcript = append(m.transcript, "Patch rejected. Disk was not changed.")
			}
			m.pendingPatch = ""
			m.codeEditor = nil
			m.state = "idle"
		}
		m.refreshViewport(false)
		return m, nil
	}

	if m.state == "reviewing_patch" {
		switch strings.ToLower(text) {
		case "e":
			m.openCodeEditor()
			m.refreshViewport(false)
			return m, nil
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

	if m.state == "help_modal" {
		switch key {
		case "esc", "q":
			m.state = "idle"
			m.helpScroll = 0
		case "up", "k":
			if m.helpScroll > 0 {
				m.helpScroll--
			}
		case "down", "j":
			m.helpScroll++
		case "pgup":
			m.helpScroll = maxInt(m.helpScroll-8, 0)
		case "pgdown":
			m.helpScroll += 8
		case "home":
			m.helpScroll = 0
		case "end":
			m.helpScroll = 9999
		}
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
					m.refreshSidebarKnowledge()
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
	case "ctrl+right", "ctrl+]":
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
	case "ctrl+b":
		m.toggleSidebar()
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
		m.chatFocused = false
		m.pasteFromClipboard()
		m.refreshViewport(true)
		return m, nil
	case "esc":
		if m.pendingDone != nil {
			done := *m.pendingDone
			m.pendingDone = nil
			m.typeTarget = ""
			m.typeShown = 0
			m.typeTicking = false
			return m.finalizeTurn(done)
		}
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
		if m.input == "" && len(m.queuedPrompts) > 0 {
			m.queuedPrompts = nil
			m.transcript = append(m.transcript, "(cleared queued prompts)")
			m.refreshViewport(true)
			return m, nil
		}
		m.chatFocused = false
		m.input = ""
		m.clearPopup()
		return m, nil
	case "pgup", "pgdown":
		m.vp, _ = m.vp.Update(msg)
		m.chatFocused = !m.vp.AtBottom()
		return m, nil
	case "up":
		if m.popupMode != "" {
			m.movePopup(-1)
			return m, nil
		}
		if m.chatFocused || (!m.vp.AtBottom() && m.promptHistIdx == -1 && m.input == "") {
			m.scrollChat(-1)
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
		m.scrollChat(-1)
		return m, nil
	case "down":
		if m.popupMode != "" {
			m.movePopup(1)
			return m, nil
		}
		if m.chatFocused || (!m.vp.AtBottom() && m.promptHistIdx == -1 && m.input == "") {
			m.scrollChat(1)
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
		m.scrollChat(1)
		return m, nil
	case "tab":
		m.completePopup()
		return m, nil
	case "backspace":
		m.chatFocused = false
		runes := []rune(m.input)
		if len(runes) > 0 {
			m.input = string(runes[:len(runes)-1])
		}
		m.updatePopup()
		return m, nil
	case "enter":
		m.chatFocused = false
		if m.popupMode != "" {
			if done := m.acceptPopup(); done {
				return m, m.submit()
			}
			return m, nil
		}
		return m, m.submit()
	default:
		if text != "" {
			m.chatFocused = false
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
		wasFirst := f.EditingName == "" && len(m.profiles) == 0
		m.reloadProfiles()
		m.syncActiveProviderState()
		m.providersMsg = "Saved " + prof.Name
		m.providerForm = nil
		m.state = "providers"
		if wasFirst && m.cfg.OnWikiBuild != nil && m.bgLabel == "" {
			return m, m.startWikiBuild([]string{"auto"})
		}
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

func (m *ShellModel) selectedTreeConvID() string {
	if m.treeSelected >= 0 && m.treeSelected < len(m.treeLines) {
		if cid := m.treeLines[m.treeSelected].ConvID; cid != "" {
			return cid
		}
	}
	if m.treeSelected >= 0 && m.treeSelected < len(m.treeDropRows) {
		return m.treeDropRows[m.treeSelected].ConvID
	}
	return ""
}

func (m *ShellModel) selectedTreeRowIndex() int {
	if len(m.treeDropRows) == 0 {
		return 0
	}
	cid := m.selectedTreeConvID()
	for i, r := range m.treeDropRows {
		if r.ConvID == cid {
			return i
		}
	}
	if m.treeSelected >= 0 && m.treeSelected < len(m.treeDropRows) {
		return m.treeSelected
	}
	return 0
}

func (m *ShellModel) setTreeSelectionByRow(row int) {
	if len(m.treeDropRows) == 0 {
		m.treeSelected = 0
		return
	}
	if row < 0 {
		row = 0
	}
	if row >= len(m.treeDropRows) {
		row = len(m.treeDropRows) - 1
	}
	cid := m.treeDropRows[row].ConvID
	for i, gl := range m.treeLines {
		if gl.ConvID == cid {
			m.treeSelected = i
			return
		}
	}
	m.treeSelected = row
}

func (m *ShellModel) moveTreeSelection(delta int) {
	if len(m.treeDropRows) > 0 {
		idx := (m.selectedTreeRowIndex() + delta + len(m.treeDropRows)) % len(m.treeDropRows)
		m.setTreeSelectionByRow(idx)
		return
	}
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
	if m.state == "thinking" || m.state == "streaming" {
		if len(m.queuedPrompts) < 10 {
			m.queuedPrompts = append(m.queuedPrompts, val)
		}
		m.refreshViewport(true)
		return nil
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
		{"Explore & Wiki", []string{"/status", "/wiki", "/wiki-build", "/context", "/find", "/blast", "/why", "/verify", "/sync"}},
		{"Git & Memory", []string{"/commit", "/save-point", "/intent", "/push"}},
		{"AI, MCP & Orchestrator", []string{"/ai-provider", "/orchestrator", "/lanes", "/mcp", "/model", "/budget"}},
		{"Chats & Attachments", []string{"/copy", "/branch", "/open", "/back", "/main", "/threads", "/graph", "/history", "/new", "/clear", "/paste", "/attach", "/detach", "/clear-attachments"}},
		{"System & External CLIs", []string{"/setting", "/settings", "/setup", "/sidebar", "/gitignore", "/update", "/doctor", "/stats", "/usage", "/clis", "/ext", "/details", "/help", "/exit"}},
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
	sb.WriteString("\n**Shortcuts:** `ctrl+o` details · `ctrl+b` sidebar · `pgup/pgdn` scroll · `ctrl+e` edit · `alt+m` replace/amend · `ctrl+v` paste · `ctrl+→` (or `ctrl+]`) sub-chat · `alt+←/→` back/child · `ctrl+g` main · `ctrl+t` tree · `ctrl+c` (x2) quit")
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
		if len(args) > 0 {
			target := "/" + strings.TrimPrefix(strings.ToLower(args[0]), "/")
			for _, c := range slashCommands {
				if c.name == target {
					m.appendSystem(val, fmt.Sprintf("%s — %s", slashLabel(c), c.desc))
					m.refreshViewport(true)
					return nil
				}
			}
			m.appendSystem(val, fmt.Sprintf("No command named %s. Type /help to list all commands.", target))
			m.refreshViewport(true)
			return nil
		}
		m.appendUser(val)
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
		m.rawEntries = nil
		m.codeBlocks = nil
		m.lastAssistantRaw = ""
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
		m.rawEntries = nil
		m.codeBlocks = nil
		m.lastAssistantRaw = ""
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
		if len(args) == 0 {
			m.appendSystem(val, fmt.Sprintf("Token budget: %d tokens (change with /budget <n >= 500> or /setting)", m.cfg.Budget))
			m.refreshViewport(true)
			return nil
		}
		var n int
		if _, err := fmt.Sscanf(args[0], "%d", &n); err != nil || n < 500 {
			m.appendSystem(val, "Usage: /budget <number >= 500>")
			m.refreshViewport(true)
			return nil
		}
		m.cfg.Budget = n
		m.appendSystem(val, fmt.Sprintf("Token budget set to %d tokens", n))
		m.refreshViewport(true)
		return nil
	case "model":
		if len(args) == 0 {
			if m.cfg.LocalOnly {
				m.appendSystem(val, "Local mode (no API key) — add a key via /ai-provider or connect /mcp")
			} else {
				m.appendSystem(val, fmt.Sprintf("Active model: %s (%s)", m.cfg.Model, m.cfg.Provider))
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
			{Label: ".cos/wiki/NOW.md", Value: ".cos/wiki/NOW.md", Description: "ephemeral session handoff state", Selected: true},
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
	case "sync":
		return m.startBackgroundCommand("Syncing repository & wiki…", "sync", args)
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
		if smCfg.TokenBudget == 0 && smCfg.RetentionDays == 0 && smCfg.Theme == "" {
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
	case "copy":
		m.appendSystem(val, m.copyCodeBlock(strings.Join(args, " ")))
		m.refreshViewport(true)
		return nil
	case "editor":
		m.openCodeEditor()
		m.refreshViewport(false)
		return nil
	case "details":
		if m.drawer != nil {
			m.drawer.Toggle()
		}
		m.refreshViewport(false)
		return nil
	case "sidebar":
		m.toggleSidebar()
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
		m.bgStart = time.Now()
		m.refreshViewport(true)
		fn := m.cfg.OnUpdate
		return tea.Batch(m.spinner.Tick, func() tea.Msg {
			msg, err := fn(context.Background())
			return shellUpdateDoneMsg{msg: msg, err: err}
		})
	case "wiki-build":
		return m.startWikiBuild(args)
	case "wiki":
		if len(args) > 0 && (strings.EqualFold(args[0], "build") || strings.EqualFold(args[0], "enrich")) {
			return m.startWikiBuild(args[1:])
		}
		ans := m.runCommand("wiki", args)
		m.appendSystem(val, ans)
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
	case "providers", "provider_form", "tree_picker", "graph_view", "lanes_view", "confirm_modal", "choice_modal", "mcp_menu", "settings_modal", "commit_modal", "help_modal", "code_editor":
		return true
	}
	return false
}

func (m *ShellModel) showSidebar() bool {
	return m.width >= 116 && !m.sidebarHidden && !m.isOverlayState() && len(m.parentStack) == 0 && len(m.transcript) > 0
}

func (m *ShellModel) chatContentWidth() int {
	w := m.width
	if w <= 0 {
		w = 80
	}
	if w >= 116 && len(m.parentStack) == 0 {
		if !m.sidebarHidden {
			return w - 36 // sidebar (32) + gap/handle (2) + sb gutter (2)
		}
		return w - 4 // sb gutter (2) + drawer handle (2)
	}
	if w >= 50 {
		return w - 2 // reserve gutter + 1-col clickable scrollbar
	}
	return w
}

func (m *ShellModel) mainContentWidth() int {
	w := m.width
	if w <= 0 {
		w = 80
	}
	if m.showSidebar() {
		return w - 34
	}
	return w
}

func (m *ShellModel) composerLineCount(cw int) int {
	composerModel := m.cfg.Model
	if m.cfg.LocalOnly {
		composerModel = ""
	}
	box := RenderComposerBoxFocused(m.input, m.modeText(), composerModel, m.cfg.Budget, cw, m.cfg.Theme, m.cursorVisible, !m.chatFocused)
	return strings.Count(box, "\n") + 1
}

func (m *ShellModel) chatEndY() int {
	return 2 + m.viewportHeight()
}

func (m *ShellModel) scrollChat(delta int) {
	if delta == 0 || m.vp.TotalLineCount() <= m.vp.Height() {
		m.chatFocused = false
		return
	}
	if delta < 0 {
		m.vp.ScrollUp(-delta)
	} else {
		m.vp.ScrollDown(delta)
	}
	m.chatFocused = !m.vp.AtBottom()
}

func (m *ShellModel) viewportHeight() int {
	h := m.height
	if h <= 0 {
		h = 24
	}
	cw := m.mainContentWidth()
	// Exact chrome height so header, viewport, activity bar, composer, and footer align flush:
	// header (2) + actual composer box height + footer hint (1).
	chrome := 2 + m.composerLineCount(cw) + 1
	hasStatusRow := false
	if m.drawer != nil && (m.drawer.Expanded || (m.state != "thinking" && m.state != "streaming")) {
		if d := m.drawer.Render(cw, m.cfg.Theme); d != "" {
			chrome += strings.Count(d, "\n") + 1
			hasStatusRow = true
		}
	}
	if p := m.renderActivePopup(); p != "" {
		chrome += strings.Count(p, "\n") + 1
	}
	if b := RenderEditBanner(m.editState, cw, m.cfg.Theme); b != "" {
		chrome += strings.Count(b, "\n") + 1
	}
	if c := RenderAttachmentChips(m.attachments, cw, m.cfg.Theme); c != "" {
		chrome += strings.Count(c, "\n") + 1
	}
	if m.state == "reviewing_patch" {
		chrome += m.reviewLineCount()
	}
	if m.state == "send_grace" {
		chrome += 1
	}
	if act := m.liveActivityLines(cw); len(act) > 0 {
		chrome += len(act)
		hasStatusRow = true
	}
	if hasStatusRow {
		chrome += 1 // clean 1-row breathing gap between chat bubbles and status/loading bar
	}
	avail := h - chrome
	if avail < 3 {
		avail = 3
	}
	return avail
}

func (m *ShellModel) refreshViewport(scrollToBottom bool) {
	cw := m.mainContentWidth()
	vpW := m.chatContentWidth()
	m.vp.SetWidth(vpW)
	m.vp.SetHeight(m.viewportHeight())
	body := make([]string, 0, len(m.transcript)+2)
	for _, entry := range m.transcript {
		if strings.TrimSpace(entry) != "" {
			body = append(body, entry)
		}
	}
	if children := m.convChildren[m.ConvID]; len(children) > 0 {
		titles := make([]string, 0, len(children))
		for _, cid := range children {
			t := m.convTitles[cid]
			if t == "" {
				t = cid
			}
			titles = append(titles, t)
		}
		body = append(body, RenderSideChatMarker(titles, cw, m.cfg.Theme))
	}
	if m.state == "streaming" && m.streaming != "" {
		cursor := " "
		if m.cursorVisible || m.typeTicking {
			cursor = styleFor(PaletteFor(m.cfg.Theme).Primary, ShouldUseColor(m.cfg.Theme)).Render("▌")
		}
		body = append(body, RenderAssistantBubble(m.streaming+cursor, "writing…", m.chatContentWidth(), m.cfg.Theme))
	}
	// Consistent 1-blank-row separation between every bubble, streaming reply, and status line.
	m.vp.SetContent(strings.Join(body, "\n\n"))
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
	sb.WriteString("[e] Open editor  [a] Apply  [r] Reject  [d] Toggle diff  [esc] Cancel")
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
		styleFor(pal.Primary, useColor).Bold(true).Render("0 API key  ·  9 local tools over stdio"),
		"",
		fmt.Sprintf("  [1] %-14s %-26s %s", "Antigravity", ".agents/mcp_config.json", status("antigravity")),
		fmt.Sprintf("  [2] %-14s %-26s %s", "Claude Code", ".mcp.json", status("claude")),
		fmt.Sprintf("  [3] %-14s %-26s %s", "Cursor", ".cursor/mcp.json", status("cursor")),
		"  [a] Install all 3 hosts safely (merges config, never deletes other servers)",
		"",
		styleFor(pal.Muted, useColor).Render("Tools: cos_context · cos_wiki · cos_status · cos_blast_radius · cos_why"),
		styleFor(pal.Muted, useColor).Render("       cos_search · cos_verify_patch · cos_save_decision · cos_save_wiki_summary"),
		styleFor(pal.Muted, useColor).Render("After installing: reload/restart your editor so it picks up ContextOS."),
		"",
		styleFor(pal.Muted, useColor).Render("Press 1 / 2 / 3 / a to install"),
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
	return strings.Join(lines, "\n")
}

// View renders the shell screen inside a clean full-screen terminal view,
// compositing active modals over a dimmed frosted backdrop of the live chat.
func (m *ShellModel) View() tea.View {
	w := m.width
	if w <= 0 {
		w = 80
	}
	h := m.height
	if h <= 0 {
		h = 24
	}
	isOverlay := m.isOverlayState()
	canSidebar := w >= 116 && len(m.parentStack) == 0 && len(m.transcript) > 0
	sidebar := canSidebar && !m.sidebarHidden
	cw := w
	if sidebar {
		cw = w - 34
	}
	chatTitle := m.convTitles[m.ConvID]
	info := m.statusBarInfo()

	var mainParts []string
	if len(m.parentStack) > 0 {
		crumbs := make([]string, 0, len(m.parentStack)+1)
		for i, id := range m.parentStack {
			t := m.convTitles[id]
			if t == "" || (i == 0 && len(t) >= 20 && !strings.Contains(t, " ")) {
				t = "Main"
			}
			crumbs = append(crumbs, t)
		}
		curTitle := m.convTitles[m.ConvID]
		if curTitle == "" {
			curTitle = "side chat"
		}
		crumbs = append(crumbs, curTitle)
		parentID := m.parentStack[len(m.parentStack)-1]
		parentTitle := m.convTitles[parentID]
		if parentTitle == "" || (len(parentTitle) >= 20 && !strings.Contains(parentTitle, " ")) {
			parentTitle = "Main"
		}
		rendered, hit := renderHorizontalWithHits(HorizontalState{
			Width:         cw,
			Height:        m.viewportHeight(),
			Scroll:        m.horizScroll,
			Depth:         len(m.parentStack),
			Breadcrumbs:   crumbs,
			ParentTitle:   parentTitle,
			ParentBody:    strings.Join(m.convTranscripts[parentID], "\n"),
			ParentEntries: m.convEntries[parentID],
			ChildTitle:    curTitle,
			ChildBody:     strings.Join(m.transcript, "\n"),
			ChildEntries:  m.rawEntries,
			UserName:      m.cfg.SettingsCfg.UserName,
			Theme:         m.cfg.Theme,
		})
		hit.y = 2
		m.horizBtnHit = hit
		mainParts = append(mainParts, rendered)
	} else if len(m.transcript) == 0 && m.state == "idle" {
		mainParts = append(mainParts, RenderWelcomeScreen(cw, m.viewportHeight(), m.cfg.Banner, m.modeText(), m.updateTag, m.cfg.Theme))
	} else {
		vpW := m.chatContentWidth()
		vpH := m.viewportHeight()
		m.vp.SetWidth(vpW)
		m.vp.SetHeight(vpH)
		if v := m.vp.View(); strings.TrimSpace(v) != "" {
			if cw >= 50 {
				sb := RenderScrollbar(vpH, m.vp.YOffset(), m.vp.TotalLineCount(), m.chatFocused, m.cfg.Theme)
				m.sbCol = vpW
				m.sbTopY = 2
				m.sbHeight = vpH
				if canSidebar && !sidebar {
					handle, y1, y2 := RenderDrawerHandle(vpH, false, m.cfg.Theme)
					m.drawerCol = vpW + 3
					m.drawerY1 = 2 + y1
					m.drawerY2 = 2 + y2
					mainParts = append(mainParts, lipgloss.JoinHorizontal(lipgloss.Top, v, " ", sb, " ", handle))
				} else {
					mainParts = append(mainParts, lipgloss.JoinHorizontal(lipgloss.Top, v, " ", sb))
				}
			} else {
				m.sbHeight = 0
				m.drawerCol = -1
				mainParts = append(mainParts, v)
			}
		} else {
			m.sbHeight = 0
			m.drawerCol = -1
		}
	}

	m.openEditorY = -1
	if m.state == "reviewing_patch" {
		rev := m.reviewText()
		mainParts = append(mainParts, rev)
		m.openEditorY = 2 + strings.Count(strings.Join(mainParts, "\n"), "\n")
	}

	drawerShown := ""
	if m.drawer != nil && (m.drawer.Expanded || (m.state != "thinking" && m.state != "streaming")) {
		drawerShown = m.drawer.Render(cw, m.cfg.Theme)
	}
	act := m.liveActivityLines(cw)
	if drawerShown != "" || len(act) > 0 {
		mainParts = append(mainParts, "")
	}
	if drawerShown != "" {
		mainParts = append(mainParts, drawerShown)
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
	if len(act) > 0 {
		if m.state == "streaming" && strings.Contains(m.streaming, "```") {
			m.openEditorY = 2 + strings.Count(strings.Join(mainParts, "\n"), "\n") + 1
		}
		mainParts = append(mainParts, act...)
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
	mainParts = append(mainParts, RenderComposerBoxFocused(m.input, m.modeText(), composerModel, m.cfg.Budget, cw, m.cfg.Theme, m.cursorVisible, !m.chatFocused))
	pal := PaletteFor(m.cfg.Theme)
	useColor := ShouldUseColor(m.cfg.Theme)
	leftHint := "ctrl+o details  ·  ctrl+e edit  ·  pgup/pgdn scroll  ·  ctrl+c ×2 quit"
	if Breakpoint(cw) == "compact" {
		leftHint = "ctrl+o · ctrl+e · ctrl+c ×2"
	}
	rightHint := ""
	if !m.isOverlayState() && len(m.parentStack) == 0 && len(m.transcript) > 0 && m.vp.TotalLineCount() > m.vp.Height() {
		pos := fmt.Sprintf("%d%%", int(m.vp.ScrollPercent()*100+0.5))
		if m.vp.AtTop() {
			pos = "TOP"
		} else if m.vp.AtBottom() {
			pos = "BOT"
		}
		rightHint = pos
	}
	if rightHint != "" {
		leftRendered := styleFor(pal.Muted, useColor).Render(" " + truncate(leftHint, maxInt(cw-len(rightHint)-6, 12)))
		rightColor := pal.Muted
		if rightHint != "BOT" {
			rightColor = pal.Primary
		}
		rightRendered := styleFor(rightColor, useColor).Bold(rightHint != "BOT").Render(rightHint + " ")
		gap := cw - lipgloss.Width(leftRendered) - lipgloss.Width(rightRendered)
		if gap >= 1 {
			mainParts = append(mainParts, leftRendered+strings.Repeat(" ", gap)+rightRendered)
		} else {
			mainParts = append(mainParts, leftRendered)
		}
	} else {
		mainParts = append(mainParts, styleFor(pal.Muted, useColor).Render(" "+truncate(leftHint, maxInt(cw-2, 12))))
	}

	body := strings.Join(mainParts, "\n")
	if sidebar {
		var events []EngineEvent
		var files []ContextFileEntry
		totalFiles := 0
		if m.drawer != nil {
			events = m.drawer.Events
			files = m.drawer.Files
			totalFiles = m.drawer.TotalFiles
		}
		elapsed := 0.0
		if m.state == "thinking" || m.state == "streaming" {
			elapsed = time.Since(m.startTime).Seconds()
		}
		modelLabel := m.cfg.Model
		if m.cfg.LocalOnly {
			modelLabel = ""
		}
		side := RenderLiveSidebar(32, maxInt(m.height-2, 6), SidebarState{
			ChatTitle:  chatTitle,
			Model:      modelLabel,
			UsedTok:    m.lastUsedTok,
			Budget:     m.cfg.Budget,
			SavedPct:   m.lastSavedPct,
			Info:       info,
			Version:    m.cfg.Banner.Version,
			UpdateTag:  m.updateTag,
			Theme:      m.cfg.Theme,
			State:      m.state,
			Spinner:    m.spinner.View(),
			ElapsedSec: elapsed,
			Events:     events,
			Files:      files,
			TotalFiles: totalFiles,
			MCPCount:   len(m.knowledge.MCPHosts),
			Knowledge:  m.knowledge,
		})
		left := lipgloss.NewStyle().Width(cw).Render(body)
		handle, y1, y2 := RenderDrawerHandle(maxInt(m.height-2, 6), true, m.cfg.Theme)
		m.drawerCol = cw
		m.drawerY1 = 2 + y1
		m.drawerY2 = 2 + y2
		body = lipgloss.JoinHorizontal(lipgloss.Top, left, handle, " ", side)
	}

	header := RenderHeaderBar(w, info, chatTitle, m.updateTag, m.cfg.Theme)
	screen := header + "\n" + body
	if m.promptMenuOpen && !isOverlay {
		menuBox := renderPromptDotsMenu(m.promptMenuSel, m.cfg.Theme)
		screen, m.promptMenuRect = overlayDropdownAt(screen, menuBox, m.promptMenuX, m.promptMenuY, w, h)
	} else {
		m.promptMenuRect = modalBounds{}
	}
	if isOverlay {
		var bounds modalBounds
		if isXLModal(m.state) {
			mw := maxInt(w*88/100-4, minInt(w-4, 48))
			mh := maxInt(h*88/100-6, minInt(h-6, 12))
			modalContent := m.renderOverlayContentXL(mw, mh)
			screen, bounds = RenderModalOverlayXL(screen, modalTitleForState(m.state), modalContent, w, h, m.cfg.Theme)
		} else {
			large := isLargeModal(m.state)
			mw := maxInt(w-12, 40)
			if large {
				if mw > 96 {
					mw = 96
				}
			} else if mw > 100 {
				mw = 100
			}
			modalContent := m.renderOverlayContent(mw)
			screen, bounds = RenderModalOverlaySized(screen, modalTitleForState(m.state), modalContent, w, h, m.cfg.Theme, large)
		}
		m.modalRect = bounds
	} else {
		m.modalRect = modalBounds{}
	}
	view := tea.NewView(screen)
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	view.WindowTitle = "ContextOS · " + info.Repo
	return view
}

func (m *ShellModel) renderHelpModalContent(mw int) string {
	maxBodyH := maxInt(m.height-9, 3)
	if maxBodyH > 26 {
		maxBodyH = 26
	}
	rendered := strings.TrimSpace(RenderMarkdown(buildHelpGuide(), maxInt(mw-2, 32), ShouldUseColor(m.cfg.Theme)))
	lines := strings.Split(rendered, "\n")
	if len(lines) <= maxBodyH {
		m.helpScroll = 0
		return strings.Join(lines, "\n")
	}
	visH := maxInt(maxBodyH-1, 1)
	maxOff := len(lines) - visH
	if m.helpScroll < 0 {
		m.helpScroll = 0
	}
	if m.helpScroll > maxOff {
		m.helpScroll = maxOff
	}
	end := m.helpScroll + visH
	slice := append([]string(nil), lines[m.helpScroll:end]...)
	foot := fmt.Sprintf("↑/↓ or wheel to scroll  ·  showing lines %d–%d of %d", m.helpScroll+1, end, len(lines))
	slice = append(slice, styleFor(PaletteFor(m.cfg.Theme).Muted, ShouldUseColor(m.cfg.Theme)).Render(foot))
	return strings.Join(slice, "\n")
}

func (m *ShellModel) renderOverlayContentXL(mw, mh int) string {
	if m.state == "code_editor" && m.codeEditor != nil {
		out, hits := m.codeEditor.Render(mw, mh, m.cfg.Theme)
		m.editorHits = hits
		return out
	}
	return ""
}

func (m *ShellModel) openCodeEditor() {
	if m.state == "streaming" && strings.Contains(m.streaming, "```") {
		if diff := verify.ExtractDiffFromResponse(m.streaming); diff != "" {
			m.codeEditor = NewCodeEditorFromDiff(diff, true, false, false, "", "streaming")
		} else {
			_, blocks := RenderMarkdownWithCode(m.streaming, 100, false, 1)
			m.codeEditor = NewCodeEditorFromBlocks(blocks, true, "streaming")
		}
		m.state = "code_editor"
		return
	}
	if m.pendingPatch != "" {
		m.codeEditor = NewCodeEditorFromDiff(m.pendingPatch, false, true, m.patchPassed, m.patchSummary, "reviewing_patch")
		m.state = "code_editor"
		return
	}
	if len(m.codeBlocks) > 0 {
		m.codeEditor = NewCodeEditorFromBlocks(m.codeBlocks, false, "idle")
		m.state = "code_editor"
		return
	}
	m.appendAssistant("No code or diff blocks yet — ask ContextOS to edit or show code, then run `/editor`.", "")
	m.refreshViewport(true)
}

func (m *ShellModel) renderOverlayContent(mw int) string {
	switch m.state {
	case "help_modal":
		return m.renderHelpModalContent(mw)
	case "mcp_menu":
		return m.renderMcpMenu()
	case "providers":
		out := RenderProvidersView(m.profiles, m.selectedProvider, mw, m.cfg.Theme)
		if m.providersMsg != "" {
			out += "\n\n" + m.providersMsg
		}
		return out
	case "provider_form":
		if m.providerForm != nil {
			return RenderProviderForm(m.providerForm, mw, m.cfg.Theme)
		}
	case "tree_picker":
		return RenderTreeDropdown(m.treeDropRows, m.ConvID, m.selectedTreeRowIndex(), mw, m.cfg.Theme, 18)
	case "graph_view":
		return RenderGraphView(m.treeNodes, mw, m.cfg.Theme)
	case "lanes_view":
		if m.lanes != nil {
			return m.lanes.Render(mw)
		}
	case "commit_modal":
		if m.commitModal != nil {
			return m.commitModal.Render(mw, m.cfg.Theme)
		}
	case "settings_modal":
		if m.settingsModal != nil {
			return m.settingsModal.Render(mw, m.cfg.Theme)
		}
	case "confirm_modal":
		if m.confirmModal != nil {
			return m.confirmModal.Render(mw, m.cfg.Theme)
		}
	case "choice_modal":
		if m.choiceModal != nil {
			return m.choiceModal.Render(mw, m.cfg.Theme)
		}
	}
	return ""
}

func (m *ShellModel) closeActiveOverlay() {
	switch m.state {
	case "confirm_modal":
		back := m.confirmCancelTo
		if back == "" {
			back = "idle"
		}
		m.confirmModal = nil
		m.confirmAction = nil
		m.confirmCancelTo = ""
		m.state = back
	case "choice_modal":
		back := m.choiceCancelTo
		if back == "" {
			back = "idle"
		}
		m.choiceModal = nil
		m.choiceAction = nil
		m.choiceCancelTo = ""
		m.state = back
	case "provider_form":
		m.providerForm = nil
		m.state = "providers"
	case "mcp_menu":
		m.mcpMsg = ""
		m.state = "idle"
	case "providers":
		m.providersMsg = ""
		m.state = "idle"
	case "settings_modal":
		m.settingsModal = nil
		m.state = "idle"
	case "commit_modal":
		m.commitModal = nil
		m.state = "idle"
	case "code_editor":
		back := "idle"
		if m.codeEditor != nil && m.codeEditor.ReturnTo != "" {
			back = m.codeEditor.ReturnTo
			if back == "streaming" && m.cancelAsk == nil {
				back = "idle"
			}
		}
		m.codeEditor = nil
		m.state = back
	default:
		m.state = "idle"
	}
	m.modalRect = modalBounds{}
	m.refreshViewport(false)
}

// sideChatChipAt parses the clickable side-chat marker line and returns the
// 1-based chip index at column x (or the first chip when clicking the label).
func sideChatChipAt(plain string, x int) int {
	if !strings.Contains(plain, "side chat(s)") {
		return -1
	}
	runes := []rune(plain)
	type chip struct {
		start int
		idx   int
	}
	var chips []chip
	for i := 0; i < len(runes); i++ {
		if runes[i] != '[' {
			continue
		}
		j := i + 1
		n := 0
		digits := 0
		for j < len(runes) && runes[j] >= '0' && runes[j] <= '9' {
			n = n*10 + int(runes[j]-'0')
			j++
			digits++
		}
		if digits > 0 && j < len(runes) && runes[j] == ']' {
			chips = append(chips, chip{start: i, idx: n})
			i = j
		}
	}
	if len(chips) == 0 {
		return -1
	}
	if x < chips[0].start {
		return chips[0].idx
	}
	for k, c := range chips {
		end := len(runes)
		if k+1 < len(chips) {
			end = chips[k+1].start
		}
		if x >= c.start && x < end {
			return c.idx
		}
	}
	return chips[len(chips)-1].idx
}

func (m *ShellModel) handleMouseClick(msg tea.MouseClickMsg) {
	mouse := msg.Mouse()
	if mouse.Button != tea.MouseLeft {
		return
	}
	if m.isOverlayState() {
		if m.modalRect.hitCloseOrCancel(mouse.X, mouse.Y) || m.modalRect.hitOutside(mouse.X, mouse.Y) {
			m.closeActiveOverlay()
			return
		}
		if m.state == "providers" && len(m.profiles) > 0 {
			bodyY := mouse.Y - (m.modalRect.y + 3)
			if bodyY >= 2 {
				idx := (bodyY - 2) / 2
				if idx >= 0 && idx < len(m.profiles) {
					m.selectedProvider = idx
					return
				}
			}
		}
		if m.state == "tree_picker" && len(m.treeDropRows) > 0 {
			bodyY := mouse.Y - (m.modalRect.y + 3)
			const maxVis = 18
			selected := m.selectedTreeRowIndex()
			start := 0
			if selected >= maxVis {
				start = selected - maxVis + 1
			}
			end := minInt(start+maxVis, len(m.treeDropRows))
			row := bodyY - 2 + start
			if row >= start && row < end {
				m.setTreeSelectionByRow(row)
				target := m.treeDropRows[row].ConvID
				m.state = "idle"
				m.modalRect = modalBounds{}
				if target != "" {
					m.switchConversation(target)
				}
				m.refreshViewport(false)
				return
			}
		}
		if m.state == "code_editor" && m.codeEditor != nil {
			bodyX := mouse.X - (m.modalRect.x + 2)
			bodyY := mouse.Y - (m.modalRect.y + 3)
			if bodyY == m.editorHits.tabY {
				if m.editorHits.uniX2 > m.editorHits.uniX1 && bodyX >= m.editorHits.uniX1 && bodyX < m.editorHits.uniX2 {
					m.codeEditor.ViewMode = "unified"
					m.codeEditor.Scroll = 0
				} else if m.editorHits.splitX2 > m.editorHits.splitX1 && bodyX >= m.editorHits.splitX1 && bodyX < m.editorHits.splitX2 {
					m.codeEditor.ViewMode = "split"
					m.codeEditor.Scroll = 0
				} else if m.editorHits.codeX2 > m.editorHits.codeX1 && bodyX >= m.editorHits.codeX1 && bodyX < m.editorHits.codeX2 {
					m.codeEditor.ViewMode = "code"
					m.codeEditor.Scroll = 0
				} else {
					for _, tc := range m.editorHits.topTabs {
						if bodyX >= tc.x1 && bodyX < tc.x2 {
							m.codeEditor.Selected = tc.idx
							m.codeEditor.Scroll = 0
							break
						}
					}
				}
			} else if bodyX >= m.editorHits.fileX1 && bodyX < m.editorHits.fileX2 {
				if dirPath, ok := m.editorHits.dirRows[bodyY]; ok {
					if m.codeEditor.CollapsedDirs == nil {
						m.codeEditor.CollapsedDirs = map[string]bool{}
					}
					m.codeEditor.CollapsedDirs[dirPath] = !m.codeEditor.CollapsedDirs[dirPath]
				} else if idx, ok := m.editorHits.fileRows[bodyY]; ok {
					m.codeEditor.Selected = idx
					m.codeEditor.Scroll = 0
					m.codeEditor.FocusFiles = true
				}
			}
		}
		return
	}
	if m.promptMenuOpen {
		if mouse.X >= m.promptMenuRect.x && mouse.X < m.promptMenuRect.x+m.promptMenuRect.w &&
			mouse.Y >= m.promptMenuRect.y && mouse.Y < m.promptMenuRect.y+m.promptMenuRect.h {
			row := mouse.Y - (m.promptMenuRect.y + 1)
			if row >= 0 && row < 4 {
				m.promptMenuSel = row
				m.executePromptMenuAction(row)
			} else {
				m.promptMenuOpen = false
			}
			return
		}
		m.promptMenuOpen = false
	}
	if m.openEditorY >= 0 && mouse.Y == m.openEditorY && (m.state == "reviewing_patch" || (m.state == "streaming" && strings.Contains(m.streaming, "```"))) {
		m.openCodeEditor()
		return
	}
	if len(m.parentStack) > 0 {
		if mouse.Y == m.horizBtnHit.y {
			switch {
			case mouse.X >= m.horizBtnHit.backX1 && mouse.X < m.horizBtnHit.backX2:
				m.goBackChat()
				return
			case mouse.X >= m.horizBtnHit.mainX1 && mouse.X < m.horizBtnHit.mainX2:
				m.goMainChat()
				return
			case mouse.X >= m.horizBtnHit.newX1 && mouse.X < m.horizBtnHit.newX2:
				m.openSubChat("side chat")
				m.refreshViewport(false)
				return
			}
		}
		m.chatFocused = false
		return
	}
	// Toggle right sidebar when clicking the centered vertical drawer handle (› / ‹).
	if m.drawerCol > 0 && mouse.X >= m.drawerCol-1 && mouse.X <= m.drawerCol+1 && mouse.Y >= m.drawerY1 && mouse.Y <= m.drawerY2 {
		m.toggleSidebar()
		return
	}
	// Clickable chat scrollbar: ▲ top, track proportional jump, ▼ bottom.
	if m.sbHeight >= 3 && mouse.X >= m.sbCol && mouse.X <= m.sbCol+1 && mouse.Y >= m.sbTopY && mouse.Y < m.sbTopY+m.sbHeight {
		rel := mouse.Y - m.sbTopY
		switch rel {
		case 0:
			m.vp.GotoTop()
			m.chatFocused = !m.vp.AtBottom()
		case m.sbHeight - 1:
			m.vp.GotoBottom()
			m.chatFocused = false
		default:
			trackH := m.sbHeight - 2
			maxOff := maxInt(m.vp.TotalLineCount()-m.vp.Height(), 0)
			if maxOff > 0 {
				pct := float64(rel-1) / float64(maxInt(trackH-1, 1))
				m.vp.SetYOffset(int(pct*float64(maxOff) + 0.5))
				m.chatFocused = !m.vp.AtBottom()
			}
		}
		return
	}
	cw := m.mainContentWidth()
	if mouse.X < cw && mouse.Y >= 2 && mouse.Y < m.chatEndY() {
		// One-click copy when clicking an IDE code block's [ ⧉ copy #N ] tab row.
		docRow := m.vp.YOffset() + (mouse.Y - 2)
		allLines := strings.Split(m.vp.GetContent(), "\n")
		if docRow >= 0 && docRow < len(allLines) {
			plain := stripANSI(allLines[docRow])
			if strings.Contains(plain, "⧉ view ide") {
				m.openCodeEditor()
				return
			}
			if idx := strings.Index(plain, "⧉ copy #"); idx >= 0 {
				var n int
				if _, err := fmt.Sscanf(plain[idx+len("⧉ copy #"):], "%d", &n); err == nil && n >= 1 && n <= len(m.codeBlocks) {
					m.copyCodeBlock(strconv.Itoa(n))
					return
				}
			}
			if strings.Contains(plain, "side chat(s)") {
				if idx := sideChatChipAt(plain, mouse.X); idx >= 1 {
					m.openChildIndex(idx)
					m.refreshViewport(false)
					return
				}
			}
			if dotX := strings.LastIndex(plain, "⋮"); dotX >= 0 {
				dotCol := lipglossWidth(plain[:dotX])
				if mouse.X >= dotCol-1 && mouse.X <= dotCol+2 {
					if msgID, txt, ok := m.userPromptAtDocRow(docRow); ok {
						m.promptMenuOpen = true
						m.promptMenuSel = 0
						m.promptMenuMsgID = msgID
						m.promptMenuText = txt
						m.promptMenuX = mouse.X - 20
						if m.promptMenuX < 1 {
							m.promptMenuX = 1
						}
						m.promptMenuY = mouse.Y + 1
						return
					}
				}
			}
		}
		if m.vp.TotalLineCount() > m.vp.Height() {
			m.chatFocused = true
			return
		}
	}
	m.chatFocused = false
}

// handleMouseWheel routes scroll wheel events to the active list or chat
// viewport so terminals don't translate wheel scrolls into Up/Down prompt history.
func (m *ShellModel) handleMouseWheel(msg tea.MouseWheelMsg) {
	btn := msg.Mouse().Button
	if btn != tea.MouseWheelUp && btn != tea.MouseWheelDown {
		return
	}
	dir := 1
	if btn == tea.MouseWheelUp {
		dir = -1
	}
	switch m.state {
	case "code_editor":
		if m.codeEditor != nil {
			m.codeEditor.Scroll = maxInt(m.codeEditor.Scroll+dir*3, 0)
		}
	case "help_modal":
		m.helpScroll = maxInt(m.helpScroll+dir*3, 0)
	case "tree_picker", "graph_view":
		m.moveTreeSelection(dir)
	case "providers":
		next := m.selectedProvider + dir
		if next >= 0 && next < len(m.profiles) {
			m.selectedProvider = next
		}
	case "lanes_view":
		if m.lanes != nil {
			next := m.lanes.Focused + dir
			if next >= 0 && next < len(m.lanes.Hunks) {
				m.lanes.Focused = next
			}
		}
	case "idle", "thinking", "streaming", "reviewing_patch":
		if m.popupMode != "" {
			m.movePopup(dir)
			return
		}
		if len(m.parentStack) > 0 {
			m.horizScroll = maxInt(m.horizScroll-dir*3, 0)
			return
		}
		m.scrollChat(dir * 3)
	}
}

func (m *ShellModel) startBackgroundCommand(label, cmdName string, args []string) tea.Cmd {
	if m.bgLabel != "" {
		m.appendAssistant("A background task is already running — watch the status bar above the composer.", "")
		m.refreshViewport(true)
		return nil
	}
	if m.cfg.OnCommand == nil {
		m.appendAssistant("Command unavailable in this shell.", "")
		m.refreshViewport(true)
		return nil
	}
	ch := make(chan string, 4)
	done := make(chan shellWikiBuildDoneMsg, 1)
	m.bgCh = ch
	m.bgDoneCh = done
	m.bgStart = time.Now()
	m.bgLabel = label
	m.bgCmdLabel = "/" + cmdName
	m.bgStage = "scan"
	if m.drawer != nil {
		m.drawer.Emit(EngineEvent{Stage: "scan", Status: "running", Label: label})
	}
	passArgs := append([]string(nil), args...)
	onCmd := m.cfg.OnCommand
	go func() {
		defer close(ch)
		out, err := onCmd(context.Background(), cmdName, passArgs)
		if err != nil {
			done <- shellWikiBuildDoneMsg{text: "error: " + err.Error()}
			return
		}
		done <- shellWikiBuildDoneMsg{text: strings.TrimSpace(out)}
	}()
	m.refreshViewport(true)
	return tea.Batch(m.spinner.Tick, m.waitBgCmd())
}

func (m *ShellModel) startWikiBuild(args []string) tea.Cmd {
	if m.bgLabel != "" {
		m.appendAssistant("Wiki enrich is already running in the background — watch the status bar above the composer.", "")
		m.refreshViewport(true)
		return nil
	}
	if m.cfg.OnWikiBuild == nil && m.cfg.OnCommand == nil {
		m.appendAssistant("Run `cos wiki build` from your terminal to AI-enrich stale summaries.", "")
		m.refreshViewport(true)
		return nil
	}
	ch := make(chan string, 32)
	done := make(chan shellWikiBuildDoneMsg, 1)
	m.bgCh = ch
	m.bgDoneCh = done
	m.bgStart = time.Now()
	m.bgLabel = "Checking stale modules…"
	m.bgCmdLabel = "/wiki-build"
	m.bgStage = "wiki"
	if m.drawer != nil {
		m.drawer.Emit(EngineEvent{Stage: "wiki", Status: "running", Label: "Updating wiki", Detail: "checking hashes"})
	}
	passArgs := append([]string(nil), args...)
	onWiki := m.cfg.OnWikiBuild
	onCmd := m.cfg.OnCommand
	go func() {
		defer close(ch)
		if onWiki != nil {
			out, err := onWiki(context.Background(), passArgs, func(label string) {
				select {
				case ch <- label:
				default:
				}
			})
			if err != nil {
				done <- shellWikiBuildDoneMsg{text: "error: " + err.Error()}
				return
			}
			done <- shellWikiBuildDoneMsg{text: strings.TrimSpace(out)}
			return
		}
		out, err := onCmd(context.Background(), "wiki-build", passArgs)
		if err != nil {
			done <- shellWikiBuildDoneMsg{text: "error: " + err.Error()}
			return
		}
		done <- shellWikiBuildDoneMsg{text: strings.TrimSpace(out)}
	}()
	m.refreshViewport(true)
	return tea.Batch(m.spinner.Tick, m.waitBgCmd())
}

func (m *ShellModel) waitBgCmd() tea.Cmd {
	ch := m.bgCh
	done := m.bgDoneCh
	if ch == nil && done == nil {
		return nil
	}
	return func() tea.Msg {
		if ch != nil {
			if lbl, ok := <-ch; ok {
				return shellBgProgressMsg(lbl)
			}
		}
		if done != nil {
			return <-done
		}
		return nil
	}
}

func (m *ShellModel) liveActivityLines(cw int) []string {
	pal := PaletteFor(m.cfg.Theme)
	useColor := ShouldUseColor(m.cfg.Theme)
	var lines []string

	if m.state == "thinking" || m.state == "streaming" {
		elapsedSec := time.Since(m.startTime).Seconds()
		activeStage := m.state
		activeDetail := ""
		if m.drawer != nil && len(m.drawer.Events) > 0 {
			last := m.drawer.Events[len(m.drawer.Events)-1]
			if m.state != "streaming" {
				activeStage = last.Stage
			}
			if strings.TrimSpace(last.Detail) != "" {
				activeDetail = last.Detail
			} else if strings.TrimSpace(last.Label) != "" {
				activeDetail = last.Label
			}
		}
		// Rotate spinner bank smoothly during long waits across Claude/Codex/Cursor/agy styles.
		spinStage := activeStage
		if m.state == "streaming" && m.streaming != "" {
			spinStage = "writing"
		} else if m.state == "thinking" && activeStage == "thinking" {
			banks := []string{"thinking", "search", "pack", "bg"}
			spinStage = banks[(m.animTick/18)%len(banks)]
		}
		glyph := StageSpinner(spinStage, m.animTick)
		streamChars := len([]rune(m.streaming))
		rawLabel := formatActivityLabel(m.state, activeStage, activeDetail, streamChars, elapsedSec)
		if m.state == "streaming" && m.typeTarget != "" {
			totalChars := len([]rune(m.typeTarget))
			if totalChars > streamChars {
				rawLabel = fmt.Sprintf("Writing reply · %d/%d chars", streamChars, totalChars)
			}
		}
		hint := fmt.Sprintf(" · %.1fs (ctrl+o to expand)", elapsedSec)
		if m.state == "streaming" && strings.Contains(m.streaming, "```") {
			hint = fmt.Sprintf(" · %.1fs · [ ⧉ open editor ]", elapsedSec)
		} else if m.pendingDone != nil {
			hint = fmt.Sprintf(" · %.1fs · esc finish", elapsedSec)
		} else if m.drawer != nil && m.drawer.Expanded {
			hint = fmt.Sprintf(" · %.1fs (ctrl+o to collapse)", elapsedSec)
		}
		if cw < 58 {
			hint = fmt.Sprintf(" · %.0fs", elapsedSec)
		}
		maxLbl := maxInt(cw-lipglossWidth(glyph)-lipglossWidth(hint)-3, 10)
		lbl := truncate(rawLabel, maxLbl)
		line1 := " " + styleFor(pal.Primary, useColor).Bold(true).Render(glyph) + " " +
			renderShimmer(lbl, m.animTick, m.cfg.Theme, useColor) +
			styleFor(pal.Muted, useColor).Render(hint)
		lines = append(lines, padRightWidth(line1, cw))

		// Fixed 2nd row when collapsed so layout height NEVER jumps mid-turn.
		if m.drawer == nil || !m.drawer.Expanded {
			sub := activityTips[(int(elapsedSec)/6)%len(activityTips)]
			if m.drawer != nil && len(m.drawer.Files) > 0 && cw >= 50 {
				var names []string
				for i, f := range m.drawer.Files {
					if i >= 3 {
						break
					}
					names = append(names, shortContextFile(f.Path, 24))
				}
				extra := ""
				if m.drawer.TotalFiles > len(names) {
					extra = fmt.Sprintf(" (+%d)", m.drawer.TotalFiles-len(names))
				}
				sub = "Reading: " + strings.Join(names, " · ") + extra
			} else if activeDetail != "" {
				sub = activeDetail
			}
			lines = append(lines, styleFor(pal.Muted, useColor).Render(padRight(truncate("   └ "+sub, cw), cw)))
		}
	}

	if m.bgLabel != "" {
		elapsedSec := time.Since(m.bgStart).Seconds()
		glyph := StageSpinner("bg", m.animTick)
		hint := fmt.Sprintf(" · %.1fs", elapsedSec)
		lbl := truncate(m.bgLabel, maxInt(cw-lipglossWidth(glyph)-lipglossWidth(hint)-3, 10))
		lines = append(lines, " "+styleFor(pal.Primary, useColor).Bold(true).Render(glyph)+" "+
			renderShimmer(lbl, m.animTick, m.cfg.Theme, useColor)+
			styleFor(pal.Muted, useColor).Render(hint))
	}

	if m.updating {
		elapsedSec := time.Since(m.bgStart).Seconds()
		glyph := StageSpinner("update", m.animTick)
		hint := fmt.Sprintf(" · %.1fs", elapsedSec)
		lbl := truncate("Downloading & verifying latest release", maxInt(cw-lipglossWidth(glyph)-lipglossWidth(hint)-3, 10))
		lines = append(lines, " "+styleFor(pal.Warning, useColor).Bold(true).Render(glyph)+" "+
			renderShimmer(lbl, m.animTick, m.cfg.Theme, useColor)+
			styleFor(pal.Muted, useColor).Render(hint))
	}

	if m.copyToast != "" {
		lines = append(lines, styleFor(pal.Primary, useColor).Bold(true).Render(" "+truncate(m.copyToast, cw-2)))
	}
	if len(m.queuedPrompts) > 0 {
		q := fmt.Sprintf(" ◷ Queued (%d): %q", len(m.queuedPrompts), truncate(m.queuedPrompts[0], maxInt(cw-34, 16)))
		if len(m.queuedPrompts) > 1 {
			q += fmt.Sprintf(" (+%d more)", len(m.queuedPrompts)-1)
		}
		q += " · esc clear"
		lines = append(lines, styleFor(pal.Muted, useColor).Render(truncate(q, cw)))
	}
	return lines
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

func (m *ShellModel) refreshTreeDropRows() {
	prevID := ""
	if m.treeSelected >= 0 && m.treeSelected < len(m.treeLines) {
		prevID = m.treeLines[m.treeSelected].ConvID
	}
	m.treeDropRows = BuildTreeDropdownRows(m.treeNodes, m.treeCollapsed)
	if len(m.treeDropRows) == 0 {
		m.treeSelected = 0
		return
	}
	row := -1
	for i, r := range m.treeDropRows {
		if r.ConvID == prevID && prevID != "" {
			row = i
			break
		}
	}
	if row < 0 {
		row = m.treeSelected
		if row >= len(m.treeDropRows) {
			row = len(m.treeDropRows) - 1
		}
		if row < 0 {
			row = 0
		}
	}
	m.setTreeSelectionByRow(row)
}

func (m *ShellModel) reloadTree() {
	if m.cfg.LoadGraph != nil {
		m.treeNodes = m.cfg.LoadGraph()
	} else {
		root := &GraphNode{ID: m.ConvID, Title: m.convTitles[m.ConvID], MsgCount: len(m.transcript)}
		m.treeNodes = []*GraphNode{root}
	}
	// Default-collapse roots with multiple side chats so the modal starts tidy.
	if m.treeCollapsed == nil {
		m.treeCollapsed = map[string]bool{}
		for _, n := range m.treeNodes {
			if n != nil && len(n.Children) > 1 {
				m.treeCollapsed[n.ID] = true
			}
		}
	}
	m.treeLines = BuildChatGraphLines(m.treeNodes, LayoutWidth(m.width)-4, m.ConvID)
	m.treeSelected = 0
	if m.treeSelected >= len(m.treeLines) || m.treeLines[m.treeSelected].ConvID == "" {
		for i, gl := range m.treeLines {
			if gl.ConvID != "" {
				m.treeSelected = i
				break
			}
		}
	}
	m.refreshTreeDropRows()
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
	ce := make([]chatEntry, len(m.rawEntries))
	copy(ce, m.rawEntries)
	m.convEntries[m.ConvID] = ce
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
		if ce, eok := m.convEntries[id]; eok {
			ecp := make([]chatEntry, len(ce))
			copy(ecp, ce)
			m.rawEntries = ecp
		} else {
			m.rawEntries = nil
		}
		m.lastChatW = -1
		m.reRenderTranscript()
	} else if m.cfg.LoadConv != nil {
		if tr, reasoning, events, ok := m.cfg.LoadConv(id); ok {
			m.transcript = nil
			m.rawEntries = nil
			m.codeBlocks = nil
			m.lastAssistantRaw = ""
			for _, entry := range tr {
				if strings.HasPrefix(entry, "❯ ") {
					m.appendUser(strings.TrimPrefix(entry, "❯ "))
				} else {
					m.appendAssistant(entry, "")
				}
			}
			if m.cfg.LoadConvUserMsgIDs != nil {
				ids := m.cfg.LoadConvUserMsgIDs(id)
				u := 0
				for i := range m.rawEntries {
					if m.rawEntries[i].kind == "user" && u < len(ids) {
						m.rawEntries[i].msgID = ids[u]
						u++
					}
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
			m.rawEntries = nil
		}
	} else {
		m.transcript = nil
		m.rawEntries = nil
	}
	if ps, ok := m.paneStates[id]; ok {
		m.input = ps.DraftInput
		m.refreshViewport(false)
		m.vp.SetYOffset(ps.ScrollOffset)
		m.chatFocused = !m.vp.AtBottom()
	} else {
		m.input = ""
		m.refreshViewport(true)
		m.chatFocused = false
	}
}

func (m *ShellModel) openSubChat(topic string) {
	m.openSubChatAt("", topic)
}

func (m *ShellModel) openSubChatAt(parentMsgID, topic string) {
	m.saveCurrentPane()
	parentID := m.ConvID
	m.parentStack = append(m.parentStack, parentID)
	var newID string
	if m.cfg.CreateSubChat != nil {
		if id, err := m.cfg.CreateSubChat(parentID, parentMsgID, topic, topic); err == nil && id != "" {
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
	m.rawEntries = nil
	m.codeBlocks = nil
	m.lastAssistantRaw = ""
	m.horizScroll = 0
	m.input = ""
}

func (m *ShellModel) userPromptAtDocRow(docRow int) (string, string, bool) {
	row := 0
	for i, blk := range m.transcript {
		lines := strings.Count(blk, "\n") + 1
		if docRow >= row && docRow < row+lines {
			for _, e := range m.rawEntries {
				if e.index == i && e.kind == "user" {
					return e.msgID, e.text, true
				}
			}
			return "", "", false
		}
		row += lines + 1 // joined with "\n\n"
	}
	return "", "", false
}

func (m *ShellModel) executePromptMenuAction(action int) {
	msgID := m.promptMenuMsgID
	text := strings.TrimSpace(m.promptMenuText)
	m.promptMenuOpen = false
	switch action {
	case 0: // + start sub-chat
		topic := truncate(text, 40)
		if topic == "" {
			topic = "side chat"
		}
		m.openSubChatAt(msgID, topic)
		m.refreshViewport(false)
	case 1: // edit
		if m.lastTurn != nil && ((msgID != "" && m.lastTurn.UserMsgID == msgID) || m.lastTurn.Query == text) {
			m.beginPromptEdit()
		} else {
			m.input = m.promptMenuText
			m.chatFocused = false
		}
		m.refreshViewport(false)
	case 2: // delete
		preview := truncate(text, 48)
		if preview == "" {
			preview = "(empty prompt)"
		}
		m.openConfirm("Delete Prompt", "Delete this prompt and its reply?\n\n\""+preview+"\"", true, m.state, func() {
			if msgID != "" && m.cfg.DeleteTurn != nil && m.ConvID != "" {
				_ = m.cfg.DeleteTurn(m.ConvID, msgID)
			}
			m.removePromptTurn(msgID, text)
			m.refreshViewport(false)
		})
	case 3: // info
		details := ""
		if msgID != "" && m.cfg.LoadMsgInfo != nil {
			if d, ok := m.cfg.LoadMsgInfo(msgID); ok {
				details = d
			}
		}
		if details == "" {
			idLabel := msgID
			if idLabel == "" {
				idLabel = "(unsaved)"
			}
			details = fmt.Sprintf("Message ID: %s\nConversation: %s\nChars: %d\nWords: %d",
				idLabel, m.ConvID, len(m.promptMenuText), len(strings.Fields(m.promptMenuText)))
		}
		m.openConfirm("Prompt Info", details, false, m.state, nil)
	}
}

func (m *ShellModel) removePromptTurn(msgID, text string) {
	pos := -1
	for i, e := range m.rawEntries {
		if e.kind == "user" && ((msgID != "" && e.msgID == msgID) || (msgID == "" && strings.TrimSpace(e.text) == text)) {
			pos = i
			break
		}
	}
	if pos < 0 {
		return
	}
	end := pos + 1
	if end < len(m.rawEntries) && m.rawEntries[end].kind == "assistant" {
		end++
	}
	drop := make(map[int]bool, end-pos)
	for i := pos; i < end; i++ {
		drop[m.rawEntries[i].index] = true
	}
	newTranscript := make([]string, 0, len(m.transcript)-len(drop))
	idxMap := make(map[int]int, len(m.transcript))
	for i, blk := range m.transcript {
		if drop[i] {
			continue
		}
		idxMap[i] = len(newTranscript)
		newTranscript = append(newTranscript, blk)
	}
	newEntries := make([]chatEntry, 0, len(m.rawEntries)-(end-pos))
	for i, e := range m.rawEntries {
		if i >= pos && i < end {
			continue
		}
		if ni, ok := idxMap[e.index]; ok {
			e.index = ni
			newEntries = append(newEntries, e)
		}
	}
	m.transcript = newTranscript
	m.rawEntries = newEntries
	m.lastChatW = -1
	m.reRenderTranscript()
}

var promptMenuLabels = []string{
	"+ start sub-chat",
	"✎ edit",
	"✕ delete",
	"ⓘ info",
}

func renderPromptDotsMenu(selected int, theme string) string {
	pal := PaletteFor(theme)
	useColor := ShouldUseColor(theme)
	const innerW = 20
	rows := make([]string, 0, len(promptMenuLabels)+2)
	if !useColor {
		rows = append(rows, "┌"+strings.Repeat("─", innerW)+"┐")
		for i, lbl := range promptMenuLabels {
			prefix := " "
			if i == selected {
				prefix = "▸"
			}
			rows = append(rows, "│"+padRightWidth(prefix+" "+lbl, innerW)+"│")
		}
		rows = append(rows, "└"+strings.Repeat("─", innerW)+"┘")
		return strings.Join(rows, "\n")
	}
	bSt := styleFor(pal.Primary, true)
	selBG := lipgloss.Color("#163326")
	if theme == "light" {
		selBG = lipgloss.Color("#d1fae5")
	}
	rows = append(rows, bSt.Render("╭"+strings.Repeat("─", innerW)+"╮"))
	for i, lbl := range promptMenuLabels {
		txt := padRightWidth("  "+lbl, innerW)
		if i == selected {
			txt = lipgloss.NewStyle().Background(selBG).Foreground(lipgloss.Color(pal.Primary)).Bold(true).Render(padRightWidth("▸ "+lbl, innerW))
		} else if i == 2 {
			txt = styleFor("#f87171", true).Render(txt)
		} else {
			txt = styleFor(pal.Text, true).Render(txt)
		}
		rows = append(rows, bSt.Render("│")+txt+bSt.Render("│"))
	}
	rows = append(rows, bSt.Render("╰"+strings.Repeat("─", innerW)+"╯"))
	return strings.Join(rows, "\n")
}

func overlayDropdownAt(base, box string, x, y, screenW, screenH int) (string, modalBounds) {
	bLines := strings.Split(box, "\n")
	bw := 0
	for _, l := range bLines {
		if w := lipgloss.Width(l); w > bw {
			bw = w
		}
	}
	bh := len(bLines)
	if x+bw >= screenW {
		x = maxInt(screenW-bw-1, 0)
	}
	if y+bh >= screenH {
		y = maxInt(screenH-bh-1, 0)
	}
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	lines := strings.Split(base, "\n")
	for i, bl := range bLines {
		row := y + i
		if row < 0 || row >= len(lines) {
			continue
		}
		lines[row] = spliceLineAt(lines[row], bl, x, bw, screenW)
	}
	return strings.Join(lines, "\n"), modalBounds{active: true, x: x, y: y, w: bw, h: bh}
}

func spliceLineAt(line, insert string, x, insertW, screenW int) string {
	r := []rune(stripANSI(line))
	if len(r) < screenW {
		pad := make([]rune, screenW-len(r))
		for i := range pad {
			pad[i] = ' '
		}
		r = append(r, pad...)
	}
	left := ""
	if x > 0 && x <= len(r) {
		left = string(r[:x])
	}
	right := ""
	if end := x + insertW; end < len(r) {
		right = string(r[end:])
	}
	return left + insert + right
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
