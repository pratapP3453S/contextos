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

func TestParseTypecheckOutput(t *testing.T) {
	// Colon format (Go vet/build, Windows & Unix overlay paths) ignores package header lines.
	rawGo := "# example.com/demo/pkg\r\n" +
		"C:\\tmp\\cos-typecheck-1\\pkg\\b.go:12:5: undefined: Missing\r\n" +
		"./pkg/c.go:7: unreachable code\r\n"
	got := parseTypecheckOutput(rawGo, `c:\tmp\cos-typecheck-1`, "pkg/a.go")
	if len(got) != 2 {
		t.Fatalf("expected 2 issues, got %+v", got)
	}
	if got[0].File != "pkg/b.go" || got[0].Line != 12 || !strings.Contains(got[0].Message, "undefined: Missing") {
		t.Fatalf("unexpected issue[0]: %+v", got[0])
	}
	if got[1].File != "pkg/c.go" || got[1].Line != 7 || got[1].Message != "unreachable code" {
		t.Fatalf("unexpected issue[1]: %+v", got[1])
	}

	// Paren format (TypeScript tsc, dotnet build) with Unix overlay prefix.
	rawTS := "/tmp/cos-ov/web/app.ts(14,5): error TS2322: Type 'string' is not assignable.\n"
	gotTS := parseTypecheckOutput(rawTS, "/tmp/cos-ov", "web/index.ts")
	if len(gotTS) != 1 || gotTS[0].File != "web/app.ts" || gotTS[0].Line != 14 {
		t.Fatalf("unexpected TS issue: %+v", gotTS)
	}

	// Unknown output format falls back cleanly to fallbackFile:0 without dropping the error.
	gotFB := parseTypecheckOutput("tool crashed: exit status 2", "/tmp/cos-ov", "pkg/a.go")
	if len(gotFB) != 1 || gotFB[0].File != "pkg/a.go" || gotFB[0].Line != 0 || !strings.Contains(gotFB[0].Message, "exit status 2") {
		t.Fatalf("unexpected fallback issue: %+v", gotFB)
	}

	// Caps parsed issues to maxTypecheckIssues.
	var many strings.Builder
	for i := 1; i <= maxTypecheckIssues+10; i++ {
		many.WriteString("pkg/a.go:1: err\n")
	}
	if gotCap := parseTypecheckOutput(many.String(), "", "pkg/a.go"); len(gotCap) != maxTypecheckIssues {
		t.Fatalf("expected cap %d, got %d", maxTypecheckIssues, len(gotCap))
	}
}

func TestBuildTypecheckOverlaySkipsJunkAndIsolatesEdits(t *testing.T) {
	repo := t.TempDir()
	overlay := t.TempDir()
	for _, p := range []string{"pkg/a.go", "pkg/b.go", "dist/out.js", ".next/cache.js", "build/app.bin"} {
		full := filepath.Join(repo, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("orig-"+p), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	patched := map[string][]byte{"pkg/a.go": []byte("patched-a")}
	if err := buildTypecheckOverlay(repo, overlay, "go", patched); err != nil {
		t.Fatal(err)
	}
	// Junk dirs must not be populated in the overlay.
	for _, skipped := range []string{"dist/out.js", ".next/cache.js", "build/app.bin"} {
		if _, err := os.Stat(filepath.Join(overlay, filepath.FromSlash(skipped))); err == nil {
			t.Fatalf("expected %s to be skipped from overlay", skipped)
		}
	}
	// Unchanged file exists in overlay.
	if b, err := os.ReadFile(filepath.Join(overlay, "pkg", "b.go")); err != nil || string(b) != "orig-pkg/b.go" {
		t.Fatalf("unchanged overlay b.go = %q (err=%v)", string(b), err)
	}
	// Patched file is updated in overlay WITHOUT mutating repo file (even if hardlinked).
	if b, err := os.ReadFile(filepath.Join(overlay, "pkg", "a.go")); err != nil || string(b) != "patched-a" {
		t.Fatalf("overlay a.go = %q (err=%v)", string(b), err)
	}
	if orig, err := os.ReadFile(filepath.Join(repo, "pkg", "a.go")); err != nil || string(orig) != "orig-pkg/a.go" {
		t.Fatalf("repo a.go was mutated: %q (err=%v)", string(orig), err)
	}
}
