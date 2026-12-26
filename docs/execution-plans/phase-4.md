# Phase 4: LLM Providers (with Streaming), Knapsack Compiler, Chat DB, `cos ask` & `cos history`

## Goal
Build a swap-friendly `llm.Provider` interface (Gemini, Anthropic/Claude, OpenAI + mock, with optional streaming callback), the **context compiler** (Trie + FTS5 + BFS + cycle-safe topo order + signature pruning + greedy knapsack with `tiktoken-go`), full **conversation persistence** in SQLite (`conversations`, `messages`, `message_context_items`, `tool_calls`, `messages_fts`), plus `cos ask` and `cos history`.

## Prerequisites
- **Phase 3 Gate Test passed.**
- All tests use `llm.MockProvider` (100% offline, zero API keys required).

---

## Exact Files to Create

| File | Responsibility |
| :--- | :--- |
| `internal/llm/provider.go` | `Provider` interface, `StreamFunc`, `Request`/`Response` structs, `NewProvider(cfg)` |
| `internal/llm/gemini.go` | Gemini REST API client (`GEMINI_API_KEY`, `net/http` + `context`, streaming + non-streaming) |
| `internal/llm/anthropic.go` | Anthropic Messages API client (`ANTHROPIC_API_KEY`, streaming + non-streaming) |
| `internal/llm/openai.go` | OpenAI Chat Completions API client (`OPENAI_API_KEY`, streaming + non-streaming) |
| `internal/llm/mock.go` | Offline mock provider for tests (supports simulated streaming chunks) |
| `internal/llm/llm_test.go` | `httptest.NewServer` tests for all 3 real client parsers + mock + missing-key errors |
| `internal/compiler/tokens.go` | `CountTokens(text)` via `tiktoken-go` (`sync.Once` + offline fallback) |
| `internal/compiler/knapsack.go` | Priority scorer, signature pruner, `PackGreedy(candidates, budget)` |
| `internal/compiler/compiler.go` | `BuildContext(...)` (Trie + FTS5 → BFS → TopoOrder → ADRs → Knapsack → Prompt) |
| `internal/compiler/compiler_test.go` | Budget cap, signature prune, topo ordering, deterministic tie-breaks |
| `internal/store/chat_repo.go` | `CreateConversation`, `ListConversations`, `GetConversation`, `DeleteConversation`, `SaveTurn`, `LoadRecentMessages`, `SearchMessagesFTS` |
| `internal/store/chat_repo_test.go` | Atomic transaction save, FTS5 search, cascade delete with zero orphans |
| `internal/cli/ask.go` | `cos ask "<query>"` (`--dry-run`, `--budget`, `--continue`, `--provider`, `--model`, `--json`) |
| `internal/cli/history.go` | `cos history` (lists saved conversations, `--search <query>`, `--delete <id>`) |

---

## Step 1: Fetch Phase 4 Dependency
```text
go get github.com/pkoukk/tiktoken-go
```

### Step 1 Check
```text
go mod verify
```

---

## Step 2: LLM Providers (`internal/llm/`)

### Micro-steps
- **2.1** Define `internal/llm/provider.go`:
  ```go
  type ChatMessage struct {
      Role    string `json:"role"` // system | user | assistant
      Content string `json:"content"`
  }
  type StreamFunc func(chunk string)
  type Request struct {
      Model       string
      System      string
      Messages    []ChatMessage
      MaxTokens   int
      Temperature float64
      OnChunk     StreamFunc // optional; if nil, non-streaming response
  }
  type Response struct {
      Content   string
      InTokens  int
      OutTokens int
      Model     string
      LatencyMs int64
  }
  type Provider interface {
      Name() string
      Generate(ctx context.Context, req Request) (Response, error)
  }
  ```
- **2.2** Implement `gemini.go` (reads `GEMINI_API_KEY`, uses `generateContent` or SSE `streamGenerateContent?alt=sse`, header `x-goog-api-key`, 90s timeout, never leak key in errors!).
- **2.3** Implement `anthropic.go` (reads `ANTHROPIC_API_KEY`, POST `https://api.anthropic.com/v1/messages`, headers `x-api-key` + `anthropic-version: 2023-06-01`, optional SSE `"stream": true`).
- **2.4** Implement `openai.go` (reads `OPENAI_API_KEY`, POST `https://api.openai.com/v1/chat/completions`, header `Authorization: Bearer ...`, optional SSE `"stream": true`).
- **2.5** Implement `mock.go` (returns deterministic canned text + simulated streaming chunks if `req.OnChunk != nil`).
- **2.6** Add `NewProvider(cfg config.Config) (Provider, error)` switching on `gemini`, `anthropic`, `openai`, `mock`. Return clear actionable error if key env var is empty (e.g., `GEMINI_API_KEY is not set; export it or run 'cos setup'`).
- **2.7** Write `internal/llm/llm_test.go` using `httptest.NewServer` (base URL injectable on client struct) verifying JSON parsing, non-200 error handling, and key never appearing in error strings.

### Step 2 Check
```text
go test -v ./internal/llm
```

---

## Step 3: Token Counter & Greedy Knapsack (`internal/compiler/`)

### Micro-steps
- **3.1** In `internal/compiler/tokens.go`:
  - Lazy-init `tiktoken.GetEncoding("cl100k_base")` inside `sync.Once`.
  - If init fails (e.g., offline without cached BPE table), fall back cleanly to `(len(text) + 3) / 4` and return `Exact: false` from `TokenEstimator`.
  - Remember: `tiktoken` is exact for OpenAI and a close estimate for Gemini/Claude.
- **3.2** In `internal/compiler/knapsack.go`:
  - Define `ContextCandidate` (`ItemKind`, `FileID`, `SymbolID`, `MemoryID`, `DisplayRef`, `FullText`, `SignatureText`, `FullTokens`, `SigTokens`, `Priority`) and `PackedItem` (`Candidate`, `IncludeMode`, `Text`, `Tokens`).
  - `PackGreedy(candidates []ContextCandidate, budget int) ([]PackedItem, int)`:
    1. Reserve `min(250, budget/10)` tokens for task header & prompt framing.
    2. Sort by `Priority` DESC → `FullTokens` ASC → `DisplayRef` ASC (deterministic!).
    3. For each candidate:
       - Fits `FullTokens` → pack as `"full"`.
       - Else if `SigTokens > 0` and fits `SigTokens` → pack as `"signature"`.
       - Else skip.
    4. Assert invariant: returned `usedTokens <= budget`.
- **3.3** Add unit tests in `internal/compiler/compiler_test.go`:
  - Budget 500 with 10 huge items → `usedTokens <= 500` always.
  - Item of 400 full / 60 sig with 100 tokens left → packed as `"signature"`.
  - Target (priority 100) beats distant caller (priority 30).

### Step 3 Check
```text
go test -v ./internal/compiler -run "TestTokens|TestPackGreedy"
```

---

## Step 4: Context Compiler (`internal/compiler/compiler.go`)

### Micro-steps
- **4.1** Extract clean keywords from `query` (lowercase, split on non-alphanumeric except `_`/`.`/`/`, drop stop words, keep len ≥ 2).
- **4.2** Find anchors (0 AI tokens):
  - Check exact file path in `branch` files.
  - Query Radix Trie (`SearchPrefix`, `GetExact`).
  - Query `db.SearchSymbolsFTS`.
  - Deduplicate anchors; assign `Priority = 100`.
- **4.3** Expand graph (`graph.BlastRadius(anchor, 1)` + `graph.Dependencies(anchor, 1)`):
  - Direct callers/callees/types → `Priority = 75`.
  - Depth 2 neighbors (if any) → `Priority = 30`.
- **4.4** Memory injection: search `memory_fts` (returns empty slice safely if Phase 5 hasn't added notes yet — add tiny `SearchMemoryFTS` call guarded cleanly once Phase 5 lands, or stub cleanly via interface!). Assign `Priority = 60`.
- **4.5** Read file slices safely (`start_line..end_line` for full text; DB `signature` + `docstring` for signature text).
- **4.6** Run `PackGreedy(candidates, budget)`, then re-order packed code items using `graph.TopoOrder` (interfaces/types before callers/implementations!).
- **4.7** Build clean Markdown prompt (`## Task`, `## Context`, `## Team Decisions`, `## Output Format`) and compute `BaselineTokens` (sum of full touched files) for savings display.
- **4.8** Add compiler integration test on a temp repo verifying prompt contains target symbol, respects budget, and places dependency file before caller file.

### Step 4 Check
```text
go test -v ./internal/compiler
```

---

## Step 5: Chat Persistence (`internal/store/chat_repo.go`)

### Micro-steps
- **5.1** Implement `CreateConversation`, `GetConversation`, `ListConversations(ctx, limit)`.
- **5.2** Implement `SaveTurn(ctx, in SaveTurnInput) error` inside ONE `WithTx`:
  - Compute next `seq` (`COALESCE(MAX(seq), 0) + 1`).
  - Insert user `messages` row + `messages_fts`.
  - Insert all `message_context_items` rows.
  - Insert any `tool_calls` rows.
  - Insert assistant `messages` row (`in_tokens`, `out_tokens`, `latency_ms`, `model`, `status`) + `messages_fts`.
  - Update `conversations.total_in_tokens`, `total_out_tokens`, `updated_at`.
- **5.3** Implement `LoadRecentMessages(ctx, convID, limit)`.
- **5.4** Implement `SearchMessagesFTS(ctx, query, limit)` (sanitize query tokens safely).
- **5.5** Implement `DeleteConversation(ctx, convID)` inside `WithTx`: **first** `DELETE FROM messages_fts WHERE conversation_id = ?`, **then** `DELETE FROM conversations WHERE id = ?` (FK cascades messages, context items, tool calls, patches).
- **5.6** Write `internal/store/chat_repo_test.go` asserting full turn save, token sum update, FTS5 hit, and zero orphan rows after delete.

### Step 5 Check
```text
go test -v ./internal/store -run TestChat
```

---

## Step 6: `cos ask` & `cos history`

### Micro-steps
- **6.1** Create `internal/cli/ask.go`:
  - Flags: `--dry-run`, `--budget`, `--continue`, `--provider`, `--model`, `--json`.
  - Open DB, load config, build context (`compiler.BuildContext`).
  - Show stats line: `Context: X items | ~Y tokens (budget Z) | saved ~W% vs raw files`.
  - If `--dry-run`: print compiled prompt and exit `0` (0 API calls, 0 DB write).
  - Create or load conversation; include last 6 messages when `--continue` is passed.
  - Stream response chunks to terminal when stdout is a TTY (plain text otherwise).
  - Persist turn via `db.SaveTurn` and print subtle footer: `conv: <id>  tokens: in=A out=B  latency: Cms`.
  - Export clean helper `RunAsk(...)` so Phase 7 interactive TUI shell can call it directly!
- **6.2** Create `internal/cli/history.go`:
  - `cos history`: lists recent conversations (`ID | Updated | Branch | Model | Tokens | Title`).
  - `cos history --search "rate limit"`: searches `messages_fts`.
  - `cos history --delete <id>`: prompts `[y/N]` then deletes conversation cleanly.
- **6.3** Add `internal/cli/phase4_test.go`: tests `--dry-run` + `RunAsk` with `llm.MockProvider` + `history` list/delete.

### Step 6 Check
```text
go test -v ./internal/cli -run TestPhase4
```

---

## Combined Steps Integration Check (All Phase 4 Together)
```text
./cos.exe ask "how does blast radius work" --dry-run --repo <temp-git-repo>
./cos.exe history --repo <temp-git-repo>
```

---

## Phase 4 Gate Test (Must Pass Before Phase 5)
```text
set CGO_ENABLED=1
go build ./cmd/cos
go vet ./...
go test -v ./...
```

---

## Rules & Common Traps
- Zero real HTTP calls in unit tests (use `httptest.NewServer` or `MockProvider`).
- Never leak API keys in logs, errors, or SQLite.
- Always delete `messages_fts` before `conversations`.
- Always fall back gracefully if `tiktoken-go` cannot fetch BPE data offline.

## Done Checklist
- [ ] All 4 LLM providers (`gemini`, `anthropic`, `openai`, `mock`) pass `httptest` tests.
- [ ] `PackGreedy` strictly respects budget and prunes to `signature` mode.
- [ ] `SaveTurn` writes atomically in one transaction.
- [ ] `DeleteConversation` leaves zero orphan rows in `messages_fts`.
- [ ] `cos ask --dry-run` works offline and shows savings stats.
- [ ] Phase 4 Gate Test (`build`, `vet`, `test ./...`) passes.
