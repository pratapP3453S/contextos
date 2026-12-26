# ContextOS (`.cos`): Visual Architecture & System Flows (Rust)

> **Detailed visual flows for the original Rust design.**  
> *Looking for the simpler **Go** version? Start with [CONTEXTOS_GO_GUIDE.md](CONTEXTOS_GO_GUIDE.md).*

This document shows step-by-step diagrams for how `.cos` works: local lookup vs. AI calls, incremental updates, dependency graphs, token budgeting, institutional memory ("The Why"), and patch checking.

---

## 1. Full System Architecture Diagram

```mermaid
flowchart TD
    subgraph TERMINAL_LAYER ["1. Developer Terminal & Files"]
        direction TB
        Dev["Developer"]

        subgraph CLI_INTERFACE ["cos CLI (clap)"]
            CmdInit["cos init : Create .cos folder"]
            CmdAsk["cos ask 'query' : Context-trimmed AI task"]
            CmdCommit["cos commit -m 'msg' --intent 'why' : Commit with reason"]
            CmdBlast["cos blast-radius 'target' : Impact check"]
            CmdWhy["cos why 'target' : History & reason"]
            CmdVerify["cos verify --patch 'diff' : Standalone patch check"]
        end

        FileWatcher["File Watcher (notify)"]
        DiskFiles["Project Files (src/, tests/, config)"]
    end

    subgraph DETERMINISTIC_SYNC ["2. Local Sync Engine (0 AI Tokens)"]
        direction TB
        HashEngine["Fast Hash (xxHash64, optional Bloom Filter)"]
        CacheCheck{"Hash unchanged?"}
        CacheHit["Cache Hit : Skip parsing"]
        ASTParser["Tree-sitter Parser (TS, Rust, Py, Go)"]
        SymbolExtractor["Extract Functions, Classes, Types, Imports"]
        GitEngine["Git Engine (git2 / gix) : HEAD, Branch, Diff, Blame"]

        subgraph LOCAL_STORAGE [".cos Local Storage"]
            TrieStore["Radix Trie : Fast prefix lookup"]
            SQLiteDB["SQLite (.cos/index.db)"]
            SQLiteTables["Tables : symbols, nodes, edges, git_refs"]
            FTS5Index["FTS5 Index : BM25 keyword search"]
            ASTCache[".cos/cache/ : Hashes & cached trees"]
        end
    end

    subgraph KNOWLEDGE_GRAPH ["3. Dependency Graph (petgraph::DiGraph)"]
        direction TB
        GraphBuilder["Build / Update Directed Graph"]

        subgraph GRAPH_EDGES ["Graph Links"]
            FileGraph["File Imports (may have cycles)"]
            CallGraph["Function Calls (may have recursion)"]
            TypeGraph["Class / Interface Links"]
            CommitDAG["Git Commit History DAG"]
        end

        subgraph GRAPH_ALGOS ["Graph Algorithms"]
            BFSEngine["BFS : Find callers & blast radius"]
            TopoSortEngine["Topo Sort (cycle-safe ordering)"]
            CentralityScorer["Distance Weight Scorer"]
        end
    end

    subgraph INSTITUTIONAL_MEMORY ["4. Memory Engine ('The Why')"]
        direction TB
        MemoryDir[".cos/memory/ (Markdown)"]
        ADRRecords[".cos/memory/decisions/ (ADRs)"]
        CommitRecords[".cos/memory/commits/{SHA}.md"]
        CommitIntentCheck{"--intent given?"}
        ManualIntent["Save reason to Markdown"]
        AIIntentExtract["AI summarizes 'why' from diff"]
    end

    subgraph CONTEXT_COMPILER ["5. Context Builder & Token Limit"]
        direction TB
        QueryRouter{"Exact symbol or keyword?"}
        DeterministicLookup["Trie & FTS5 Lookup"]
        SemanticRouter["AI maps fuzzy query to likely symbols"]

        ContextGather["Collect Target + BFS Neighbors + Types"]
        TopoOrdering["Order : Types -> Interfaces -> Code"]
        MemoryGather["Fetch matching ADRs & notes via FTS5"]

        subgraph KNAPSACK_BUDGET ["Greedy Knapsack (tiktoken-rs)"]
            TokenCounter["Token Counter (exact OpenAI, est. Gemini/Claude)"]
            PriorityScorer["Score by distance & symbol type"]
            KnapsackSolver["Fit best items under limit (e.g. 8k tokens)"]
        end

        ContextProofedPrompt["Small, Focused Prompt"]
    end

    subgraph AI_LAYER ["6. AI API Layer (Only When Needed)"]
        direction TB
        AsyncClient["tokio + reqwest"]
        LLMProvider["LLM API : Gemini / Claude / OpenAI"]
        RawAIResponse["Proposed Code Patch"]
    end

    subgraph VERIFICATION_ENGINE ["7. Patch Checker"]
        direction TB
        PatchParser["Tree-sitter Parse of Patch"]

        subgraph GUARDRAILS ["Local Checks"]
            SyntaxCheck["Syntax Check (Tree-sitter)"]
            ScopeCheck["Import & Symbol Check (Trie)"]
            TypeContractCheck["Basic Signature Check + Optional tsc/cargo/go vet"]
            DocLinkCheck["Doc / File Link Check"]
        end

        DiffEngine["Diff Builder (similar)"]
        VerificationCheck{"Checks passed?"}

        DiagnosticReport["Error Report"]
        AILoopback["Optional AI Retry with Error"]

        TerminalDiff["Show Diff in Terminal"]
        ApprovalCheck{"Approve (y/n)?"}
        DiscardPatch["Discard (no file changes)"]
        ApplyPatch["Apply Patch to Disk"]
    end

    Dev --> CLI_INTERFACE
    DiskFiles --> FileWatcher
    FileWatcher --> HashEngine
    CmdInit --> LOCAL_STORAGE

    HashEngine --> CacheCheck
    CacheCheck -->|Yes| CacheHit
    CacheCheck -->|No| ASTParser
    ASTParser --> SymbolExtractor
    ASTParser --> ASTCache
    GitEngine --> SymbolExtractor
    SymbolExtractor --> TrieStore
    SymbolExtractor --> SQLiteTables
    SymbolExtractor --> FTS5Index

    SymbolExtractor --> GraphBuilder
    SQLiteTables --> GraphBuilder
    GraphBuilder --> FileGraph
    GraphBuilder --> CallGraph
    GraphBuilder --> TypeGraph
    GitEngine --> CommitDAG

    CmdBlast --> BFSEngine
    FileGraph --> BFSEngine
    CallGraph --> BFSEngine
    BFSEngine --> TerminalDiff

    CmdCommit --> GitEngine
    CmdCommit --> CommitIntentCheck
    CommitIntentCheck -->|Yes| ManualIntent
    CommitIntentCheck -->|No| AIIntentExtract
    AIIntentExtract --> LLMProvider
    LLMProvider --> ManualIntent
    ManualIntent --> CommitRecords
    CommitRecords --> FTS5Index
    ADRRecords --> FTS5Index

    CmdWhy --> GitEngine
    GitEngine --> SQLiteTables
    SQLiteTables --> CommitRecords
    SQLiteTables --> ADRRecords
    CommitRecords --> TerminalDiff

    CmdAsk --> QueryRouter
    QueryRouter -->|Yes| DeterministicLookup
    QueryRouter -->|No| SemanticRouter
    TrieStore --> DeterministicLookup
    FTS5Index --> DeterministicLookup
    SemanticRouter --> DeterministicLookup

    DeterministicLookup --> ContextGather
    ContextGather --> BFSEngine
    BFSEngine --> CentralityScorer
    CentralityScorer --> TopoSortEngine
    TopoSortEngine --> TopoOrdering
    TopoOrdering --> MemoryGather
    FTS5Index --> MemoryGather
    MemoryGather --> TokenCounter

    TokenCounter --> PriorityScorer
    PriorityScorer --> KnapsackSolver
    KnapsackSolver --> ContextProofedPrompt

    ContextProofedPrompt --> AsyncClient
    AsyncClient --> LLMProvider
    LLMProvider --> RawAIResponse

    RawAIResponse --> PatchParser
    CmdVerify --> PatchParser
    PatchParser --> SyntaxCheck
    SyntaxCheck --> ScopeCheck
    TrieStore -.-> ScopeCheck
    ScopeCheck --> TypeContractCheck
    TypeGraph -.-> TypeContractCheck
    TypeContractCheck --> DocLinkCheck
    DocLinkCheck --> DiffEngine
    DiffEngine --> VerificationCheck

    VerificationCheck -->|No| DiagnosticReport
    DiagnosticReport --> AILoopback
    AILoopback --> AsyncClient
    DiagnosticReport --> Dev

    VerificationCheck -->|Yes| TerminalDiff
    TerminalDiff --> ApprovalCheck
    ApprovalCheck -->|No| DiscardPatch
    ApprovalCheck -->|Yes| ApplyPatch
    ApplyPatch --> DiskFiles
    ApplyPatch --> FileWatcher

    classDef terminalStyle fill:#1e293b,stroke:#475569,stroke-width:2px,color:#f8fafc;
    classDef deterministicStyle fill:#0284c7,stroke:#0369a1,stroke-width:2px,color:#ffffff;
    classDef kgStyle fill:#059669,stroke:#047857,stroke-width:2px,color:#ffffff;
    classDef memoryStyle fill:#d97706,stroke:#b45309,stroke-width:2px,color:#ffffff;
    classDef compilerStyle fill:#4f46e5,stroke:#4338ca,stroke-width:2px,color:#ffffff;
    classDef aiStyle fill:#7c3aed,stroke:#6d28d9,stroke-width:2px,color:#ffffff;
    classDef guardStyle fill:#dc2626,stroke:#b91c1c,stroke-width:2px,color:#ffffff;
    classDef storageStyle fill:#334155,stroke:#1e293b,stroke-width:2px,color:#f8fafc;

    class Dev,CmdInit,CmdAsk,CmdCommit,CmdBlast,CmdWhy,CmdVerify,FileWatcher,DiskFiles terminalStyle;
    class HashEngine,CacheCheck,CacheHit,ASTParser,SymbolExtractor,GitEngine deterministicStyle;
    class TrieStore,SQLiteDB,SQLiteTables,FTS5Index,ASTCache storageStyle;
    class GraphBuilder,FileGraph,CallGraph,TypeGraph,CommitDAG,BFSEngine,TopoSortEngine,CentralityScorer kgStyle;
    class MemoryDir,ADRRecords,CommitRecords,CommitIntentCheck,ManualIntent memoryStyle;
    class QueryRouter,DeterministicLookup,SemanticRouter,ContextGather,TopoOrdering,MemoryGather,TokenCounter,PriorityScorer,KnapsackSolver,ContextProofedPrompt compilerStyle;
    class AsyncClient,LLMProvider,RawAIResponse,AIIntentExtract,AILoopback aiStyle;
    class PatchParser,SyntaxCheck,ScopeCheck,TypeContractCheck,DocLinkCheck,DiffEngine,VerificationCheck,DiagnosticReport,TerminalDiff,ApprovalCheck,DiscardPatch,ApplyPatch guardStyle;
```

---

## 2. Deep Dive: 6 Core Ideas

### 2.1 Local Lookup vs. AI Calls (90/10 Rule)

Most work (~90%) runs locally on CPU with 0 AI tokens. AI (~10%) is called only when reasoning or writing code is needed.

```mermaid
flowchart TD
    InputQuery["Developer Command"] --> RouteCheck{"What kind of task?"}
    RouteCheck --> IsSymbol{"File or symbol name?"}
    RouteCheck --> IsKeyword{"Exact text keyword?"}
    RouteCheck --> IsIntent{"Commit 'why'?"}
    RouteCheck --> IsCodeGen{"Write / edit code?"}
    RouteCheck --> IsHistory{"History 'why'?"}

    IsSymbol -->|Exact match| RadixLookup["Local: Radix Trie prefix match"]
    IsSymbol -->|Fuzzy query| SemanticMap["AI: Suggest likely files/symbols"]
    SemanticMap -.-> RadixLookup

    IsKeyword -->|Exact terms| BM25Lookup["Local: SQLite FTS5 (BM25)"]
    IsKeyword -->|Meaning-based| SemanticMap

    IsIntent -->|--intent given| ManualIntentWrite["Local: Save to .cos/memory/commits/{SHA}.md"]
    IsIntent -->|--intent skipped| AIIntentSynth["AI: Summarize 'why' from diff"]
    AIIntentSynth --> ManualIntentWrite

    IsCodeGen --> CodeGenLLM["AI: Generate patch from small prompt"]

    IsHistory -->|Single commit/ADR| GitBlameLookup["Local: Git blame + ADR read"]
    GitBlameLookup --> DirectADR["Show note"]
    IsHistory -->|Many old commits| HistorySynth["AI: Combine notes into summary"]

    classDef inStyle fill:#1e293b,stroke:#475569,stroke-width:2px,color:#f8fafc;
    classDef logicStyle fill:#4f46e5,stroke:#4338ca,stroke-width:2px,color:#ffffff;
    classDef detStyle fill:#0284c7,stroke:#0369a1,stroke-width:2px,color:#ffffff;
    classDef aiStyle fill:#7c3aed,stroke:#6d28d9,stroke-width:2px,color:#ffffff;

    class InputQuery inStyle;
    class RouteCheck,IsSymbol,IsKeyword,IsIntent,IsCodeGen,IsHistory logicStyle;
    class RadixLookup,BM25Lookup,GitBlameLookup,DirectADR,ManualIntentWrite detStyle;
    class SemanticMap,AIIntentSynth,CodeGenLLM,HistorySynth aiStyle;
```

**Local (0 AI tokens):**
1. **Radix Trie:** Fast prefix search for symbols (`auth.service.validateToken`) and paths.
2. **SQLite FTS5 (BM25):** Keyword search across comments, ADRs, and commit notes.
3. **xxHash64 (optional Bloom Filter):** Skip unchanged files without re-parsing.
4. **Git graph (`git2` / `gix`):** Active branch, diffs, commits, and blame.
5. **Graph walk (`petgraph`):** Follow real import and call edges.

**AI (only when needed):**
1. **Fuzzy query routing:** Map a plain-English goal to likely anchor files.
2. **Missing commit reason:** Summarize *why* from the diff when `--intent` is skipped.
3. **Long history summary:** Combine many old ADRs/commits into one short answer.
4. **Code writing:** Generate the actual patch from the trimmed context.

---

### 2.2 How `.cos` Updates Locally

```mermaid
flowchart TD
    FSEvent["File saved"] --> Watcher["notify File Watcher"]
    CLIAction["cos init / cos sync"] --> Hasher
    GitCommitAction["Git commit / hook"] --> GitState["git2 / gix : HEAD, branch, diff"]

    Watcher --> Hasher["xxHash64 fingerprint"]
    Hasher --> CacheCheck{"Matches .cos/cache?"}
    CacheCheck -->|Yes| Skip["Skip parsing (0 tokens)"]
    CacheCheck -->|No| TSParser["Tree-sitter Parser"]
    TSParser --> CST["Syntax Tree (CST)"]
    CST --> ASTNodes["Extract Symbols, Imports, Comments"]
    ASTNodes --> Trie["Radix Trie"]
    ASTNodes --> TableSymbols["SQLite: symbols"]
    ASTNodes --> TableEdges["SQLite: edges"]
    ASTNodes --> FTS5Table["SQLite: FTS5"]
    GitState --> TableGit["SQLite: git_refs"]

    classDef trigStyle fill:#1e293b,stroke:#475569,stroke-width:2px,color:#f8fafc;
    classDef pipeStyle fill:#0284c7,stroke:#0369a1,stroke-width:2px,color:#ffffff;
    classDef idxStyle fill:#334155,stroke:#1e293b,stroke-width:2px,color:#f8fafc;

    class FSEvent,CLIAction,GitCommitAction trigStyle;
    class Watcher,Hasher,CacheCheck,Skip,TSParser,CST,ASTNodes,GitState pipeStyle;
    class Trie,TableSymbols,TableEdges,TableGit,FTS5Table idxStyle;
```

1. `notify` sees a saved file.
2. `xxHash64` checks if the file changed. If not, skip it immediately.
3. Only changed files are parsed by Tree-sitter into a Concrete Syntax Tree (CST).
4. Functions, classes, types, imports, and comments are updated in SQLite and the Radix Trie.
5. `petgraph` updates the graph links.

---

### 2.3 Dependency Graph (`petgraph`)

Real codebases can have **cycles** (File A imports File B and B imports A). So the graph is a **directed graph** (not always a strict DAG). When sorting, `.cos` handles cycles safely (for example, grouping strongly connected nodes or falling back to priority order).

```mermaid
flowchart TD
    TargetSymbol["Anchor Symbols & Files (Trie / FTS5)"] --> Graph["Directed Graph (petgraph::DiGraph)"]
    Graph --> BFSTraverse["BFS : Expand k hops"]
    BFSTraverse --> DirectCallers["Direct Callers & Callees"]
    BFSTraverse --> TypeContracts["Types & Interfaces"]
    BFSTraverse --> TestSuites["Related Tests"]

    DirectCallers --> TopoSort["Cycle-safe Topo Sort"]
    TypeContracts --> TopoSort
    TopoSort --> OrderedNodes["Order : Types -> Interfaces -> Code"]

    OrderedNodes --> BPECounter["Count Tokens (tiktoken-rs)"]
    BPECounter --> Value["Assign Priority (Target=100, Direct=75, ADR=60, Others=30)"]
    Value --> Budget{"Over token limit (e.g. 8k)?"}
    Budget -->|Yes| PruneBodies["Keep signatures, drop long bodies"]
    Budget -->|No| GreedyPack["Greedy Knapsack Pack"]
    PruneBodies --> GreedyPack
    GreedyPack --> FinalPrompt["Trimmed Prompt Ready for AI"]

    classDef seedStyle fill:#1e293b,stroke:#475569,stroke-width:2px,color:#f8fafc;
    classDef graphStyle fill:#059669,stroke:#047857,stroke-width:2px,color:#ffffff;
    classDef knapStyle fill:#4f46e5,stroke:#4338ca,stroke-width:2px,color:#ffffff;

    class TargetSymbol seedStyle;
    class Graph,BFSTraverse,DirectCallers,TypeContracts,TestSuites,TopoSort,OrderedNodes graphStyle;
    class BPECounter,Value,Budget,PruneBodies,GreedyPack,FinalPrompt knapStyle;
```

---

### 2.4 Token-Budget Knapsack Packing (`tiktoken-rs`)

Instead of dumping 50,000+ tokens into the prompt, `.cos` treats context selection like packing a fixed-size bag (**Knapsack Problem**):

```text
Goal: Maximize total Value of selected code items
Rule: Total Tokens of selected items <= Token Budget (e.g. 8,000)
```

- **Token count (`Weight`):** Counted locally with `tiktoken-rs` (exact for OpenAI; good estimate for Gemini and Claude).
- **Importance (`Value`):** Target code (100), direct interfaces/callers (75), related ADRs (60), further callers (30).
- **Signature pruning:** When near the limit, helper files keep only signatures and docstrings instead of full bodies.

---

### 2.5 Institutional Memory ("The Why")

1. **Capture:** Run `cos commit -m "..." --intent "..."`. The note is saved in `.cos/memory/commits/{SHA}.md`.
2. **ADRs:** Big design choices live in `.cos/memory/decisions/`.
3. **Recall:** Run `cos why src/auth/jwt.strategy.ts` to read the commit SHA, author, and reason together.

---

### 2.6 Patch Checker Guardrails

Tree-sitter checks **syntax**, not full compiler types. For complete type safety, `.cos` can also call the project's real tool (`tsc`, `cargo check`, `go vet`, `pyright`).

```mermaid
flowchart TD
    AIPatch["Proposed AI Patch"] --> ParsePatch["Parse Patch (Tree-sitter)"]
    ParsePatch --> Gate1{"1. Valid syntax?"}
    Gate1 -->|No| FailSyntax["Reject : Syntax error"]
    Gate1 -->|Yes| Gate2{"2. Imports & symbols exist?"}
    Gate2 -->|No| FailScope["Reject : Missing/invented symbol"]
    Gate2 -->|Yes| Gate3{"3. Signature / optional type check OK?"}
    Gate3 -->|No| FailType["Reject : Signature or type mismatch"]
    Gate3 -->|Yes| Gate4{"4. Doc / file links valid?"}
    Gate4 -->|No| FailLink["Reject : Broken link"]
    Gate4 -->|Yes| ASTDiff["Build Diff (similar)"]

    ASTDiff --> ShowTerminalDiff["Show Diff + Blast Radius"]
    ShowTerminalDiff --> DevChoice{"Approve (y/n)?"}
    DevChoice -->|y| ApplyDisk["Apply Patch to Disk"]
    DevChoice -->|n| AbortDiscard["Discard (no changes)"]
    ApplyDisk --> ReindexSync["Watcher updates .cos index"]

    classDef aiStyle fill:#7c3aed,stroke:#6d28d9,stroke-width:2px,color:#ffffff;
    classDef verStyle fill:#dc2626,stroke:#b91c1c,stroke-width:2px,color:#ffffff;
    classDef devStyle fill:#1e293b,stroke:#475569,stroke-width:2px,color:#f8fafc;

    class AIPatch aiStyle;
    class ParsePatch,Gate1,FailSyntax,Gate2,FailScope,Gate3,FailType,Gate4,FailLink,ASTDiff verStyle;
    class ShowTerminalDiff,DevChoice,ApplyDisk,ReindexSync,AbortDiscard devStyle;
```

---

## 3. End-to-End Walkthrough: `cos ask`

```text
1. Developer runs: cos ask "Add rate limiting to invoice generation endpoint"
2. CLI searches Radix Trie + SQLite FTS5:
   - Finds `src/invoices/invoice.controller.ts`
   - Finds `src/config/ratelimit.ts`
3. Graph BFS collects:
   - Target route handler
   - Middleware interface
   - Upstream router caller
4. Cycle-safe topological sort orders context:
   [Middleware Interface] -> [RateLimit Config] -> [InvoiceController Handler]
5. FTS5 pulls related ADR:
   - ADR-004: "Use Redis token-bucket for distributed rate limits"
6. Knapsack packs within budget:
   - Target handler body: ~450 tokens (instead of 1,800 full file)
   - Middleware interface: ~300 tokens
   - ADR note: ~180 tokens
   - Total: ~930 tokens (instead of ~45,000 for the whole invoices folder)
7. Sends small prompt to Gemini / Claude / OpenAI (tokio + reqwest).
8. Checks returned patch:
   - Tree-sitter syntax: PASS
   - Import check (Trie): PASS
   - Signature / optional tsc check: PASS
9. Shows colored diff and affected files in terminal.
10. Developer presses `y` -> Patch applied safely.
```

---

## 4. Design Targets (vs. Standard Tools)

| Area | Standard AI Tools | ContextOS (`.cos`) Target |
| :--- | :--- | :--- |
| **Token usage** | Often 50k–100k tokens per request | Kept inside budget (e.g., < 8k tokens; often up to ~80–90% less) |
| **Local lookup cost** | Repeated vector/embedding calls | Local Trie, FTS5, xxHash64 (0 AI tokens) |
| **Prompt order** | Random chunks, split functions | Dependency order with complete symbols/signatures |
| **Branch safety** | Vector index goes stale | Tied to current Git branch and commit SHA |
| **Patch safety** | Raw code written directly | Syntax + import + optional type checks + diff review |
| **Team memory** | No "why" stored | Versioned ADRs and notes in `.cos/memory/` |
