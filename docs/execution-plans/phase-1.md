# Phase 1: Project Setup, Config, SQLite Store, `cos init` & `cos doctor`

## Goal
Set up the Go module, load `.cos/config.toml`, create the complete SQLite + FTS5 schema from [../DB_SCHEMA.md](../DB_SCHEMA.md), and build `cos init` + `cos doctor` with clean step-by-step tests.

## Prerequisites
- Go 1.22+ installed (`go version`).
- Network access for `go get`.
- Read [README.md](README.md) Global Rules.

---

## Exact Files to Create

| File | Responsibility |
| :--- | :--- |
| `go.mod` | Module `github.com/contextos/cos` |
| `cmd/cos/main.go` | Entry point calling `cli.Execute()` |
| `internal/config/config.go` | Config struct, defaults, TOML writer, `viper` loader |
| `internal/config/config_test.go` | Config unit tests |
| `internal/store/schema.go` | Complete DDL from `docs/DB_SCHEMA.md` |
| `internal/store/db.go` | `Open`, `Close`, `WithTx`, `NewID`, pragmas, migrations |
| `internal/store/repo.go` | `SetMeta`, `GetMeta`, `UpsertBranch`, `GetCurrentBranch` |
| `internal/store/db_test.go` | DB schema, WAL, FK, FTS5, and branch unit tests |
| `internal/cli/root.go` | Cobra root command `cos`, `--repo` flag, `resolveRepo()` |
| `internal/cli/init.go` | `cos init` command (idempotent `.cos/` scaffolding) |
| `internal/cli/doctor.go` | `cos doctor` command (checks Go build/DB/FTS5/git/API key env) |
| `internal/cli/phase1_test.go` | Combined CLI smoke test (`init` twice + `doctor`) |

---

## Step 1: Initialize Go Module & Dependencies

### Micro-steps
- **1.1** From repo root, run:
  ```text
  go mod init github.com/contextos/cos
  go get github.com/spf13/cobra
  go get github.com/spf13/viper
  go get modernc.org/sqlite
  go get github.com/oklog/ulid/v2
  ```
- **1.2** Verify `go.mod` exists and lists all 4 packages (do **not** install Tree-sitter yet — that is Phase 2).

### Step 1 Check
```text
go mod verify
```
Must print `all modules verified`.

---

## Step 2: Config Package (`internal/config/`)

### Micro-steps
- **2.1** In `internal/config/config.go`, define:
  ```go
  type Config struct {
      TokenBudget   int               `mapstructure:"token_budget"`
      Provider      string            `mapstructure:"provider"`       // gemini | anthropic | openai
      Model         string            `mapstructure:"model"`
      IgnorePaths   []string          `mapstructure:"ignore_paths"`
      TypeChecker   map[string]string `mapstructure:"type_checker"`   // e.g. {"go":"go vet ./..."}
      RetentionDays int               `mapstructure:"retention_days"`
      Theme         string            `mapstructure:"theme"`          // auto | dark | light | plain
  }
  ```
- **2.2** Implement `Default() Config`:
  - `TokenBudget: 8000`
  - `Provider: "gemini"`
  - `Model: "gemini-2.5-flash"`
  - `IgnorePaths: []string{".git", ".cos", "node_modules", "dist", "build", "vendor", ".venv", "__pycache__", "target", "bin", "obj"}`
  - `TypeChecker: map[string]string{}`
  - `RetentionDays: 90`
  - `Theme: "auto"`
- **2.3** Implement `WriteDefault(path string) error`:
  - Return `nil` immediately if `path` already exists (never overwrite user config).
  - Write clean commented TOML with all default keys.
- **2.4** Implement `Load(cosDir string) (Config, error)`:
  - Start from `Default()`.
  - Load `filepath.Join(cosDir, "config.toml")` via `viper` (`v.SetConfigType("toml")`). If missing, return defaults without crashing.
  - Enable env overrides: `COS_PROVIDER`, `COS_MODEL`, `COS_TOKEN_BUDGET`, `COS_THEME`.
  - Validate `TokenBudget >= 500` and `Provider` is non-empty (return descriptive error otherwise).
- **2.5** Write `internal/config/config_test.go`:
  - Default write creates file; calling `WriteDefault` twice does not overwrite edited values.
  - `Load` returns edited TOML values.
  - Env override (`t.Setenv("COS_TOKEN_BUDGET", "4000")`) overrides file value.
  - Invalid `TokenBudget: 10` returns an error.

### Step 2 Check
```text
go test -v ./internal/config
```
Every test in `internal/config` must pass.

---

## Step 3: SQLite Schema & DB Wrapper (`internal/store/`)

### Micro-steps
- **3.1** In `internal/store/schema.go`:
  - Export `const SchemaVersion = "1"`.
  - Export `const SchemaSQL` copying **every table, FTS5 virtual table, and index** exactly from [../DB_SCHEMA.md](../DB_SCHEMA.md) Section 3:
    - Tables (12): `meta`, `branches`, `files`, `symbols`, `edges`, `commits`, `memory_notes`, `conversations`, `messages`, `message_context_items`, `tool_calls`, `patches`.
    - FTS5 tables (3): `symbols_fts`, `memory_fts`, `messages_fts`.
    - Indexes (16): all indexes in Section 3F.
- **3.2** In `internal/store/db.go`:
  - Blank import `_ "modernc.org/sqlite"`.
  - Define `type DB struct { SQL *sql.DB; Path string }`.
  - Implement `Open(dbPath string) (*DB, error)`:
    1. `os.MkdirAll(filepath.Dir(dbPath), 0o755)`.
    2. `sql.Open("sqlite", dbPath)`.
    3. `db.SetMaxOpenConns(1)` (prevents `SQLITE_BUSY` on embedded SQLite).
    4. Execute `PRAGMA journal_mode = WAL;`, `PRAGMA busy_timeout = 5000;`, `PRAGMA foreign_keys = ON;`.
    5. Run `SchemaSQL`.
    6. Set `meta` key `schema_version = SchemaVersion` with `INSERT OR IGNORE`.
  - Implement `Close() error`, `WithTx(ctx context.Context, fn func(*sql.Tx) error) error`, and `NewID() string` (`ulid.Make().String()`).
- **3.3** In `internal/store/repo.go`:
  - Define `type Branch struct { ID, Name, HeadSHA string; IsCurrent bool; UpdatedAt int64 }`.
  - Implement `SetMeta(ctx, key, value) error` (upsert using `ON CONFLICT(key) DO UPDATE`).
  - Implement `GetMeta(ctx, key) (string, error)`.
  - Implement `UpsertBranch(ctx, name, headSHA string, isCurrent bool) (string, error)`:
    - Inside `WithTx`: if `isCurrent`, reset `is_current = 0` on all rows first; insert or update by `name`, keeping original `id`; return `id`.
  - Implement `GetCurrentBranch(ctx) (Branch, error)`.
- **3.4** Write `internal/store/db_test.go`:
  - Open DB in `t.TempDir()`.
  - Verify all 12 tables and all 3 FTS5 tables exist in `sqlite_master`.
  - Verify `PRAGMA foreign_keys` returns `1`.
  - Verify `INSERT` + `SELECT ... WHERE symbols_fts MATCH 'ValidateToken'` works.
  - Verify `UpsertBranch("main", ...)` then `UpsertBranch("feat/a", ..., true)` leaves **only** `"feat/a"` with `is_current = 1`.
  - Verify `SetMeta`/`GetMeta` round-trip.

### Step 3 Check
```text
go test -v ./internal/store
```
All tests in `internal/store` must pass.

---

## Step 4: Cobra Root, `cos init`, `cos doctor` & `cmd/cos/main.go`

### Micro-steps
- **4.1** Create `cmd/cos/main.go` calling `cli.Execute()` and exiting with code `1` on error.
- **4.2** Create `internal/cli/root.go`:
  - Define `Version = "0.1.0-dev"`.
  - Root command `Use: "cos"`, `SilenceUsage: true`, `SilenceErrors: true`.
  - Persistent flag `--repo` (default `"."`).
  - Helper `resolveRepo() (string, error)` using `filepath.Abs`.
  - Export `Execute() error`.
- **4.3** Create `internal/cli/init.go`:
  1. Resolve repo path; build `cosDir = filepath.Join(repo, ".cos")`.
  2. Create `.cos/cache`, `.cos/memory/decisions`, `.cos/memory/commits`.
  3. Call `config.WriteDefault(filepath.Join(cosDir, "config.toml"))`.
  4. Write `.cos/sitemap.json` (`{"version":"1","frameworks":[],"dirs":[]}`) only if missing.
  5. Open `.cos/index.db`, defer close.
  6. Save `meta` key `repo_root_name = filepath.Base(repo)`.
  7. Insert default branch row (`"main"`, `"UNBORN"`, `true`) **only if** no current branch exists yet. *(Phase 3 replaces this with real Git state.)*
  8. Print success + reminder to add `.cos/index.db*` and `.cos/cache/` to `.gitignore` (never modify `.gitignore` silently).
- **4.4** Create `internal/cli/doctor.go`:
  - Checks and prints clear `OK` / `WARN` / `FAIL` lines for:
    - `git` binary in `PATH` (`exec.LookPath("git")`).
    - `.cos/config.toml` valid (if initialized).
    - `.cos/index.db` opens + FTS5 responds (if initialized).
    - API key env var present for configured provider (`GEMINI_API_KEY`, `ANTHROPIC_API_KEY`, or `OPENAI_API_KEY`).
    - Exit `0` on `OK`/`WARN`, non-zero only on `FAIL`.
- **4.5** Write `internal/cli/phase1_test.go`:
  - Run `init` logic on `t.TempDir()`, assert all folders/files exist.
  - Edit `config.toml` `token_budget = 6000`, run `init` again, confirm `token_budget` is still `6000` (idempotent!).
  - Confirm `doctor` returns zero error against that temp repo.

### Step 4 Check
```text
go test -v ./internal/cli
```

---

## Combined Steps Integration Check (All Phase 1 Together)
```text
go build -o cos.exe ./cmd/cos
./cos.exe --help
./cos.exe doctor --repo .
```
Smoke test in a temp folder:
```text
./cos.exe init --repo <temp-dir>
./cos.exe init --repo <temp-dir>
./cos.exe doctor --repo <temp-dir>
```
*(Delete temporary `cos.exe` binary if you don't want it tracked, or ignore it in `.gitignore`.)*

---

## Phase 1 Gate Test (Must Pass Before Phase 2)
```text
go build ./cmd/cos
go vet ./...
go test -v ./...
```

---

## Rules & Common Traps
- Do **not** use `mattn/go-sqlite3` — use `modernc.org/sqlite` (pure Go, FTS5 built-in).
- Always set `db.SetMaxOpenConns(1)`.
- Never silently edit the user's `.gitignore` or overwrite an existing `config.toml`.
- Keep all schema columns identical to [../DB_SCHEMA.md](../DB_SCHEMA.md).

## Done Checklist
- [ ] Step 1 (`go mod verify`) passes.
- [ ] Step 2 (`go test ./internal/config`) passes.
- [ ] Step 3 (`go test ./internal/store` — all 12 tables + 3 FTS5 tables) passes.
- [ ] Step 4 (`go test ./internal/cli` — idempotent `init` + `doctor`) passes.
- [ ] Combined smoke test + Phase 1 Gate Test (`build`, `vet`, `test ./...`) pass.
