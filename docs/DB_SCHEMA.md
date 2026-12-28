# ContextOS (`.cos`) — Database Schema Design (SQLite)

> **Simple, complete SQLite schema for `.cos/index.db` — built for Go (`modernc.org/sqlite` + FTS5).**  
> Covers code indexing, dependency graphs, Git memory ("The Why"), and **AI conversations** (similar to how Gemini / Antigravity saves chats, context, tool calls, and patches).

---

## 1. Quick Rules Before the Tables

1. **One embedded file:** Everything lives in `.cos/index.db` with `WAL` mode (fast reads while background watcher writes) and `PRAGMA foreign_keys = ON`.
2. **Keep large Markdown in files, searchable text in DB:** ADRs and commit notes live as real files inside `.cos/memory/` (so Git tracks them). The DB stores metadata + pointers + FTS5 search text.
3. **What goes into Git vs. stays local:**
   - **Commit to Git:** `.cos/config.toml`, `.cos/memory/` (shared team decisions & "why" notes).
   - **Keep local (`.gitignore`):** `.cos/index.db`, `.cos/cache/` (rebuilt locally; keeps private chats off Git).
4. **Simple types:** IDs are `TEXT` (UUID/ULID) or `INTEGER`, timestamps are UTC Unix milliseconds (`INTEGER`), JSON fields are `TEXT` (valid JSON).

---

## 2. Visual ER Diagram

```mermaid
erDiagram
    branches ||--o{ files : "tracks"
    files ||--o{ symbols : "contains"
    symbols ||--o{ edges : "calls / imports (src)"
    symbols ||--o{ edges : "target (dst)"

    commits ||--o{ memory_notes : "explains"
    memory_notes }o--o| files : "about file"
    memory_notes }o--o| symbols : "about symbol"

    branches ||--o{ conversations : "started on"
    conversations ||--o{ conversations : "forked from"
    conversations ||--o{ messages : "has turns"
    messages ||--o{ messages : "branch/retry"
    messages ||--o{ message_context_items : "packed context"
    messages ||--o{ tool_calls : "ran tools"
    messages ||--o{ patches : "proposed diffs"

    message_context_items }o--o| files : "file"
    message_context_items }o--o| symbols : "symbol"
    message_context_items }o--o| memory_notes : "ADR / note"
    patches }o--o| commits : "committed as"
```

---

## 3. SQL Schema (Copy-Paste Ready)

```sql
PRAGMA journal_mode = WAL;
PRAGMA foreign_keys = ON;

-- ============================================================
-- A. PROJECT & BRANCH STATE
-- ============================================================

-- Stores repo-level metadata (schema version, repo root hash, etc.)
CREATE TABLE IF NOT EXISTS meta (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at INTEGER NOT NULL
);

-- Tracks Git branches so context never mixes across branches
CREATE TABLE IF NOT EXISTS branches (
    id          TEXT PRIMARY KEY,              -- e.g. branch UUID/ULID
    name        TEXT NOT NULL UNIQUE,          -- e.g. main, feat/rate-limit
    head_sha    TEXT NOT NULL,                 -- latest Git commit SHA
    is_current  INTEGER NOT NULL DEFAULT 0,    -- 1 = active branch
    updated_at  INTEGER NOT NULL
);

-- ============================================================
-- B. CODE INDEX & DEPENDENCY GRAPH
-- ============================================================

-- One row per tracked source file on a branch
CREATE TABLE IF NOT EXISTS files (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    branch_id   TEXT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    path        TEXT NOT NULL,                 -- relative path: internal/auth/jwt.go
    language    TEXT NOT NULL,                 -- go, ts, py, rust, md
    content_hash TEXT NOT NULL,                -- xxHash64 (skip re-parse if same)
    size_bytes  INTEGER NOT NULL,
    token_count INTEGER NOT NULL DEFAULT 0,    -- estimated total tokens
    indexed_at  INTEGER NOT NULL,
    UNIQUE(branch_id, path)
);

-- Functions, methods, classes, types, interfaces extracted by Tree-sitter
CREATE TABLE IF NOT EXISTS symbols (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    file_id        INTEGER NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    parent_id      INTEGER REFERENCES symbols(id) ON DELETE CASCADE, -- e.g. method inside class
    name           TEXT NOT NULL,              -- ValidateToken
    qualified_name TEXT NOT NULL,              -- auth.Service.ValidateToken (for Trie)
    kind           TEXT NOT NULL,              -- function|method|struct|class|interface|type|const
    signature      TEXT NOT NULL,              -- func (s *Service) ValidateToken(t string) error
    docstring      TEXT NOT NULL DEFAULT '',
    start_line     INTEGER NOT NULL,
    end_line       INTEGER NOT NULL,
    sig_tokens     INTEGER NOT NULL DEFAULT 0, -- tokens for signature only
    body_tokens    INTEGER NOT NULL DEFAULT 0, -- tokens for full body
    body_hash      TEXT NOT NULL               -- detect if only this symbol changed
);

-- Links between symbols or files (directed graph: may contain cycles)
CREATE TABLE IF NOT EXISTS edges (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    branch_id     TEXT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    src_file_id   INTEGER REFERENCES files(id) ON DELETE CASCADE,
    dst_file_id   INTEGER REFERENCES files(id) ON DELETE CASCADE,
    src_symbol_id INTEGER REFERENCES symbols(id) ON DELETE CASCADE,
    dst_symbol_id INTEGER REFERENCES symbols(id) ON DELETE SET NULL,
    edge_kind     TEXT NOT NULL,               -- imports|calls|implements|embeds|tests
    dst_raw_name  TEXT NOT NULL DEFAULT ''     -- unresolved external import name if any
);

-- ============================================================
-- C. GIT HISTORY & INSTITUTIONAL MEMORY ("THE WHY")
-- ============================================================

-- Cached Git commits from go-git
CREATE TABLE IF NOT EXISTS commits (
    sha          TEXT PRIMARY KEY,
    branch_name  TEXT,
    author_name  TEXT NOT NULL,
    author_email TEXT NOT NULL,
    message      TEXT NOT NULL,
    parent_shas  TEXT NOT NULL DEFAULT '[]',   -- JSON array of parent SHAs
    files_changed TEXT NOT NULL DEFAULT '[]',  -- JSON array of paths
    committed_at INTEGER NOT NULL
);

-- Mirror of .cos/memory/decisions/*.md and .cos/memory/commits/{SHA}.md
CREATE TABLE IF NOT EXISTS memory_notes (
    id          TEXT PRIMARY KEY,
    note_kind   TEXT NOT NULL,                 -- adr|commit_intent|manual
    title       TEXT NOT NULL,
    body        TEXT NOT NULL,                 -- short "why" explanation
    file_path   TEXT NOT NULL UNIQUE,          -- .cos/memory/commits/{SHA}.md
    commit_sha  TEXT REFERENCES commits(sha) ON DELETE SET NULL,
    target_path TEXT,                          -- optional file this note applies to
    target_sym  TEXT,                          -- optional qualified symbol name
    source      TEXT NOT NULL,                 -- human|ai_draft|ai_approved
    status      TEXT NOT NULL DEFAULT 'active',-- active|superseded|archived
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);

-- ============================================================
-- D. CONVERSATIONS & MESSAGES (GEMINI / ANTIGRAVITY STYLE)
-- ============================================================

-- One row per chat / task session (supports nested horizontal sub-chats)
CREATE TABLE IF NOT EXISTS conversations (
    id                TEXT PRIMARY KEY,          -- UUID/ULID
    title             TEXT NOT NULL,             -- short task title
    branch_id         TEXT REFERENCES branches(id) ON DELETE SET NULL,
    parent_conv_id    TEXT REFERENCES conversations(id) ON DELETE SET NULL, -- parent chat if branched
    parent_message_id TEXT REFERENCES messages(id) ON DELETE SET NULL,      -- message anchored to
    anchor_excerpt    TEXT NOT NULL DEFAULT '',  -- word/heading/section asked about
    status            TEXT NOT NULL DEFAULT 'active', -- active|archived
    model             TEXT NOT NULL,             -- e.g. gemini-2.5-pro, claude-sonnet
    provider          TEXT NOT NULL,             -- gemini|anthropic|openai
    pinned            INTEGER NOT NULL DEFAULT 0,
    total_in_tokens   INTEGER NOT NULL DEFAULT 0,
    total_out_tokens  INTEGER NOT NULL DEFAULT 0,
    created_at        INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL
);

-- Every turn inside a conversation (user, assistant, system, tool)
CREATE TABLE IF NOT EXISTS messages (
    id                TEXT PRIMARY KEY,        -- UUID/ULID
    conversation_id   TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    parent_message_id TEXT REFERENCES messages(id) ON DELETE SET NULL, -- for retries / edits
    seq               INTEGER NOT NULL,        -- 1, 2, 3... order in thread
    role              TEXT NOT NULL,           -- system|user|assistant|tool
    content           TEXT NOT NULL,           -- visible text / prompt / reply
    reasoning_summary TEXT NOT NULL DEFAULT '',-- optional short plan/summary (no bloated dumps)
    model             TEXT,
    status            TEXT NOT NULL DEFAULT 'done', -- streaming|done|error|cancelled
    error_message     TEXT,
    in_tokens         INTEGER NOT NULL DEFAULT 0,
    out_tokens        INTEGER NOT NULL DEFAULT 0,
    latency_ms        INTEGER NOT NULL DEFAULT 0,
    created_at        INTEGER NOT NULL,
    UNIQUE(conversation_id, seq)
);

-- Exact context packed by Knapsack compiler for a message (audit + token debug)
CREATE TABLE IF NOT EXISTS message_context_items (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    message_id    TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    item_kind     TEXT NOT NULL,               -- file|symbol|memory_note|git_diff
    file_id       INTEGER REFERENCES files(id) ON DELETE SET NULL,
    symbol_id     INTEGER REFERENCES symbols(id) ON DELETE SET NULL,
    memory_id     TEXT REFERENCES memory_notes(id) ON DELETE SET NULL,
    display_ref   TEXT NOT NULL,               -- snapshot label even if file deleted later
    include_mode  TEXT NOT NULL,               -- full|signature|summary
    priority_score REAL NOT NULL DEFAULT 0,    -- score used by knapsack packer
    token_count   INTEGER NOT NULL DEFAULT 0
);

-- Tool/command steps run during an assistant turn (like agent steps)
CREATE TABLE IF NOT EXISTS tool_calls (
    id            TEXT PRIMARY KEY,
    message_id    TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    seq           INTEGER NOT NULL,
    tool_name     TEXT NOT NULL,               -- blast_radius|search_fts|git_diff|verify_patch
    args_json     TEXT NOT NULL DEFAULT '{}',
    result_text   TEXT NOT NULL DEFAULT '',    -- trimmed result summary
    status        TEXT NOT NULL,               -- ok|error
    duration_ms   INTEGER NOT NULL DEFAULT 0,
    created_at    INTEGER NOT NULL
);

-- AI-generated code diffs, check results, and user approval (y/n)
CREATE TABLE IF NOT EXISTS patches (
    id                 TEXT PRIMARY KEY,
    message_id         TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    unified_diff       TEXT NOT NULL,
    target_files_json  TEXT NOT NULL DEFAULT '[]', -- JSON list of touched paths
    verify_status      TEXT NOT NULL DEFAULT 'pending', -- pending|passed|failed
    verify_errors_json TEXT NOT NULL DEFAULT '[]', -- syntax / missing import / go vet errors
    user_decision      TEXT NOT NULL DEFAULT 'pending', -- pending|applied|rejected
    committed_sha      TEXT REFERENCES commits(sha) ON DELETE SET NULL,
    created_at         INTEGER NOT NULL,
    decided_at         INTEGER
);

-- ============================================================
-- E. FULL-TEXT SEARCH (SQLite FTS5 / BM25)
-- ============================================================

-- Search code symbols & docstrings
CREATE VIRTUAL TABLE IF NOT EXISTS symbols_fts USING fts5(
    symbol_id UNINDEXED,
    qualified_name,
    signature,
    docstring
);

-- Search ADRs & commit "why" notes
CREATE VIRTUAL TABLE IF NOT EXISTS memory_fts USING fts5(
    memory_id UNINDEXED,
    title,
    body,
    target_path
);

-- Search past AI conversations & replies
CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts USING fts5(
    message_id UNINDEXED,
    conversation_id UNINDEXED,
    role UNINDEXED,
    content
);

-- ============================================================
-- F. INDEXES (For Fast Common Queries)
-- ============================================================

CREATE INDEX IF NOT EXISTS idx_files_branch_path      ON files(branch_id, path);
CREATE INDEX IF NOT EXISTS idx_files_hash             ON files(content_hash);
CREATE INDEX IF NOT EXISTS idx_symbols_file           ON symbols(file_id);
CREATE INDEX IF NOT EXISTS idx_symbols_qname          ON symbols(qualified_name);
CREATE INDEX IF NOT EXISTS idx_edges_branch_src_file  ON edges(branch_id, src_file_id);
CREATE INDEX IF NOT EXISTS idx_edges_branch_dst_file  ON edges(branch_id, dst_file_id);
CREATE INDEX IF NOT EXISTS idx_edges_src_sym          ON edges(src_symbol_id);
CREATE INDEX IF NOT EXISTS idx_edges_dst_sym          ON edges(dst_symbol_id);
CREATE INDEX IF NOT EXISTS idx_commits_time           ON commits(committed_at DESC);
CREATE INDEX IF NOT EXISTS idx_memory_target_path     ON memory_notes(target_path);
CREATE INDEX IF NOT EXISTS idx_memory_commit          ON memory_notes(commit_sha);
CREATE INDEX IF NOT EXISTS idx_convs_updated          ON conversations(updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_convs_parent           ON conversations(parent_conv_id, parent_message_id);
CREATE INDEX IF NOT EXISTS idx_messages_conv_seq      ON messages(conversation_id, seq);
CREATE INDEX IF NOT EXISTS idx_ctx_message            ON message_context_items(message_id);
CREATE INDEX IF NOT EXISTS idx_tools_message          ON tool_calls(message_id, seq);
CREATE INDEX IF NOT EXISTS idx_patches_message        ON patches(message_id);
```

---

## 4. How Common Flows Save Data (In Short)

### Flow 1: Running `cos ask "..."`

```mermaid
flowchart LR
    A["Create/reuse conversation"] --> B["Insert user message (seq=N)"]
    B --> C["Save packed context rows (message_context_items)"]
    C --> D["Log tool calls (if any)"]
    D --> E["Insert assistant message (tokens + latency)"]
    E --> F["Save patch + verify result + user y/n"]
    F --> G["Update conversation totals + messages_fts"]
```

- All writes for each turn run inside a **single SQLite transaction** so data is never half-saved if you press `Ctrl+C`.

### Flow 2: Running `cos commit` / `cos push`
1. Run `git commit` (getting the new `sha`).
2. Insert row into `commits`.
3. Write `.cos/memory/commits/{SHA}.md` on disk.
4. Insert matching row into `memory_notes` + `memory_fts`.
5. If a patch from a recent chat was just committed, update `patches.committed_sha`.

### Flow 3: Switching Git Branches
1. Check `branches` for the target branch name (create row if new).
2. Set `is_current = 1` on the active branch and `0` on others.
3. Only re-parse files whose `content_hash` changed compared to the branch's rows in `files`.
4. Reload in-memory Radix Trie and `gonum/graph` from that branch's rows.

### Flow 4: Rebuilding or Pruning Conversations
- **Privacy / size control:** Add a simple retention setting in `.cos/config.toml` (for example, keep full `unified_diff` for 90 days, or delete archived chats).
- **Safe deletion:** `ON DELETE CASCADE` on `conversations` automatically cleans up `messages`, `message_context_items`, `tool_calls`, and `patches` (just remember to delete matching rows from `messages_fts`).

---

## 5. Why This Design Works Well

| Need | How This Schema Handles It |
| :--- | :--- |
| **Chat history like Gemini / Antigravity** | `conversations`, `messages` (with `parent_message_id` for retries/branches), `tool_calls`, and `patches`. |
| **Know *exactly* what AI saw** | `message_context_items` records every file, symbol, ADR, include mode (`full`/`signature`), and token count. |
| **Fast search without vector DB** | Built-in SQLite `FTS5` tables for symbols, memory notes, and past chats. |
| **No branch corruption** | `files` and `edges` are scoped by `branch_id`. |
| **Easy team sharing** | `.cos/memory/` Markdown stays in Git; `.cos/index.db` stays local and can be rebuilt from code + Git + `.cos/memory/`. |
