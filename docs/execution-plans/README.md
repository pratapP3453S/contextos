# ContextOS (`.cos`) — Step-by-Step Execution Plans (Go)

> **Instructions for any AI agent executing these plans:**  
> Follow the phases **strictly in order** (Phase 1 → Phase 7.2.1). Inside every phase, finish **one step at a time**: complete its micro-steps, run its **Step Check**, then move to the next step. Do **not** skip ahead, do **not** guess package APIs (check with `go doc` after `go get` if unsure), and do **not** start the next phase until the **Phase Gate Test** passes completely.

---

## Testing Ladder (Required in Every Phase)

```text
Micro-steps implemented
   └──► Step Check / Unit Test (that step alone works)
           └──► Next Step ...
                   └──► Combined Steps Test (all steps in this phase work together)
                           └──► Phase Gate Test (build + vet + ALL tests from Phase 1..N)
```

---

## Phase Index

| Phase | File | What You Build | Depends On |
| :--- | :--- | :--- | :--- |
| **1** | [phase-1.md](phase-1.md) | Go module, config (`viper`), SQLite + FTS5 schema (`modernc.org/sqlite`), `cobra` root, `cos init`, `cos doctor` | None |
| **2** | [phase-2.md](phase-2.md) | File walker, `xxHash`, **12 industry Tree-sitter grammars + framework detector**, Radix Trie, `symbols_fts`, `cos sync` + `fsnotify` | Phase 1 |
| **3** | [phase-3.md](phase-3.md) | `go-git` reader, `commits` sync, directed graph (`gonum/graph`), cycle-safe topo sort, branch switch, `cos blast-radius` | Phase 2 |
| **4** | [phase-4.md](phase-4.md) | LLM providers (Gemini, Anthropic, OpenAI + mock, streaming), knapsack compiler (`tiktoken-go`), chat DB, `cos ask`, `cos history` | Phase 3 |
| **5** | [phase-5.md](phase-5.md) | `.cos/memory/` Markdown store, smart `cos commit` (safe auto-stage + AI draft), `cos push`, `cos why` | Phase 4 |
| **6** | [phase-6.md](phase-6.md) | Patch checker (syntax, local imports, optional type-check for all 12 languages, doc links), `cos verify`, `cos ask` patch flow, E2E test | Phase 5 |
| **7** | [phase-7.md](phase-7.md) | **Beautiful, minimal, responsive CLI/TUI** (`charm.land/*/v2`): interactive `cos` chat shell, `/slash` commands, `@file` autocomplete, streaming Markdown, themed diffs, `cos status`, `cos setup` | Phase 6 |
| **7.1** | [phase-7.1.md](phase-7.1.md) | **MCP server (`go-sdk`), `AGENTS.md`/`CLAUDE.md` rule files, Local-only answers (no API key), project-folder guards & `/` command polish** | Phase 7 |
| **7.2** | [phase-7.2.md](phase-7.2.md) | **Multi-key AI vault (OS keyring), Orchestrator, Horizontal Sub-Chats, `cos graph`, 3-pane `/lanes` merge view & `Ctrl+O` live engine drawer** | Phase 7.1 |
| **7.2.1** | [phase-7.2.1.md](phase-7.2.1.md) | **In-flight prompt edit (`Ctrl+E`, replace/amend + context cache) & clipboard image/doc pasting (`Ctrl+V`, `/paste`, `/attach`)** | Phase 7.2 |

---

## 12 Supported Industry Languages (Tree-sitter, All Compiled Into Go Binary)

| # | Language | Common Frameworks Detected | Go Grammar Binding |
| :--- | :--- | :--- | :--- |
| 1 | **Go** | Gin, Fiber, Echo, Chi | `github.com/tree-sitter/tree-sitter-go/bindings/go` |
| 2 | **TypeScript / TSX** | Next.js, NestJS, Angular, React, Express, Fastify | `github.com/tree-sitter/tree-sitter-typescript/bindings/go` |
| 3 | **JavaScript / JSX** | Node.js, Express, React, Vue, Vite | `github.com/tree-sitter/tree-sitter-javascript/bindings/go` |
| 4 | **Python** | Django, FastAPI, Flask, PyTorch | `github.com/tree-sitter/tree-sitter-python/bindings/go` |
| 5 | **Java** | Spring Boot, Quarkus, Micronaut | `github.com/tree-sitter/tree-sitter-java/bindings/go` |
| 6 | **C#** | .NET / ASP.NET Core, Unity | `github.com/tree-sitter/tree-sitter-c-sharp/bindings/go` |
| 7 | **Rust** | Axum, Actix Web, Tokio | `github.com/tree-sitter/tree-sitter-rust/bindings/go` |
| 8 | **C** | Embedded, Linux / Systems | `github.com/tree-sitter/tree-sitter-c/bindings/go` |
| 9 | **C++** | Systems, Qt, Unreal / Game | `github.com/tree-sitter/tree-sitter-cpp/bindings/go` |
| 10 | **PHP** | Laravel, Symfony | `github.com/tree-sitter/tree-sitter-php/bindings/go` |
| 11 | **Ruby** | Ruby on Rails | `github.com/tree-sitter/tree-sitter-ruby/bindings/go` |
| 12 | **Kotlin** | Android, Ktor, Spring Boot | `github.com/fwcd/tree-sitter-kotlin/bindings/go` |

---

## Global Rules (Read Before Every Phase)

1. **Follow existing specs only:**
   - Architecture & Go stack: [../CONTEXTOS_GO_GUIDE.md](../CONTEXTOS_GO_GUIDE.md)
   - SQLite schema: [../DB_SCHEMA.md](../DB_SCHEMA.md)
2. **No bloat or heavy frameworks:**
   - No NestJS-style DI, no ORM (use `database/sql`), no heavy DDD boilerplate.
   - Keep `internal/cli/` thin: parse flags, call one package function, render via `internal/ui/`.
3. **Never hallucinate package APIs:**
   - After any `go get`, if you are unsure of a function signature, run `go doc <pkg>` before writing code.
4. **Stay inside the current phase:**
   - Create or edit **only** the files listed in that phase.
   - Never break or delete working tests from earlier phases.
5. **Windows & Cross-Platform Safety:**
   - Always store paths inside SQLite and `.cos/memory/` using forward slashes (`filepath.ToSlash`).
   - Always use `filepath.Join` for disk operations.
6. **Database Safety:**
   - Open SQLite with `WAL`, `busy_timeout = 5000`, `foreign_keys = ON`, and `SetMaxOpenConns(1)`.
   - Wrap multi-row writes in `WithTx`.
   - Remember: `FTS5` virtual tables do **not** cascade delete — always delete from `*_fts` explicitly.
7. **User & Security Safety:**
   - Never overwrite user files without showing a diff and asking `[y/N]` (default NO).
   - Never force-push (`git push --force`).
   - Never auto-stage secret files (`.env`, `.env.*`, `*.pem`, `*.key`, `id_rsa`, `id_ed25519`, `credentials.json`).
   - Never print, log, or save API keys inside SQLite or `.cos/config.toml`.
8. **Charm v2 Consistency (Phase 7):**
   - Use **`charm.land/*/v2`** everywhere — **never** mix v1 (`github.com/charmbracelet/*`) and v2 (`charm.land/*/v2`) imports.

---

## Environment Check (Run Once Before Phase 1)

```text
go version          # Required: Go 1.22+ (1.23+ recommended)
gcc --version       # Required from Phase 2 onward for go-tree-sitter (CGO_ENABLED=1)
git --version       # Required from Phase 3 onward
```

> **Note:** Phase 1 is pure Go (`modernc.org/sqlite`), so it builds even without `gcc`. Phase 2 onward requires `gcc` (on Windows: MSYS2/MinGW-w64 or TDM-GCC) and `CGO_ENABLED=1`.

---

## Final Module Layout (After Phase 7.2)

```text
contextos/
├── cmd/cos/main.go
├── internal/
│   ├── cli/          # cobra commands (root, init, sync, blast-radius, ask, history, graph, orchestrate, commit, push, why, verify, status, doctor, setup, mcp, providers)
│   ├── config/       # viper loader (.cos/config.toml), global providers.json, OS keyring SecretStore
│   ├── store/        # SQLite DB (schema v2), migrations, files, symbols, edges, commits, memory, nested chats, patches, FTS5
│   ├── parser/       # xxHash, walker, 12 Tree-sitter grammars, framework detector, Radix Trie, sync, watcher
│   ├── git/          # go-git wrapper + safe git CLI helpers (stage, commit, push, diff, blame, secret filter)
│   ├── graph/        # gonum directed graph, BFS blast radius, cycle-safe topo sort
│   ├── compiler/     # query match, BFS expansion, signature prune, greedy knapsack, tiktoken-go
│   ├── llm/          # Provider interface, model catalog: gemini, anthropic, openai, mock (with streaming)
│   ├── orchestrator/ # task-role classifier, profile picker, plan -> implement -> review + parallel lanes runner
│   ├── memory/       # .cos/memory/decisions & commits/{SHA}.md reader/writer
│   ├── rules/        # idempotent AGENTS.md & CLAUDE.md rule-block writer
│   ├── mcpserver/    # official Go MCP SDK stdio server, 6 tools, cos://sitemap, IDE config installer
│   ├── verify/       # diff parser, syntax check, local import check, optional type check, doc link check
│   ├── attach/       # clipboard image/doc reader (Windows/macOS/Linux), docx extractor, attachment chips
│   └── ui/           # Charm v2 theme, 3-zone shell, /ai-provider, horizontal split, graph_view, 3-pane lanes_view, Ctrl+O engine drawer
├── go.mod
└── go.sum
```
