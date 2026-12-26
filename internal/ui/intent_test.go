package ui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIntentClassification(t *testing.T) {
	cases := []struct {
		in   string
		kind IntentKind
		arg  string
	}{
		{"hi", IntentGreeting, "hi"},
		{"Hello", IntentGreeting, "Hello"},
		{"help", IntentGreeting, "help"},
		{"what can you do", IntentGreeting, "what can you do"},
		{"status", IntentStatus, "status"},
		{"show status", IntentStatus, "show status"},
		{"where is ValidateToken?", IntentFind, "ValidateToken"},
		{"find ValidateToken", IntentFind, "ValidateToken"},
		{"search jwt", IntentFind, "jwt"},
		{"show symbols in auth", IntentFind, "auth"},
		{"what breaks if I touch auth/jwt.go", IntentBlast, "auth/jwt.go"},
		{"who calls ValidateToken", IntentBlast, "ValidateToken"},
		{"impact of service.go", IntentBlast, "service.go"},
		{"blast auth.go", IntentBlast, "auth.go"},
		{"why auth/jwt.go", IntentWhy, "auth/jwt.go"},
		{"why did we switch to JWT", IntentWhy, "did we switch to JWT"},
		{"history of service.go", IntentWhy, "service.go"},
		{"who changed auth.go", IntentWhy, "auth.go"},
		{"recent commits", IntentWhy, ""},
		{"/blast auth.go", IntentSlash, "blast auth.go"},
		{"/exit", IntentSlash, "exit"},
		{"commit", IntentGitAction, ""},
		{"push", IntentGitAction, ""},
		{"sync", IntentGitAction, ""},
		{"doctor", IntentGitAction, ""},
		{"mcp", IntentGitAction, ""},
		{"setup", IntentGitAction, ""},
		{"add rate limiting to invoices", IntentAsk, "add rate limiting to invoices"},
		{"how does auth work", IntentAsk, "how does auth work"},
		{"", IntentAsk, ""},
	}
	for _, tc := range cases {
		kind, arg := ClassifyInput(tc.in)
		if kind != tc.kind {
			t.Errorf("ClassifyInput(%q) kind = %s, want %s", tc.in, kind.String(), tc.kind.String())
			continue
		}
		if arg != tc.arg {
			t.Errorf("ClassifyInput(%q) arg = %q, want %q", tc.in, arg, tc.arg)
		}
	}
}

func TestFindCosRoot(t *testing.T) {
	repo := t.TempDir()
	nested := filepath.Join(repo, "src", "auth")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := FindCosRoot(nested); ok {
		t.Fatal("found .cos in a repo without .cos")
	}
	if err := os.MkdirAll(filepath.Join(repo, ".cos"), 0o755); err != nil {
		t.Fatal(err)
	}
	root, ok := FindCosRoot(nested)
	if !ok || root != repo {
		t.Fatalf("FindCosRoot(nested) = %q, %v; want %q, true", root, ok, repo)
	}
	empty := t.TempDir()
	if _, ok := FindCosRoot(empty); ok {
		t.Fatal("FindCosRoot(empty temp dir) should be false")
	}
}
