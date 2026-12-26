# Phase 7: Beautiful, Minimal, Responsive CLI & Interactive `cos` Shell (Charm v2)

## Goal
Make `cos` feel like a polished, modern, minimal developer CLI (in the spirit of Antigravity CLI / Claude Code): clean startup header, live responsive layout across terminal widths, animated streaming Markdown responses, `@file` autocomplete from Radix Trie, `/slash` commands, `cos status` health card, interactive `cos setup` wizard, and automatic plain-text fallback when piped or `NO_COLOR=1`.

## Prerequisites
- **Phase 6 Gate Test passed.**
- Use **`charm.land/*/v2`** consistently — **never** mix `github.com/charmbracelet/*` v1 with `charm.land/*/v2`!

---

## Exact Files to Create / Edit

| File | Action | Responsibility |
| :--- | :--- | :--- |
| `internal/ui/theme.go` | Create | Minimal color palette (`auto`/`dark`/`light`/`plain`), TTY + `NO_COLOR` detection, `lipgloss/v2` styles, width breakpoints (`compact < 72`, `normal 72–110`, `wide > 110`) |
| `internal/ui/components.go` | Create | Compact banner, status badges (`OK`/`WARN`/`FAIL`/`PASS`), token-savings bar, clean responsive table, colored diff panel |
| `internal/ui/confirm_modal.go` | Create | **Shared reusable Confirmation Modal** (centered overlay card, title, short impact summary, `[Cancel]` / `[Confirm]` buttons, `←`/`→`/`Tab`/`y`/`n`/`Esc`, **default focus ALWAYS on safe Cancel/No**) |
| `internal/ui/markdown.go` | Create | `glamour/v2` Markdown renderer wrapped to live terminal width (with plain fallback) |
| `internal/ui/shell.go` | Create | Interactive `bubbletea/v2` chat shell (`cos` with no args): input box, spinner, streaming tokens, `@file` autocomplete, `/slash` commands, inline patch approval (`a`/`r`) |
| `internal/ui/ui_test.go` | Create | Theme/NO_COLOR tests, width-wrapping tests (50, 80, 120 cols), slash-command parser tests, headless Bubble Tea model update tests |
| `internal/cli/status.go` | Create | `cos status` (one-screen responsive repo + context + AI health card, `--json`) |
| `internal/cli/setup.go` | Create | `cos setup` (`huh/v2` interactive wizard for provider, model, token budget, theme, and env key check — never saves API key to disk!) |
| `internal/cli/root.go` | Edit | When `cos` runs with no subcommand and stdout is a TTY, launch `ui.RunShell(...)`; otherwise print clean help |
| `internal/cli/blast.go`, `why.go`, `verify.go`, `history.go`, `doctor.go` | Edit | Format output using `internal/ui` components (keeping `--json` output strictly raw JSON!) |

---

## Step 1: Fetch Charm v2 Dependencies & Inspect Exact APIs

### Micro-steps
- **1.1** Run:
  ```text
  go get charm.land/bubbletea/v2@latest
  go get charm.land/lipgloss/v2@latest
  go get charm.land/bubbles/v2@latest
  go get charm.land/glamour/v2@latest
  go get charm.land/huh/v2@latest
  ```
- **1.2** Verify exact v2 API signatures before writing a single line of UI code (never guess!):
  ```text
  go doc charm.land/bubbletea/v2 Model
  go doc charm.land/bubbletea/v2 NewView
  go doc charm.land/lipgloss/v2 NewStyle
  go doc charm.land/glamour/v2 NewTermRenderer
  go doc charm.land/huh/v2 NewForm
  ```
  *(Note: `bubbletea/v2` uses `View() tea.View` returning `tea.NewView(content)` — NOT `View() string`!)*

### Step 1 Check
```text
go mod verify
```

---

## Step 2: Theme, Width Breakpoints & TTY Detection (`internal/ui/theme.go`)

### Micro-steps
- **2.1** Define `IsTTY() bool` (checks `os.Stdout.Stat()` char device) and `ShouldUseColor(theme string) bool`:
  - Return `false` if `theme == "plain"`, `NO_COLOR != ""`, or `!IsTTY()`.
- **2.2** Define **minimal, calm, professional palette** (no rainbow clutter!):
  - Primary accent (soft indigo/blue), Success (muted green), Warning (amber), Error (soft red), Muted gray (borders, hints, metadata).
- **2.3** Define `LayoutWidth(termWidth int) int`:
  - Clamp safely (min `40`, max `120` for readable prose/chat).
  - Helper `Breakpoint(w int) string` → `"compact"` (`< 72`), `"normal"` (`72–110`), `"wide"` (`> 110`).
- **2.4** Unit test: `NO_COLOR=1` disables ANSI codes; `LayoutWidth(200)` caps at `120`; `LayoutWidth(0)` defaults safely to `80`.

### Step 2 Check
```text
go test -v ./internal/ui -run TestTheme
```

---

## Step 3: Reusable UI Components & Markdown (`components.go` & `markdown.go`)

### Micro-steps
- **3.1** `RenderBanner(width int, info BannerInfo) string`:
  - Minimal rounded box (NO giant ASCII art!), e.g.:
    ```text
    ╭─ cos v0.1.0 ─────────────────────────────────╮
    │ repo: contextos (main) · go, ts · 128 files  │
    │ ai:   gemini / gemini-2.5-flash · budget 8k  │
    ╰──────────────────────────────────────────────╯
    ```
  - On `compact` (`< 72` cols), wrap cleanly onto shorter stacked lines without overflowing or breaking borders!
- **3.2** `RenderTokenBar(used, budget, width int) string`: clean slim bar (`██████░░░░ 5,200 / 8,000 tokens`).
- **3.3** `RenderBadge(status string) string`: `PASS`, `OK`, `WARN`, `FAIL`, `APPLIED`, `REJECTED`.
- **3.4** `RenderTable(headers []string, rows [][]string, width int) string`: clean minimal header rule + auto-truncation on narrow terminals.
- **3.5** `RenderMarkdown(md string, width int, color bool) string` via `charm.land/glamour/v2` (`glamour.WithStylePath("dark")` or `"light"`, `glamour.WithWordWrap(width - 4)`); remember `glamour/v2` is a pure renderer so print with `lipgloss/v2` for terminal color downsampling. Fallback to raw `md` if `!color` or renderer errors.
- **3.6** `ConfirmModal` (`internal/ui/confirm_modal.go`) — **one shared modal for ALL confirmations in the TUI** (patch apply, delete provider, delete chat branch, commit/push, sensitive-file warning):
  - Centered minimal rounded card with subtle muted scrim, responsive width (`min(56, width-4)`).
  - Fields: `Title`, `Body` (1–3 short lines showing what will change, e.g., file count/path), `ConfirmLabel` (e.g., `Apply`, `Delete`), `CancelLabel` (`Cancel`), `Danger bool` (soft red confirm accent on destructive actions).
  - Keys: `←`/`→`/`Tab` switches focus, `Enter` activates focused button, `y` confirms, `n`/`Esc` cancels. **Default focus is ALWAYS `Cancel` (`false`)** so an accidental Enter never deletes data or edits disk!
  - *(Non-TTY / piped CLI commands keep plain `[y/N]` stdin prompts so scripts never hang.)*
- **3.7** Unit test rendering banner, token bar, table, Markdown, and `ConfirmModal` (asserts Enter on default focus cancels, `y` confirms, `n`/`Esc` cancels) at **50, 80, and 120 columns** asserting no panic and output stays valid.

### Step 3 Check
```text
go test -v ./internal/ui -run "TestComponents|TestMarkdown"
```

---

## Step 4: `cos status` & `cos setup` Wizard

### Micro-steps
- **4.1** Create `internal/cli/status.go` (`--json`):
  - One-screen responsive card showing: repo + active branch + HEAD SHA, dirty files count, indexed files/symbols/edges, detected frameworks, ADR + commit note counts, saved conversations count, active provider/model, API key status (`set` / `missing` — **never print the key value!**), token budget.
- **4.2** Create `internal/cli/setup.go`:
  - Uses `huh/v2` clean interactive form:
    1. Select provider (`gemini` / `anthropic` / `openai`).
    2. Input/select model name.
    3. Input token budget (`2000`, `4000`, `8000`, `16000`).
    4. Select theme (`auto` / `dark` / `light` / `plain`).
  - Saves selections to `.cos/config.toml` (never writes API keys to disk!).
  - Shows exact command to set the env var in PowerShell (`$env:GEMINI_API_KEY="..."`) and bash/zsh (`export GEMINI_API_KEY="..."`).

### Step 4 Check
```text
go build ./cmd/cos
./cos.exe status --repo . --json
```

---

## Step 5: Interactive Responsive `cos` Chat Shell (`internal/ui/shell.go`)

### Micro-steps
- **5.1** Build `ShellModel` implementing `tea.Model` (Charm v2!):
  - Handles `tea.WindowSizeMsg` → live reflow of banner, viewport, input, and help footer!
  - States: `idle`, `thinking` (spinner + live elapsed ms), `streaming` (append chunks via Bubble Tea `tea.Msg` channel), `reviewing_patch` (`a` Apply / `r` Reject / `d` toggle full diff).
- **5.2** Wire `/` **slash commands** directly to existing tested functions (zero duplicated logic!):
  - `/help` — compact command sheet
  - `/status` — inline health card
  - `/why <file|symbol>` — runs `why`
  - `/blast <file|symbol>` — runs `blast-radius`
  - `/commit` — runs `RunSmartCommit`
  - `/push` — runs `push`
  - `/model <name>` — switches active model in session
  - `/budget <num>` — changes token budget in session
  - `/history` — lists recent conversations
  - `/new` — starts a fresh conversation ID
  - `/exit` (or `Ctrl+C` twice / `Ctrl+D`) — quits cleanly
- **5.3** Wire **`@` file/symbol autocomplete** using `parser.SymbolTrie` + tracked file paths (typing `@auth` shows compact suggestion popup; `Tab` inserts it into input!).
- **5.4** Footer shortcut hint bar (muted gray, adapts to width): `enter send · / commands · @ context · ctrl+c quit`.
- **5.5** Hook into `internal/cli/root.go`: if invoked with **no subcommand** and `ui.IsTTY()`, launch `ui.RunShell(...)`; otherwise print Cobra help.
- **5.6** Write headless unit tests in `internal/ui/ui_test.go` sending synthetic `tea.WindowSizeMsg`, slash command inputs (`/help`, `/budget 4000`, `/new`), and `@` prefix lookup to `model.Update(...)` — confirm zero panics and correct state transitions!

### Step 5 Check
```text
go test -v ./internal/ui
```

---

## Step 6: Polish Existing CLI Commands (Non-Breaking!)

### Micro-steps
- **6.1** Update `blast.go`, `why.go`, `verify.go`, `history.go`, and `doctor.go` to render tables, badges, and token bars via `internal/ui`.
- **6.2** **CRITICAL:** Never print banners, ANSI colors, or spinners when `--json` is passed or stdout is not a TTY (keeps scripts/CI 100% clean!).

### Step 6 Check
Verify `--json` output parses cleanly with no ANSI escape codes:
```text
./cos.exe doctor --repo .
./cos.exe status --repo . --json
```

---

## Combined Steps Integration Check (All Phase 7 Together)
Test interactively in a real terminal:
1. Run `./cos.exe` with no args → banner + input + footer appear cleanly.
2. Resize terminal narrower and wider → layout reflows without broken borders.
3. Type `/help`, `/status`, `/new`, `@` autocomplete → all work smoothly.
4. Type `/exit` → returns to shell cleanly (cursor visible, terminal mode restored!).
5. Pipe output (`./cos.exe doctor | more`) → zero stray ANSI garbage.

---

## Final Full-Project Gate Test (Phase 1 through Phase 7)
```text
set CGO_ENABLED=1
go build -o cos.exe ./cmd/cos
go vet ./...
go test -v ./...
```

---

## Rules & Common Traps
- **Never mix Charm v1 and v2 imports:** Only `charm.land/*/v2`.
- **Check `go doc` for `bubbletea/v2`:** `View()` returns `tea.View`, not `string`.
- **Never corrupt terminal state:** Panic recovery / clean exit via Bubble Tea `p.Run()` restores cursor & screen.
- **Never pollute `--json`:** Raw JSON only when `--json` is set.
- **Never write API keys to `.cos/config.toml` or SQLite:** Only instruct users to export env vars.

## Done Checklist
- [ ] All Charm v2 packages installed with zero v1/v2 mixing.
- [ ] Banner, badges, token bar, tables, and Markdown render cleanly at 50, 80, and 120 cols.
- [ ] `cos status` and `cos setup` work cleanly and never print/store API keys.
- [ ] Interactive `cos` shell supports streaming, `/slash` commands, `@` autocomplete, inline diff approval, and live resize.
- [ ] `NO_COLOR=1` and `--json` outputs contain zero ANSI escape codes.
- [ ] Final Full-Project Gate Test (`build`, `vet`, `test ./...`) passes 100%!
