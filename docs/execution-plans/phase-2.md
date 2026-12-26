# Phase 2: 12-Language Tree-sitter Parser, Framework Detector, `xxHash`, Radix Trie & `cos sync`

## Goal
Scan repositories in parallel, skip unchanged files with `xxHash`, parse **12 industry-standard languages** using official `go-tree-sitter` bindings, detect major **frameworks** from project manifest files, store symbols/imports/`symbols_fts` in SQLite, build a thread-safe Radix Trie, add `cos sync` (`--watch` via `fsnotify`), and trigger initial scan from `cos init`.

## Prerequisites
- **Phase 1 Gate Test passed.**
- C compiler installed (`gcc --version`) and `CGO_ENABLED=1` (required by `go-tree-sitter`).

---

## 12 Languages & Verified Go Bindings

| Language Key | File Extensions | Go Binding Import Path | Entry Function |
| :--- | :--- | :--- | :--- |
| `go` | `.go` | `github.com/tree-sitter/tree-sitter-go/bindings/go` | `Language()` |
| `ts` | `.ts`, `.mts`, `.cts` | `github.com/tree-sitter/tree-sitter-typescript/bindings/go` | `LanguageTypescript()` |
| `tsx` | `.tsx` | `github.com/tree-sitter/tree-sitter-typescript/bindings/go` | `LanguageTSX()` |
| `js` | `.js`, `.mjs`, `.cjs` | `github.com/tree-sitter/tree-sitter-javascript/bindings/go` | `Language()` |
| `jsx` | `.jsx` | `github.com/tree-sitter/tree-sitter-javascript/bindings/go` | `Language()` |
| `py` | `.py` | `github.com/tree-sitter/tree-sitter-python/bindings/go` | `Language()` |
| `java` | `.java` | `github.com/tree-sitter/tree-sitter-java/bindings/go` | `Language()` |
| `cs` | `.cs` | `github.com/tree-sitter/tree-sitter-c-sharp/bindings/go` | `Language()` |
| `rs` | `.rs` | `github.com/tree-sitter/tree-sitter-rust/bindings/go` | `Language()` |
| `c` | `.c`, `.h` | `github.com/tree-sitter/tree-sitter-c/bindings/go` | `Language()` |
| `cpp` | `.cpp`, `.cc`, `.cxx`, `.hpp`, `.hh`, `.hxx` | `github.com/tree-sitter/tree-sitter-cpp/bindings/go` | `Language()` |
| `php` | `.php` | `github.com/tree-sitter/tree-sitter-php/bindings/go` | `LanguagePHP()` |
| `rb` | `.rb` | `github.com/tree-sitter/tree-sitter-ruby/bindings/go` | `Language()` |
| `kt` | `.kt`, `.kts` | `github.com/fwcd/tree-sitter-kotlin/bindings/go` | `Language()` |

*(Plus `.md` indexed by path/hash only, no Tree-sitter AST needed.)*

---

## Exact Files to Create / Edit

| File | Action | Responsibility |
| :--- | :--- | :--- |
| `internal/store/index_repo.go` | Create | DB DTOs + CRUD: `ListFileHashes`, `ReplaceParsedFile`, `DeleteMissingFiles`, `LoadSymbolsForTrie`, `SearchSymbolsFTS` |
| `internal/parser/hash.go` | Create | `HashBytes([]byte) string` (`xxhash/v2`) + `ApproxTokens(string) int` |
| `internal/parser/walker.go` | Create | Repo walker respecting `cfg.IgnorePaths`, size limit (1 MB), binary skip, language detection |
| `internal/parser/frameworks.go` | Create | Detects frameworks from manifest files (`package.json`, `go.mod`, `pyproject.toml`, `requirements.txt`, `pom.xml`, `build.gradle*`, `*.csproj`, `Cargo.toml`, `composer.json`, `Gemfile`) |
| `internal/parser/grammars.go` | Create | Registry mapping all 12 language keys → `*tree_sitter.Language` + per-language AST node rules |
| `internal/parser/treesitter.go` | Create | Incremental-safe `ParseFile(relPath, lang string, src []byte)` extracting symbols, imports, calls, docstrings, signatures |
| `internal/parser/trie.go` | Create | Thread-safe Radix Trie (`hashicorp/go-immutable-radix/v2`) |
| `internal/parser/sync.go` | Create | Parallel worker pool + `SyncRepo(...)` + `.cos/sitemap.json` writer |
| `internal/parser/watch.go` | Create | Debounced (250 ms) `fsnotify` watcher calling single-file sync |
| `internal/cli/sync.go` | Create | `cos sync` command (`--watch`) |
| `internal/cli/init.go` | Edit | Trigger initial `parser.SyncRepo` after creating `.cos/` |
| `internal/parser/parser_test.go` | Create | Tests covering **all 12 languages**, framework detection, hash skipping, Radix Trie, and `symbols_fts` |

---

## Step 1: Fetch Phase 2 Dependencies & Verify Binding APIs

### Micro-steps
- **1.1** Run:
  ```text
  go get github.com/cespare/xxhash/v2
  go get github.com/hashicorp/go-immutable-radix/v2
  go get github.com/fsnotify/fsnotify
  go get github.com/tree-sitter/go-tree-sitter
  go get github.com/tree-sitter/tree-sitter-go
  go get github.com/tree-sitter/tree-sitter-typescript
  go get github.com/tree-sitter/tree-sitter-javascript
  go get github.com/tree-sitter/tree-sitter-python
  go get github.com/tree-sitter/tree-sitter-java
  go get github.com/tree-sitter/tree-sitter-c-sharp
  go get github.com/tree-sitter/tree-sitter-rust
  go get github.com/tree-sitter/tree-sitter-c
  go get github.com/tree-sitter/tree-sitter-cpp
  go get github.com/tree-sitter/tree-sitter-php
  go get github.com/tree-sitter/tree-sitter-ruby
  go get github.com/fwcd/tree-sitter-kotlin/bindings/go
  ```
  *(If any grammar repository uses a nested `bindings/go/go.mod`, fetch with `/bindings/go@latest` directly.)*
- **1.2** Verify exact exported function names (never guess!):
  ```text
  go doc github.com/tree-sitter/go-tree-sitter Parser.Parse
  go doc github.com/tree-sitter/tree-sitter-typescript/bindings/go
  go doc github.com/tree-sitter/tree-sitter-php/bindings/go
  go doc github.com/fwcd/tree-sitter-kotlin/bindings/go
  ```
  If any grammar module version differs slightly, match its exact exported function name from `go doc`.

### Step 1 Check
```text
go mod verify
```

---

## Step 2: Hash, Walker & Framework Detector

### Micro-steps
- **2.1** `internal/parser/hash.go`:
  - `HashBytes(b []byte) string` → `fmt.Sprintf("%016x", xxhash.Sum64(b))`.
  - `ApproxTokens(s string) int` → `(len(s) + 3) / 4`.
- **2.2** `internal/parser/walker.go`:
  - `DetectLanguage(path string) string` mapping all extensions from the table above (lowercase ext check).
  - `WalkRepo(repoRoot string, ignorePaths []string) ([]WalkEntry, error)`:
    - Skip directories matching `ignorePaths`.
    - Skip files `> 1 MB` or with null byte `\x00` in first 512 bytes.
    - Return slash-normalized `RelPath`, `AbsPath`, `Language`, `SizeBytes`.
- **2.3** `internal/parser/frameworks.go`:
  - `DetectFrameworks(repoRoot string) []string` (inspects top-level manifests safely; never errors if missing):
    - `go.mod`: `gin-gonic/gin` → `"gin"`, `gofiber/fiber` → `"fiber"`, `labstack/echo` → `"echo"`, `go-chi/chi` → `"chi"`.
    - `package.json`: `"next"` → `"nextjs"`, `"@nestjs/core"` → `"nestjs"`, `"@angular/core"` → `"angular"`, `"react"` → `"react"`, `"vue"` → `"vue"`, `"express"` → `"express"`, `"fastify"` → `"fastify"`, `"vite"` → `"vite"`.
    - `pyproject.toml` / `requirements.txt`: `"django"` → `"django"`, `"fastapi"` → `"fastapi"`, `"flask"` → `"flask"`, `"torch"` → `"pytorch"`.
    - `pom.xml` / `build.gradle*`: `"spring-boot"` → `"spring-boot"`, `"quarkus"` → `"quarkus"`, `"micronaut"` → `"micronaut"`.
    - `*.csproj`: `"Microsoft.AspNetCore"` → `"aspnet-core"`.
    - `Cargo.toml`: `"axum"` → `"axum"`, `"actix-web"` → `"actix-web"`, `"tokio"` → `"tokio"`.
    - `composer.json`: `"laravel/framework"` → `"laravel"`, `"symfony/"` → `"symfony"`.
    - `Gemfile`: `"rails"` → `"rails"`.
    - Sort + deduplicate results.
- **2.4** Add unit tests in `internal/parser/parser_test.go` for `HashBytes`, `DetectLanguage`, `WalkRepo` (ignores `node_modules` & binary files), and `DetectFrameworks` (temp `package.json` with `next` + `react`).

### Step 2 Check
```text
go test -v ./internal/parser -run "TestHash|TestWalk|TestDetect"
```

---

## Step 3: SQLite Index Repo (`internal/store/index_repo.go`)

### Micro-steps
- **3.1** Put DB input structs **inside `internal/store`** so `store` never imports `parser` (zero import cycles!):
  - `ParsedFileRecord`, `ParsedSymbolRecord`, `ParsedEdgeRecord`, `FileHashRow`, `SymbolTrieRow`, `SymbolSearchHit`.
- **3.2** Implement `ListFileHashes(ctx, branchID) (map[string]FileHashRow, error)`.
- **3.3** Implement `ReplaceParsedFile(ctx, branchID string, pf ParsedFileRecord) (int64, error)` inside `WithTx`:
  - Upsert `files` row by `(branch_id, path)` → get `fileID`.
  - Select old `symbols.id` for `fileID` → delete each from `symbols_fts WHERE symbol_id = ?`.
  - Delete old `symbols` (`file_id = ?`) and `edges` (`src_file_id = ?`).
  - Insert new `symbols` in slice order, mapping `ParentLocalIdx` → inserted DB ID.
  - Insert matching rows into `symbols_fts`.
  - Insert new `edges` (`src_file_id = fileID`, optional `src_symbol_id`, `edge_kind`, `dst_raw_name`).
- **3.4** Implement `DeleteMissingFiles(ctx, branchID string, keepPaths map[string]bool) (int, error)` inside `WithTx` (delete `symbols_fts` rows **before** deleting `files`).
- **3.5** Implement `LoadSymbolsForTrie(ctx, branchID) ([]SymbolTrieRow, error)` and `SearchSymbolsFTS(ctx, query string, limit int) ([]SymbolSearchHit, error)` (ordered by `bm25(symbols_fts)`). Sanitize FTS5 query tokens safely so punctuation like `.` or `-` never causes SQL syntax error (quote each token `"tok"*`).
- **3.6** Add unit test covering replace, re-replace (no stale FTS5 rows!), delete (no orphan FTS5 rows!), and FTS5 punctuation safety.

### Step 3 Check
```text
go test -v ./internal/store
```

---

## Step 4: Grammar Registry & Tree-sitter Parser (`grammars.go` & `treesitter.go`)

### Micro-steps
- **4.1** In `internal/parser/grammars.go`:
  - Map each of the 14 language keys (`go`, `ts`, `tsx`, `js`, `jsx`, `py`, `java`, `cs`, `rs`, `c`, `cpp`, `php`, `rb`, `kt`) to:
    - `LanguageFn func() *tree_sitter.Language` (`tree_sitter.NewLanguage(binding.Language())`)
    - `SymbolNodes` (node kinds for function, method, class/struct/interface/type/enum/trait)
    - `ImportNodes` (node kinds for imports/includes/using/require)
    - `CallNodes` (node kinds for calls)
  - Note:
    - Go: `function_declaration`, `method_declaration`, `type_declaration` | `import_spec` | `call_expression`
    - TS/TSX/JS/JSX: `function_declaration`, `class_declaration`, `interface_declaration`, `method_definition`, `type_alias_declaration` | `import_statement` | `call_expression`
    - Python: `function_definition`, `class_definition` | `import_statement`, `import_from_statement` | `call`
    - Java: `class_declaration`, `interface_declaration`, `record_declaration`, `enum_declaration`, `method_declaration` | `import_declaration` | `method_invocation`
    - C#: `class_declaration`, `interface_declaration`, `struct_declaration`, `record_declaration`, `method_declaration` | `using_directive` | `invocation_expression`
    - Rust: `function_item`, `struct_item`, `enum_item`, `trait_item`, `impl_item` | `use_declaration` | `call_expression`
    - C: `function_definition`, `struct_specifier`, `enum_specifier`, `type_definition` | `preproc_include` | `call_expression`
    - C++: same as C + `class_specifier`, `namespace_definition` | `preproc_include` | `call_expression`
    - PHP: `class_declaration`, `interface_declaration`, `trait_declaration`, `function_definition`, `method_declaration` | `namespace_use_declaration` | `function_call_expression`, `member_call_expression`
    - Ruby: `class`, `module`, `method`, `singleton_method` | `call` (`require`/`require_relative`) | `call`
    - Kotlin: `class_declaration`, `object_declaration`, `function_declaration` | `import_header` | `call_expression`
- **4.2** In `internal/parser/treesitter.go`:
  - Signature of official `go-tree-sitter`: `tree := p.Parse(src, nil)` (**no `context.Context` arg!**). Always `defer p.Close()` and `defer tree.Close()`.
  - Walk CST recursively with a helper tracking `parentSymbolIdx` (`-1` at root):
    - Extract symbol `Name` (check `child.ChildByFieldName("name")`, fallback to first `identifier`/`type_identifier`).
    - Build `QualifiedName` from slash-free module path + parent name + symbol name.
    - Build `Signature` (header lines before `{`, `:`, or `end`, capped at 300 chars).
    - Grab immediately preceding comment nodes as `Docstring`.
    - Compute `StartLine` (1-based), `EndLine`, `SigTokens`, `BodyTokens`, `BodyHash`.
    - Extract `imports` and `calls` raw names (for Phase 3 edge resolution).
  - Handle malformed files cleanly (Tree-sitter still parses with `ERROR` nodes; do not fail whole sync!).
- **4.3** Write a table-driven test `TestParseAll12Languages` in `internal/parser/parser_test.go` passing one tiny realistic snippet for **every single language** (Go, TS, TSX, JS, JSX, Python, Java, C#, Rust, C, C++, PHP, Ruby, Kotlin) asserting at least 1 symbol and 1 import/include/using are extracted with non-empty `Name`, `Kind`, and `Signature`!

### Step 4 Check
```text
set CGO_ENABLED=1
go test -v ./internal/parser -run TestParseAll12Languages
```
All 14 subtests (12 languages + TSX/JSX) **must pass**.

---

## Step 5: Thread-Safe Radix Trie (`internal/parser/trie.go`)

### Micro-steps
- **5.1** Wrap `github.com/hashicorp/go-immutable-radix/v2` storing `store.SymbolTrieRow`.
- **5.2** Store lowercase key = `strings.ToLower(row.QualifiedName)`. Also index short `strings.ToLower(row.Name)` if needed (use `[]store.SymbolTrieRow` per key so colliding names like `New` or `Handler` are never overwritten!).
- **5.3** Implement `NewSymbolTrie()`, `ReplaceAll(rows)`, `SearchPrefix(prefix, limit)`, `GetExact(qname)`.
- **5.4** Unit test: insert 2 symbols named `Validate` in different files, confirm both are returned on prefix `"val"` and `GetExact` finds the exact one.

### Step 5 Check
```text
go test -v ./internal/parser -run TestTrie
```

---

## Step 6: Parallel `SyncRepo`, `fsnotify` Watcher, `cos sync` & `cos init` Hook

### Micro-steps
- **6.1** `internal/parser/sync.go`:
  - `SyncRepo(ctx, db, repoRoot, branchID, cfg) (SyncStats, error)`:
    1. Walk files (`WalkRepo`) and detect frameworks (`DetectFrameworks`).
    2. Load existing hashes (`db.ListFileHashes`).
    3. Queue **only new or hash-changed** files to a worker pool of `max(2, runtime.NumCPU())` goroutines.
    4. Workers run `ParseFile` (CPU-only — **no DB access in workers**).
    5. Main goroutine writes parsed results via `db.ReplaceParsedFile`.
    6. Call `db.DeleteMissingFiles` for deleted files.
    7. Save `.cos/sitemap.json` (version, detected frameworks, directory counts, top symbols).
- **6.2** `internal/parser/watch.go`:
  - `WatchRepo(ctx, db, repoRoot, branchID, cfg) error`:
    - Uses `fsnotify.NewWatcher()`. Adds repo dirs skipping `cfg.IgnorePaths`.
    - Debounces per-file changes by `250ms` using `time.AfterFunc` + mutex.
    - On write/create: re-hash and re-parse single file. On remove/rename: delete file + `symbols_fts`. Stops cleanly on `ctx.Done()`.
- **6.3** Create `internal/cli/sync.go` (`cos sync`, flag `--watch`).
- **6.4** Edit `internal/cli/init.go`: call `parser.SyncRepo` after creating branch row and print summary line (`Scanned | Parsed | Skipped | Frameworks`).

### Step 6 Check
```text
set CGO_ENABLED=1
go test -v ./internal/parser -run TestSync
```

---

## Combined Steps Integration Check (All Phase 2 Together)
Create a temp directory with one `.go`, one `.ts`, one `.py`, one `.java`, and a `package.json`:
```text
./cos.exe init --repo <temp-dir>
./cos.exe sync --repo <temp-dir>    # 2nd run MUST print Parsed: 0, Skipped == Scanned
```

---

## Phase 2 Gate Test (Must Pass Before Phase 3)
```text
set CGO_ENABLED=1
go build ./cmd/cos
go vet ./...
go test -v ./...
```

---

## Rules & Common Traps
- **No import cycles:** `store` never imports `parser`.
- **CGO memory safety:** Always `defer p.Close()` and `defer tree.Close()`.
- **Official `go-tree-sitter` `Parse` signature:** `p.Parse(src, nil)` — no `context.Context` argument.
- **One DB writer:** Workers parse in parallel; only the main goroutine writes to SQLite.
- **FTS5 cleanup:** Always delete from `symbols_fts` before deleting `symbols`/`files`.
- **Verify grammar helper names:** Run `go doc` on any binding if it fails to compile.

## Done Checklist
- [ ] All 12 languages + TSX/JSX compile and pass `TestParseAll12Languages`.
- [ ] Framework detector recognizes major manifests (`go.mod`, `package.json`, `pyproject.toml`, `pom.xml`, `*.csproj`, `Cargo.toml`, `composer.json`, `Gemfile`).
- [ ] `cos sync` second run parses `0` files.
- [ ] Radix Trie handles duplicate short names without overwriting.
- [ ] `symbols_fts` search handles punctuation safely and leaves zero orphans.
- [ ] Phase 2 Gate Test (`build`, `vet`, `test ./...`) passes.
