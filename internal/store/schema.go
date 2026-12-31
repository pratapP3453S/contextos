package store

// SchemaVersion is the current schema version stored in meta.
const SchemaVersion = "2"

// SchemaSQL contains every table, FTS5 virtual table and index from docs/DB_SCHEMA.md.
const SchemaSQL = `
-- A. PROJECT & BRANCH STATE
CREATE TABLE IF NOT EXISTS meta (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS branches (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    head_sha    TEXT NOT NULL,
    is_current  INTEGER NOT NULL DEFAULT 0,
    updated_at  INTEGER NOT NULL
);

-- B. CODE INDEX & DEPENDENCY GRAPH
CREATE TABLE IF NOT EXISTS files (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    branch_id   TEXT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    path        TEXT NOT NULL,
    language    TEXT NOT NULL,
    content_hash TEXT NOT NULL,
    size_bytes  INTEGER NOT NULL,
    token_count INTEGER NOT NULL DEFAULT 0,
    indexed_at  INTEGER NOT NULL,
    UNIQUE(branch_id, path)
);

CREATE TABLE IF NOT EXISTS symbols (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    file_id        INTEGER NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    parent_id      INTEGER REFERENCES symbols(id) ON DELETE CASCADE,
    name           TEXT NOT NULL,
    qualified_name TEXT NOT NULL,
    kind           TEXT NOT NULL,
    signature      TEXT NOT NULL,
    docstring      TEXT NOT NULL DEFAULT '',
    start_line     INTEGER NOT NULL,
    end_line       INTEGER NOT NULL,
    sig_tokens     INTEGER NOT NULL DEFAULT 0,
    body_tokens    INTEGER NOT NULL DEFAULT 0,
    body_hash      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS edges (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    branch_id     TEXT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    src_file_id   INTEGER REFERENCES files(id) ON DELETE CASCADE,
    dst_file_id   INTEGER REFERENCES files(id) ON DELETE CASCADE,
    src_symbol_id INTEGER REFERENCES symbols(id) ON DELETE CASCADE,
    dst_symbol_id INTEGER REFERENCES symbols(id) ON DELETE SET NULL,
    edge_kind     TEXT NOT NULL,
    dst_raw_name  TEXT NOT NULL DEFAULT ''
);

-- C. GIT HISTORY & INSTITUTIONAL MEMORY
CREATE TABLE IF NOT EXISTS commits (
    sha          TEXT PRIMARY KEY,
    branch_name  TEXT,
    author_name  TEXT NOT NULL,
    author_email TEXT NOT NULL,
    message      TEXT NOT NULL,
    parent_shas  TEXT NOT NULL DEFAULT '[]',
    files_changed TEXT NOT NULL DEFAULT '[]',
    committed_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS memory_notes (
    id          TEXT PRIMARY KEY,
    note_kind   TEXT NOT NULL,
    title       TEXT NOT NULL,
    body        TEXT NOT NULL,
    file_path   TEXT NOT NULL UNIQUE,
    commit_sha  TEXT REFERENCES commits(sha) ON DELETE SET NULL,
    target_path TEXT,
    target_sym  TEXT,
    source      TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'active',
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);

-- D. CONVERSATIONS & MESSAGES
CREATE TABLE IF NOT EXISTS conversations (
    id                TEXT PRIMARY KEY,
    title             TEXT NOT NULL,
    branch_id         TEXT REFERENCES branches(id) ON DELETE SET NULL,
    parent_conv_id    TEXT REFERENCES conversations(id) ON DELETE SET NULL,
    parent_message_id TEXT REFERENCES messages(id) ON DELETE SET NULL,
    anchor_excerpt    TEXT NOT NULL DEFAULT '',
    status            TEXT NOT NULL DEFAULT 'active',
    model           TEXT NOT NULL,
    provider        TEXT NOT NULL,
    pinned          INTEGER NOT NULL DEFAULT 0,
    total_in_tokens INTEGER NOT NULL DEFAULT 0,
    total_out_tokens INTEGER NOT NULL DEFAULT 0,
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS messages (
    id                TEXT PRIMARY KEY,
    conversation_id   TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    parent_message_id TEXT REFERENCES messages(id) ON DELETE SET NULL,
    seq               INTEGER NOT NULL,
    role              TEXT NOT NULL,
    content           TEXT NOT NULL,
    reasoning_summary TEXT NOT NULL DEFAULT '',
    model             TEXT,
    status            TEXT NOT NULL DEFAULT 'done',
    error_message     TEXT,
    in_tokens         INTEGER NOT NULL DEFAULT 0,
    out_tokens        INTEGER NOT NULL DEFAULT 0,
    latency_ms        INTEGER NOT NULL DEFAULT 0,
    created_at        INTEGER NOT NULL,
    UNIQUE(conversation_id, seq)
);

CREATE TABLE IF NOT EXISTS message_context_items (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    message_id    TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    item_kind     TEXT NOT NULL,
    file_id       INTEGER REFERENCES files(id) ON DELETE SET NULL,
    symbol_id     INTEGER REFERENCES symbols(id) ON DELETE SET NULL,
    memory_id     TEXT REFERENCES memory_notes(id) ON DELETE SET NULL,
    display_ref   TEXT NOT NULL,
    include_mode  TEXT NOT NULL,
    priority_score REAL NOT NULL DEFAULT 0,
    token_count   INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS tool_calls (
    id            TEXT PRIMARY KEY,
    message_id    TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    seq           INTEGER NOT NULL,
    tool_name     TEXT NOT NULL,
    args_json     TEXT NOT NULL DEFAULT '{}',
    result_text   TEXT NOT NULL DEFAULT '',
    status        TEXT NOT NULL,
    duration_ms   INTEGER NOT NULL DEFAULT 0,
    created_at    INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS patches (
    id                 TEXT PRIMARY KEY,
    message_id         TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    unified_diff       TEXT NOT NULL,
    target_files_json  TEXT NOT NULL DEFAULT '[]',
    verify_status      TEXT NOT NULL DEFAULT 'pending',
    verify_errors_json TEXT NOT NULL DEFAULT '[]',
    user_decision      TEXT NOT NULL DEFAULT 'pending',
    committed_sha      TEXT REFERENCES commits(sha) ON DELETE SET NULL,
    created_at         INTEGER NOT NULL,
    decided_at         INTEGER
);

-- Per-chat working memory (shared across CLI conversations, MCP sessions, and web bridge chats).
CREATE TABLE IF NOT EXISTS conversation_state (
    conversation_id   TEXT PRIMARY KEY,
    source            TEXT NOT NULL DEFAULT '',
    branch_id         TEXT REFERENCES branches(id) ON DELETE SET NULL,
    topic             TEXT NOT NULL DEFAULT '',
    active_files_json TEXT NOT NULL DEFAULT '[]',
    active_syms_json  TEXT NOT NULL DEFAULT '[]',
    active_mem_json   TEXT NOT NULL DEFAULT '[]',
    updated_at        INTEGER NOT NULL
);

-- E. FULL-TEXT SEARCH (FTS5)
CREATE VIRTUAL TABLE IF NOT EXISTS symbols_fts USING fts5(
    symbol_id UNINDEXED,
    qualified_name,
    signature,
    docstring
);

CREATE VIRTUAL TABLE IF NOT EXISTS memory_fts USING fts5(
    memory_id UNINDEXED,
    title,
    body,
    target_path
);

CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts USING fts5(
    message_id UNINDEXED,
    conversation_id UNINDEXED,
    role UNINDEXED,
    content
);

-- F. INDEXES
CREATE INDEX IF NOT EXISTS idx_files_branch_path      ON files(branch_id, path);
CREATE INDEX IF NOT EXISTS idx_files_hash             ON files(content_hash);
CREATE INDEX IF NOT EXISTS idx_symbols_file           ON symbols(file_id);
CREATE INDEX IF NOT EXISTS idx_symbols_name_lower     ON symbols(LOWER(name));
CREATE INDEX IF NOT EXISTS idx_symbols_qname          ON symbols(qualified_name);
CREATE INDEX IF NOT EXISTS idx_symbols_qname_lower    ON symbols(LOWER(qualified_name));
CREATE INDEX IF NOT EXISTS idx_edges_branch_src_file  ON edges(branch_id, src_file_id);
CREATE INDEX IF NOT EXISTS idx_edges_branch_dst_file  ON edges(branch_id, dst_file_id);
CREATE INDEX IF NOT EXISTS idx_edges_src_sym          ON edges(src_symbol_id);
CREATE INDEX IF NOT EXISTS idx_edges_dst_sym          ON edges(dst_symbol_id);
CREATE INDEX IF NOT EXISTS idx_commits_time           ON commits(committed_at DESC);
CREATE INDEX IF NOT EXISTS idx_memory_target_path     ON memory_notes(target_path);
CREATE INDEX IF NOT EXISTS idx_memory_commit          ON memory_notes(commit_sha);
CREATE INDEX IF NOT EXISTS idx_convs_updated          ON conversations(updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_convs_parent           ON conversations(parent_conv_id);
CREATE INDEX IF NOT EXISTS idx_convs_parent_msg       ON conversations(parent_message_id);
CREATE INDEX IF NOT EXISTS idx_messages_conv_seq      ON messages(conversation_id, seq);
CREATE INDEX IF NOT EXISTS idx_ctx_message            ON message_context_items(message_id);
CREATE INDEX IF NOT EXISTS idx_tools_message          ON tool_calls(message_id, seq);
CREATE INDEX IF NOT EXISTS idx_patches_message        ON patches(message_id);
`
