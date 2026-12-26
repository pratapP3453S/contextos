# Phase 7.1.2 — Human-Friendly Local Assistant, Chat-First Shell & Command Audit

> **Goal:** Make `cos` immediately clear, warm, and genuinely useful **before** any API key is added, keep internal plumbing collapsed until `Ctrl+O`, keep previous chat messages visible at all terminal heights, and fix broken/missing slash commands.

## 1. Problems Found in Real Usage
1. **Previous messages clipped off screen:** `viewportHeight()` subtracted a fixed constant instead of the actual height of header + drawer + popup + composer + chips + hint. Long local replies (30+ raw file bullets) pushed user messages off-screen.
2. **Internal noise in chat:** `runLocalBrief()` dumped raw `(~711 tok)` file lists straight into chat replies instead of keeping raw packed details inside `Ctrl+O`.
3. **Robotic local responses:** Prompts like `hii`, `explain project`, and `explain this feature` missed `IntentGreeting` or matched literal words like `"project"` inside file names (`project.orm-entity.ts`).
4. **Missing/broken commands:** `/clear` and `/wiki` were absent; `/setup` returned an error instead of opening `/setting`; `/why` with no target failed even though `ClassifyInput("history")` returned `IntentWhy, ""`.
5. **Onboarding clarity:** Welcome screen needed clear "Try asking" examples and quick commands (`/ai-provider`, `/mcp`, `/help`, `/update`).

## 2. Architecture Changes
- **`internal/ui/intent.go`** — expand natural greetings (`hii`, `heyy`, `namaste`, `good morning`, `how are you`, `thanks`, `ok`, etc.). Keep existing `IntentAsk` / `IntentStatus` contracts untouched.
- **`internal/cli/local_answer.go`** (new) — human-readable zero-token Local Assistant:
  - Project overview (`explain project`, `architecture`, `structure`, `modules`, `tech stack`, `languages`, `files`) reads `.cos/sitemap.json`, `README.md`, `.cos/wiki/README.md`, and `context/README.md`.
  - Feature explanation (`explain <X>`, `how does <X> work`, `what is <X>`) strips filler words, prefers `.cos/wiki/modules/<name>.md` and `context/` docs, shows top 5 relevant files & symbols cleanly (no raw token dump), and asks a clarifying question listing real modules when no topic matches.
  - Full packed file list + token breakdown go into `ReasoningSummary` so **`Ctrl+O`** expands them on demand.
  - Adds `readWikiPage(repo, page)` for `/wiki [page]` and `recentCommitsText(repo, limit)` for `/why` with no target.
- **`internal/ui/brand.go`** — restores `❯ ` inside `RenderComposerBox`, wraps text cleanly in `RenderUserCard`, and adds clear "Try asking" & "Commands" instructions to `RenderWelcomeScreen`.
- **`internal/ui/shell.go`** — calculates `viewportHeight()` from exact rendered chrome line counts, keeps `EngineDrawer` hidden when idle and strictly 1 line when collapsed, adds `/clear`, `/wiki`, `/setup` → Settings modal, contextual greeting reply, and `PgUp`/`PgDn` chat scrolling.
- **`internal/cli/shell.go`** — routes `OnLocalAskMeta` to `runLocalAnswer`, adds `/wiki`, and makes `/why` with empty target show recent commits.

## 3. Verification Checklist (run locally with CGO / `gcc`)
- `CGO_ENABLED=1 go build -o cos.exe ./cmd/cos`
- `CGO_ENABLED=1 go test ./internal/ui/... ./internal/cli/...`
- Manual smoke checks inside a real repo with no API key:
  1. Launch `cos` → clean full-screen welcome with logo + clear instructions.
  2. Type `hii` → short friendly reply (no raw file list).
  3. Type `explain project` → clean overview using sitemap + README + modules.
  4. Type `explain this feature` → asks which module/feature to explain, listing detected modules.
  5. Type `explain <module>` → concise summary; press `Ctrl+O` to verify full packed details expand.
  6. Send 4+ messages → verify previous user cards and replies remain visible and `PgUp`/`PgDn` scroll cleanly.
  7. Run `/help`, `/status`, `/wiki`, `/why`, `/clear`, `/setup`, `/update`.
