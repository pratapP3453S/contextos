# Phase 3: Git Engine, Dependency Graph, Branch Switching & `cos blast-radius`

## Goal
Wire real Git state (`go-git/v5`), sync commit history into SQLite, resolve cross-file import/call links across all 12 languages, build a directed graph (`gonum/graph`) with **cycle-safe topological sort** and **BFS blast radius**, handle branch switches cleanly, and ship `cos blast-radius <file|symbol>`.

## Prerequisites
- **Phase 2 Gate Test passed.**
- `git` installed (`git --version`).

---

## Exact Files to Create / Edit

| File | Action | Responsibility |
| :--- | :--- | :--- |
| `internal/git/client.go` | Create | `go-git/v5` wrapper: branch, HEAD SHA, commit log, blame, diff, uncommitted check |
| `internal/git/client_test.go` | Create | Unit tests on temp `git init` repo (including unborn repo with 0 commits!) |
| `internal/store/git_repo.go` | Create | `UpsertCommit`, `ListCommitsForFile`, `ResolveEdges`, `LoadBranchGraph` |
| `internal/graph/graph.go` | Create | Builds `gonum` directed graphs (`FileGraph`, `SymbolGraph`) from `GraphData` |
| `internal/graph/algo.go` | Create | `BlastRadius` (BFS upstream) + `Dependencies` (BFS downstream) + `TopoOrder` (cycle-safe via `topo.TarjanSCC`) |
| `internal/graph/graph_test.go` | Create | Unit tests: chain BFS, test-file flagging, **cycle `A -> B -> A`**, topo order orientation |
| `internal/cli/blast.go` | Create | `cos blast-radius <file|symbol>` (`--depth`, `--json`) |
| `internal/cli/init.go` | Edit | Use real Git branch/HEAD, sync commits, resolve edges |
| `internal/cli/sync.go` | Edit | Update active branch on switch, sync commits, resolve edges |

---

## Step 1: Fetch Phase 3 Dependencies
```text
go get github.com/go-git/go-git/v5
go get gonum.org/v1/gonum
```

### Step 1 Check
```text
go mod verify
```

---

## Step 2: Git Reader (`internal/git/client.go`)

### Micro-steps
- **2.1** Define structs: `CommitInfo` (`SHA, AuthorName, AuthorEmail, Message string; ParentSHAs, FilesChanged []string; CommittedAt int64`) and `BlameLine` (`Line int; SHA, Author string`).
- **2.2** `Open(repoPath string) (*Client, error)` using `git.PlainOpenWithOptions(..., &git.PlainOpenOptions{DetectDotGit: true})`.
- **2.3** `CurrentBranchAndHEAD() (branch, sha string, err error)`:
  - If `plumbing.ErrReferenceNotFound` (unborn repo with 0 commits): read `.git/HEAD` symbolic ref or return `"main", "UNBORN", nil`.
  - If detached HEAD: return `"detached-" + sha[:8], sha, nil`.
  - Otherwise: return `head.Name().Short(), head.Hash().String(), nil`.
- **2.4** `ListCommits(limit int) ([]CommitInfo, error)`:
  - On unborn repo return `nil, nil`.
  - Walk `repo.Log(&git.LogOptions{Order: git.LogOrderCommitterTime})` up to `limit`.
  - Capture changed paths cleanly (for root commit, list tree files; cap at 200 paths per commit so huge initial commits stay fast).
- **2.5** `BlameFile(relPath string) ([]BlameLine, error)`:
  - Call `git blame --line-porcelain -- <relPath>` via `exec.Command` (fast, handles all Git features and symlinks cleanly!).
- **2.6** `DiffWorkingTree(staged bool) (string, error)` (`git diff` or `git diff --cached`).
- **2.7** `HasUncommittedChanges() (bool, error)` (`git status --porcelain`).
- **2.8** Write `internal/git/client_test.go`:
  - Test unborn `git init` repo returns `"UNBORN"` and empty commit list without error.
  - Test repo with 2 commits returns correct branch, HEAD SHA, commit count, and blame author.

### Step 2 Check
```text
go test -v ./internal/git
```

---

## Step 3: Commit Sync & Edge Resolution (`internal/store/git_repo.go`)

### Micro-steps
- **3.1** `UpsertCommit(ctx, c CommitRecord) error` (`INSERT OR IGNORE` by `sha`; JSON-encode `ParentSHAs` & `FilesChanged`).
- **3.2** `ListCommitsForFile(ctx, relPath string, limit int) ([]CommitRecord, error)` (queries recent commits whose `files_changed` JSON contains `relPath` using `LIKE` + exact Go slice verify).
- **3.3** `ResolveEdges(ctx, branchID string) (int, error)`:
  - Load all `files(id, path)` and `symbols(id, file_id, name, qualified_name)` for `branchID`.
  - For unresolved `imports` edges (`dst_file_id IS NULL`):
    - Clean quotes/semicolons from `dst_raw_name`.
    - Match relative imports (`./foo`, `../bar`) against `src` directory + common extensions (`.ts`, `.tsx`, `.js`, `.jsx`, `.py`, `.php`, `.rb`, `.c`, `.h`, `.cpp`, `.hpp`, `/index.ts`, `/index.js`).
    - Match Go package imports by directory suffix matching `filepath.Dir(file.Path)`.
    - Match Java/Kotlin/C#/Python dotted imports by replacing `.` with `/` and matching suffix.
  - For unresolved `calls` edges (`dst_symbol_id IS NULL`):
    - Prefer symbol matching `dst_raw_name` in same `src_file_id`, then in imported files of `src_file_id`.
  - Update resolved edges inside `WithTx`; return total resolved count.
- **3.4** `LoadBranchGraph(ctx, branchID string) (GraphData, error)`.
- **3.5** Add unit test in `internal/store/git_repo_test.go` inserting 2 Go files + 1 TS file with relative import and confirming `ResolveEdges` fills `dst_file_id`.

### Step 3 Check
```text
go test -v ./internal/store -run "TestResolveEdges|TestUpsertCommit"
```

---

## Step 4: Directed Graph & Cycle-Safe Algorithms (`internal/graph/`)

### Micro-steps
- **4.1** In `internal/graph/graph.go`, build `CodeGraph`:
  - `FileGraph *simple.DirectedGraph` (nodes = `fileID`).
  - `SymbolGraph *simple.DirectedGraph` (nodes = `symbolID`).
  - Lookup maps: `FilesByID`, `FileIDByPath`, `SymbolsByID`, `SymbolsByQName`, `SymbolsByName`.
  - Edge orientation rule: **`A -> B` means "A imports or calls B"**.
- **4.2** In `internal/graph/algo.go`:
  - `BlastRadius(startFileID int64, maxDepth int) []ImpactNode`:
    - BFS walking **reverse edges** (`g.To(id)`) with a `visited` map (prevents infinite loops on cycles!).
    - Each `ImpactNode` has `FileID`, `Path`, `Depth`, `IsTest` (`*_test.go`, `*.test.*`, `*.spec.*`, `test_*.py`, `*_test.py`, `*Test.java`, `*Tests.cs`).
    - Sort result by `Depth` ascending, then `Path` ascending.
  - `Dependencies(startFileID int64, maxDepth int) []ImpactNode`:
    - BFS walking **forward edges** (`g.From(id)`).
  - `TopoOrder(fileIDs []int64) []int64` (**cycle-safe!**):
    - Build induced subgraph of `fileIDs`.
    - Run `topo.TarjanSCC(sub)`.
    - **Orientation check:** In `gonum`'s `topo.TarjanSCC`, sink SCCs (dependencies with no outgoing edges) come **first**! So iterating SCCs in order puts dependency/interface `B` **before** caller `A` (where `A -> B`). Confirm with a unit test and flip only if your test proves opposite!
    - Within any cycle component (`len(scc) > 1`), sort deterministically by `fileID` ascending.
- **4.3** Write `internal/graph/graph_test.go`:
  - Chain `routes.go -> service.go -> types.go`: `BlastRadius(types.go, 3)` returns `service.go` (depth 1) and `routes.go` (depth 2).
  - Cycle `a.go -> b.go -> a.go`: `BlastRadius(a.go, 5)` terminates cleanly with no duplicate nodes, and `TopoOrder([a, b])` returns both without panicking.
  - `TopoOrder` asserts `types.go` appears **before** `service.go`, and `service.go` appears **before** `routes.go`.
  - Test-file flagging checks Go, TS, Python, Java, and C# test naming patterns.

### Step 4 Check
```text
go test -v ./internal/graph
```

---

## Step 5: `cos blast-radius` & Hook `init` / `sync`

### Micro-steps
- **5.1** Create `internal/cli/blast.go`:
  - `cos blast-radius <file-or-symbol>` with flags `--depth` (default `3`) and `--json` (default `false`).
  - Matches relative file path first (`filepath.ToSlash`), else symbol `qualified_name`, else exact symbol `name`.
  - Prints grouped sections (`Direct callers (depth 1)`, `Transitive (depth 2+)`, `Related tests`) or JSON array.
- **5.2** Update `internal/cli/init.go` and `internal/cli/sync.go`:
  - Try `git.Open(repo)`. If not a Git repo, use fallback `("local", "NO_GIT")` cleanly.
  - Call `db.UpsertBranch(ctx, branch, sha, true)` (handles branch switches automatically!).
  - Sync up to 200 recent commits into `commits`.
  - Run `parser.SyncRepo` for the active `branchID`.
  - Run `db.ResolveEdges(ctx, branchID)`.
- **5.3** Add test `internal/cli/phase3_test.go`:
  - Creates temp Git repo with `types.go` and `service.go` (importing/calling `types.go`) + `service_test.go`.
  - Runs `init` → `sync` → `blast-radius types.go --json` → asserts JSON includes `service.go` and `service_test.go`!

### Step 5 Check
```text
go test -v ./internal/cli -run TestPhase3
```

---

## Combined Steps Integration Check (All Phase 3 Together)
```text
./cos.exe init --repo <temp-git-repo>
./cos.exe blast-radius types.go --repo <temp-git-repo>
./cos.exe blast-radius types.go --json --repo <temp-git-repo>
```
Switch branch (`git checkout -b feat/test`), modify a file, run `./cos.exe sync`, confirm old branch rows remain intact and active branch updated.

---

## Phase 3 Gate Test (Must Pass Before Phase 4)
```text
set CGO_ENABLED=1
go build ./cmd/cos
go vet ./...
go test -v ./...
```

---

## Rules & Common Traps
- Handle unborn repos (`0` commits) gracefully — never crash on `ErrReferenceNotFound`.
- Never use plain `topo.Sort` without cycle handling — always use `topo.TarjanSCC`.
- Always verify `TopoOrder` direction using the unit test (`types.go` before `service.go`).
- Always keep `files` and `edges` scoped by `branch_id`.

## Done Checklist
- [ ] Step 1 (`go mod verify`) passes.
- [ ] Step 2 (`go test ./internal/git`) passes (including unborn repo).
- [ ] Step 3 (`ResolveEdges` across files) passes.
- [ ] Step 4 (`BlastRadius`, cycle `A -> B -> A`, `TopoOrder`) passes.
- [ ] Step 5 (`cos blast-radius --json` + branch switch) passes.
- [ ] Phase 3 Gate Test (`build`, `vet`, `test ./...`) passes.
