package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/llm"
)

type captureCLIProvider struct {
	name    string
	reply   string
	onCall  func(llm.Request)
}

func (p *captureCLIProvider) Name() string { return p.name }

func (p *captureCLIProvider) Generate(ctx context.Context, req llm.Request) (llm.Response, error) {
	if p.onCall != nil {
		p.onCall(req)
	}
	return llm.Response{Content: p.reply, InTokens: 12, OutTokens: 6, Model: p.name}, nil
}

func TestRunOrchestrateIncludesContextAndSystem(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "helper.go"), []byte("package demo\n\nfunc MagicTokenHelper() int { return 42 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := InitRepoWithOptions(context.Background(), dir, InitOptions{Force: true, NoRules: true, Yes: true}); err != nil {
		t.Fatalf("InitRepoWithOptions: %v", err)
	}

	profiles := []config.ProviderProfile{
		{ID: "p1", Name: "alpha", Provider: "mock", Model: "m1", Roles: []string{"default"}, KeySource: "env", IsDefault: true},
		{ID: "p2", Name: "beta", Provider: "mock", Model: "m2", Roles: []string{"plan"}, KeySource: "env"},
	}

	var gotSys, gotUser string
	var buf bytes.Buffer
	err := runOrchestrateWith(context.Background(), dir, "explain MagicTokenHelper", "default", "single", false, profiles,
		func(p config.ProviderProfile, secret string) (llm.Provider, error) {
			return &captureCLIProvider{
				name:  p.Name,
				reply: "helper returns 42",
				onCall: func(req llm.Request) {
					gotSys = req.System
					if len(req.Messages) > 0 {
						gotUser = req.Messages[len(req.Messages)-1].Content
					}
				},
			}, nil
		}, &buf)
	if err != nil {
		t.Fatalf("runOrchestrateWith: %v", err)
	}
	if !strings.Contains(gotSys, "ContextOS") {
		t.Fatalf("expected ContextOS system prompt, got %q", gotSys)
	}
	if !strings.Contains(gotUser, "MagicTokenHelper") || !strings.Contains(gotUser, "helper.go") {
		t.Fatalf("expected compiled repo context with helper.go, got %q", gotUser)
	}

	var laneReqs []llm.Request
	buf.Reset()
	err = runOrchestrateWith(context.Background(), dir, "explain MagicTokenHelper", "", "auto", true, profiles,
		func(p config.ProviderProfile, secret string) (llm.Provider, error) {
			return &captureCLIProvider{
				name:  p.Name,
				reply: p.Name + " answer",
				onCall: func(req llm.Request) {
					laneReqs = append(laneReqs, req)
				},
			}, nil
		}, &buf)
	if err != nil {
		t.Fatalf("runOrchestrateWith parallel: %v", err)
	}
	if len(laneReqs) != 2 {
		t.Fatalf("expected 2 lane requests, got %d", len(laneReqs))
	}
	for i, req := range laneReqs {
		if !strings.Contains(req.System, "ContextOS") {
			t.Fatalf("lane %d missing system prompt: %q", i, req.System)
		}
		if len(req.Messages) == 0 || !strings.Contains(req.Messages[0].Content, "helper.go") {
			t.Fatalf("lane %d missing compiled context: %+v", i, req.Messages)
		}
	}
}
