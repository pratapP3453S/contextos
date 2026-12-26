package verify

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const validPatch = `diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ -1,3 +1,3 @@
 package main
 
-func A() {}
+func A() { println("hi") }
`

func TestExtractParseApplyInMemory(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("package main\n\nfunc A() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Fenced extraction
	resp := "Here is a fix:\n```diff\n" + validPatch + "```\nDone."
	diff := ExtractDiffFromResponse(resp)
	if !strings.HasPrefix(diff, "diff --git") {
		t.Fatalf("extract failed: %q", diff)
	}
	if ExtractDiffFromResponse("no diff here") != "" {
		t.Fatal("expected empty diff")
	}
	patches, err := ParseUnifiedDiff(diff)
	if err != nil {
		t.Fatal(err)
	}
	if len(patches) != 1 || patches[0].TargetPath() != "a.go" {
		t.Fatalf("patches = %+v", patches)
	}
	content, err := ApplyInMemory(repo, patches[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), `println("hi")`) {
		t.Fatalf("applied content = %q", content)
	}
	// Disk untouched.
	orig, _ := os.ReadFile(filepath.Join(repo, "a.go"))
	if strings.Contains(string(orig), "println") {
		t.Fatal("ApplyInMemory modified disk")
	}
}

func TestNewFilePatchAndMismatch(t *testing.T) {
	repo := t.TempDir()
	newPatch := `diff --git a/new.go b/new.go
--- /dev/null
+++ b/new.go
@@ -0,0 +1,2 @@
+package main
+func New() {}
`
	patches, err := ParseUnifiedDiff(newPatch)
	if err != nil {
		t.Fatal(err)
	}
	if !patches[0].IsNew {
		t.Fatal("expected new file patch")
	}
	content, err := ApplyInMemory(repo, patches[0])
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "package main\nfunc New() {}\n" {
		t.Fatalf("new file content = %q", content)
	}

	// Mismatched context must fail.
	bad := `--- a/a.go
+++ b/a.go
@@ -1,2 +1,2 @@
 package main
-this line does not exist
+new
`
	patches, err = ParseUnifiedDiff(bad)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(repo, "a.go"), []byte("package main\nfunc A() {}\n"), 0o644)
	if _, err := ApplyInMemory(repo, patches[0]); err == nil {
		t.Fatal("expected context mismatch error")
	}
}

func TestPathTraversalRejected(t *testing.T) {
	bad := `--- a/../../../etc/passwd
+++ b/../../../etc/passwd
@@ -1 +1 @@
-x
+y
`
	if _, err := ParseUnifiedDiff(bad); err == nil {
		t.Fatal("expected traversal rejection in ParseUnifiedDiff")
	}
	for _, p := range []string{"../etc/passwd", "/etc/passwd", "C:/Windows/system32", "", "a/../../b"} {
		if err := ValidateRepoPath(".", p); err == nil {
			t.Errorf("path %q should be rejected", p)
		}
	}
	if err := ValidateRepoPath(".", "internal/auth/jwt.go"); err != nil {
		t.Errorf("valid path rejected: %v", err)
	}
}

func TestChecksSyntaxImportsDoclinks(t *testing.T) {
	repo := t.TempDir()
	_ = os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module example.com/demo\n\ngo 1.22\n"), 0o644)
	ctx := context.Background()

	// Broken Go syntax fails.
	badGo := `--- a/bad.go
+++ b/bad.go
@@ -0,0 +1,3 @@
+package main
+func Broken( {
+}
`
	patches, err := ParseUnifiedDiff(badGo)
	if err != nil {
		t.Fatal(err)
	}
	files, err := BuildPatchedFiles(repo, patches)
	if err != nil {
		t.Fatal(err)
	}
	rep := CheckPatch(ctx, repo, patches, files, CheckOptions{})
	if rep.Passed || len(rep.Issues) == 0 || rep.Issues[0].Gate != "syntax" {
		t.Fatalf("expected syntax failure, got %+v", rep)
	}

	// stdlib and third-party imports pass.
	goodGo := `--- a/good.go
+++ b/good.go
@@ -0,0 +1,4 @@
+package main
+import "fmt"
+func Good() { fmt.Println("ok") }
+const X = 1
`
	patches, _ = ParseUnifiedDiff(goodGo)
	files, _ = BuildPatchedFiles(repo, patches)
	if rep := CheckPatch(ctx, repo, patches, files, CheckOptions{}); !rep.Passed {
		t.Fatalf("stdlib import flagged: %+v", rep.Issues)
	}

	// Missing relative TS import fails.
	badTS := `--- a/web/app.ts
+++ b/web/app.ts
@@ -0,0 +1,2 @@
+import { x } from './nope';
+export const y = x;
`
	patches, _ = ParseUnifiedDiff(badTS)
	files, _ = BuildPatchedFiles(repo, patches)
	rep = CheckPatch(ctx, repo, patches, files, CheckOptions{})
	if rep.Passed {
		t.Fatal("expected missing import failure")
	}
	foundImport := false
	for _, is := range rep.Issues {
		if is.Gate == "import" && strings.Contains(is.Message, "./nope") {
			foundImport = true
		}
	}
	if !foundImport {
		t.Fatalf("issues = %+v", rep.Issues)
	}

	// Missing Go module import fails; third-party is ignored.
	badGoImport := `--- a/x.go
+++ b/x.go
@@ -0,0 +1,4 @@
+package main
+import (
+	"example.com/demo/missing"
+)
`
	patches, _ = ParseUnifiedDiff(badGoImport)
	files, _ = BuildPatchedFiles(repo, patches)
	rep = CheckPatch(ctx, repo, patches, files, CheckOptions{})
	if rep.Passed {
		t.Fatal("expected missing module import failure")
	}

	// Broken docs link fails.
	badMD := `--- a/docs/readme.md
+++ b/docs/readme.md
@@ -0,0 +1,2 @@
+# Docs
+See [x](missing.md) and [web](https://example.com) and [here](#anchor).
`
	patches, _ = ParseUnifiedDiff(badMD)
	files, _ = BuildPatchedFiles(repo, patches)
	rep = CheckPatch(ctx, repo, patches, files, CheckOptions{})
	if rep.Passed || rep.Issues[0].Gate != "doclink" {
		t.Fatalf("expected doclink failure, got %+v", rep)
	}
}

func TestApplyToDiskAtomicAndColored(t *testing.T) {
	repo := t.TempDir()
	if err := ApplyToDisk(repo, map[string][]byte{"sub/a.go": []byte("package main\n")}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(repo, "sub", "a.go"))
	if err != nil || string(b) != "package main\n" {
		t.Fatalf("disk content = %q err=%v", b, err)
	}
	if err := ApplyToDisk(repo, map[string][]byte{"../escape.txt": []byte("x")}); err == nil {
		t.Fatal("expected traversal rejection in ApplyToDisk")
	}
	colored := FormatColoredDiff(validPatch, true)
	if !strings.Contains(colored, "\x1b[") && os.Getenv("NO_COLOR") == "" {
		t.Fatal("expected ANSI colors")
	}
	t.Setenv("NO_COLOR", "1")
	if FormatColoredDiff(validPatch, true) != validPatch {
		t.Fatal("NO_COLOR should disable colors")
	}
	if FormatColoredDiff(validPatch, false) != validPatch {
		t.Fatal("useColor=false should return plain diff")
	}
}
