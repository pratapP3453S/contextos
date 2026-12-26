# Phase 7.2.1: In-Flight Edit, Smart Context/Attachments, Reverify Loop & `/setting` Modal

## Goal
Ship the complete developer UX polish with **zero new DB tables and zero new CGO dependencies**:
1. **Done in repo:** Clipboard image/doc/PDF/DOCX pasting (`Ctrl+V` / `/paste` / `/attach`), multimodal LLM payloads, `Ctrl+E` in-flight edit (`replace` / `amend` + `Alt+M`), cached-context reuse, and historical `Ctrl+O` stage events.
2. **Added below (ready to implement):**
   - **Pre-send grace progress bar (~1.5s)** so you can catch/edit a prompt *before* calling the AI (no confirm modal).
   - **Keyword-diff cache invalidation** so `Ctrl+E` rebuilds `.cos` context when intent/files/symbols change.
   - **Smart 2-pass prompt enhancer** (triggered **only** for vague / 0-anchor prompts).
   - **Smart attachment relevance** (local BM25 excerpt matching for text/DOCX, image resize/summary option, explicit video skip message).
   - **Configurable `max_reverify` verify → retry loop** inside the **same chat thread** (both CLI & TUI, hard stop on repeated identical error).
   - **Full-screen `/setting` (`/settings`) modal** with a left sidebar (`General`, `Profile`, `AI & API Keys`, `Orchestrator`, `Verify & Limits`, `Theme`, `Chat History`) and a wide right detail panel.

## Prerequisites
- **Phases 1–7.2 implemented.**
- Pure Go standard library + existing dependencies only (`charm.land/*/v2` for UI; zero extra CGO packages).

---

## Status Snapshot

| Area | Status | Notes |
| :--- | :--- | :--- |
| **Phases 1–7.2** | Done | Config, SQLite v2 + FTS5, 12 Tree-sitter langs + frameworks, Git/Graph, LLM streaming, memory, smart commit/push/why, verify, Charm v2 UI, MCP, keyring vault, Orchestrator, horizontal sub-chats, `cos graph`, 3-pane `/lanes`, `Ctrl+O`. |
| **7.2.1 Steps 1–4** | Done | `internal/attach/`, multimodal `internal/llm/`, `Ctrl+E` replace/amend, `LoadStageCalls` for `Ctrl+O` past turns. |
| **7.2.1 Steps 5–9** | Done | Grace bar, keyword-diff cache check, 2-pass enhancer, smart doc excerpts + video message, `max_reverify` loop, `/setting` modal. |
| **Outside code** | User action | Install `gcc` on PATH to run full CGO `go test ./...`, then `git commit` + `git tag v0.1.0` + `git push origin main --tags`. |

---

## Files Already Created / Edited (Steps 1–4 — Done)

- `internal/attach/attachment.go`, `clipboard.go`, `attach_test.go` — pure-Go attachment loader, DOCX zip+xml extractor, Windows/macOS/Linux clipboard reader, chips.
- `internal/llm/provider.go`, `gemini.go`, `anthropic.go`, `openai.go`, `llm_test.go` — multimodal `Attachments` payloads (image inline on all 3, PDF inline on Gemini).
- `internal/store/chat_repo.go` — optional `ParentMessageID` on `SaveTurnInput` + `LoadStageCalls`.
- `internal/cli/ask.go`, `internal/cli/shell.go` — `Attachments`, `AmendDraft`, `ReuseCompiled`, `LoadConv` restoring `stage:*` events.
- `internal/ui/edit_inflight.go`, `internal/ui/shell.go`, `internal/ui/ui_test.go` — `Ctrl+E`, `Alt+M`, `Ctrl+V`, `/paste`, `/attach`, `/detach`, `/clear-attachments`, compact chips.

---

## Files Created / Edited (Steps 5–9 — Done)

| File | Action | Responsibility |
| :--- | :--- | :--- |
| `internal/config/config.go` | Edit | Add `MaxReverify` (default `2`, range `0..5`), `SendGraceMs` (default `1500`, `0` = instant), `PromptEnhancer` (`"auto"` \| `"off"`), `SemanticVerify` (`bool`, default `false`), `UserName` (optional display name) |
| `internal/attach/relevance.go` | Create | Local BM25/keyword chunk ranker for large text/DOCX attachments against the prompt; explicit video-extension message |
| `internal/attach/relevance_test.go` | Create | Tests verifying only top matching doc excerpts are sent and `.mp4`/`.mov`/`.mkv` return a clear v1 message |
| `internal/compiler/keywords.go` | Create | Export `ExtractKeywords(query string) []string` + `ShouldReuseCache(oldQuery, newQuery string, newAtts int) bool` |
| `internal/compiler/enhance.go` | Create | Optional 2-pass prompt enhancer (`quick` model + `sitemap.json` → sharp query + target files) triggered only on vague / 0-anchor queries |
| `internal/compiler/enhance_test.go` | Create | Cache reuse vs invalidation tests + enhancer skipped on clear prompts, triggered on 0-anchor prompts (mock LLM) |
| `internal/cli/ask.go` | Edit | Replace hardcoded 1 retry with `cfg.MaxReverify` loop in the **same chat thread**; stop immediately on duplicate error fingerprint; optional context rebuild + semantic check |
| `internal/cli/shell.go` | Edit | Wire `ShouldReuseCache` into `lastCompiled` reuse; wire `max_reverify` retry into TUI `OnPatchReview` / auto-verify |
| `internal/ui/settings_modal.go` | Create | Big `/setting` (`/settings`) split modal: left sidebar sections + right detail panel (responsive `< 80` cols fallback), saves safely via `config` / `ProviderStore` / `ConfirmModal` |
| `internal/ui/shell.go` | Edit | Add ~1.5s pre-send grace progress bar (`Ctrl+E` holds before AI call, `Enter` skips wait); add `/setting` & `/settings` slash commands; wire `settings_modal` state |
| `internal/ui/settings_modal_test.go` | Create | Section switching, edit/save config values, `max_reverify` bounds, chat-history jump/delete via `ConfirmModal`, resize at `60`/`90`/`130` cols |

---

## Step 1–4: Core Attachments, Multimodal LLM, `Ctrl+E` & Past `Ctrl+O` (Done)
- Pure-Go attachment core (`internal/attach/`), multimodal provider payloads (`internal/llm/`), `Ctrl+E` replace/amend (`internal/ui/edit_inflight.go`), and `LoadStageCalls` (`internal/store/chat_repo.go`).
- *Verified (`CGO_ENABLED=0`):* `internal/attach`, `internal/llm`, `internal/store`, `internal/config`, `internal/orchestrator`, `internal/rules`, `internal/graph`, `internal/memory`.

---

## Step 5: Pre-Send Grace Progress Bar & Smart Context Cache Invalidation

### Micro-steps
- **5.1** Add `SendGraceMs` (default `1500`, `0` disables) to `internal/config/config.go` (`config.toml` key `send_grace_ms`).
- **5.2** In `internal/ui/shell.go`, when user hits `Enter` on an AI prompt:
  - Start local context check immediately and show a slim inline progress bar (NO modal popup!):
    `Holding before send · ████░░░░ 0.9s · ctrl+e edit · enter send now · esc cancel`
  - **`Ctrl+E`** during the grace bar → holds immediately, restores prompt + attachments in composer (**0 AI tokens spent, 0 cancelled API calls!**).
  - **`Enter`** during the grace bar → skips remaining wait and sends immediately.
  - **`Esc`** → cancels cleanly with zero API call.
- **5.3** In `internal/compiler/keywords.go`:
  - `ShouldReuseCache(oldQuery, newQuery string, addedAtts int) bool`:
    - Return `false` if `addedAtts > 0`.
    - Return `false` if the edited prompt introduces any **new** file path, `@mention`, identifier, or keyword not in the previous query (triggers instant local AST/Trie/FTS5 rebuild — 0 AI tokens!).
    - Return `true` only when keywords match (e.g., adding formatting/test/style constraints).
- **5.4** Wire `ShouldReuseCache` into `internal/cli/shell.go` `lastCompiled` check.

### Step 5 Check
```text
go test -v ./internal/compiler -run TestCacheReuse
go test -v ./internal/ui -run TestGraceBar
```

---

## Step 6: Optional 2-Pass Prompt Enhancer (Vague / 0-Anchor Prompts Only)

### Micro-steps
- **6.1** Add `PromptEnhancer` (`"auto"` \| `"off"`, default `"auto"`) to `internal/config/config.go`.
- **6.2** In `internal/compiler/enhance.go`:
  - **Trigger rule (strict — never waste tokens on clear prompts!):**
    - Skip when `cfg.PromptEnhancer == "off"`.
    - Skip when local lookup already found **>= 1 strong anchor** (`Priority == 100`) OR user explicitly tagged `@file`.
    - Trigger **only** when local lookup returns `0` anchors (e.g., `"fix the slow login thing"`).
  - **Pass 1 (cheap `quick` role/model + compact `.cos/sitemap.json`):** returns strict JSON `{"rewritten_query":"...","targets":["path1","path2"]}` (capped `MaxTokens: 250`).
  - **Local rebuild (0 tokens):** re-runs `BuildContext` with the sharpened query + targets.
  - **Pass 2 (main model):** solves the task using the much better context.
  - Emit real `EngineEvent` (`stage: "enhance"`) so it shows neatly inside `Ctrl+O`!

### Step 6 Check
```text
go test -v ./internal/compiler -run TestPromptEnhancer
```

---

## Step 7: Smart Attachment Relevance (Docs, Images & Videos)

### Micro-steps
- **7.1** In `internal/attach/relevance.go`:
  - For text / Markdown / DOCX attachments larger than ~1,500 tokens: split into paragraph/heading chunks, score each chunk by keyword overlap (simple BM25/TF score against the user prompt + repo symbols), and send **only the top-scoring chunks** inside a cap (saves tokens while keeping the relevant content!). Keep full text for small files (`<= 1,500` tokens).
  - For **video files** (`.mp4`, `.mov`, `.mkv`, `.webm`, `.avi`): return a clear, helpful message (`Video parsing is skipped in v1 — attach 1–2 screenshots or a short transcript instead.`).
- **7.2** **Images (smart hybrid):**
  - When user sends an image directly for UI/bug/diagram inspection: send raw image bytes to vision-capable API (Gemini/Anthropic/OpenAI).
  - When a `quick` vision profile is configured and the repo needs file lookup from an error screenshot: optionally run 1 tiny extraction call (`error text + file/symbol names`) so `.cos` pulls the exact code files alongside the image.
- **7.3** Note clearly in Local-only mode: text/DOCX excerpts work locally; image analysis needs a vision API key or MCP host.

### Step 7 Check
```text
go test -v ./internal/attach
```

---

## Step 8: Configurable `max_reverify` Loop (Same Chat Thread, CLI & TUI)

### Micro-steps
- **8.1** Add to `internal/config/config.go`:
  - `MaxReverify int` (default `2`, validated `0..5`) — TOML key `max_reverify`.
  - `SemanticVerify bool` (default `false`, opt-in) — optional cheap `review`-role check comparing AI answer/diff against the user's original prompt requirements.
- **8.2** In `internal/cli/ask.go` (`handlePatchFlow`):
  - Replace hardcoded single retry with a bounded loop: `for attempt := 1; attempt <= cfg.MaxReverify && !report.Passed; attempt++`.
  - **Same chat thread only:** every reverify retry appends the AI's previous response + exact diagnostic error report (and newly discovered file context if an import/symbol was missing!) to `priorMsgs` inside that same turn/chat — normal new `cos ask` commands stay stateless!
  - **Loop breaker:** compute a hash of sorted error messages; if the **exact same errors repeat** back-to-back, stop immediately instead of burning tokens!
  - Optional `SemanticVerify` step: runs only when deterministic checks PASS and `cfg.SemanticVerify == true` (asks `review` role if all user requirements were met; if missing something concrete, triggers 1 targeted retry within `MaxReverify`).
- **8.3** Wire the same `max_reverify` flow into the interactive TUI (`internal/cli/shell.go` / `internal/ui/shell.go`) so both CLI and TUI share one tested code path.

### Step 8 Check
```text
go test -v ./internal/cli -run TestReverifyLoop
```

---

## Step 9: Big `/setting` (`/settings`) Modal (Left Sidebar + Right Detail Panel)

### Micro-steps
- **9.1** Register `/setting` and `/settings` in `slashCommands` inside `internal/ui/shell.go`.
- **9.2** Create `internal/ui/settings_modal.go` (Charm v2 `lipgloss/v2` + reusable `ConfirmModal`):
  - **Wide terminals (`width >= 80` cols) — Centered 2-pane Settings Modal:**
    ```text
    ╭─ Settings ──────────────────────────────────────────── [esc] close ─╮
    │  Categories      │  Verify & Limits                                 │
    │  ──────────────  │  ──────────────────────────────────────────────  │
    │  ▸ General       │  Token budget       [ 8000     ]                 │
    │    Profile       │  Max reverify       [ 2        ]  (0..5)         │
    │    AI & API Keys │  Send grace bar     [ 1500 ms  ]  (0 = instant)  │
    │    Orchestrator  │  Prompt enhancer    [ auto ▾   ]  (auto | off)   │
    │    Verify/Limits │  Semantic verify    [ off  ▾   ]  (on | off)     │
    │    Theme         │                                                  │
    │    Chat History  │  [s] Save changes · [r] Reset section            │
    ╰──────────────────┴──────────────────────────────────────────────────╯
    ↑/↓ section · tab focus panel · enter edit · s save · esc close
    ```
  - **7 Sections (left sidebar → right detail panel):**
    1. **General:** repo name/branch/HEAD (read-only), `ignore_paths`, retention days, rule files status (`AGENTS.md`/`CLAUDE.md`), MCP status.
    2. **Profile:** optional local display name (`user_name`), default role preference, active `.cos/config.toml` path (no cloud account required!).
    3. **AI & API Keys:** reuses existing `providers_view.go` list/add/edit/test/delete right inside the detail panel (OS keyring + masked hints only, **never** plaintext keys!).
    4. **Orchestrator:** toggle `auto` / `off`, view & edit role → profile mapping (`default`, `plan`, `implement`, `review`, `quick`).
    5. **Verify & Limits:** `token_budget`, `max_reverify` (0–5), `send_grace_ms`, `prompt_enhancer` (`auto`/`off`), `semantic_verify` (`on`/`off`), optional `type_checker` commands.
    6. **Theme:** live preview cards for `auto` / `dark` / `light` / `plain` (changes apply immediately!).
    7. **Chat History:** scrollable list of saved conversations (`Title`, `Branch`, `Model`, `Tokens`, `Messages`) with `Enter` jump to chat and `x` delete (opens shared **`ConfirmModal`** with `Danger: true` and descendant count!).
  - **Narrow terminals (`width < 80` cols):** clean stacked view — top category strip + full-width detail panel below (zero broken borders or overflow!).
  - **Safe persistence:** saves project settings to `.cos/config.toml` (via existing `SaveSetupConfig` helper — **zero API keys**!) and global key metadata to `~/.cos/providers.json` + OS keyring.
- **9.3** Add `internal/ui/settings_modal_test.go`:
  - Switch across all 7 sidebar sections with `↑`/`↓`.
  - Edit `max_reverify` (`2` → `3`, reject `9` as out of `0..5` bounds).
  - Switch theme (`dark` → `plain`) and confirm `ShouldUseColor("plain") == false` when non-TTY / plain.
  - Delete a chat from `Chat History` section → asserts `ConfirmModal` opens first with `Cancel` focused.
  - Render cleanly at `60`, `90`, and `130` columns with zero panic or border break.

### Step 9 Check
```text
go test -v ./internal/ui -run TestSettingsModal
```

---

---

## Step 10: Architecture Detection, Nested Workspaces & Zero-Token LLM Wiki Sync (Done)

- **`internal/parser/arch.go`:** Detects `monorepo`, `ddd`, `clean-architecture`, `layered-mvc`, `feature-modules`, and `go-standard-layout`, scans nested manifests up to depth **2** (e.g., `backend/` + `frontend/`), and builds `role_map` labeling every directory (`entrypoint`, `api/routes`, `service/usecase`, `domain/model`, `data/infra`, `worker/jobs`, `ui/frontend`, `tests`, `config`, `middleware`, `shared/util`, `docs/memory`).
- **`internal/parser/sync.go`:** Writes enriched `sitemap.json` v2 (`patterns`, `workspaces`, `role_map`, merged `frameworks`, `dirs`, `top_symbols`).
- **`internal/wiki/wiki.go`:**
  - **Respects existing human docs (`context/`):** imports every `.md` file into `memory_notes` + `memory_fts` (`note_kind = "wiki_doc"`) and **never modifies or deletes** human files.
  - **Generates/syncs `.cos/wiki/` (0 AI tokens, SHA-256 incremental skip):**
    - `.cos/wiki/README.md` — LLM Wiki router (links to `context/README.md` if present, architecture, workspaces, quick route, module index).
    - `.cos/wiki/modules/<slug>.md` — files, roles, caller counts, key signatures, dependencies, and linked decisions/docs.
    - `.cos/wiki/file-map.md` — files grouped by responsibility.
    - `.cos/wiki/dependencies.md` — module-to-module import summary.
- **Wired into `cos init`, `cos sync`, and `internal/rules/rules.go`** (`AGENTS.md` / `CLAUDE.md` now point to `.cos/wiki/README.md` and `context/README.md` if present).

---

## Step 11: Auto-Intent Ledger & Checkbox `/commit` / `/save-point` Modal (Done)

- **`internal/memory/intents.go`:**
  - `ExtractInlineIntent` captures a trailing `INTENT: <under 15 words>` line from AI edit responses (**zero extra API call!**) and strips it from the visible chat reply.
  - Pending intents persist cleanly in `.cos/cache/pending_intents.json` (gitignored).
  - `SummarizePendingIntents` builds the commit title and bulleted intent body with **zero extra AI calls**; `ClearCommittedIntents` removes only committed files' intents (uncommitted files keep theirs!).
- **`internal/ui/commit_modal.go`:** Checkbox file staging modal (`↑/↓` move, `Space` toggle, `a` toggle all safe files, `m` edit message, `i` edit intent, `Enter` → shared `ConfirmModal`, `Esc` cancel). Sensitive files (`.env`, `*.key`, `*.pem`) start **unchecked** with `!secret`.
- **Wired into `ask.go`, `commit.go`, `cli/shell.go`, and `ui/shell.go`** (`/commit`, `/save-point`, `/intent [note]`). Never runs `git push` automatically on commit!

---

## Phase 7.2.1 Gate Test (Run on Terminal with `gcc`)
```text
set CGO_ENABLED=1
go build -o cos.exe ./cmd/cos
go vet ./...
go test -v ./...
```

## Rules & Common Traps
- **Never block UI on clipboard errors:** show a quiet hint pointing to `/attach <path>`.
- **Never commit pasted images:** keep clipboard captures under `.cos/cache/attachments/` (gitignored).
- **Never run the 2-pass enhancer unconditionally:** trigger only on vague / 0-anchor prompts.
- **Hard cap `max_reverify` (0..5) and break on duplicate errors:** prevents infinite token-burning loops.
- **Only reverify retries share the same chat turn:** normal new `cos ask` calls stay stateless.
- **Reuse `providers_view.go` and `ConfirmModal` inside `/setting`:** zero duplicated UI logic or ad-hoc delete prompts.
- **Never store plaintext API keys** in `.cos/config.toml`, SQLite, or `~/.cos/providers.json`.
