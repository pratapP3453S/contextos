# Phase 5: Institutional Memory, Smart `cos commit`, `cos push` & `cos why`

## Goal
Build `.cos/memory/` Markdown storage synced with `memory_notes` + `memory_fts`, smart Git controls (`cos commit` with safe auto-stage + diff analysis + `--intent` drafting, and `cos push`), and `cos why <file|symbol>` (including lazy catch-up summaries for repos initialized mid-project).

## Prerequisites
- **Phase 4 Gate Test passed.**

---

## Exact Files to Create / Edit

| File | Action | Responsibility |
| :--- | :--- | :--- |
| `internal/store/memory_repo.go` | Create | `UpsertMemoryNote`, `GetMemoryByCommit`, `ListMemoryForPath`, `SearchMemoryFTS`, `DeleteMemoryNote` |
| `internal/memory/store.go` | Create | Write/parse `.cos/memory/decisions/*.md` and `commits/{SHA}.md` (optional YAML-style frontmatter), `SyncDir`, `DraftCommitAndIntent` |
| `internal/memory/memory_test.go` | Create | Note write/parse, ADR sync, plain `.md` without frontmatter, `memory_fts` search/delete |
| `internal/git/safety.go` | Create | Secret-file detector, `ListChangedFiles`, `StageAll`, `StageFiles`, `Commit`, `PushCurrentBranch` |
| `internal/git/safety_test.go` | Create | Secret detection tests + push test against local `git init --bare` remote |
| `internal/cli/commit.go` | Create | Smart `cos commit` + exported `RunSmartCommit(...)` |
| `internal/cli/push.go` | Create | Smart `cos push` (reuses `RunSmartCommit` if dirty, never force-pushes) |
| `internal/cli/why.go` | Create | `cos why <file|symbol>` (`--limit`, `--summarize`, `--json`) |
| `internal/cli/sync.go` | Edit | Call `memory.SyncDir` on sync |
| `internal/compiler/compiler.go` | Edit | Wire `db.SearchMemoryFTS` into context compilation (priority 60) |

---

## Step 1: Memory DB Repo (`internal/store/memory_repo.go`)

### Micro-steps
- **1.1** Define `MemoryNote` struct matching [../DB_SCHEMA.md](../DB_SCHEMA.md) (`ID, NoteKind, Title, Body, FilePath, CommitSHA, TargetPath, TargetSym, Source, Status string; CreatedAt, UpdatedAt int64`).
- **1.2** Implement `UpsertMemoryNote` inside `WithTx`: upsert by `file_path`, delete old `memory_fts` row for `memory_id`, insert updated `memory_fts` row.
- **1.3** Implement `GetMemoryByCommit`, `ListMemoryForPath`, `SearchMemoryFTS` (sanitized tokens + `bm25(memory_fts)`), and `DeleteMemoryNote` (delete `memory_fts` first!).
- **1.4** Add unit tests in `internal/store/memory_repo_test.go`.

### Step 1 Check
```text
go test -v ./internal/store -run TestMemory
```

---

## Step 2: `.cos/memory/` File Manager (`internal/memory/store.go`)

### Micro-steps
- **2.1** Simple frontmatter format for `.cos/memory/commits/{SHA}.md`:
  ```markdown
  ---
  kind: commit_intent
  commit_sha: abc1234...
  title: refactor(auth): switch to JWT
  target_path: internal/auth/jwt.go
  source: human
  status: active
  ---

  Faster mobile login and simpler stateless API scaling.
  ```
- **2.2** Parse frontmatter cleanly using `strings.SplitN` (no heavy YAML dependency needed!). If a user drops a plain ADR `.md` without `---`, extract first `# Heading` (or filename) as `title`, full text as `body`, `kind = "adr"`.
- **2.3** `WriteCommitIntent(ctx, db, cosDir, in CommitIntentInput) (string, error)`: writes file atomically and calls `UpsertMemoryNote`.
- **2.4** `SyncDir(ctx, db, cosDir) (int, error)`: scans `decisions/*.md` and `commits/*.md`, upserts all into SQLite + `memory_fts`.
- **2.5** `DraftCommitAndIntent(ctx, provider, diffText, changedSymbols) (msg, intent string, err error)`:
  - Caps `diffText` at `6000` chars so drafting stays cheap.
  - Asks LLM for strict JSON `{"message":"...","intent":"..."}`; strips markdown code fences if present before `json.Unmarshal`.
- **2.6** Write `internal/memory/memory_test.go` (round-trip commit intent, ADR without frontmatter, `DraftCommitAndIntent` using `llm.MockProvider` returning fenced JSON).

### Step 2 Check
```text
go test -v ./internal/memory
```

---

## Step 3: Safe Git Write Helpers (`internal/git/safety.go`)

### Micro-steps
- **3.1** `FindSensitiveFiles(paths []string) []string`:
  - Flag: `.env`, `.env.*` (**except** `.env.example`, `.env.sample`, `.env.template`), `*.pem`, `*.key`, `id_rsa`, `id_ed25519`, `*.p12`, `*.pfx`, `credentials.json`, `secrets.toml`.
  - Match case-insensitively on basename!
- **3.2** `ListChangedFiles() ([]string, error)` (parses `git status --porcelain -uall`, ignores `.gitignore`d files automatically).
- **3.3** `StageAll() error` (`git add -A` — never `--force`!).
- **3.4** `StageFiles(paths []string) error` (`git add -- <paths>`).
- **3.5** `Commit(message string) (sha string, err error)` (`git commit -m <message>`, then `git rev-parse HEAD`).
- **3.6** `PushCurrentBranch() (branch string, err error)` (`git push -u origin <branch>` — **never** `--force` or `-f`).
- **3.7** Write `internal/git/safety_test.go`:
  - `.env` / `server.key` / `id_rsa` / `.env.local` → flagged.
  - `.env.example` / `.env.sample` / `main.go` → allowed.
  - Create temp repo + local bare remote (`git init --bare`), commit, push via `PushCurrentBranch()`, verify remote has commit!

### Step 3 Check
```text
go test -v ./internal/git
```

---

## Step 4: Smart `cos commit` & `cos push`

### Micro-steps
- **4.1** Create `internal/cli/commit.go` with exported `RunSmartCommit(ctx, opts) (sha string, committed bool, err error)`:
  - Flags: `-m/--message`, `--intent`, `--yes`, `--no-ai`.
  - Step A: Check `HasUncommittedChanges()`. If clean, print `Nothing to commit.` and return `("", false, nil)`.
  - Step B: List candidate files; run `FindSensitiveFiles`. If any found, print warning list and prompt `Include sensitive files? [y/N]` (default **NO**; stage only safe files if user says no!). *Even with `--yes`, never auto-stage sensitive files!*
  - Step C: Read staged diff (`git diff --cached`) and look up affected symbols from SQLite.
  - Step D: If both `-m` and `--intent` provided → **0 AI calls!** Else if `--no-ai` is false → call `memory.DraftCommitAndIntent(...)` to fill only missing field(s).
  - Step E: Show staged count, message, intent, prompt `[y/e/n]` (`e` lets user edit message/intent inline; `n` unstages only the files staged by this command via `git reset HEAD -- <files>` and aborts without committing).
  - Step F: `git.Commit(msg)` → `UpsertCommit` → `memory.WriteCommitIntent(...)` → print SHA + saved note path.
- **4.2** Create `internal/cli/push.go`:
  - Reuses `RunSmartCommit` if dirty; skips commit if clean.
  - Calls `memory.SyncDir`.
  - Calls `git.PushCurrentBranch()`.
  - Prints pushed branch + latest SHA.

### Step 4 Check
```text
go build ./cmd/cos
```
Smoke test in temp repo with bare remote (offline using `-m` + `--intent` + `--yes`):
```text
./cos.exe commit -m "feat: demo" --intent "Test smart commit" --yes --repo <temp-git-repo>
./cos.exe push --repo <temp-git-repo>
```

---

## Step 5: `cos why` + Wire `sync` & `compiler`

### Micro-steps
- **5.1** Create `internal/cli/why.go` (`--limit 10`, `--summarize`, `--json`):
  - Resolve target file or symbol (if symbol, use its file path + line range for blame).
  - Combine `git.BlameFile`, `db.ListCommitsForFile`, `db.GetMemoryByCommit`, and `db.ListMemoryForPath` (ADRs).
  - Show clean timeline (short SHA, author, date, Git message, **Intent/Why** or `(no intent recorded yet)` for pre-`.cos` commits).
  - If `--summarize` passed, call `llm.Provider` once to summarize multi-commit history concisely.
- **5.2** Edit `internal/cli/sync.go` to call `memory.SyncDir`.
- **5.3** Edit `internal/compiler/compiler.go` to include matching `db.SearchMemoryFTS` notes with `Priority = 60`.
- **5.4** Add `internal/cli/phase5_test.go` testing `commit` (0 AI calls with flags) → `why` (finds saved intent) → `compiler` (injects ADR into prompt!).

### Step 5 Check
```text
go test -v ./internal/cli -run TestPhase5
```

---

## Combined Steps Integration Check (All Phase 5 Together)
In a temp Git repo initialized with a local bare remote (`git init --bare`):
1. Run `./cos.exe init --repo <temp-git-repo>`.
2. Add a manual ADR in `.cos/memory/decisions/001-auth.md` and run `./cos.exe sync --repo <temp-git-repo>`.
3. Edit a source file and create a fake `.env` file → verify `cos commit` warns about `.env` and skips it when choosing default `N`.
4. Commit the code with `-m` + `--intent` → run `./cos.exe push --repo <temp-git-repo>` (confirms no duplicate commit, pushes to bare remote).
5. Run `./cos.exe why <file> --repo <temp-git-repo>` (shows intent note + ADR).
6. Run `./cos.exe ask "auth decision" --dry-run --repo <temp-git-repo>` (confirms ADR appears in prompt context!).

---

## Phase 5 Gate Test (Must Pass Before Phase 6)
```text
set CGO_ENABLED=1
go build ./cmd/cos
go vet ./...
go test -v ./...
```

---

## Rules & Common Traps
- **NEVER force-push.**
- **NEVER auto-stage `.env` / keys**, even with `--yes`.
- **0 AI calls** when `-m` and `--intent` are supplied.
- **Delete `memory_fts` before `memory_notes`.**
- **Trim diffs** before sending to LLM for commit drafting.

## Done Checklist
- [ ] `internal/memory` parses frontmatter AND plain ADR Markdown.
- [ ] `FindSensitiveFiles` flags secrets and allows `.env.example`.
- [ ] `cos commit` writes `{SHA}.md` + `commits` + `memory_notes` + `memory_fts`.
- [ ] `cos push` commits only if dirty and pushes to local bare remote in test.
- [ ] `cos why` shows commit timeline + intent notes + ADRs.
- [ ] Compiler injects relevant ADRs into `cos ask --dry-run`.
- [ ] Phase 5 Gate Test passes.
