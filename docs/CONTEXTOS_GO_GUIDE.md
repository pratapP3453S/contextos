# ContextOS (`.cos`) — Complete Go Guide

> **Smart, local memory and context tool for AI coding — built in Go.**  
> *Note: This is the active **Go** guide. For SQLite tables & chat storage, see [DB_SCHEMA.md](DB_SCHEMA.md). The other two files in `docs/` are the older Rust reference docs.*

---

## 1. What Problem Does It Solve? (Quick Intro)

When we ask AI (Gemini, Claude, ChatGPT) to fix a bug or add a feature, four common problems happen:

1. **Too many tokens (High cost):** The AI reads full files or whole folders just to fix 5 lines.
2. **Wrong guesses (Hallucinations):** With too much or messy code, AI invents functions that do not exist or breaks other files.
3. **No reason ("The Why"):** `git blame` tells *who* changed a line and *when*, not *why* it was changed.
4. **Branch confusion:** When you switch Git branches, AI vector indexes often keep old data.

### How `.cos` Solves It (In 3 Simple Steps)

1. **Read locally:** It checks your code and Git history on your laptop using Go (0 AI tokens used).
2. **Pick only what matters:** It finds the exact functions and files related to your task and trims them to fit your token limit.
3. **Check the answer:** Before changing your files, it checks the AI's code for syntax errors and missing imports.

```mermaid
flowchart LR
    A["1. Run cos command"] --> B["2. Read .cos index + Git"]
    B --> C["3. Pick only needed code"]
    C --> D["4. Send small prompt to AI"]
    D --> E["5. Check AI code"]
    E --> F["6. Review diff (y/n)"]
```

---

## 2. Vision & Core Principles

### Vision
Just like `.git` tracks your **code**, `.cos` tracks your **code context and team decisions** right inside your project folder. Any developer can clone the repo, run `cos`, and get better AI help at a much lower token cost.

### 4 Core Principles

| Principle | Simple Meaning |
| :--- | :--- |
| **90/10 Rule (Local First)** | Most work (parsing code, searching, checking files) runs locally on your CPU for free. AI is called only when thinking or code writing is needed. |
| **Structured Wiki, Not Blind Search** | Instead of cutting code into random 500-token chunks, `.cos` maps real functions, imports, and call links. |
| **Git-Native** | Context is tied to your current Git branch and commit ID. Switch branches and context stays right. |
| **Remember "The Why"** | Every important commit or decision can store a short note explaining *why* it was done. |

### Visual: Local Work vs. AI Work (90/10 Rule)

```mermaid
flowchart TD
    Q["Developer Action"] --> T{"What is needed?"}
    T -->|"Exact file/symbol or keyword"| L1["Local: Radix Trie + SQLite FTS5"]
    T -->|"Changed files / imports"| L2["Local: xxHash + Tree-sitter + Graph"]
    T -->|"cos commit with --intent"| L3["Local: Save note to .cos/memory/"]
    T -->|"cos why (single commit/ADR)"| L4["Local: Git blame + Markdown note"]

    T -->|"Fuzzy question (no file name)"| A1["AI: Map question to likely files"]
    T -->|"cos commit without --intent"| A2["AI: Short summary of 'why' from diff"]
    T -->|"cos ask code change"| A3["AI: Write patch using small prompt"]
    T -->|"cos why (many old commits)"| A4["AI: Combine notes into one summary"]
```

---

## 3. High-Level Architecture (Go Version)

```mermaid
flowchart TD
    Dev["Developer Terminal"] --> CLI["cos CLI (Cobra)"]
    CLI --> Sync["Sync Engine (Goroutines + fsnotify)"]

    subgraph LOCAL ["Local Data inside .cos/"]
        Cache["File Hashes (xxHash) & Parse Cache"]
        Trie["Radix Trie (In-Memory Symbol Lookup)"]
        DB["SQLite DB (.cos/index.db + FTS5)"]
        Mem["Memory Notes (.cos/memory/*.md)"]
    end

    Sync --> Cache
    Sync --> Parser["Code Parser (go-tree-sitter)"]
    Parser --> Trie
    Parser --> DB
    CLI --> Git["Git Reader (go-git)"]
    Git --> DB

    DB --> Graph["Dependency Graph (gonum/graph)"]
    Graph --> Compiler["Context Builder: BFS + Order + Token Limit"]
    Trie --> Compiler
    Mem --> Compiler

    Compiler --> LLM["AI API (Gemini / Claude / OpenAI)"]
    LLM --> Verify["Code Checker (tree-sitter + optional go vet / tsc)"]
    Verify --> Out["Terminal Diff (Apply y / Reject n)"]
```

### Fast Local Sync (Why It Skips Unchanged Files)

```mermaid
flowchart LR
    F["File saved / changed"] --> H["Compute xxHash fingerprint"]
    H --> C{"Same hash as cache?"}
    C -->|"Yes"| S["Skip parsing (0 ms, 0 tokens)"]
    C -->|"No"| P["Parse with Tree-sitter"]
    P --> U["Update Trie + SQLite + Graph"]
```

### The `.cos/` Folder Layout

```text
my-project/
├── .git/
├── .cos/
│   ├── config.toml          # Settings: token limit, AI provider, ignored folders
│   ├── index.db             # SQLite DB: files, symbols, edges, FTS5 search
│   ├── cache/               # Saved file hashes and parsed syntax info
│   ├── memory/
│   │   ├── decisions/       # Architecture Decision Records (ADRs) in Markdown
│   │   └── commits/         # Short "why" notes named by commit SHA (SHA.md)
│   └── sitemap.json         # Simple folder & module overview
└── src/
```

---

## 4. Go Technology Stack (Frameworks & Libraries)

Go fits well here: fast single binary, easy parallel work with **goroutines**, simple to read, and easy to build across OSes.

| Need | Go Library / Tool | Why We Use It |
| :--- | :--- | :--- |
| **CLI Commands** | `github.com/spf13/cobra` | Clean commands like `cos init`, `cos ask`, `cos why`. |
| **Interactive TUI / CLI** | Charm v2 (`charm.land/bubbletea/v2`, `lipgloss/v2`, `bubbles/v2`, `glamour/v2`, `huh/v2`) | Minimal, responsive chat shell, streaming Markdown, forms, and themed diffs. |
| **Config File** | `github.com/spf13/viper` | Reads `.cos/config.toml` and environment variables easily. |
| **Code Parsing (CST/AST)** | `github.com/tree-sitter/go-tree-sitter` + 12 language grammars | Official modular parser bindings (uses CGO). Supports Go, TS/TSX, JS/JSX, Python, Java, C#, Rust, C, C++, PHP, Ruby, Kotlin. |
| **Symbol Prefix Lookup** | `github.com/hashicorp/go-immutable-radix/v2` | Thread-safe radix tree with Go generics for fast prefix search. |
| **Dependency Graph** | `gonum.org/v1/gonum/graph` | Builds directed graphs, runs BFS, and cycle-safe ordering (`topo.TarjanSCC`). |
| **Git Operations** | `github.com/go-git/go-git/v5` | Reads commits, branches, diffs, and blame in pure Go (uses `git` CLI for diff/blame/stage/push). |
| **Local Database** | `modernc.org/sqlite` (or `mattn/go-sqlite3`) | `modernc.org/sqlite` is pure Go with FTS5 built-in. (`go-sqlite3` needs CGO and `-tags fts5`.) |
| **File Watcher** | `github.com/fsnotify/fsnotify` | Watches saved files and updates the index in the background. |
| **Fast Hashing** | `github.com/cespare/xxhash/v2` | Gives each file a quick fingerprint to skip unchanged files. |
| **Token Counting** | `github.com/pkoukk/tiktoken-go` | Exact token count for OpenAI; good estimate for Gemini/Claude. |
| **Diffing** | Unified-diff parser + `github.com/sergi/go-diff` | Clean hunk parsing, in-memory patch checks, and colored line diffs. |
| **HTTP / Streaming** | Standard `net/http` + `context` | Built-in Go client for calling AI APIs with SSE streaming and timeouts. |
| **Concurrency** | Goroutines + Channels + `sync` | Parses many files in parallel without blocking the CLI. |

### Supported Languages & Frameworks (Out of the Box)

All 12 languages are parsed by one Go binary using official/community Tree-sitter bindings, and frameworks are detected from project manifest files (`go.mod`, `package.json`, `pyproject.toml`, `pom.xml`, `*.csproj`, `Cargo.toml`, `composer.json`, `Gemfile`):

- **Go** (Gin, Fiber, Echo, Chi) · **TypeScript / TSX** (Next.js, NestJS, Angular, React, Express, Fastify) · **JavaScript / JSX** (Node.js, Express, React, Vue, Vite) · **Python** (Django, FastAPI, Flask, PyTorch)
- **Java** (Spring Boot, Quarkus, Micronaut) · **C#** (ASP.NET Core, Unity) · **Rust** (Axum, Actix Web, Tokio) · **C / C++** (Systems, Qt, Unreal)
- **PHP** (Laravel, Symfony) · **Ruby** (Rails) · **Kotlin** (Android, Ktor, Spring Boot)

> **CGO note:** Most libraries above are pure Go. Only `go-tree-sitter` needs CGO enabled (a C compiler on the machine that builds the binary).

### Suggested Go Project Structure

```text
contextos/
├── cmd/
│   └── cos/
│       └── main.go              # Entry point
├── internal/
│   ├── cli/                     # Cobra commands (init, sync, ask, history, commit, push, why, verify, status, doctor, setup)
│   ├── config/                  # Viper config loader for .cos/config.toml
│   ├── parser/                  # 12 Tree-sitter grammars, framework detector, xxHash, Radix Trie, watcher
│   ├── store/                   # SQLite DB, FTS5 search, commits, memory, chats, patches
│   ├── graph/                   # Dependency graph, BFS, cycle-safe topological sort
│   ├── compiler/                # Query matching + token budget packer (tiktoken-go)
│   ├── git/                     # go-git wrapper + safe git CLI helpers (secret filter, stage, commit, push)
│   ├── memory/                  # Reading/writing .cos/memory Markdown files
│   ├── llm/                     # AI API clients (Gemini, Claude, OpenAI, mock) with streaming
│   ├── verify/                  # Unified diff parser, syntax, local import, optional type checks
│   └── ui/                      # Charm v2 theme, responsive layout, status cards, interactive cos shell
├── go.mod
└── go.sum
```

---

## 5. Core Requirements

### Functional Requirements
- Initialize `.cos/` in any Git repo with one command.
- Parse source files and save functions, types, classes, and imports.
- Skip unchanged files using fast hashing (`xxHash`).
- Find affected files and functions (**blast radius**) using the dependency graph.
- Pack the most useful code inside a fixed token limit (for example, 8,000 tokens).
- Store and query commit reasons ("why" notes) and ADRs.
- Check AI patches for syntax errors and missing symbols before saving.

### Non-Functional Requirements
- **Fast:** Startup and local lookups should feel instant (milliseconds).
- **Offline-friendly:** Everything except AI calls works without internet.
- **Single binary:** Easy to install, no Node or Python runtime needed.
- **Safe:** Never change user files without showing the diff and asking first.

---

## 6. Data Structures & Algorithms (Simple Explanations)

| Concept | Simple Idea | Where `.cos` Uses It |
| :--- | :--- | :--- |
| **Syntax Tree (CST/AST)** | Turns code into a tree of functions, types, and imports. *(Tree-sitter builds a CST, often called AST.)* | Pulling exact code blocks instead of raw text chunks. |
| **Directed Graph** | Arrows showing "A imports B" or "X calls Y". *(May have loops/cycles.)* | Tracking file and function links. |
| **BFS (Breadth-First Search)** | Starts at one node and visits neighbors layer by layer. | Finding all files affected by a change (**blast radius**). |
| **Topological Sort** | Orders items so dependencies come before code that uses them. *(If a cycle exists, break/group it safely.)* | Putting interfaces and types before implementations in the prompt. |
| **Radix Trie (Prefix Tree)** | Fast lookup by starting letters. | Instant search for names like `auth.service.Login`. |
| **Inverted Index (FTS5 / BM25)** | Works like a book's back index, ranked by match score. | Fast keyword search in docs, comments, and memory notes. |
| **Greedy Knapsack** | Packs the highest-value items into a fixed-size bag. | Fitting the most useful code inside the token limit. |
| **Fast Hashing (xxHash)** | Gives each file a short fingerprint number. | Exact check to skip unchanged files *(no Bloom filter needed for normal repos)*. |

### Visual: BFS → Order → Token Packing

```mermaid
flowchart LR
    subgraph BFS ["1. BFS Blast Radius"]
        A["invoice.go (target)"] --> B["billing.go"]
        A --> C["routes.go"]
        B --> D["invoice_test.go"]
    end

    subgraph ORDER ["2. Topological Sort"]
        O1["Interfaces & Types"] --> O2["Config / Schemas"] --> O3["Target Code"]
    end

    subgraph KNAP ["3. Greedy Knapsack (8k Limit)"]
        P1["Target function body (High)"]
        P2["Caller signatures only (Medium)"]
        P3["Unrelated code (Dropped)"]
    end

    BFS --> ORDER --> KNAP
```

> **Tip for saving tokens:** If the budget fills up, `.cos` keeps function **signatures** (name, inputs, return type) and hides long function bodies for helper files.

---

## 7. CLI Commands (How Developers Use It)

```bash
# 1. Open interactive responsive cos shell (or run commands directly)
cos

# 2. Setup .cos in your project & check environment
cos init
cos setup
cos doctor
cos status

# 3. Sync code index (optional --watch for live background updates)
cos sync --watch

# 4. Ask AI to make a change with trimmed context (or inspect saved chats)
cos ask "Add rate limiting to the invoice endpoint"
cos history

# 5. Smart commit (auto add ., analyzes diff to draft message + --intent)
cos commit
# Or pass them yourself:
cos commit -m "refactor(auth): switch to JWT" --intent "Faster mobile login"

# 6. Smart push (runs smart commit if needed, syncs .cos memory, then git push)
cos push

# 7. See what else gets affected if you edit a file
cos blast-radius internal/invoice/service.go

# 8. Ask why a file or function exists / was changed
cos why internal/auth/jwt.go

# 9. Check an AI patch before applying it
cos verify --patch fix.diff
```

### Smart Git Controls (`cos commit` & `cos push`)

Instead of typing `git add .`, writing commit messages by hand, and forgetting `--intent`, you can just run `cos commit` or `cos push`:

```mermaid
flowchart LR
    Run["cos commit / cos push"] --> Stage["1. Stage changes (git add .) — skip .gitignore & warn on secrets"]
    Stage --> Diff["2. Read diff + changed symbols"]
    Diff --> Draft["3. Draft commit msg + 'why' (--intent)"]
    Draft --> Confirm{"4. Confirm (y/edit/n)?"}
    Confirm -->|"Yes"| Commit["5. git commit + save .cos/memory/commits/{SHA}.md"]
    Commit --> IsPush{"cos push?"}
    IsPush -->|"Yes"| Push["6. git push"]
    IsPush -->|"No"| Done["Done"]
```

- **Safe auto-staging:** Respects `.gitignore` and warns before staging sensitive files (like `.env` or keys).
- **Only asks AI if needed:** If you pass `-m` and `--intent`, no AI call is made. If you skip them, `.cos` reads the diff and drafts both for you to approve or edit.
- **No duplicate work:** On `cos push`, if everything is already committed, it simply pushes the current branch.

---

## 8. Patch Checker Guardrails

Tree-sitter only checks **syntax** (not full compiler types). So `.cos` runs quick checks itself, and can optionally call real language tools (`go vet`, `tsc`, `pyright`) for full type safety.

```mermaid
flowchart LR
    Patch["AI Patch"] --> G1["1. Syntax Check (Tree-sitter)"]
    G1 -->|"OK"| G2["2. Symbol/Import Check (Trie)"]
    G2 -->|"OK"| G3["3. Optional Type Check (go vet / tsc)"]
    G3 -->|"OK"| Diff["Show Diff & Ask y/n"]
    G1 -->|"Fail"| Err["Report Error / Optional Retry"]
    G2 -->|"Fail"| Err
    G3 -->|"Fail"| Err
```

---

## 9. End-to-End Flow: `cos ask`

```mermaid
sequenceDiagram
    actor Dev as Developer
    participant CLI as cos CLI
    participant Local as Local Index (Trie + DB + Graph)
    participant AI as AI Provider
    participant Check as Code Checker

    Dev->>CLI: cos ask "Add rate limit to invoice API"
    CLI->>Local: Find matching symbols (Trie + FTS5)
    Local-->>CLI: Anchor files + neighbors (BFS)
    CLI->>Local: Sort order + pack under 8k tokens (Topo + Knapsack)
    CLI->>AI: Send small, clean prompt
    AI-->>CLI: Return code patch
    CLI->>Check: Check syntax, imports, optional types
    alt Errors found
        Check-->>Dev: Show error (or retry AI once)
    else Clean patch
        Check-->>Dev: Show terminal diff
        Dev->>CLI: Approve (y)
        CLI-->>Dev: Apply changes to disk
    end
```

---

## 10. Step-by-Step Build Plan (Matches `docs/execution-plans/`)

```mermaid
flowchart LR
    P1["1. Setup & DB"] --> P2["2. 12 Langs & Sync"]
    P2 --> P3["3. Git & Graph"]
    P3 --> P4["4. AI & Context"]
    P4 --> P5["5. Memory & Push"]
    P5 --> P6["6. Patch Checker"]
    P6 --> P7["7. Charm v2 TUI"]
```

1. **Phase 1 — Setup, Config & DB:** Build `cos init`, `cos doctor`, `viper` config, and SQLite + FTS5 schema ([DB_SCHEMA.md](DB_SCHEMA.md)).
2. **Phase 2 — 12 Languages, Frameworks & Sync:** Parse 12 languages with `go-tree-sitter`, detect frameworks, add Radix Trie, `xxHash`, and `cos sync --watch`.
3. **Phase 3 — Git & Graph:** Connect `go-git`, sync commits, resolve cross-file links, run cycle-safe `gonum/graph` ordering, add `cos blast-radius`.
4. **Phase 4 — AI Providers, Knapsack & Chats:** Add Gemini/Claude/OpenAI streaming clients, `tiktoken-go` packer, chat DB, `cos ask`, and `cos history`.
5. **Phase 5 — Memory, Smart Commit/Push & Why:** Add `.cos/memory/` notes, safe `cos commit` / `cos push`, and `cos why`.
6. **Phase 6 — Patch Checker & E2E Tests:** Add unified-diff verification (syntax, local imports, optional type check, doc links), `cos verify`, and full E2E tests.
7. **Phase 7 — Minimal Responsive CLI/TUI:** Build Charm v2 interactive `cos` shell (`/slash`, `@file`, streaming Markdown, resize reflow), `cos status`, and `cos setup`.

> Detailed micro-steps, checks, and gate tests live in [execution-plans/README.md](execution-plans/README.md).

---

## 11. Quick Comparison

| Feature | Standard AI Coding Tools | ContextOS (`.cos` in Go) |
| :--- | :--- | :--- |
| **How it picks code** | Random chunks or full files | Real syntax tree + dependency graph |
| **Token usage** | High | Much lower (only needed code) |
| **Git branch awareness** | Often outdated | Tied directly to current branch/commit |
| **Stores "Why"** | No | Yes (`.cos/memory/`) |
| **Patch checking** | Often none | Syntax + import checks before applying |
| **Setup** | Heavy plugins / runtimes | Single Go binary |
