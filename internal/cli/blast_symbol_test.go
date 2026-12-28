package cli

import (
	"context"
	"strings"
	"testing"
)

func TestSymbolBlastRadiusSurvivesTargetReindex(t *testing.T) {
	repo := t.TempDir()
	gitRun(t, repo, "init", "-b", "main")

	writeRepoFile(t, repo, "service.go", "package main\n\nimport \"fmt\"\n\nfunc GetUserID(name string) string {\n\treturn \"u_\" + name\n}\n\nfunc Describe() string {\n\treturn fmt.Sprint(GetUserID(\"a\"))\n}\n")
	writeRepoFile(t, repo, "service_test.go", "package main\n\nimport \"testing\"\n\nfunc TestGetUserID(t *testing.T) {\n\t_ = GetUserID(\"b\")\n}\n")
	// Same symbol name in another directory so global-unique fallback alone cannot link calls.
	writeRepoFile(t, repo, "sub/other.go", "package sub\n\nfunc GetUserID(name string) string {\n\treturn \"sub:\" + name\n}\n")
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-m", "initial commit")

	ctx := context.Background()
	if err := initRepo(ctx, repo); err != nil {
		t.Fatalf("init: %v", err)
	}
	if err := runSync(ctx, repo, false); err != nil {
		t.Fatalf("sync: %v", err)
	}

	assertTestCaller := func(stage string) {
		t.Helper()
		impact, err := RunBlastRadius(ctx, repo, "GetUserID", 3, true)
		if err != nil {
			t.Fatalf("%s: RunBlastRadius symbol: %v", stage, err)
		}
		foundTest := false
		for _, n := range impact {
			if n.Path == "service_test.go" {
				foundTest = true
			}
			if n.Path == "sub/other.go" {
				t.Errorf("%s: symbol blast reached unrelated sub/other.go: %+v", stage, impact)
			}
		}
		if !foundTest {
			t.Fatalf("%s: expected service_test.go in GetUserID symbol blast, got %+v", stage, impact)
		}

		// file.go:Symbol syntax.
		impact2, err := RunBlastRadius(ctx, repo, "service.go:GetUserID", 3, true)
		if err != nil {
			t.Fatalf("%s: RunBlastRadius file:sym: %v", stage, err)
		}
		foundTest = false
		for _, n := range impact2 {
			if n.Path == "service_test.go" {
				foundTest = true
			}
		}
		if !foundTest {
			t.Fatalf("%s: expected service_test.go for service.go:GetUserID, got %+v", stage, impact2)
		}

		out, err := shellBlast(ctx, repo, "GetUserID")
		if err != nil || !strings.Contains(out, "service_test.go:") || !strings.Contains(out, "TestGetUserID") {
			t.Fatalf("%s: shellBlast output wrong (err=%v):\n%s", stage, err, out)
		}
	}

	assertTestCaller("initial")

	// Edit target file body only; service_test.go hash is unchanged and skipped by sync.
	writeRepoFile(t, repo, "service.go", "package main\n\nimport \"fmt\"\n\nfunc GetUserID(name string) string {\n\treturn \"changed_\" + name + \"!\"\n}\n\nfunc Describe() string {\n\treturn fmt.Sprint(GetUserID(\"a\"))\n}\n")
	if err := runSync(ctx, repo, false); err != nil {
		t.Fatalf("sync after edit: %v", err)
	}
	assertTestCaller("after target reindex")
}
