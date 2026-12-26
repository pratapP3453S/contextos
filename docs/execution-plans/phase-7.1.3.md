# Phase 7.1.3 — Brand Logo Everywhere, Project Manager Knowledge Base & Diagrammatic Local Q&A

> **Goal:** Ship the official ContextOS C-cube logo across terminal and web, build a compact zero-token **Project Manager Knowledge Base** at `cos init` / `cos sync` (with clean Unicode diagrams for project and feature explanations), progressively cache general AI Q&A answers for later offline reuse, and politely hand off genuinely complex tasks to an AI API key or MCP.

## 1. Logo Integration
- **`cos-web`:**
  - `public/logo.png` (512×512 transparent, cropped, watermark-free) and `public/favicon.png` (64×64).
  - Wired into `index.html` favicon, navbar (`App.jsx`), and docs topbar (`DocsLayout.jsx`).
- **`cos` CLI (`internal/ui/brand.go`):**
  - 18×18 true-color ANSI half-block (`▀`) pixel art rendered beside `ContextOS` on the welcome screen (clean Unicode fallback under `NO_COLOR`/`plain`).

## 2. Zero-Bloat Project Manager Knowledge Base (`internal/wiki/knowledge.go`)
Generated deterministically inside `SyncWiki` (so `cos init`, `cos sync`, `cos commit`, and `cos mcp` keep it fresh at **0 AI tokens**):
- Stored at **`.cos/wiki/knowledge.json`** (SHA-256 skip when unchanged).
- Captures:
  1. Project identity & summary (`README.md`, `context/README.md`, or manifest description).
  2. Architecture patterns, frameworks, workspaces, and role distribution.
  3. Detected entrypoints (`cmd/*/main.go`, `src/main.*`, `app.module.*`, `manage.py`, etc.).
  4. Key scripts/commands (`package.json` scripts).
  5. Per-module card: file count, roles, top exported symbols, **`depends_on`**, **`used_by`**, and linked docs/ADRs.
  6. Top cross-module edges (`flow_edges`) for real architecture diagrams.

## 3. Progressive AI Q&A Memory (`.cos/memory/qa/`)
- When an API key answers a **general / explanation / overview** question (not an error, not a code diff/patch), `ask.go` saves a compact Markdown note (`<= 1.2 KB`) under `.cos/memory/qa/<slug>.md` and indexes it into `memory_notes` / `memory_fts` (`note_kind = "qa_note"`).
- Later offline questions match saved `qa_note` entries first at **0 tokens**.
- Deterministic `SyncWiki` rebuilds **never** overwrite `.cos/memory/qa/`.

## 4. Smarter Project-Manager Local Answering (`internal/cli/local_answer.go`)
- **Typo tolerance:** lightweight edit-distance `<= 2` on core question words (`projecct` → `project`, `architecure` → `architecture`, `featur` → `feature`, `modul` → `module`).
- **Natural phrasing cleanup:** handles `what is this about`, `what is X about`, `how does X work`, `flow of X`, `diagram of X`, `how to run`, `scripts`, `entrypoints`, `dependencies of X`, `explain project`, `explain <module>`.
- **Real Unicode diagrams:**
  - Project overview renders detected architecture/workspace flow boxes + top real module edges.
  - Feature/module explanation renders `used_by ──► ╭─ module ─╮ ──► depends_on` using real graph edges!
- **Clear complexity handoff:** coding, debugging, bug fixing, refactoring, test generation, optimization, security audits, or trade-off comparisons respond honestly with:
  - *"That goes beyond local static analysis — it needs AI reasoning. Add an API key with `/ai-provider`, or connect your editor via `/mcp`."* (plus `ctrl+o` hint showing already-packed context).

## 5. Verification Checklist (run locally with CGO / `gcc`)
- `CGO_ENABLED=1 go build -o cos.exe ./cmd/cos`
- `CGO_ENABLED=1 go test ./internal/wiki/... ./internal/ui/... ./internal/cli/...`
- `pnpm build` inside `cos-web`
- Smoke checks (no API key): launch `cos` (verify C-cube pixel logo + macOS-style rounded cards), test `hii`, `explain projecct`, `what is this about`, `what is <module> about`, `how to run`, and `fix the login bug`.
