# Phase 6: Patch Checker Guardrails, `cos verify`, `cos ask` Patch Flow & E2E Test

## Goal
Verify every AI-generated diff before it touches disk: unified diff parsing, **path-traversal rejection**, Tree-sitter syntax checks across **all 12 languages**, local import checks (zero false positives on stdlib/3rd-party packages), optional real type-check hooks (`go vet`, `tsc`, `pyright`, `cargo check`, etc.), Markdown link check, colored diff + blast radius review, `y/n` atomic apply, `patches` DB tracking, `cos verify`, and a full end-to-end test.

## Prerequisites
- **Phase 5 Gate Test passed.**

---

## Exact Files to Create / Edit

| File | Action | Responsibility |
| :--- | :--- | :--- |
| `internal/verify/diff.go` | Create | `ExtractDiffFromResponse`, `ParseUnifiedDiff`, safe path validator, `ApplyInMemory` |
| `internal/verify/checks.go` | Create | 4 checks: syntax (all 12 Tree-sitter langs), local imports, optional type-checker (`cfg.TypeChecker`), Markdown links |
| `internal/verify/apply.go` | Create | `FormatColoredDiff` (respects `NO_COLOR`/non-TTY) + atomic `ApplyToDisk` |
| `internal/verify/verify_test.go` | Create | Security, syntax, import false-positive check, doclink, atomic apply tests |
| `internal/store/patch_repo.go` | Create | `SavePatch`, `UpdatePatchDecision`, `LinkLatestAppliedPatchToCommit` |
| `internal/cli/verify.go` | Create | Standalone `cos verify --patch <file>` (`--apply`, `--run-typecheck`, `--json`) |
| `internal/cli/ask.go` | Edit | Extract diff → verify → optional `--retry` (max 1) → save `patches` row → show diff + blast radius → `[y/N]` apply → single-file re-sync |
| `internal/cli/commit.go` | Edit | Call `db.LinkLatestAppliedPatchToCommit(ctx, sha)` after commit |
| `internal/e2e_test.go` | Create | Full pipeline test: `init` → `sync` → `blast-radius` → `ask` (mock) → `verify` → `apply` → `commit` → `why` |

---

## Step 1: Fetch Phase 6 Dependency
```text
go get github.com/sergi/go-diff
```
*(Note: `sergi/go-diff/diffmatchpatch` provides diffing utilities, not Git unified-diff hunk parsing — so write a small, clean, dependency-free unified-diff parser in `internal/verify/diff.go` as specified in Step 2.)*

### Step 1 Check
```text
go mod verify
```

---

## Step 2: Diff Extractor, Parser & In-Memory Applier (`internal/verify/diff.go`)

### Micro-steps
- **2.1** `ExtractDiffFromResponse(text string) string`:
  - Find a fenced `diff` block (three backticks + `diff`); return its inner text if found.
  - Otherwise, if text contains `diff --git ` or starts with `--- `, return from that line onward.
  - Otherwise return `""`.
- **2.2** `ValidateRepoPath(repoRoot, relPath string) error`:
  - Reject empty path, absolute paths, drive-letter paths on Windows, or any path whose `filepath.Rel(repoRoot, filepath.Join(repoRoot, relPath))` starts with `..`!
- **2.3** `ParseUnifiedDiff(diffText string) ([]FilePatch, error)`:
  - Parse `--- a/...`, `+++ b/...`, `/dev/null` (new or deleted file), and `@@ -l,c +l,c @@` hunks cleanly.
  - Call `ValidateRepoPath` on every path.
- **2.4** `ApplyInMemory(repoRoot string, fp FilePatch) ([]byte, error)`:
  - Read original file (empty slice if new file).
  - Apply hunks strictly in memory; fail clearly if hunk context mismatches. **Never touch disk here.**
- **2.5** Write unit tests in `internal/verify/verify_test.go` testing valid patch, new file patch, mismatched context, and **`../../../etc/passwd` rejection**.

### Step 2 Check
```text
go test -v ./internal/verify -run "TestExtract|TestParse|TestApplyInMemory"
```

---

## Step 3: 4 Deterministic Checks (`internal/verify/checks.go`)

### Micro-steps
- **3.1** Define `CheckIssue` (`Gate, File string; Line int; Message string`) and `Report` (`Passed bool; Issues []CheckIssue`).
- **3.2** **Gate 1 — Syntax (`syntax`):**
  - Detect language with `parser.DetectLanguage(path)`.
  - For all 12 supported Tree-sitter languages, parse patched in-memory bytes and check `tree.RootNode().HasError()`. If true, walk children checking `node.IsError() || node.IsMissing()` and record the first 1-based line number.
- **3.3** **Gate 2 — Local imports (`import`):**
  - Only check **local relative imports** (`./`, `../`) or imports matching the repo's own Go module path (from `go.mod`).
  - **Never flag** stdlib (`fmt`, `os`, `json`) or third-party packages (`react`, `fastapi`, `github.com/...`).
  - Verify target exists on disk **or** is created inside the same patch!
- **3.4** **Gate 3 — Optional real type check (`typecheck`):**
  - Runs **only** when `--run-typecheck` is passed AND `cfg.TypeChecker[lang]` is configured (examples users can add in `config.toml`: `go = "go vet ./..."`, `ts = "npx tsc --noEmit"`, `py = "pyright"`, `rs = "cargo check"`, `java = "mvn -q compile"`, `cs = "dotnet build --no-restore"`).
  - Copies patched files into a temp overlay (or warns if running in-place isn't isolated) so disk stays untouched on failure.
- **3.5** **Gate 4 — Doc links (`doclink`):**
  - For `.md` files, verify relative links `[text](other.md)` exist (skip `http://`, `https://`, `#anchor`, `mailto:`).
- **3.6** Add unit tests for all 4 gates: broken Go syntax fails, `fmt` passes, missing `./nope` fails, broken `[x](missing.md)` fails.

### Step 3 Check
```text
set CGO_ENABLED=1
go test -v ./internal/verify -run TestChecks
```

---

## Step 4: Colored Diff Printer & Atomic Disk Writer (`internal/verify/apply.go`)

### Micro-steps
- **4.1** `FormatColoredDiff(diffText string, useColor bool) string`:
  - Green `+`, red `-`, cyan `@@`, bold headers. Automatically off when `useColor == false` or `NO_COLOR != ""`.
- **4.2** `ApplyToDisk(repoRoot string, files map[string][]byte) error`:
  - Re-validate every path with `ValidateRepoPath`.
  - Write to temp file in same directory + `os.Rename` (atomic replace).
- **4.3** Unit test verifying disk file updates cleanly on apply and remains untouched when not called.

### Step 4 Check
```text
go test -v ./internal/verify
```

---

## Step 5: Patch DB Repo (`internal/store/patch_repo.go`)

### Micro-steps
- **5.1** Implement `SavePatch`, `UpdatePatchDecision` (`"applied"` | `"rejected"`, sets `decided_at`), and `LinkLatestAppliedPatchToCommit(ctx, sha)`.
- **5.2** Add unit test verifying lifecycle `pending → applied → committed_sha linked`.

### Step 5 Check
```text
go test -v ./internal/store -run TestPatch
```

---

## Step 6: `cos verify`, Wire `cos ask` & `cos commit`, and Full E2E Test

### Micro-steps
- **6.1** Create `internal/cli/verify.go`:
  - `cos verify --patch <file>` with `--apply`, `--run-typecheck`, `--json`.
  - Prints `PASS` or listed issues (`gate | file:line | message`); exits non-zero on failure.
  - With `--apply` and `Passed == true`: prints colored diff + blast radius, prompts `Apply patch? [y/N]`.
- **6.2** Edit `internal/cli/ask.go`:
  - Add `--retry` flag (max **1** retry on syntax/import error — never loop!).
  - When `ExtractDiffFromResponse` returns a diff:
    1. Run `verify.CheckPatch` and save `patches` row.
    2. If failed and `--retry` is true, send diagnostic error report to LLM once and re-verify.
    3. Print report + colored diff + blast radius for touched files.
    4. Prompt `Apply patch? [y/N]` (default NO).
    5. On `y`: call `ApplyToDisk`, update `user_decision = "applied"`, trigger single-file re-sync.
    6. On `n`: leave disk untouched, update `user_decision = "rejected"`.
- **6.3** Edit `internal/cli/commit.go`: call `db.LinkLatestAppliedPatchToCommit(ctx, sha)` after committing.
- **6.4** Write `internal/e2e_test.go` running the complete lifecycle in `t.TempDir()`:
  1. `git init` + create `types.go`, `service.go`, `service_test.go` + initial commit.
  2. `init` + `sync` (assert 2nd sync skips 100%).
  3. `blast-radius types.go` (assert finds `service.go` and `service_test.go`).
  4. `compiler.BuildContext` + `llm.MockProvider` returning a valid patch diff.
  5. `verify.CheckPatch` passes → apply patch → `patches` row saved.
  6. `commit -m "feat: update service" --intent "Add helper" --yes` → links `committed_sha`.
  7. `why types.go` → outputs saved intent `"Add helper"`.

### Step 6 Check
```text
set CGO_ENABLED=1
go test -v ./internal -run TestE2E
```

---

## Combined Steps Integration Check (All Phase 6 Together)
In a temp Git repo:
1. Build `./cos.exe` and run `init` + `sync`.
2. Save a valid `good.diff` → run `./cos.exe verify --patch good.diff --repo <temp-git-repo>` (must print `PASS` and exit `0`).
3. Save a syntax-broken `bad.diff` → run `./cos.exe verify --patch bad.diff --repo <temp-git-repo>` (must fail with `syntax`, exit non-zero, and leave disk untouched).
4. Save a traversal patch targeting `../outside.txt` → must be rejected immediately.
5. Run `./cos.exe verify --patch good.diff --apply --repo <temp-git-repo>`, press Enter (default `N`) → confirm file on disk is still unchanged.

---

## Phase 6 Gate Test (Must Pass Before Phase 7)
```text
set CGO_ENABLED=1
go build ./cmd/cos
go vet ./...
go test -v ./...
```
*(If `gcc` supports race detector on your OS, also run `go test -race ./...`.)*

---

## Rules & Common Traps
- Path traversal (`../`) must always be rejected in **both** `ParseUnifiedDiff` and `ApplyToDisk`.
- Default `[y/N]` must always be **NO**.
- Max **1** AI retry — never infinite loop.
- No false-positive import warnings on stdlib or third-party packages.

## Done Checklist
- [ ] `internal/verify` tests pass (including `../` traversal rejection and stdlib no-false-positive).
- [ ] `patches` table tracks `verify_status`, `user_decision`, and `committed_sha`.
- [ ] `cos verify --patch` exits non-zero on invalid syntax/imports.
- [ ] `internal/e2e_test.go` passes end-to-end.
- [ ] Phase 6 Gate Test (`build`, `vet`, `test ./...`) passes.
