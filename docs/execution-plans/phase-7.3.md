# Phase 7.3 — AI-Enriched Living LLM Wiki (`.cos/wiki/summaries/`)

> **Goal:** Bring the clarity and retrieval accuracy of human-maintained `context/README.md` wikis automatically into ContextOS — updated incrementally via AI (either API key or MCP host AI), strictly skipping unchanged modules (0 tokens), and clearly reporting exact staleness timestamp when AI is unavailable.

## 1. Storage Layout (Plain Markdown, Git-Shareable)
- **`.cos/wiki/summaries/<slug>.md`** — concise (`<= 1.2 KB`) AI-written summary per module (`Purpose`, `Key Responsibilities`, `Flows & Integrations`, `Gotchas`), stamped with `<!-- cos:ai-summary hash=<sha> updated=<RFC3339> provider=<name> -->`.
- **`.cos/wiki/summaries/_overview.md`** — concise repo overview + **Domain Quick Reference** table (`Module | Role | Key File | Key Symbol | Summary`), inspired by `context/README.md`.
- **`.cos/wiki/summaries/.state.json`** — tracks `last_ai_update`, `provider`, `model`, and per-module structural SHA-256 hash.
- Every saved summary is indexed into `memory_notes` / `memory_fts` (`note_kind = "wiki_summary"`) so `compiler.BuildContext` automatically injects it on future prompts.
- User-owned `context/` docs are **never** modified, and deterministic `SyncWiki` rebuilds **never** overwrite `.cos/wiki/summaries/`.

## 2. Incremental Update Triggers (Zero Runaway Token Burn)
1. **Manual:** `cos wiki status`, `cos wiki build [module|all]`, or `/wiki-build [module|all]` inside `cos`.
2. **On Commit (`cos commit` / `/save-point`):** refreshes **only** modules touched by committed files (`MaxModules = 2`).
3. **On AI Response (`ask.go`):** if a module directly linked to `compiled.Anchors` is stale/missing a summary, refreshes **at most 1 module** (`15s` timeout, non-fatal if rate-limited).
4. **Via MCP (`cos_save_wiki_summary`):** host editors (`agy`, Claude Code, Cursor) save concise summaries using their own AI subscription with **zero extra API key**.
5. **When AI is unavailable:** never errors or hides staleness — prints the exact last-updated timestamp, provider, and enriched module count (`FormatWikiStaleness`).

## 3. Local Read Integration
- `local_answer.go` prefers `.cos/wiki/summaries/<slug>.md` when answering `explain <module>` and `explain project` — giving plain-English business explanations even offline with 0 tokens.
- `cos_wiki` appends the matching AI summary when reading `modules/<slug>.md`.

## 4. Verification
- Pure-Go unit tests in `internal/wiki/enrich_test.go` (incremental SHA-256 skip, overview table, staleness message, MCP/shared `SaveModuleSummary` path).
- Local CGO build & full test run: `CGO_ENABLED=1 go test ./... && go build -o cos.exe ./cmd/cos`.
