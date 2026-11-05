# ContextOS (`.cos`): Architecture & Requirements Specification

**Document Version:** 1.0.0  
**Date:** November 2026  
**Status:** Architecture Proposal & Blueprint  
**Authors:** Pratap & Antigravity  

---

## 1. Executive Summary & Vision

Modern software development has entered an era where code is increasingly drafted by AI and reviewed by humans. However, AI coding assistants face severe structural bottlenecks:

1. **Token Bloat & Astronomical Costs:** LLMs are fed bloated context dumps (entire directories, multi-thousand-line files, irrelevant modules) just to solve a 5-line bug.
2. **Context Drift & Hallucinations:** When context is unconstrained or poorly segmented, models invent APIs, break cross-file contracts, and hallucinate existing architecture.
3. **Loss of Tribal Knowledge ("The Why"):** Tools like `git blame` record *who* changed a line and *when*, but never capture *why* (the architectural intent, user requirements, and constraints).
4. **Stale Multi-Branch Context:** Standard vector embeddings fall apart when branching, merging, or rebasing code.

### The Solution: `ContextOS` (`.cos`)
`ContextOS` is a **terminal-first, Git-native context management system** stored locally inside a `.cos/` directory in any repository. It acts as an intelligent, deterministic proxy between the developer and any LLM provider:

```
[ Developer / Terminal ]
          │
          ▼
    [ cos CLI ] ──────────► [ Reads .cos Engine & Local Git State ]
                                  │
                                  ├─► Deterministic AST & Dependency Traversal
                                  ├─► Token-Budget Knapsack Optimization
                                  └─► Minimal "Context-Proofed" Prompt Built
                                  │
                                  ▼
                        [ LLM Provider API ]
                   (Gemini / Claude / OpenAI)
                                  │
                                  ▼
                       [ Raw AI Code Proposal ]
                                  │
                                  ▼
                       [ .cos Verification Engine ]
                        (AST check, broken links,
                         type boundary & lint check)
                                  │
                                  ▼
[ Accurate, Zero-Regression Output Applied to Developer Workspace ]
```

---

## 2. Core Paradigms & Architectural Principles

### 2.1 The "Karpathy LLM Wiki" Pattern
Rather than treating LLM context as an opaque vector database dump, `.cos` treats repository knowledge as an **interlinked, modular Markdown & Symbol Wiki**:
- **Entry Point / Bootstrap:** A lightweight router (akin to `AGENTS.md` and `context/README.md`).
- **Hierarchical Routing:** Agents navigate top-down from high-level domains down to individual module specifications and symbol definitions.
- **Selective Loading:** Only documents and AST nodes strictly relevant to the task's scope are pulled into the context window.

### 2.2 Why Hierarchical Structural RAG > Blind Vector RAG
Traditional vector RAG (chunking text into 500-token blocks + cosine similarity) fails on codebases because:
- It severs parent-child syntax relationships (classes, scopes, function bodies).
- It cannot understand call graphs (File A calls function in File B).
- It produces false-positive matches based on generic naming (`utils`, `index`, `handlers`).

**`.cos` uses Structural / Graph-Based Retrieval:**
1. Traverses the AST dependency tree.
2. Follows explicit architectural links in documentation.
3. Injects whole, syntactically complete symbol definitions or scoped blocks.

### 2.3 The "Deterministic-First" Hybrid Update Engine
To prevent `.cos` from consuming the very tokens it aims to save:
- **90% Deterministic (Zero Cost, Zero Tokens):** AST parsing (Tree-sitter), Git diff extraction, import resolution, call-graph edge updates, and file hashing occur instantly on the local CPU via Rust.
- **10% Sparse Semantic AI Updates (High ROI):** LLMs are invoked *only* to summarize high-level intent when meaningful PRs or architectural commits are merged, recording the *rationale* into the `.cos` database.

### 2.4 The AI Project Manager & Institutional Memory
`.cos` records not just code changes, but the semantic layer above Git:
- **Intent Tracking:** What business goal, ticket, or bug did this commit solve?
- **Author Ownership & Blast Radius:** Who works on what module? What other services are affected if module $X$ is modified?
- **Deterministic Historical Answers:** Developers can ask *"Why did we deprecate the Redis cache in v2.1?"* and receive a hallucination-free answer grounded in `.cos` intent records.

---

## 3. Detailed System Architecture

### 3.1 The `.cos/` Directory Structure

```
my-project/
├── .git/
├── .cos/
│   ├── config.toml           # Configuration (token budget, model provider, ignored paths)
│   ├── index.db              # SQLite database (nodes, edges, symbols, git refs, FTS5)
│   ├── memory/               # Versioned intent & decision records (Markdown)
│   │   ├── decisions/        # Architecture Decision Records (ADRs)
│   │   └── commits/          # Semantic commit intent notes indexed by SHA
│   ├── cache/                # Cached AST trees and symbol hashes
│   └── sitemap.json          # High-level hierarchical map of the repository
├── src/
└── ...
```

---

## 4. Data Structures & Algorithms (DSA) Blueprint

The entire engine relies on proven, high-performance Data Structures and Algorithms:

| DSA Concept | Implementation | Where & Why in `.cos` |
| :--- | :--- | :--- |
| **N-ary Trees (ASTs)** | Tree-sitter AST nodes | Parsing source code to extract functions, classes, imports, signatures, and scopes. |
| **DAG (Directed Acyclic Graph)** | `petgraph::Directed` | Modeling module dependencies, function call graphs, and Git commit histories. |
| **Breadth-First Search (BFS)** | Graph traversal | Finding the blast radius / all direct and indirect callers when a file or function is modified. |
| **Topological Sort** | `petgraph::algo::toposort` | Ordering extracted context logically (interfaces/types first, implementations second) before LLM prompt assembly. |
| **Trie (Prefix Tree)** | Radix Tree / Compact Trie | Sub-millisecond lookup for symbol namespaces (`auth.service.validateToken`) and file paths. |
| **Inverted Index & BM25** | SQLite FTS5 | Instant full-text search across documentation, comments, and commit intent notes without vector embeddings. |
| **Knapsack Problem (Greedy)** | Priority-based knapsack | Fitting the most critical context nodes into a strict token budget limit (e.g. 8,000 tokens). |
| **Bloom Filters / Fast Hashing** | xxHash / Murmur3 | Instant check on file modification: skip re-parsing files whose hashes match the cache. |

---

## 5. Technology Stack (Rust-Native)

Rust is selected as the implementation language for sub-millisecond startup, memory safety, cross-platform portability, and zero-runtime single binary distribution.

| Category | Crate / Technology | Purpose & Responsibility |
| :--- | :--- | :--- |
| **CLI Framework** | `clap` (derive feature) | Subcommands, argument parsing, flags (`cos init`, `cos ask`, `cos blast-radius`). |
| **Code Parsing (ASTs)** | `tree-sitter` + grammars | High-speed multi-language incremental AST generation (TypeScript, Python, Rust, Go, etc.). |
| **Graph Engine** | `petgraph` | In-memory dependency graph building, cycle detection, path traversal, and topological sorting. |
| **Git Engine** | `git2` (libgit2) or `gix` | Programmatic Git commit tracking, tree diffing, branch head resolution, and blame queries. |
| **Embedded Storage** | `rusqlite` (with FTS5) | Embedded database inside `.cos/index.db` to store symbol indexes, graph edges, and commit metadata. |
| **File Watcher** | `notify` | Real-time file system events to trigger instant background incremental re-indexing. |
| **Token Budgeting** | `tiktoken-rs` | Local token estimation (BPE) to ensure prompts strictly conform to context windows. |
| **Diff & Verification** | `similar` | High-speed text and AST diffing to inspect and verify AI-generated patches before application. |
| **Async & Networking** | `tokio` + `reqwest` | Asynchronous runtime and HTTP client for streaming requests to AI providers. |

---

## 6. Functional Capabilities & CLI Interface

### Core Commands

```bash
# 1. Initialize ContextOS in a repository
cos init

# 2. Ask a question or request a change with context-proofed pruning
cos ask "Add rate limiting to the invoice generation endpoint"
# -> Gathers affected routes, service dependencies, config files
# -> Enforces token budget (e.g. 5,200 tokens used instead of 80,000)
# -> Verifies response before showing diff

# 3. Commit with semantic intent capture
cos commit -m "refactor(auth): switch to JWT tokens" --intent "Improves mobile app login latency"

# 4. Blast-radius and dependency impact analysis
cos blast-radius src/invoices/invoice.service.ts
# -> Outputs all upstream callers, endpoints, and test suites affected

# 5. Institutional memory query
cos why src/auth/jwt.strategy.ts
# -> Returns author, commit SHAs, original intent, and architectural rationale

# 6. Verify and validate AI patches
cos verify --patch proposed_change.diff
```

---

## 7. Implementation Phases

```mermaid
flowchart LR
    Phase1["Phase 1: Core Engine & AST"] --> Phase2["Phase 2: Git Native & Graph"]
    Phase2 --> Phase3["Phase 3: Context Compiler"]
    Phase3 --> Phase4["Phase 4: Institutional Memory"]
    Phase4 --> Phase5["Phase 5: Output Verification"]
```

### Phase 1: Core Engine & AST Parsing
- Implement `cos init` and directory scaffolding (`.cos/`).
- Integrate `tree-sitter` for major languages (TS/JS, Python, Rust, Go).
- Extract symbols (functions, classes, interfaces, imports) into local SQLite storage.

### Phase 2: Git Native Integration & Knowledge Graph
- Integrate `git2` / `gix` to read commits, active branch, and modified files.
- Construct the dependency graph with `petgraph`.
- Map file-to-file and symbol-to-symbol relationships.

### Phase 3: Context Compiler & Token Pruning
- Implement the query intent resolver (combining Trie search + FTS5 full text search).
- Implement BFS graph traversal from entry points to gather dependencies.
- Apply the greedy knapsack algorithm with `tiktoken-rs` to generate the minimal context-proofed prompt.

### Phase 4: Institutional Memory & Intent Logging
- Add `cos commit` / Git hook wrappers to capture developer rationale.
- Add `cos why <file|symbol>` to query institutional memory.
- Track author ownership and module hotspots.

### Phase 5: Output Verification & Patch Guardrails
- Validate AI responses for syntax errors, missing imports, and type signature breakages using Tree-sitter.
- Provide interactive terminal diff review before applying code to disk.

---

## 8. Summary of Competitive Advantage

| Feature | Standard AI Assistants (Copilot, Cursor) | ContextOS (`.cos`) |
| :--- | :--- | :--- |
| **Context Assembly** | Blind embeddings or full-file dumping | Deterministic AST + Graph BFS traversal |
| **Token Consumption** | Very high (bloated prompts) | Ultra-minimal (only required AST signatures) |
| **Branch Awareness** | Often stale across Git branches | Bound directly to Git commit SHAs and refs |
| **"Why" / Intent Tracking** | None (only code diffs exist) | First-class institutional memory |
| **Runtime Dependencies** | Heavy IDE extensions / node runtimes | Single, portable native Rust binary |
