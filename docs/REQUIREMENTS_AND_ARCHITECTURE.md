# ContextOS (`.cos`): Requirements & Architecture Spec (Rust)

**Version:** 1.0.0  
**Date:** November 2026  
**Status:** Original Rust Reference Blueprint  
**Authors:** Pratap & Antigravity  

> **Looking for the Go version?** Start with the simpler, updated [CONTEXTOS_GO_GUIDE.md](CONTEXTOS_GO_GUIDE.md). This file is kept as the original **Rust** reference spec.

---

## 1. Summary & Vision

AI coding tools help write code faster, but they face four common problems:

1. **Too many tokens (High cost):** Full folders or huge files are sent to the AI just to fix a 5-line bug.
2. **Context drift & wrong guesses:** With noisy or huge prompts, models invent APIs or break links across files.
3. **Missing "The Why":** `git blame` shows *who* changed a line and *when*, not *why* it was changed.
4. **Stale branch context:** Standard vector indexes go out of date when you switch, merge, or rebase Git branches.

### The Solution: `ContextOS` (`.cos`)
`ContextOS` is a **terminal-first, Git-native context tool** stored inside `.cos/` in your repo. It sits between you and any AI provider:

```mermaid
flowchart TD
    Dev["Developer / Terminal"] --> CLI["cos CLI"]
    CLI --> Local["Local .cos Engine + Git"]
    Local --> Build["Syntax Tree + Graph + Token Budget"]
    Build --> Prompt["Small, Focused Prompt"]
    Prompt --> LLM["AI Provider (Gemini / Claude / OpenAI)"]
    LLM --> Patch["AI Code Patch"]
    Patch --> Verify[".cos Patch Checker (Syntax, Imports, Optional Type Check)"]
    Verify --> Out["Review Diff & Apply (y/n)"]
```

---

## 2. Core Principles

### 2.1 The "Karpathy LLM Wiki" Pattern
Instead of dumping code into a black-box vector database, `.cos` treats repo knowledge as a **linked Markdown & symbol wiki**:
- **Entry point:** A small router file (like `AGENTS.md` or `sitemap.json`).
- **Top-down lookup:** Go from high-level modules down to specific files and symbols.
- **Load only what is needed:** Pull only docs and functions tied to the task.

### 2.2 Why Structure/Graph Search Beats Blind Vector Search
Cutting code into 500-token chunks for vector search breaks on real projects because:
- It cuts functions and classes in half.
- It misses call links (File A calls a function in File B).
- Generic names (`utils`, `index`, `handler`) cause noisy matches.

**`.cos` uses graph-based lookup:**
1. Walks the import and call graph.
2. Follows explicit links in docs.
3. Sends complete symbols (or clean signatures) to the AI.

### 2.3 The 90/10 Hybrid Rule (Local First)
So `.cos` does not waste the very tokens it tries to save:
- **~90% Local (0 AI tokens):** Parsing (Tree-sitter), Git diffs, import links, graph updates, and file hashing run locally on CPU.
- **~10% AI (Only when needed):** AI is called only for tasks needing reasoning, like code changes or summarizing *why* a big commit happened.

### 2.4 Institutional Memory ("The Why")
`.cos` adds a simple human-intent layer on top of Git:
- **Intent notes:** Which bug, ticket, or business goal did this commit solve?
- **Ownership & impact:** Who owns this module, and what breaks if it changes?
- **Grounded answers:** Ask *"Why did we remove Redis cache in v2.1?"* and get answers backed by `.cos/memory/` notes (fewer wrong guesses).

---

## 3. `.cos/` Directory Layout

```text
my-project/
├── .git/
├── .cos/
│   ├── config.toml           # Token limit, AI provider, ignored paths
│   ├── index.db              # SQLite DB (nodes, edges, symbols, git refs, FTS5)
│   ├── memory/               # Versioned "why" notes (Markdown)
│   │   ├── decisions/        # Architecture Decision Records (ADRs)
│   │   └── commits/          # Commit intent notes named by SHA (SHA.md)
│   ├── cache/                # File hashes and cached syntax info
│   └── sitemap.json          # High-level folder/module map
├── src/
└── ...
```

---

## 4. Data Structures & Algorithms (DSA) Blueprint

| DSA Concept | Rust Option | Where & Why in `.cos` |
| :--- | :--- | :--- |
| **Syntax Tree (CST/AST)** | `tree-sitter` nodes | Pull functions, classes, imports, and signatures cleanly. *(Tree-sitter builds a CST, often called AST.)* |
| **Directed Graph** | `petgraph::DiGraph` | Track imports, calls, and commit history. *(Code graphs can have cycles, so not always a strict DAG.)* |
| **Breadth-First Search (BFS)** | Graph traversal | Find all direct and indirect callers (**blast radius**) of a changed file/function. |
| **Topological Sort** | `petgraph::algo::toposort` | Put types/interfaces before implementations. *(Handle cycles safely by grouping/fallback order.)* |
| **Radix Trie (Prefix Tree)** | Compact / radix tree | Fast lookup for symbol names (`auth.service.validateToken`) and paths. |
| **Inverted Index & BM25** | SQLite FTS5 | Fast keyword search across docs, comments, and commit notes without vectors. |
| **Greedy Knapsack** | Priority packing | Fit the most useful code inside a strict token limit (e.g., 8,000 tokens). |
| **Fast Hashing** | `xxHash` (optional Bloom filter) | Skip re-parsing files whose hash has not changed. |

---

## 5. Technology Stack (Rust-Native)

Rust gives a fast single binary, low memory use, and easy cross-platform builds.

| Category | Crate | Purpose |
| :--- | :--- | :--- |
| **CLI** | `clap` (derive) | Commands like `cos init`, `cos ask`, `cos blast-radius`. |
| **Parsing** | `tree-sitter` + grammars | Fast multi-language parsing (TS, Python, Rust, Go, etc.). |
| **Graph** | `petgraph` | Dependency graphs, cycle checks, BFS, topological sort. |
| **Git** | `git2` or `gix` | Read commits, diffs, active branch, and blame. |
| **Storage** | `rusqlite` (with FTS5) | Embedded `.cos/index.db` for symbols, edges, and text search. |
| **File Watcher** | `notify` | Watches file changes to trigger quick re-indexing. |
| **Token Counter** | `tiktoken-rs` | Exact token count for OpenAI; close estimate for Gemini/Claude. |
| **Diffing** | `similar` | Fast text diffs to review AI patches before applying. |
| **Async / HTTP** | `tokio` + `reqwest` | Streaming requests to AI providers. |

---

## 6. CLI Commands

```bash
# 1. Initialize .cos in a repo
cos init

# 2. Ask for a change with trimmed context
cos ask "Add rate limiting to the invoice generation endpoint"
# -> Finds related routes, services, and config files
# -> Keeps prompt inside token budget
# -> Checks response and shows diff before applying

# 3. Commit with a short reason ("why")
cos commit -m "refactor(auth): switch to JWT tokens" --intent "Faster mobile login"

# 4. Check what else is affected by changing a file
cos blast-radius src/invoices/invoice.service.ts

# 5. Ask why a file or symbol exists / was changed
cos why src/auth/jwt.strategy.ts

# 6. Check an AI patch before applying it
cos verify --patch proposed_change.diff
```

---

## 7. Implementation Phases

```mermaid
flowchart LR
    Phase1["Phase 1: Core & Parser"] --> Phase2["Phase 2: Git & Graph"]
    Phase2 --> Phase3["Phase 3: Context Builder"]
    Phase3 --> Phase4["Phase 4: Memory & Why"]
    Phase4 --> Phase5["Phase 5: Patch Checker"]
```

### Phase 1: Core Engine & Parsing
- Build `cos init` and `.cos/` folder layout.
- Add `tree-sitter` for major languages (TS/JS, Python, Rust, Go).
- Save symbols (functions, classes, interfaces, imports) into SQLite.

### Phase 2: Git & Knowledge Graph
- Add `git2` / `gix` to read commits, active branch, and changed files.
- Build file and symbol dependency graph with `petgraph` (handle cycles safely).

### Phase 3: Context Builder & Token Limit
- Match queries using Radix Trie + SQLite FTS5.
- Expand neighbors using BFS and order with topological sort.
- Apply greedy knapsack with `tiktoken-rs` to stay inside the token budget.

### Phase 4: Memory & "The Why"
- Add `cos commit --intent` (and optional Git hook) to save developer rationale.
- Add `cos why <file|symbol>` to read memory notes and ownership.

### Phase 5: Patch Verification
- Check AI patches for syntax errors and missing imports using Tree-sitter + Trie.
- Optionally run real language type checks (`cargo check`, `tsc`, `go vet`).
- Show an interactive diff in the terminal before saving to disk.

---

## 8. Quick Comparison

| Feature | Standard AI Assistants | ContextOS (`.cos`) |
| :--- | :--- | :--- |
| **Context selection** | Blind embeddings or full files | Syntax tree + graph traversal |
| **Token usage** | Very high | Much lower (only needed symbols/signatures) |
| **Branch awareness** | Often stale across branches | Tied to active Git branch and commit SHA |
| **"Why" tracking** | None (only code diffs) | First-class Markdown notes in `.cos/memory/` |
| **Runtime** | Heavy IDE plugins / runtimes | Single portable native binary |
