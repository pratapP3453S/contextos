package parser

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/store"
)

func TestHashBytesAndApproxTokens(t *testing.T) {
	h1 := HashBytes([]byte("hello"))
	h2 := HashBytes([]byte("hello"))
	h3 := HashBytes([]byte("world"))
	if len(h1) != 16 || !strings.Contains("0123456789abcdef", string(h1[0])) {
		t.Fatalf("bad hash format: %q", h1)
	}
	if h1 != h2 {
		t.Fatal("hash not deterministic")
	}
	if h1 == h3 {
		t.Fatal("different inputs gave same hash")
	}
	if ApproxTokens("12345678") != 2 {
		t.Fatalf("ApproxTokens = %d", ApproxTokens("12345678"))
	}
}

func TestDetectLanguage(t *testing.T) {
	cases := map[string]string{
		"a.go": "go", "a.ts": "ts", "a.tsx": "tsx", "a.js": "js", "a.jsx": "jsx",
		"a.py": "py", "a.java": "java", "a.cs": "cs", "a.rs": "rs", "a.c": "c",
		"a.h": "c", "a.cpp": "cpp", "a.hpp": "cpp", "a.php": "php", "a.rb": "rb",
		"a.kt": "kt", "a.kts": "kt", "README.md": "md", "Makefile": "",
	}
	for p, want := range cases {
		if got := DetectLanguage(p); got != want {
			t.Errorf("DetectLanguage(%q) = %q, want %q", p, got, want)
		}
	}
}

func TestWalkRepoSkipsIgnoredAndBinary(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "main.go"), "package main\n")
	mustWrite(t, filepath.Join(dir, "node_modules", "x.js"), "const x = 1\n")
	mustWrite(t, filepath.Join(dir, "bin.dat"), "abc")
	// binary file with .go extension
	if err := os.WriteFile(filepath.Join(dir, "bin.go"), []byte("abc\x00def"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := WalkRepo(dir, []string{"node_modules"})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, e := range entries {
		found[e.RelPath] = true
		if strings.Contains(e.RelPath, "\\") {
			t.Errorf("path not slash-normalized: %q", e.RelPath)
		}
	}
	if !found["main.go"] {
		t.Error("main.go missing")
	}
	if found["node_modules/x.js"] {
		t.Error("node_modules not ignored")
	}
	if found["bin.go"] {
		t.Error("binary file not skipped")
	}
}

func TestDetectFrameworks(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "package.json"), `{"dependencies":{"next":"14","react":"18"}}`)
	mustWrite(t, filepath.Join(dir, "go.mod"), "module x\nrequire github.com/gin-gonic/gin v1.9.0\n")
	mustWrite(t, filepath.Join(dir, "Cargo.toml"), "[dependencies]\naxum = \"0.7\"\n")
	got := DetectFrameworks(dir)
	want := map[string]bool{"nextjs": true, "react": true, "gin": true, "axum": true}
	if len(got) != len(want) {
		t.Fatalf("got %v, want keys %v", got, want)
	}
	for _, g := range got {
		if !want[g] {
			t.Errorf("unexpected framework %q", g)
		}
	}
	if DetectFrameworks(filepath.Join(dir, "nope")) != nil {
		t.Error("missing dir should return nil")
	}
}

func TestParseAll12Languages(t *testing.T) {
	cases := []struct {
		name string
		lang string
		path string
		src  string
	}{
		{"go", "go", "main.go", "package main\n\nimport \"fmt\"\n\n// Hello greets\nfunc Hello(name string) string {\n\tfmt.Println(name)\n\treturn name\n}\n"},
		{"ts", "ts", "app.ts", "import { x } from './x';\n\nexport function greet(name: string): string {\n  return x(name);\n}\n"},
		{"tsx", "tsx", "App.tsx", "import React from 'react';\n\nexport function App() {\n  return <div>hi</div>;\n}\n"},
		{"js", "js", "app.js", "import fs from 'fs';\n\nfunction greet(name) {\n  return name;\n}\n"},
		{"jsx", "jsx", "App.jsx", "import React from 'react';\n\nfunction App() {\n  return <div>hi</div>;\n}\n"},
		{"python", "py", "app.py", "import os\n\ndef greet(name):\n    return name\n"},
		{"java", "java", "App.java", "import java.util.List;\n\npublic class App {\n  public String greet(String n) {\n    return n;\n  }\n}\n"},
		{"csharp", "cs", "App.cs", "using System;\n\npublic class App {\n  public string Greet(string n) {\n    return n;\n  }\n}\n"},
		{"rust", "rs", "lib.rs", "use std::fmt;\n\npub fn greet(name: &str) -> String {\n    name.to_string()\n}\n"},
		{"c", "c", "app.c", "#include <stdio.h>\n\nint add(int a, int b) {\n  return a + b;\n}\n"},
		{"cpp", "cpp", "app.cpp", "#include <iostream>\n\nclass App {\npublic:\n  int add(int a, int b) { return a + b; }\n};\n\nint main() {\n  return 0;\n}\n"},
		{"php", "php", "app.php", "<?php\nuse App\\Models\\User;\n\nclass Controller {\n  public function index() {\n    return 1;\n  }\n}\n"},
		{"ruby", "rb", "app.rb", "require 'json'\n\nclass App\n  def greet(name)\n    name\n  end\nend\n"},
		{"kotlin", "kt", "App.kt", "import kotlin.math.max\n\nfun greet(name: String): String {\n    return name\n}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec, err := ParseFile(tc.path, tc.lang, []byte(tc.src))
			if err != nil {
				t.Fatalf("ParseFile: %v", err)
			}
			if len(rec.Symbols) == 0 {
				t.Fatalf("no symbols extracted; edges=%v", rec.Edges)
			}
			hasImport := false
			for _, s := range rec.Symbols {
				if s.Name == "" || s.Kind == "" || s.Signature == "" {
					t.Errorf("incomplete symbol: %+v", s)
				}
			}
			for _, e := range rec.Edges {
				if e.EdgeKind == "imports" && e.DstRawName != "" {
					hasImport = true
				}
			}
			if !hasImport {
				t.Errorf("no import extracted; edges=%+v", rec.Edges)
			}
		})
	}
}

func TestTrieDuplicateNames(t *testing.T) {
	trie := NewSymbolTrie()
	rows := []store.SymbolTrieRow{
		{ID: 1, Name: "Validate", QualifiedName: "auth.Validate", FilePath: "auth.go", Kind: "function"},
		{ID: 2, Name: "Validate", QualifiedName: "user.Validate", FilePath: "user.go", Kind: "function"},
	}
	trie.ReplaceAll(rows)
	hits := trie.SearchPrefix("val", 10)
	if len(hits) != 2 {
		t.Fatalf("expected 2 hits, got %d: %+v", len(hits), hits)
	}
	exact := trie.GetExact("auth.Validate")
	if len(exact) != 1 || exact[0].ID != 1 {
		t.Fatalf("GetExact failed: %+v", exact)
	}
}

func TestSyncRepoParsesAndSkips(t *testing.T) {
	repo := t.TempDir()
	mustWrite(t, filepath.Join(repo, "main.go"), "package main\n\nimport \"fmt\"\n\nfunc Run() { fmt.Println(\"hi\") }\n")
	mustWrite(t, filepath.Join(repo, "app.ts"), "import { x } from './x';\n\nexport function greet(n: string) { return x(n); }\n")
	mustWrite(t, filepath.Join(repo, "deleted.py"), "import os\n\ndef gone():\n    pass\n")
	mustWrite(t, filepath.Join(repo, "package.json"), `{"dependencies":{"next":"14","react":"18"}}`)

	db, err := store.Open(filepath.Join(repo, ".cos", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	branchID, err := db.UpsertBranch(ctx, "main", "UNBORN", true)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()

	stats, err := SyncRepo(ctx, db, repo, branchID, cfg)
	if err != nil {
		t.Fatalf("SyncRepo: %v", err)
	}
	if stats.Parsed == 0 || stats.Scanned == 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if len(stats.Frameworks) != 2 {
		t.Fatalf("frameworks: %v", stats.Frameworks)
	}

	stats2, err := SyncRepo(ctx, db, repo, branchID, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if stats2.Parsed != 0 || stats2.Skipped != stats2.Scanned {
		t.Fatalf("second sync should skip all: %+v", stats2)
	}

	// Delete a file and confirm it is removed with FTS rows.
	if err := os.Remove(filepath.Join(repo, "deleted.py")); err != nil {
		t.Fatal(err)
	}
	stats3, err := SyncRepo(ctx, db, repo, branchID, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if stats3.Deleted != 1 {
		t.Fatalf("expected 1 deleted, got %d", stats3.Deleted)
	}
	var ftsCount int
	if err := db.SQL.QueryRow(`SELECT COUNT(*) FROM symbols_fts`).Scan(&ftsCount); err != nil {
		t.Fatal(err)
	}
	var symCount int
	if err := db.SQL.QueryRow(`SELECT COUNT(*) FROM symbols`).Scan(&symCount); err != nil {
		t.Fatal(err)
	}
	if ftsCount != symCount {
		t.Fatalf("orphan FTS rows: fts=%d symbols=%d", ftsCount, symCount)
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
