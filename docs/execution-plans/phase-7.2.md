# Phase 7.2: Multi-Key AI Providers, Role Orchestrator & Horizontal Sub-Chats

## Goal
Add five high-craft power-user features cleanly without breaking Phases 1–7.1 (**zero new DB tables** — only 2 additive columns on `conversations`):
1. **Multi-Key AI Provider Vault & Role Orchestrator (`/ai-provider` & `/orchestrator`):** Save multiple named API keys safely in the OS keyring (`github.com/zalando/go-keyring`), assign models to task roles (`plan`, `implement`, `review`, `quick`, `default`), and optionally run a `plan → implement → review → verify` pipeline.
2. **Horizontal Sub-Chats (`/branch`, `/back`, `/main`, `/threads`):** Branch sideways from any message/section into a fully isolated sub-chat (unlimited nesting), render true side-by-side panes on wide terminals (single-pane + breadcrumb on narrow ones), and jump back to Main without breaking the running context.
3. **Chat Branch Graph (`cos graph` / `/graph`):** Clean `git log --oneline --graph` style visualization of all conversation branches and nested sub-chats (interactive jump + `--json`).
4. **Parallel Orchestrator 3-Pane Merge View (`/lanes` / `cos orchestrate`):** WebStorm-merge-inspired 3-column live execution UI (Left model lane + color-coded connectors → **Center `Result` lane** ← Right model lane) with interactive hunk picking (`1` Left / `2` Right / `x` Skip / `m` Auto-merge / `v` Verify / `a` Apply).
5. **Collapsible Live Engine & Thinking Drawer (`Ctrl+O` / `/details`):** Stays **collapsed** by default showing a clean, alive 1-line status ticker (`Reading AST · internal/auth/jwt.go`, `Packing context`, `Thinking`, `Implementing`, etc.) — press `Ctrl+O` anytime (live or after completion) to open the full pipeline diagram, real timings, and reasoning summary.

## Prerequisites
- **Phase 7.1 Gate Test passed.**
- Keep using **`charm.land/*/v2`** everywhere (never mix v1 and v2 Charm imports).

---

## Exact Files to Create / Edit

| File | Action | Responsibility |
| :--- | :--- | :--- |
| `internal/config/providers.go` | Create | Global `~/.cos/providers.json` metadata store (names, provider, model, roles, masked hint, key source — **zero plaintext keys!**) |
| `internal/config/keyring.go` | Create | Tiny `SecretStore` interface (`Set`/`Get`/`Delete`) wrapping `github.com/zalando/go-keyring` + in-memory fake for tests |
| `internal/config/providers_test.go` | Create | CRUD, duplicate-name guard, default role fallback, keyring isolation (asserts raw key never appears in JSON!), delete cleanup |
| `internal/llm/catalog.go` | Create | Default model options per provider (editable dropdown + `"Custom..."`), default fallbacks |
| `internal/orchestrator/router.go` | Create | Deterministic role picker (`plan`/`implement`/`review`/`quick`/`default`), explicit override rule, `RunPipeline` (`plan → implement → verify`) |
| `internal/orchestrator/router_test.go` | Create | Routing rules, single-key fallback, multi-key `plan → implement` flow using `llm.MockProvider` |
| `internal/store/db.go` | Edit | Idempotent v1 → v2 migration adding `parent_message_id`, `anchor_excerpt`, and `idx_convs_parent` to `conversations` |
| `internal/store/schema.go` | Edit | Match `docs/DB_SCHEMA.md` v2 columns + `SchemaVersion = "2"` |
| `internal/store/chat_repo.go` | Edit | `CreateSubConversation`, `ListConversationTree`, `GetBreadcrumb`, recursive `DeleteConversationTree` (with `messages_fts` cleanup) |
| `internal/store/chat_repo_test.go` | Edit | Nested 3-level tree (`Main → Sub → Sub.1`), context isolation, breadcrumb order, recursive delete + zero FTS5 orphans |
| `internal/ui/providers_view.go` | Create | Interactive `/ai-provider` list + `huh/v2` add/edit form + `[t]` ping test + `[x]` delete confirmation |
| `internal/ui/horizontal.go` | Create | Side-by-side split renderer (`>= 110` cols), single-pane breadcrumb view (`< 110` cols), anchor token extractor, `/threads` tree picker, per-pane scroll/draft cache |
| `internal/ui/shell.go` | Edit | Wire `/ai-provider`, `/orchestrator`, `/branch`, `/back`, `/main`, `/threads`, `/graph`, `/lanes`, `/details` (`Ctrl+O`), inline `↳ side chats` markers, and live status ticker |
| `internal/ui/graph_view.go` | Create | `git log --oneline --graph` style renderer + interactive lane picker for chat branches (deterministic column allocator, muted lane colors, truncation) |
| `internal/ui/lanes_view.go` | Create | WebStorm-inspired 3-pane parallel orchestrator screen (Left / Center `Result` / Right, colored connectors, hunk picker `1`/`2`/`x`/`m`/`v`/`a`, tabbed fallback `< 115` cols) |
| `internal/ui/engine_drawer.go` | Create | Real-time `EngineEvent` stream + collapsed 1-line live ticker + `Ctrl+O` expandable pipeline/reasoning drawer (capped buffer, works in Local + AI modes) |
| `internal/ui/ui_test.go` | Edit | Provider list UI, split vs single-pane, nested draft preservation, `cos graph` lane layout, 3-pane `lanes_view` width/key tests, `Ctrl+O` drawer toggle & event cap tests |
| `internal/cli/providers.go` | Create | `cos providers` CLI command launching the same list/test helpers (plus `--json` listing masked metadata only) |
| `internal/cli/graph.go` | Create | `cos graph [--all] [--limit 30] [--json]` CLI command reusing `internal/ui/graph_view.go` |
| `internal/cli/orchestrate.go` | Create | `cos orchestrate "<query>" [--compare]` CLI command opening the 3-pane lane execution view |
| `internal/cli/ask.go` | Edit | Add optional `--role` flag and orchestrator resolution when resolving provider/model |
| `docs/DB_SCHEMA.md` | Edit | Keep schema doc in sync with the 2 additive columns + index (already updated alongside this plan) |

---

## Feature A — Multi-Key AI Providers & Role Orchestrator

### Step 1: Fetch OS Keyring Dependency & Verify API

#### Micro-steps
- **1.1** Run:
  ```text
  go get github.com/zalando/go-keyring
  ```
- **1.2** Confirm exact signatures (never guess!):
  ```text
  go doc github.com/zalando/go-keyring Set
  go doc github.com/zalando/go-keyring Get
  go doc github.com/zalando/go-keyring Delete
  ```

#### Step 1 Check
```text
go mod verify
```

---

### Step 2: Global Provider Metadata + OS Keyring Store (`internal/config/`)

#### Micro-steps
- **2.1** In `internal/config/keyring.go`:
  - Define tiny interface:
    ```go
    type SecretStore interface {
        Set(account, secret string) error
        Get(account string) (string, error)
        Delete(account string) error
    }
    ```
  - Implement `OSKeyring` using `zalando/go-keyring` with service name `"contextos-cos"`.
  - Implement `MemoryKeyring` (small map) for offline unit tests.
- **2.2** In `internal/config/providers.go`:
  - Store metadata in **global** user config dir (`os.UserConfigDir()` + `/cos/providers.json`, fallback `~/.cos/providers.json`) — **never inside the project repo**, so personal key names never leak into Git!
  - Struct:
    ```go
    type ProviderProfile struct {
        ID         string   `json:"id"`          // ULID
        Name       string   `json:"name"`        // unique nickname, e.g. "work-gemini"
        Provider   string   `json:"provider"`    // gemini | anthropic | openai
        Model      string   `json:"model"`       // e.g. gemini-2.5-flash (or custom)
        Roles      []string `json:"roles"`       // default | plan | implement | review | quick
        KeySource  string   `json:"key_source"`  // keyring | env
        EnvVar     string   `json:"env_var,omitempty"`
        MaskedHint string   `json:"masked_hint"` // last 4 chars only, e.g. "...8a2f"
        IsDefault  bool     `json:"is_default"`
        CreatedAt  int64    `json:"created_at"`
    }
    ```
  - **Rules:**
    - If `Roles` is empty on save → default automatically to `[]string{"default"}`.
    - Reject duplicate `Name` (case-insensitive) with a clear error.
    - First added profile automatically becomes `IsDefault = true`.
    - Save `providers.json` atomically (`0o600` file permission via temp file + `os.Rename`).
    - When deleting a profile, delete its secret from `SecretStore` (if `KeySource == "keyring"`), remove from `providers.json`, and if it was `IsDefault`, promote the next remaining profile (if any).
    - Helper `ResolveSecret(p ProviderProfile, ks SecretStore) (string, error)` reads keyring or `os.Getenv(p.EnvVar)`.
- **2.3** Create `internal/llm/catalog.go`:
  - Single source of truth for dropdown options + default model when user leaves dropdown blank:
    - `gemini`: default `gemini-2.5-flash` (options: `gemini-2.5-flash`, `gemini-2.5-pro`, `"Custom model..."`)
    - `anthropic`: default `claude-sonnet-4-5` (options: `claude-sonnet-4-5`, `claude-opus-4`, `claude-haiku-3-5`, `"Custom model..."`)
    - `openai`: default `gpt-4o-mini` (options: `gpt-4o-mini`, `gpt-4o`, `o3-mini`, `"Custom model..."`)
  - *Note:* Dropdown always allows typing any custom model ID so future models work without updating `cos`!
- **2.4** Write `internal/config/providers_test.go`:
  - Add 2 profiles with `MemoryKeyring`, confirm raw key string is **NOT present anywhere** in `providers.json`.
  - Confirm empty `Roles` defaults to `["default"]`.
  - Confirm duplicate name returns an error.
  - Confirm deleting default promotes remaining profile and removes secret from `MemoryKeyring`.
  - Confirm invalid `KeySource` returns an error.

#### Step 2 Check
```text
go test -v ./internal/config
```

---

### Step 3: Role-Based Orchestrator (`internal/orchestrator/router.go`)

#### Micro-steps
- **3.1** Roles (small, clear, practical):
  - `default` — fallback for any unassigned role
  - `plan` — design, architecture, breaking down multi-step tasks
  - `implement` — writing code edits / unified diffs
  - `review` — reviewing diffs, retry diagnostics, commit message drafting
  - `quick` — short Q&A, `cos why --summarize`, horizontal side-chat explanations
- **3.2** `ClassifyTaskRole(query string, hasExplicitRole string) string`:
  - Explicit role wins immediately.
  - Simple deterministic keyword match (0 AI calls!):
    - `"plan"`, `"design"`, `"architect"`, `"approach"`, `"strategy"`, `"break down"` → `"plan"`
    - `"implement"`, `"add "`, `"fix "`, `"refactor"`, `"write "`, `"create "`, `"update "`, `"patch"` → `"implement"`
    - `"review"`, `"audit"`, `"bug"`, `"security"`, `"check diff"` → `"review"`
    - Short side-chat / `"what is"`, `"explain briefly"`, `"why"` → `"quick"`
    - Otherwise → `"default"`.
- **3.3** `PickProfile(profiles []config.ProviderProfile, role string) (config.ProviderProfile, bool)`:
  1. Match profile whose `Roles` includes `role` (prefer `IsDefault` if multiple match).
  2. Else fallback to profile with role `"default"` or `IsDefault == true`.
  3. Else fallback to legacy env vars (`GEMINI_API_KEY` / `ANTHROPIC_API_KEY` / `OPENAI_API_KEY`).
  4. Else return `false` (triggers Phase 7.1 Local-only mode!).
- **3.4** `RunOrchestrated(ctx, req) (Result, error)` (only runs multi-step when orchestrator mode is `"auto"` AND task role is `"implement"` AND a distinct `plan` profile exists!):
  1. **Step 1 (`plan`):** send trimmed `.cos` context + user request asking for a crisp 3–6 bullet plan (cap `MaxTokens: 500`). Store in `reasoning_summary`.
  2. **Step 2 (`implement`):** send trimmed `.cos` context + user request + that short plan asking for the answer / unified diff.
  3. **Step 3 (`review`, optional):** only runs if a distinct `review` profile is assigned and a diff was returned; checks logic/risks briefly (cap `MaxTokens: 350`) before `cos verify` runs syntax/import checks!
  - If only **1** key/profile exists, runs a single clean stateless call (zero extra latency or wasted tokens!).
  - Emit concise step metadata (`Steps []StepTrace`: role, profile name, model, latency ms, tokens) for the muted chat pill: `plan: claude-plan → implement: work-gemini`.
- **3.5** Write `internal/orchestrator/router_test.go`:
  - `ClassifyTaskRole` covers all 5 roles.
  - `PickProfile` selects role-specific profile when set, falls back cleanly to `default`, never panics on empty slice.
  - `RunOrchestrated` with 2 mock providers asserts `plan` runs first, its output is passed to `implement`, and `StepTrace` records both!
  - Single-profile mode calls LLM **exactly once**.

#### Step 3 Check
```text
go test -v ./internal/orchestrator
```

---

### Step 4: `/ai-provider` UI, `/orchestrator` Toggle & `cos providers` CLI

#### Micro-steps
- **4.1** Create `internal/ui/providers_view.go` (Charm v2):
  - Clean minimal list view (reflows cleanly at 50/80/120 cols):
    ```text
    ╭─ AI Providers & Keys ──────────────────────────────────╮
    │  ▸ work-gemini     gemini / gemini-2.5-flash  ...8a2f  │
    │    [default, quick]   keyring                          │
    │    claude-plan     anthropic / claude-sonnet  ...c41d  │
    │    [plan, review]     keyring                          │
    │    openai-impl     openai / gpt-4o-mini       $OPENAI  │
    │    [implement]        env                              │
    ╰────────────────────────────────────────────────────────╯
    [a] add · [e] edit · [d] default · [r] roles · [t] test · [x] delete · [esc] back
    ```
  - `[a]` / `[e]` launches a clean `huh/v2` form:
    1. Nickname (required, unique)
    2. Provider dropdown (`gemini` / `anthropic` / `openai`)
    3. Model dropdown (defaults to provider default + `"Custom model..."` text input)
    4. Key source (`OS Keyring` / `Environment Variable`)
    5. Masked password input (`EchoModePassword`) for key — or env var name input
    6. Role multi-select (`default`, `plan`, `implement`, `review`, `quick` — defaults to `default` if nothing picked!)
  - `[t]` sends a tiny `"ping"` request with 10s timeout → shows `OK (310ms)` or clean masked error.
  - `[x]` opens the shared **`ConfirmModal`** (`Danger: true`, default focus `Cancel`) before removing metadata + keyring secret.
  - If OS keyring fails (e.g., headless Linux without D-Bus), show clear message and offer switching Key Source to `Environment Variable` — never silently write plaintext keys to disk!
- **4.2** Add `/orchestrator` slash command (`on`/`auto` | `off`, shows current role → profile table):
  - Example:
    ```text
    Orchestrator: auto
      default   → work-gemini (gemini-2.5-flash)
      plan      → claude-plan (claude-sonnet-4-5)
      implement → openai-impl (gpt-4o-mini)
      review    → claude-plan (claude-sonnet-4-5)
      quick     → work-gemini (gemini-2.5-flash)
    ```
- **4.3** Create `internal/cli/providers.go` (`cos providers [--json]`):
  - With `--json`: prints metadata array **without** keys (only `masked_hint`).
  - On TTY without `--json`: opens `providers_view` directly.
- **4.4** Wire `internal/cli/ask.go`: add optional `--role` flag and use `orchestrator.PickProfile` / `RunOrchestrated` (preserving `--provider`/`--model` explicit overrides).

#### Step 4 Check
```text
go test -v ./internal/ui -run TestProvidersView
go build ./cmd/cos
./cos.exe providers --json
```

---

## Feature B — Horizontal Sub-Chats (Nested Branching Without Breaking Main Context)

### Step 5: Additive DB v2 Migration & Tree Queries (`internal/store/`)

#### Micro-steps
- **5.1** Update `internal/store/schema.go`:
  - Bump `SchemaVersion = "2"`.
  - Add to `conversations` DDL:
    ```sql
    parent_message_id TEXT REFERENCES messages(id) ON DELETE SET NULL,
    anchor_excerpt    TEXT NOT NULL DEFAULT '',
    ```
  - Add index:
    ```sql
    CREATE INDEX IF NOT EXISTS idx_convs_parent ON conversations(parent_conv_id, parent_message_id);
    ```
- **5.2** Update `internal/store/db.go` migration logic:
  - Check existing columns with `PRAGMA table_info(conversations)`.
  - Run `ALTER TABLE conversations ADD COLUMN ...` **only** if missing (100% idempotent upgrade for existing v1 `.cos/index.db` files!).
  - Update `meta.schema_version = "2"`.
- **5.3** Update `internal/store/chat_repo.go`:
  - `CreateSubConversation(ctx, parentConvID, parentMsgID, anchorExcerpt, title, branchID, provider, model) (string, error)`.
  - `ListChildConversations(ctx, parentConvID) ([]Conversation, error)` (for inline `↳ side chats` markers!).
  - `GetBreadcrumb(ctx, convID) ([]BreadcrumbItem, error)` (walks `parent_conv_id` up to root, stops if cycle guard > 32 hops, returns `[Main, Sub1, Sub2...]`).
  - `ListConversationTree(ctx, rootConvID) ([]TreeNode, error)` (returns full nested tree with depth + message count).
  - `DeleteConversationTree(ctx, convID)` inside `WithTx`: collect `convID` + all descendant IDs, delete matching `messages_fts` rows for **all** of them first, then delete conversations bottom-up (zero orphans!).
- **5.4** Update `internal/store/chat_repo_test.go`:
  - Upgrade test: create a v1-shaped `conversations` table without the 2 columns → run `migrate` → verify columns added and existing row preserved!
  - Create `Main → SubA → SubA1` and `Main → SubB`.
  - Confirm `GetBreadcrumb(SubA1)` returns `[Main, SubA, SubA1]`.
  - Confirm `LoadRecentMessages(SubA)` contains **zero** messages from `Main` (strict isolation!).
  - Confirm `DeleteConversationTree(Main)` removes all 4 conversations and leaves **0** rows in `messages_fts`.

#### Step 5 Check
```text
go test -v ./internal/store -run TestChat
```

---

### Step 6: Horizontal Split UI, Anchor Picker & Tree Navigator (`internal/ui/horizontal.go`)

#### Micro-steps
- **6.1** **Anchor extractor (`ExtractAnchors(markdown string) []string`):**
  - Pulls unique headings (`## ...`), inline `` `code` `` identifiers, and key terms (capped at 12 clean short entries) from the selected message so users can branch off a specific word/section with arrows + Enter (zero mouse required!).
- **6.2** **Per-pane state cache (`paneState map[string]PaneState`):**
  - Stores `{ScrollOffset int; DraftInput string}` per `convID`.
  - Switching Main ↔ Sub-chat ↔ Grandchild ↔ Main **always** restores scroll position and half-typed draft!
- **6.3** **Responsive Horizontal Layout Renderer:**
  - **Breadcrumb bar** (shown whenever depth ≥ 1):
    ```text
    Main: Add rate limiting  ›  TarjanSCC  ›  Cycle example    [alt+← back]
    ```
  - **Wide terminals (`width >= 110`):** **True 2-column split view** (using `lipgloss/v2` `JoinHorizontal`):
    - Left pane (~42% width, subtle muted border): parent chat scrolled to the anchored message with subtle `▸` indicator.
    - Right pane (~58% width, active accent border): active horizontal sub-chat with live streaming, its own composer, and badge `L2`.
  - **Normal / Compact terminals (`width < 110`):** **Single-pane slide view**:
    - Active sub-chat gets 100% width so text stays readable; breadcrumb bar shows exact path back.
    - Pressing `Alt+Left` (or `/back`) instantly returns to parent.
- **6.4** **Inline parent marker** under any message that has side-chats:
  ```text
  ↳ 2 side chats: [1] TarjanSCC · [2] Redis token bucket
  ```
- **6.5** **`/threads` (`Ctrl+T`) Tree Picker overlay:**
  ```text
  ╭─ Conversation Tree ────────────────────────────────────╮
  │ ● Main: Add rate limiting to invoices       (6 msgs)   │
  │   ├─ ○ TarjanSCC                            (3 msgs)   │
  │   │   └─ ▸ Cycle example                    (2 msgs)   │
  │   └─ ○ Redis token bucket                   (1 msg)    │
  ╰────────────────────────────────────────────────────────╯
  [↑/↓] move · [enter] jump · [x] delete branch · [esc] close
  ```
- **6.6** **Safe cross-platform keybindings** *(NOTE: never bind core navigation only to `Ctrl+[`, because Windows Terminal maps `Ctrl+[` to `Esc`!)*:
  - `Ctrl+]` or `/branch [topic]` — open new horizontal sub-chat from latest (or selected) message.
  - `Alt+Left` or `/back` — step **left** to parent chat (restores scroll + draft).
  - `Alt+Right` or `/open <n>` — step **right** into child sub-chat #n.
  - `Ctrl+G` or `/main` — jump straight back to **Main** from any depth.
  - `Ctrl+T` or `/threads` — open full conversation tree picker.
  - Sub-chats default to the **`quick`** orchestrator role (when assigned!) so side explanations stay fast and cheap without polluting the main task!

#### Step 6 Check
```text
go test -v ./internal/ui -run "TestHorizontal|TestAnchors|TestTreePicker"
```

---

### Step 7: Wire Into `internal/ui/shell.go` & Full UI Tests

#### Micro-steps
- **7.1** Register new slash commands in the `/` popup menu: `/ai-provider`, `/orchestrator`, `/branch`, `/back`, `/main`, `/threads`, `/graph`, `/lanes`, `/details`.
- **7.2** Wire `ShellModel` states: `stateChat`, `stateProviders`, `stateAnchorPicker`, `stateTreePicker`, `stateGraphView`, `stateLanesView`, `statePatchReview`.
- **7.3** On `stateChat` submit:
  - Resolve profile/role via `orchestrator.PickProfile` (uses `quick` role inside sub-chats unless explicit `/model` or role keyword overrides!).
  - Emit real `EngineEvent`s on a buffered channel (`scan → search → graph → pack → plan → impl → review → verify`) so the collapsed live ticker updates smoothly!
  - If orchestrator is `auto` and task is `implement` with distinct `plan` profile → run `orchestrator.RunOrchestrated` (or launch `stateLanesView` when parallel `/lanes` mode is triggered).
  - Persist compact final stage timings into `tool_calls` and plan text into `messages.reasoning_summary` (so `Ctrl+O` works on past turns too!).
  - Save turn strictly inside the active `convID` (main or sub-chat — zero context bleed!).
- **7.4** Update `internal/ui/ui_test.go`:
  - Send synthetic `tea.WindowSizeMsg` at `50`, `80`, and `120` cols in horizontal sub-chat mode: assert `120` renders side-by-side split (`│` divider between parent and child), while `80` and `50` render clean single-pane + breadcrumb with no overflow/panic!
  - Type draft `"half typed"` in Main → open sub-chat → type `"side question"` → press `/back` → assert Main draft is **still** `"half typed"`!
  - Open `/threads` → jump directly from grandchild to sibling → assert active `convID` matches!
  - Test `/ai-provider` add/default/delete using `MemoryKeyring` (zero OS popup in CI!).

#### Step 7 Check
```text
go test -v ./internal/ui
```

---

## Feature C — Chat Branch Graph (`cos graph` / `/graph`)

### Step 8: `git log --oneline --graph` for Conversations (`internal/ui/graph_view.go` & `internal/cli/graph.go`)

#### Micro-steps
- **8.1** **Deterministic graph layout (`BuildChatGraphLines(roots []store.TreeNode, width int, activeID string) []GraphLine`):**
  - Walk each root conversation + its descendants in `created_at` ascending order (with a `visited` map and depth cap `32` so corrupt parent links can never infinite-loop!).
  - Maintain active vertical rails (`lanes []string`) and emit clean Unicode connectors matching `git log --oneline --graph`:
    ```text
    * 01JQ7A (main) Add rate limiting to invoices · 6m · gemini-2.5-flash · 3.1k tok
    |\
    | * 01JQ7B [TarjanSCC] What is TarjanSCC? · 3m · quick · 480 tok
    | |\
    | | * 01JQ7D [cycle] Cycle example in Go · 2m · quick · 290 tok
    | |/
    | * 01JQ7C [Redis] Token bucket vs sliding window · 1m · quick · 210 tok
    |/
    * 01JQ6Z (main) Fix JWT expiry bug · 4m · claude-sonnet-4-5 · 1.8k tok
    ```
  - Color each vertical lane with calm rotating accents (`indigo`, `teal`, `amber`, `rose`); mark the currently open chat with `▸` and bold title; turn off ANSI automatically when `NO_COLOR=1` or non-TTY.
  - **Smart width truncation:** compute remaining title budget after rails + short ID + badge + meta, truncate with `…` so lines **never wrap** and break vertical `|` rails!
- **8.2** **CLI command `cos graph` (`internal/cli/graph.go`):**
  - Flags: `--all` (all root conversations; default shows current root tree + latest 10 roots), `--limit` (default `30`), `--json` (raw structured array with `id`, `parent_id`, `depth`, `anchor`, `title`, `msg_count`, `tokens`, `model`).
- **8.3** **Interactive `/graph` overlay inside `cos` shell:**
  - `↑`/`↓` moves selection, `Enter` jumps directly into that chat/sub-chat (restoring its draft + scroll!), `x` opens the shared **`ConfirmModal`** (`Danger: true`, shows count of linked sub-chats to be deleted, default focus `Cancel`), `Esc` closes.
- **8.4** Unit tests in `internal/ui/ui_test.go`:
  - Assert 3-level nested tree (`Main → SubA → SubA1`, `Main → SubB`) produces valid `|\`, `| *`, `|/` connectors with zero broken columns.
  - Assert narrow width (`50` cols) truncates titles cleanly (line visual width `<= 50`).
  - Assert cycle-guard handles corrupted `A.parent = B, B.parent = A` without hanging!

#### Step 8 Check
```text
go test -v ./internal/ui -run TestChatGraph
go build ./cmd/cos
./cos.exe graph --repo <temp-git-repo> --json
```

---

## Feature D — Parallel Orchestrator 3-Pane Merge/Execution View (`/lanes` / `cos orchestrate`)

### Step 9: WebStorm-Inspired 3-Pane Live Execution Screen (`internal/ui/lanes_view.go` & `internal/cli/orchestrate.go`)

#### Micro-steps
- **9.1** **Parallel runner in `internal/orchestrator/router.go`:**
  - Add `RunParallelLanes(ctx, leftProfile, rightProfile, mergeProfile, req, onEvent) (LaneResult, error)`.
  - Run **Left lane** (e.g., `plan` or Model A draft) and **Right lane** (e.g., `review` / risk check or Model B draft) concurrently using `sync.WaitGroup` + `context.WithCancel`.
  - **Clean cancellation:** Pressing `Esc` or `Ctrl+C` cancels `ctx` immediately so all in-flight HTTP calls abort with zero goroutine leaks!
  - Build **Center `Result` lane** from the synthesized / chosen hunks (if both sides touch non-overlapping sections, auto-combine cleanly; mark overlapping sections as `conflict` for user pick).
  - Log each lane execution into existing `tool_calls` (`tool_name = "lane:left"`, `"lane:right"`, `"lane:center"` — zero new DB tables!).
- **9.2** **3-Pane Visual Layout (`internal/ui/lanes_view.go`):**
  - **Top toolbar (1 line):**
    ```text
    Orchestrator Lanes · [1] take left · [2] take right · [x] skip · [m] auto-merge · [v] verify · [a] apply · [esc] back
    ```
  - **Wide terminals (`width >= 115` cols) — WebStorm-style 3 columns + colored flow connectors:**
    ```text
    ╭─ Left · claude-plan ────────╮    ╭─── Center · Merged Result ────╮    ╭─ Right · openai-review ────────╮
    │ ● done · 1.2s · 410 tok     │    │ ● verified · PASS · 1,120 tok │    │ ● done · 0.9s · 280 tok        │
    │ 1 + token bucket middleware │─»─╮│ 1 + tokenBucketMiddleware()   │╭─«─│ 1 ! guard burst == 0 edge case │
    │ 2 + share limiter via ctx   │ × ││ 2 + redisClient.Incr(ctx,...) ││ × │ 2 + add ctx timeout (2s)       │
    │ 3 + return 429 + RetryAfter │─»─╯│ 3 + w.Header().Set("Retry..") │╰─«─│ 3 ✓ matches ADR-004            │
    ╰─────────────────────────────╯    ╰───────────────────────────────╯    ╰────────────────────────────────╯
    ```
    - Subtle background/border tints: **blue** = Left lane, **green** = Right lane, **amber** = conflict hunk, **muted gray** = skipped hunk.
    - When `NO_COLOR=1`, replace tint with clear ASCII tags: `[L]`, `[R]`, `[!]`, `[x]`.
  - **Normal / Compact terminals (`width < 115` cols) — Clean tabbed single pane:**
    - `[1 Left ●]  [2 Result ★]  [3 Right ●]` — press `1`/`2`/`3` or `←`/`→` to flip cleanly without crushing code lines!
- **9.3** **Interactive Hunk Picker & Verify Gate:**
  - `↑`/`↓` (`j`/`k`) moves focused hunk.
  - `1` accepts Left hunk → updates Center (`»`); `2` accepts Right hunk → updates Center (`«`); `x` skips hunk (`×`); `m` resets to auto-merged Center.
  - `v` runs `verify.CheckPatch` live on Center Result and updates badge (`PASS` / `FAIL`).
  - `a` opens the shared **`ConfirmModal`** (showing files touched, verify status, and remaining conflict count; `Danger: true` if conflicts/verify errors remain; default focus `Cancel`) before applying Center Result to disk.
- **9.4** **CLI command `cos orchestrate "<query>" [--compare]` (`internal/cli/orchestrate.go`) + `/lanes` slash command:**
  - If only **1** provider key is configured, show clean 1-line note (`Add a second provider in /ai-provider to compare lanes side by side`) and run the single model gracefully without crashing!
- **9.5** Unit tests in `internal/ui/ui_test.go`:
  - Render `lanes_view` at `130` cols → asserts 3 panes + `»`/`«` connectors visible.
  - Render `lanes_view` at `90` cols and `55` cols → asserts clean tabbed view with zero line overflow/panic.
  - Test hunk selection: press `1`, `2`, `x`, `m` → verify Center `Result` updates deterministically.
  - Test cancellation: cancel `ctx` during slow mock lanes → both goroutines exit promptly.

#### Step 9 Check
```text
go test -v ./internal/orchestrator
go test -v ./internal/ui -run TestLanesView
```

---

## Feature E — Collapsible Live Engine & Thinking Drawer (`Ctrl+O` / `/details`)

### Step 10: Real-Time Engine Activity Ticker & Expandable Internals (`internal/ui/engine_drawer.go`)

#### Micro-steps
- **10.1** Define structured real event stream (**zero fake text, zero fake sleeps!**):
  ```go
  type EngineEvent struct {
      Stage     string // scan | search | graph | pack | plan | impl | review | verify
      Status    string // running | done | warn | error
      Label     string // short plain phrase, e.g. "Reading AST"
      Detail    string // project-specific info, e.g. "internal/auth/jwt.go · 4/12 files"
      Tokens    int
      ElapsedMs int64
      At        time.Time
  }
  ```
  - Wire a non-blocking `Emit(EngineEvent)` callback into `parser`, `compiler`, `orchestrator`, and `verify` (no-op when `nil` so non-UI commands pay zero overhead!).
  - Cap stored trace buffer per turn at **100 events / 8 KB** (and **never** log API keys or raw full-file prompt dumps!).
- **10.2** **Collapsed state (DEFAULT — clean, minimal, alive!):**
  - While working: show a smooth rotating micro-spinner (`⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏`) + active plain-English stage + live project detail + elapsed timer + subtle `ctrl+o details` hint:
    ```text
    ◐ Reading AST · 4/12 files · internal/auth/jwt.go         1.1s · ctrl+o details
    ◐ Mapping callers · ValidateToken · 3 hits                1.4s · ctrl+o details
    ◐ Packing context · 920 / 8,000 tok (84% saved)           1.5s · ctrl+o details
    ◐ Thinking · claude-plan (plan)                           2.8s · ctrl+o details
    ◐ Implementing · work-gemini (248 tok)                    4.6s · ctrl+o details
    ◐ Checking patch · syntax ok · imports ok                 4.9s · ctrl+o details
    ```
  - Once complete: collapse cleanly into **1 muted summary line** right above the reply:
    ```text
    ▸ Worked 4.9s · 4 items · 920 tok (84% saved) · plan → impl → verify PASS · ctrl+o expand
    ```
- **10.3** **Expanded state (`Ctrl+O` or `/details` — works LIVE while running AND on completed/past turns!):**
  ```text
  ▾ Engine Pipeline (4.9s)                                        ctrl+o collapse
    ✓ scan    xxHash 128 ok · 4 dirty parsed                                0.12s
    ✓ search  Trie(2) + FTS5(4) → auth/jwt.go, routes.go                    0.04s
    ✓ graph   BFS depth 1 · TarjanSCC order · 3 callers                     0.02s
    ✓ pack    Knapsack 920 / 8,000 tok (84% saved) · ADR-004                0.03s
    ✓ plan    claude-plan · 3 bullets · 410 tok                             1.20s
    ✓ impl    work-gemini · 510 tok · unified diff extracted                2.90s
    ✓ verify  syntax PASS · local imports PASS · 0 issues                   0.59s
    ─────────────────────────────────────────────────────────────────────────────
    Reasoning summary:
    • Reuse existing Redis limiter middleware (matches ADR-004)
    • Guard zero-burst config before incrementing counter
  ```
  - Also works in **Local-only mode** (shows `scan → search → graph → pack` so users see the real engine working even with 0 API keys!).
  - Reconstruct compact drawer lines from persisted `tool_calls` + `messages.reasoning_summary` when pressing `Ctrl+O` on a previous turn!
- **10.4** Unit tests in `internal/ui/ui_test.go`:
  - Assert drawer starts **collapsed** (`Expanded == false`) and shows only the 1-line live ticker with current project detail.
  - Press `Ctrl+O` (and `/details`) → asserts `Expanded == true` and all stage rows + `reasoning_summary` render cleanly at `50`, `80`, and `120` cols.
  - Push 250 synthetic events → asserts ring buffer stays capped at `100` events and never grows unbounded.
  - Assert mock API key string passed anywhere never appears in rendered drawer output!

#### Step 10 Check
```text
go test -v ./internal/ui -run TestEngineDrawer
```

---

## Combined Steps Integration Check (All Phase 7.2 Together)
1. **Multi-key safety:** Add 2 test provider profiles via `/ai-provider` → inspect `~/.cos/providers.json` (confirm **only** `masked_hint`, zero raw key text!).
2. **Orchestrator:** Set `claude-plan` → `plan` and `work-gemini` → `implement`, set `/orchestrator auto`, ask `"implement a helper function..."` → verify step pill shows `plan: claude-plan → implement: work-gemini`.
3. **Horizontal chat + `cos graph`:**
   - Start Main chat, ask a question, `/branch` into a side chat, `/branch` again (depth 2!).
   - Resize between wide (`≥ 110`) and narrow (`< 110`) → verify smooth switch between 2-pane split and single-pane breadcrumb.
   - Run `/graph` and `./cos.exe graph` → verify crisp `git log --oneline --graph` Unicode lanes + `--json` output.
   - Jump across branches with `/threads` (`Ctrl+T`) and back to Main with `/main` (`Ctrl+G`) → confirm Main's context and draft remained 100% untouched!
4. **3-Pane Parallel Lanes (`/lanes` / `cos orchestrate --compare`):**
   - Run with 2 mock/real models → verify Left / Center `Result` / Right panes with colored connectors at `≥ 115` cols and tabbed view at `< 115` cols.
   - Test `1` (take left), `2` (take right), `x` (skip), `m` (auto-merge), `v` (verify), and `Esc` cancel.
5. **Live Engine Drawer (`Ctrl+O` / `/details`):**
   - Verify collapsed 1-line ticker shows real project stage words (`Reading AST`, `Mapping callers`, `Packing context`, `Thinking`, `Implementing`, `Checking patch`).
   - Press `Ctrl+O` mid-run AND after completion → verify full pipeline + timings + reasoning summary expand cleanly, and collapse back on second `Ctrl+O`.
6. **Upgrade check:** Open a v1 `.cos/index.db` → verify idempotent upgrade to v2 with zero lost data.

---

## Final Phase 7.2 Gate Test (All Phases 1 through 7.2)
```text
set CGO_ENABLED=1
go build -o cos.exe ./cmd/cos
go vet ./...
go test -v ./...
```

---

## Rules & Common Traps
- **One shared confirmation modal:** Always reuse `internal/ui/confirm_modal.go` (`Danger: true` on deletes/conflicts, default focus `Cancel`) for every TUI confirmation — including `/ai-provider` delete, `/threads` & `/graph` delete branch, `/lanes` apply, and `/commit`/`/push`. Never build ad-hoc `y/n` prompts inside individual views.
- **Zero new DB tables:** All 5 features reuse existing v2 `conversations`, `messages`, and `tool_calls` (only 2 additive columns added to `conversations`).
- **NEVER store plaintext API keys** in SQLite, `.cos/config.toml`, or `~/.cos/providers.json` — use OS keyring (`zalando/go-keyring`) or env var name only.
- **Keep `providers.json` global** (`~/.cos/providers.json`), never inside a project repo.
- **Never bind core navigation only to `Ctrl+[`** — Windows Terminal treats it as `Esc`. Always support `Alt+Left` / `/back` / `/main`.
- **Keep horizontal chats strictly isolated** — sub-chat messages must NEVER be sent inside parent chat requests.
- **Prevent broken `cos graph` rails:** Always truncate titles to terminal width before printing and guard cycles with `visited` + depth cap `32`.
- **Cancel parallel lanes cleanly:** Always pass cancellable `ctx` into `RunParallelLanes` so `Esc` stops in-flight LLM requests immediately.
- **Keep `Ctrl+O` honest & bounded:** Only real `EngineEvent`s (no fake sleeps/fluff), buffer capped at 100 events / 8 KB, never log secrets or huge raw prompts.
- **Idempotent DB migration:** Always check `PRAGMA table_info(conversations)` before `ALTER TABLE ADD COLUMN`.
- **FTS5 recursive delete:** `DeleteConversationTree` must delete `messages_fts` for *every* descendant `convID` before deleting rows.
- **Graceful single-key fallback:** Orchestrator and `/lanes` must work smoothly with 1 key (or 0 keys in Local mode).

## Done Checklist
- [ ] `zalando/go-keyring` verified via `go doc` and wrapped behind `SecretStore` interface for offline tests.
- [ ] `~/.cos/providers.json` contains zero plaintext keys (verified by unit test).
- [ ] Empty role dropdown defaults safely to `["default"]`; empty model dropdown picks provider default.
- [ ] Orchestrator runs `plan → implement (→ optional review)` with step pill, and cleanly falls back to 1 call when only 1 key exists.
- [ ] DB v1 → v2 migration adds `parent_message_id`, `anchor_excerpt`, and `idx_convs_parent` idempotently.
- [ ] Unlimited nested horizontal sub-chats stay strictly isolated from parent context.
- [ ] Split view renders at `≥ 110` cols; single-pane + breadcrumb renders cleanly at `< 110` cols.
- [ ] Drafts & scroll offsets persist across Main, child, grandchild, and sibling via `/back`, `/main`, and `/threads`.
- [ ] `cos graph` / `/graph` renders crisp `git log --oneline --graph` lanes with width truncation, cycle guard, and `--json`.
- [ ] `/lanes` / `cos orchestrate` renders WebStorm-style 3-pane merge view (`≥ 115` cols) with colored connectors, hunk picker (`1`/`2`/`x`/`m`/`v`/`a`), tabbed fallback (`< 115` cols), and clean `Esc` cancel.
- [ ] `Ctrl+O` / `/details` starts collapsed (1-line live project status ticker), expands to real pipeline + timings + reasoning summary, stays capped at 100 events, and works in Local mode + past turns.
- [ ] Recursive delete leaves zero orphan rows in `messages_fts`.
- [ ] Final Gate Test (`go build`, `go vet`, `go test -v ./...`) passes 100%!
