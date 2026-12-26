# Phase 7.1: MCP Server, Agent Rule Files, Local Mode & Upgraded CLI/TUI UX

## Goal
Make `cos` feel complete and effortless in **every** setup — **API Key mode**, **MCP mode** (Antigravity / Claude Code / Cursor with zero ban risk and zero API key), and **Local-only mode** (useful answers even with no AI connected at all). Eliminate cheap copy-paste UX, auto-add clean 5-line agent instructions (`AGENTS.md` / `CLAUDE.md`) on `cos init`, and polish the `cos` shell so users just open `cos` and type naturally (no `cos ask` or `--dry-run` needed).

## Prerequisites
- **Phase 7 Gate Test passed.**
- Keep using **`charm.land/*/v2`** everywhere (never mix v1 and v2 Charm imports).
- Use the **official Go MCP SDK**: `github.com/modelcontextprotocol/go-sdk/mcp` (never use third-party `mark3labs/mcp-go`).

---

## How the 3 Modes Work Together (Same Local Go Engine)

| Mode | When Active | Who Owns the Chat | What User Gets |
| :--- | :--- | :--- | :--- |
| **API Key** | `GEMINI_API_KEY` / `ANTHROPIC_API_KEY` / `OPENAI_API_KEY` set | `cos` CLI (`.cos/index.db`) | Fresh stateless AI call per prompt, internal context hidden, streaming Markdown, patch verify + `[a/r]` apply, searchable history |
| **MCP** | `cos mcp` configured in Antigravity / Claude Code / Cursor | Host IDE / CLI | Zero API key, zero ban risk; warm in-memory Go engine + `ServerOptions.Instructions` + `AGENTS.md`/`CLAUDE.md` so the host AI calls `cos` first |
| **Local-Only** | No API key and outside MCP | `cos` CLI | Natural questions answered locally via Trie + FTS5 + graph + Git (`where is`, `who calls`, `what breaks`, `why`, `status`, `context`), plus `commit`, `push`, `verify` |

> **No copy-paste mode:** Keep only API Key + MCP (+ built-in Local mode). Keep `--dry-run` solely as a developer flag on `cos ask`.

---

## Exact Files to Create / Edit

| File | Action | Responsibility |
| :--- | :--- | :--- |
| `internal/rules/rules.go` | Create | Idempotent 5-line `AGENTS.md` & `CLAUDE.md` block (`<!-- cos:start --> ... <!-- cos:end -->`) |
| `internal/rules/rules_test.go` | Create | Fresh repo, preserve user content, idempotent re-run, `--no-rules` |
| `internal/mcpserver/server.go` | Create | Official MCP SDK server (`ServerOptions.Instructions`, warm DB/Trie/graph state, freshness check, stderr-only logging) |
| `internal/mcpserver/tools.go` | Create | 6 tools (`cos_context`, `cos_blast_radius`, `cos_why`, `cos_search`, `cos_verify_patch`, `cos_save_decision`) + `ToolAnnotations` |
| `internal/mcpserver/resource.go` | Create | Read-only `cos://sitemap` resource |
| `internal/mcpserver/mcp_test.go` | Create | Full offline tests via `mcp.NewInMemoryTransports()` |
| `internal/mcpserver/install.go` | Create | Print / safely merge `mcpServers` JSON for Antigravity, Claude Code, and Cursor |
| `internal/mcpserver/install_test.go` | Create | Empty file, merge alongside existing server, idempotent re-run, malformed JSON backup/error |
| `internal/cli/mcp.go` | Create | `cos mcp`, `cos mcp config`, `cos mcp install` commands |
| `internal/cli/init.go` | Edit | Guard `cos init` (require `.git`, manifest, or supported source file; allow `--force` override); write/update `AGENTS.md` & `CLAUDE.md` (unless `--no-rules`); print 1-line `cos mcp install` hint |
| `internal/ui/intent.go` | Create | Deterministic local router for natural questions & actions (0 AI calls, 0 network) |
| `internal/ui/intent_test.go` | Create | Pattern tests for greetings, status, search, blast radius, why, git actions, local brief fallback |
| `internal/ui/shell.go` | Edit | Clean 3-zone responsive layout, floating `/` + `@` popups, hidden context pill, local-mode answers, `/mcp` + `/context` + `/find` commands |
| `internal/ui/components.go` | Edit | Minimal top status bar (shows active mode: `AI: <model>` vs `Local · MCP ready`), muted context pill, compact `/` popup |
| `internal/ui/ui_test.go` | Edit | `/` popup navigation, hidden-context chat view, resize reflow at 50/80/120 cols |
| `internal/cli/root.go` | Edit | Walk upward for `.cos/` (like `git` finds `.git/`); launch `ui.RunShell` only when `.cos/` is found and stdout is a TTY, else print concise `"Run 'cos init' in a project first."` message |
| `internal/cli/status.go` | Edit | Show detected MCP configs (`antigravity` / `claude` / `cursor`) and rule file status (`AGENTS.md` / `CLAUDE.md`) |

---

## Step 1: Fetch Official Go MCP SDK & Verify Exact Signatures

### Micro-steps
- **1.1** Run:
  ```text
  go get github.com/modelcontextprotocol/go-sdk@latest
  ```
- **1.2** Verify exact API signatures before writing any MCP code (never guess!):
  ```text
  go doc github.com/modelcontextprotocol/go-sdk/mcp ServerOptions
  go doc github.com/modelcontextprotocol/go-sdk/mcp AddTool
  go doc github.com/modelcontextprotocol/go-sdk/mcp ToolAnnotations
  go doc github.com/modelcontextprotocol/go-sdk/mcp NewInMemoryTransports
  go doc github.com/modelcontextprotocol/go-sdk/mcp StdioTransport
  ```
- **1.3** Confirm `go doc` shows exact field types for `ToolAnnotations` (`ReadOnlyHint`, `DestructiveHint`, `IdempotentHint` — check whether each is `bool` or `*bool` in the installed version!).

### Step 1 Check
```text
go mod verify
```

---

## Step 2: Agent Rule Files on `cos init` (`internal/rules/`)

### Micro-steps
- **2.1** Define the exact concise marker block:
  ```markdown
  <!-- cos:start -->
  ## ContextOS (`.cos`) — Use First
  - Before searching or reading multiple files, call `cos_context` with your task.
  - Before editing shared code, call `cos_blast_radius` to see callers and tests.
  - Before refactoring old code, call `cos_why` to read intent notes and ADRs.
  - Before finalizing changes, call `cos_verify_patch` on your unified diff.
  - After making an important design choice, save a short note via `cos_save_decision`.
  <!-- cos:end -->
  ```
- **2.2** Implement `EnsureRuleFiles(repoRoot string) ([]string, error)` handling `AGENTS.md` and `CLAUDE.md`:
  - If file does not exist → create it with the marker block.
  - If file exists and contains both `<!-- cos:start -->` and `<!-- cos:end -->` → replace **only** the text between markers (preserving everything before and after!).
  - If file exists without markers → append `\n\n` + marker block (never overwrite user instructions!).
  - Write atomically via temp file + `os.Rename`.
- **2.3** Wire into `internal/cli/init.go`:
  - **Project-folder guard (before creating `.cos/`):** check whether the folder (or parent) contains `.git`, **or** has a known project manifest (`go.mod`, `package.json`, `pyproject.toml`, `requirements.txt`, `pom.xml`, `build.gradle*`, `*.csproj`, `Cargo.toml`, `composer.json`, `Gemfile`), **or** has at least one supported Tree-sitter source file (shallow scan, max depth 2, skip ignored/home-junk folders). If none match and `--force` is not set, exit non-zero with: `Not a code project (no .git, manifest, or supported source files found). Pass --force to initialize anyway.`
  - Add `--no-rules` bool flag (default `false`).
  - When false, call `rules.EnsureRuleFiles(repo)` and print updated filenames.
  - Add one quiet tip line: `Tip: connect Antigravity / Claude Code / Cursor with 'cos mcp install --target all'`.
- **2.4** Write `internal/rules/rules_test.go`:
  - Fresh temp repo creates `AGENTS.md` and `CLAUDE.md`.
  - Existing `CLAUDE.md` with custom text keeps every custom line intact.
  - Running `EnsureRuleFiles` twice creates **zero** duplicates.
  - Old block text between markers gets cleanly updated to the new block.
  - Add a guard test in `internal/cli/` confirming `cos init` refuses an empty/random folder (`only notes.pdf`) without `--force`, and succeeds when a `.go` file, manifest, `.git`, or `--force` is present.

### Step 2 Check
```text
go test -v ./internal/rules
```

---

## Step 3: Warm Local MCP Server (`internal/mcpserver/`)

### Micro-steps
- **3.1** Create `internal/mcpserver/server.go`:
  - Hold warm state: `repoRoot`, `cosDir`, `cfg`, `*store.DB`, `branchID`, `*parser.SymbolTrie`, `*graph.CodeGraph`, `mu sync.Mutex`.
  - **Logging golden rule:** Use `slog.New(slog.NewTextHandler(os.Stderr, nil))`. **Never** write banners, logs, or ANSI codes to `os.Stdout` — `stdout` belongs 100% to JSON-RPC frames!
  - `EnsureReady(ctx)` helper:
    - If `.cos/index.db` is missing, return a friendly error string: `"ContextOS is not initialized in this repo. Run 'cos init' first."` (never crash the server!).
    - If initialized and files changed (or branch switched) since last call, run a quick incremental sync + reload Trie/graph once inside `mu` (`xxHash` skips unchanged files in milliseconds).
  - Configure `mcp.NewServer` with `ServerOptions.Instructions`:
    ```text
    ContextOS (.cos) is active for this repository. Prefer cos_context over reading many files directly, cos_blast_radius before modifying shared code, cos_why before refactoring, and cos_verify_patch on proposed diffs. Record key architecture choices with cos_save_decision.
    ```
  - Export `NewServer(repoRoot string) (*mcp.Server, func() error, error)` and `RunStdio(ctx context.Context, repoRoot string) error` (using `&mcp.StdioTransport{}`).

- **3.2** Create `internal/mcpserver/tools.go` registering **6 tools** via generic `mcp.AddTool`:
  - Remember `jsonschema` tags: omit `,omitempty` only on required fields; put `,omitempty` on optional fields!
  - Return app-level errors as `&mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}` so the host AI can read and recover.

  | Tool | Input Struct (JSON keys) | `ReadOnlyHint` | Output Summary |
  | :--- | :--- | :--- | :--- |
  | `cos_context` | `query` (req), `budget` (opt), `files` (opt `[]string`) | `true` | Packed topo-ordered Markdown context + ADRs + `used_tokens`, `baseline_tokens`, `saved_pct`, `skipped_count` |
  | `cos_blast_radius` | `target` (req), `depth` (opt, default 3) | `true` | Direct callers (depth 1), transitive callers, related test files |
  | `cos_why` | `target` (req), `limit` (opt, default 10) | `true` | Blame + commit timeline + intent notes + ADRs |
  | `cos_search` | `query` (req), `scope` (opt: `symbols\|memory\|all`), `limit` (opt, default 15) | `true` | Trie prefix + FTS5 matches (`file:line`, signature, snippet) |
  | `cos_verify_patch` | `diff` (req), `run_typecheck` (opt bool) | `true` | In-memory checks: `passed` + list of `syntax`/`import`/`typecheck`/`doclink` issues (never writes disk!) |
  | `cos_save_decision` | `title` (req), `body` (req), `target_path` (opt) | `false` *(non-destructive)* | Writes `.cos/memory/decisions/<slug>.md` + updates `memory_fts`. **Validate slug** (lowercase alphanumeric + `-`, no `..`, no `/`, no `\`). |

- **3.3** Create `internal/mcpserver/resource.go`:
  - Register `cos://sitemap` via `server.AddResource`: returns JSON containing active branch, HEAD SHA, detected frameworks, directory file counts, total symbols/edges, and ADR count.

- **3.4** Write `internal/mcpserver/mcp_test.go` using **`mcp.NewInMemoryTransports()`**:
  - Connect an `mcp.Client` to `mcp.Server` in memory (100% offline, instant!).
  - Assert `Initialize` result includes non-empty `Instructions`.
  - Assert `ListTools` returns all 6 tool names and the 5 read-only tools have `ReadOnlyHint == true`.
  - Call `cos_context`, `cos_blast_radius`, `cos_why`, `cos_search`, `cos_verify_patch` (both clean & syntax-broken diff!), `cos_save_decision` (including `../evil` title rejection check!), and read `cos://sitemap`.
  - Test against an **uninitialized** temp repo: confirm `cos_context` returns `res.IsError == true` with `"cos init"` guidance instead of crashing.

### Step 3 Check
```text
set CGO_ENABLED=1
go test -v ./internal/mcpserver -run "TestMCPServer"
```

---

## Step 4: `cos mcp`, `cos mcp config` & Safe `cos mcp install`

### Micro-steps
- **4.1** Create `internal/mcpserver/install.go`:
  - Exact verified target paths:
    - `antigravity`: project `.agents/mcp_config.json` (global: `~/.gemini/antigravity/mcp_config.json`)
    - `claude`: project `.mcp.json` (global: `~/.claude.json`)
    - `cursor`: project `.cursor/mcp.json` (global: `~/.cursor/mcp.json`)
  - Entry shape (local stdio works identically across all 3 via `mcpServers` + `command`/`args`!):
    ```json
    {
      "mcpServers": {
        "cos": {
          "command": "<abs-path-to-cos-or-cos>",
          "args": ["mcp", "--repo", "<abs-repo-path>"]
        }
      }
    }
    ```
    *(Note: for Antigravity remote HTTP servers it uses `"serverUrl"`, but `cos mcp` is local stdio so `"command"` + `"args"` is correct everywhere.)*
  - `InstallConfig(target, repoRoot string, global bool) (string, error)`:
    - Read existing JSON into `map[string]any` (if file missing, start fresh `{}`).
    - **If existing JSON is invalid/corrupt:** do **not** overwrite it — return a clear error with path!
    - Preserve every existing top-level key and every other server inside `mcpServers`; set only `mcpServers["cos"]`.
    - Write formatted JSON atomically (`json.MarshalIndent` + temp file + `os.Rename`).
  - `DetectInstalled(repoRoot string) []string` (used by `cos status` and `/mcp`).
- **4.2** Create `internal/cli/mcp.go`:
  - `cos mcp` — runs `mcpserver.RunStdio(ctx, repo)`.
  - `cos mcp config [--target all|antigravity|claude|cursor]` — prints copy-free setup guide / exact JSON.
  - `cos mcp install --target <antigravity|claude|cursor|all> [--global]` — merges config safely and prints exact file(s) updated + reminder to restart/reload the IDE.
- **4.3** Write `internal/mcpserver/install_test.go`:
  - Empty dir creates `.agents/mcp_config.json` / `.mcp.json` / `.cursor/mcp.json`.
  - Pre-existing `{"mcpServers":{"other":{"command":"node"}}}` keeps `"other"` intact while adding `"cos"`.
  - Re-running install is idempotent.
  - Invalid JSON returns error and leaves original file untouched!

### Step 4 Check
```text
go test -v ./internal/mcpserver -run TestInstall
```

---

## Step 5: Local-Only Intent Router (Smart Answers With ZERO API Key!)

### Micro-steps
- **5.1** Create `internal/ui/intent.go` with pure deterministic Go routing (0 LLM calls, 0 network, instant):
  ```go
  type IntentKind int
  const (
      IntentSlash IntentKind = iota // starts with '/'
      IntentGreeting                // hi, hello, hey, help, what can you do
      IntentStatus                  // status, overview, branch, frameworks, repo info
      IntentFind                    // where is X, find X, search X, show symbols in X
      IntentBlast                   // what breaks if X, who calls X, impact of X, blast X
      IntentWhy                     // why X, history of X, who changed X, recent commits
      IntentGitAction               // commit, push, sync, doctor, mcp, setup
      IntentAsk                     // everything else (uses AI if key set, else rich Local Context Brief)
  )
  func ClassifyInput(raw string) (kind IntentKind, arg string)
  ```
- **5.2** Keep pattern rules simple, exact, and predictable (case-insensitive trimmed strings + prefix/keyword match — no fragile regex soup!).
- **5.3** When `IntentAsk` runs with **no API key configured**:
  - Call `compiler.BuildContext(...)` locally.
  - Render a clean, genuinely useful **Local Context Brief** (not a raw prompt dump!):
    - Matching files & key symbols (with `file:line` and signatures)
    - Direct callers / related test files
    - Matching ADRs / commit intent notes
    - Token bar showing how small the context is vs raw files
    - One muted tip: `Local mode · run /setup to add an API key, or /mcp to connect Antigravity / Claude / Cursor.`
- **5.4** When `IntentAsk` runs **with an API key configured**:
  - Send a **fresh stateless request** to the AI (only packed `.cos` context + current user question — never dump old history unless user explicitly runs `--continue`).
  - Save **only** the user's raw question + AI's reply in `messages`. Store internal context strictly as rows in `message_context_items`.
  - Render a **tiny muted pill** above the AI reply: `context: 4 items · 920 tok · 84% saved` — **never** show raw packed prompt text in the chat transcript!
- **5.5** Write `internal/ui/intent_test.go` covering every `IntentKind` (including edge cases like `"where is ValidateToken?"`, `"what breaks if I touch auth/jwt.go"`, `"why did we switch to JWT"`, `"hi"`, `"/blast auth.go"`, `"add rate limiting to invoices"`).

### Step 5 Check
```text
go test -v ./internal/ui -run TestIntent
```

---

## Step 6: Project Guard for `cos` & Polished Minimal 3-Zone Shell

### Micro-steps
- **6.1** Update `internal/ui/components.go`:
  - **Minimal Top Status Bar** (replaces bulky startup box during chat — 1–2 lines max, clean hairline border, reflows at `< 72` cols):
    ```text
    cos · contextos (main) · go, ts · 128 files · AI: gemini-2.5-flash
    ```
    (When no API key: `cos · contextos (main) · go, ts · 128 files · Local · MCP ready`.)
  - **Context Pill:** `context: 4 items · 920 tok · 84% saved` (muted gray, compact).
  - **Floating Popup Menu** (`RenderPopup`): renders directly above the input box for **both `/` commands and `@` files/symbols**, highlighting the active selection row cleanly, capped at 6 visible rows so narrow terminals never break!
- **6.2** Update `internal/ui/shell.go`:
  - **3-zone live responsive layout** (reflows on `tea.WindowSizeMsg`):
    1. Top status bar (1–2 lines)
    2. Scrollable transcript (`bubbles/v2/viewport`) — clean `❯ <user input>` + optional muted context pill + `glamour/v2` Markdown reply
    3. Pinned input composer + optional floating `/` or `@` popup + 1-line muted footer (`enter send · / commands · @ files · tab complete · ctrl+c quit`)
  - **Complete `/` slash command list** (fuzzy-filtered popup as soon as you type `/`, zero flags like `--dry-run` needed):
    - `/status`, `/context <query>`, `/find <query>`, `/blast <target>`, `/why <target>`, `/verify <diff-file>`, `/commit`, `/push`, `/history`, `/sync`, `/mcp`, `/setup`, `/doctor`, `/model <name>`, `/budget <num>`, `/new`, `/help`, `/exit`
  - **`/mcp` view inside shell:** lists whether Antigravity / Claude Code / Cursor configs are detected, and offers direct install keys (`1` Antigravity · `2` Claude · `3` Cursor · `a` All · `esc` Back).
  - **Inline patch review:** when AI returns a diff, show verify badge (`PASS` / `FAIL`) + colored diff + blast radius + `[a] Apply  [r] Reject  [d] Toggle diff` — pressing `[a]` opens the shared **`ConfirmModal`** (Phase 7 `internal/ui/confirm_modal.go`, default focus `Cancel`) before touching disk!
  - **All TUI confirmations reuse `ConfirmModal`:** patch apply, commit/push confirmation, sensitive-file warning, and overwriting/installing MCP configs via `/mcp`. (Non-TTY CLI flags keep plain `[y/N]`.)
  - **Escape hatch:** typing `cos ask ...` is still supported on the shell command line for scripts, **never** required inside the interactive `cos` UI.
- **6.3** Update `internal/cli/root.go`:
  - Add `findCosRoot(startDir string) (string, bool)` that walks **upward** looking for `.cos/` (just like `git` finds `.git/` — so running `cos` inside `src/auth/` still works!).
  - When `cos` runs with no subcommand:
    - If no `.cos/` is found anywhere upward: print `No ContextOS (.cos) project found here. Run 'cos init' inside a code project first.` and exit `1`.
    - If `.cos/` is found and `ui.IsTTY()`: launch `ui.RunShell(...)` rooted at that `.cos` folder.
    - If `.cos/` is found and stdout is not a TTY: print Cobra help.
- **6.4** Update `internal/cli/status.go`:
  - Add `mcp_configs` (`[]string`) and `rule_files` (`AGENTS.md`, `CLAUDE.md`) to both the status card and `--json` output.
- **6.5** Update `internal/ui/ui_test.go`:
  - Test `findCosRoot` finds `.cos/` from a nested subfolder and returns `false` when absent.
  - Test typing `/` opens command popup and filtering `/bl` selects `/blast`.
  - Test chat transcript rendering hides raw packed prompt text (asserts secret marker inside packed context does **not** appear in `View()` while muted pill does!).
  - Test resize reflow at `50`, `80`, and `120` columns with zero panics.

### Step 6 Check
```text
go test -v ./internal/ui
```

---

## Combined Steps Integration Check (All Phase 7.1 Together)
1. **MCP stdio cleanliness test (CRITICAL):**
   Send a single JSON-RPC `initialize` line to `./cos.exe mcp --repo <temp-git-repo>` and confirm **stdout contains valid JSON-RPC only** (zero banners, zero logs, zero ANSI codes!).
2. **Rule files test:** Run `./cos.exe init --repo <temp-git-repo>` twice → confirm `AGENTS.md` and `CLAUDE.md` exist with **exactly 1** `<!-- cos:start -->` block.
3. **MCP config merge test:** Run `./cos.exe mcp install --target all --repo <temp-git-repo>` → confirm `.agents/mcp_config.json`, `.mcp.json`, and `.cursor/mcp.json` all exist and stay valid JSON.
4. **Project-guard & local mode test:**
   - Run `./cos.exe` and `./cos.exe init` in an empty/random folder (e.g., containing only `notes.pdf`) → confirm `cos init` refuses cleanly (unless `--force`) and `cos` exits with `"Run 'cos init' inside a code project first."`.
   - Open `./cos.exe` inside a real initialized repo (and from a nested subfolder like `src/`) with **no API key**:
     - Confirm it opens straight into the live 3-zone shell.
     - Ask `status`, `where is main`, `who calls ...`, `why ...`, and an open-ended question → all give real, clean answers with zero crash.
     - Type `/` → floating popup filters and completes with Tab/Enter.
     - Type `/mcp` → shows installed IDE configs.
     - Type `/exit` → clean terminal restore, cursor visible.

---

## Final Phase 7.1 Gate Test (All Phases 1 through 7.1)
```text
set CGO_ENABLED=1
go build -o cos.exe ./cmd/cos
go vet ./...
go test -v ./...
```

---

## Rules & Common Traps
- **Stdio purity:** In `cos mcp`, NEVER write anything except MCP JSON-RPC frames to `os.Stdout`. All logs go to `os.Stderr`.
- **Use official MCP SDK only:** `github.com/modelcontextprotocol/go-sdk/mcp` (check `go doc` for `ToolAnnotations` field types after `go get`).
- **Keep `AGENTS.md` / `CLAUDE.md` edits safe:** Replace **only** between `<!-- cos:start -->` and `<!-- cos:end -->`.
- **Never corrupt existing MCP JSON configs:** Abort with error on malformed JSON instead of overwriting.
- **No path traversal:** Validate `cos_save_decision` slug strictly (alphanumeric + `-` only).
- **Never dump raw context into `messages.content`:** Keep chat clean and readable; store context refs in `message_context_items`.
- **No copy-paste UX:** Keep only API Key mode + MCP mode + built-in Local mode.
- **Default safe:** `[a]` applies, Enter alone never modifies disk.

## Done Checklist
- [ ] Official `github.com/modelcontextprotocol/go-sdk` installed and signatures verified via `go doc`.
- [ ] `cos init` idempotently writes `AGENTS.md` and `CLAUDE.md` (with `--no-rules` opt-out).
- [ ] All 6 MCP tools + `cos://sitemap` + `ServerOptions.Instructions` pass `NewInMemoryTransports()` tests.
- [ ] `cos mcp` emits strictly JSON-RPC on stdout (all logs on stderr).
- [ ] `cos mcp install` merges safely for Antigravity, Claude Code, and Cursor without touching other servers.
- [ ] `cos init` refuses random non-project folders (unless `--force`); `cos` walks upward for `.cos/` and exits cleanly if none exists.
- [ ] Local-only mode answers normal questions (`where`, `find`, `who calls`, `what breaks`, `why`, `status`, local context brief) with zero API key.
- [ ] Chat view hides raw packed context and shows only user prompt + subtle pill + Markdown reply.
- [ ] Floating `/` and `@` popups work cleanly and reflow at 50, 80, and 120 cols.
- [ ] Final Gate Test (`go build`, `go vet`, `go test -v ./...`) passes 100%!
