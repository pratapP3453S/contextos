package orchestrator

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/llm"
)

type recordingProvider struct {
	name    string
	reply   string
	err     error
	calls   *atomic.Int32
	onCall  func(llm.Request)
	delayMs int
}

func (p *recordingProvider) Name() string { return p.name }

func (p *recordingProvider) Generate(ctx context.Context, req llm.Request) (llm.Response, error) {
	if p.calls != nil {
		p.calls.Add(1)
	}
	if p.onCall != nil {
		p.onCall(req)
	}
	if p.delayMs > 0 {
		select {
		case <-time.After(time.Duration(p.delayMs) * time.Millisecond):
		case <-ctx.Done():
			return llm.Response{}, ctx.Err()
		}
	}
	if p.err != nil {
		return llm.Response{}, p.err
	}
	return llm.Response{Content: p.reply, InTokens: 10, OutTokens: 5, Model: p.name}, nil
}

func TestClassifyTaskRole(t *testing.T) {
	cases := []struct {
		query    string
		explicit string
		want     string
	}{
		{"implement rate limit", "review", RoleReview},
		{"plan the auth redesign", "", RolePlan},
		{"implement a helper function", "", RoleImplement},
		{"review this patch for bugs", "", RoleReview},
		{"what is TarjanSCC?", "", RoleQuick},
		{"hi", "", RoleQuick},
		{"tell me about the repository layout and modules", "", RoleDefault},
	}
	for _, tc := range cases {
		if got := ClassifyTaskRole(tc.query, tc.explicit); got != tc.want {
			t.Errorf("ClassifyTaskRole(%q, %q) = %q, want %q", tc.query, tc.explicit, got, tc.want)
		}
	}
}

func TestPickProfile(t *testing.T) {
	if _, ok := PickProfile(nil, RolePlan); ok {
		t.Fatal("expected false for empty profiles")
	}
	profiles := []config.ProviderProfile{
		{ID: "1", Name: "default-one", Roles: []string{"default"}, IsDefault: true},
		{ID: "2", Name: "planner", Roles: []string{"plan"}},
	}
	p, ok := PickProfile(profiles, RolePlan)
	if !ok || p.ID != "2" {
		t.Fatalf("PickProfile(plan) = %+v, %v", p, ok)
	}
	p, ok = PickProfile(profiles, RoleReview)
	if !ok || p.ID != "1" {
		t.Fatalf("PickProfile(review fallback) = %+v, %v", p, ok)
	}
}

func TestRunOrchestratedMultiAndSingle(t *testing.T) {
	var planCalls, implCalls atomic.Int32
	var sawPlanInImpl bool
	ks := config.NewMemoryKeyring()
	_ = ks.Set("p1", "k1")
	_ = ks.Set("p2", "k2")

	profiles := []config.ProviderProfile{
		{ID: "p1", Name: "claude-plan", Provider: "mock", Model: "m1", Roles: []string{"plan"}, KeySource: "keyring"},
		{ID: "p2", Name: "work-gemini", Provider: "mock", Model: "m2", Roles: []string{"implement", "default"}, KeySource: "keyring", IsDefault: true},
	}
	factory := func(p config.ProviderProfile, secret string) (llm.Provider, error) {
		if p.ID == "p1" {
			return &recordingProvider{name: "plan", reply: "- step 1\n- step 2", calls: &planCalls}, nil
		}
		return &recordingProvider{
			name:  "impl",
			reply: "done implementing",
			calls: &implCalls,
			onCall: func(req llm.Request) {
				for _, m := range req.Messages {
					if strings.Contains(m.Content, "step 1") {
						sawPlanInImpl = true
					}
				}
			},
		}, nil
	}

	res, err := RunOrchestrated(context.Background(), Request{
		Query:    "implement rate limiter",
		Messages: []llm.ChatMessage{{Role: "user", Content: "implement rate limiter"}},
		Profiles: profiles,
		Factory:  factory,
		Secrets:  ks,
		Mode:     "auto",
	})
	if err != nil {
		t.Fatalf("RunOrchestrated: %v", err)
	}
	if planCalls.Load() != 1 || implCalls.Load() != 1 {
		t.Fatalf("calls plan=%d impl=%d, want 1/1", planCalls.Load(), implCalls.Load())
	}
	if !sawPlanInImpl {
		t.Fatal("implement step did not receive plan output")
	}
	if len(res.Steps) != 2 || !strings.Contains(res.ReasoningSummary, "claude-plan") || !strings.Contains(res.ReasoningSummary, "work-gemini") {
		t.Fatalf("unexpected steps/summary: %+v %q", res.Steps, res.ReasoningSummary)
	}

	// Single-profile mode calls LLM exactly once.
	var singleCalls atomic.Int32
	singleRes, err := RunOrchestrated(context.Background(), Request{
		Query:    "implement rate limiter",
		Messages: []llm.ChatMessage{{Role: "user", Content: "implement rate limiter"}},
		Profiles: profiles[1:],
		Factory: func(p config.ProviderProfile, secret string) (llm.Provider, error) {
			return &recordingProvider{name: "single", reply: "single reply", calls: &singleCalls}, nil
		},
		Secrets: ks,
		Mode:    "auto",
	})
	if err != nil {
		t.Fatalf("single RunOrchestrated: %v", err)
	}
	if singleCalls.Load() != 1 || len(singleRes.Steps) != 1 {
		t.Fatalf("single mode calls=%d steps=%d", singleCalls.Load(), len(singleRes.Steps))
	}
}

func TestRunParallelLanesAndCancel(t *testing.T) {
	left := config.ProviderProfile{ID: "l", Name: "left-m", Model: "m1", KeySource: "env"}
	right := config.ProviderProfile{ID: "r", Name: "right-m", Model: "m2", KeySource: "env"}

	lr, err := RunParallelLanes(context.Background(), left, right, config.ProviderProfile{}, Request{
		Messages: []llm.ChatMessage{{Role: "user", Content: "hi"}},
		Factory: func(p config.ProviderProfile, secret string) (llm.Provider, error) {
			if p.ID == "l" {
				return &recordingProvider{name: "l", reply: "same\nleft line"}, nil
			}
			return &recordingProvider{name: "r", reply: "same\nright line"}, nil
		},
	}, nil)
	if err != nil {
		t.Fatalf("RunParallelLanes: %v", err)
	}
	if lr.Left == "" || lr.Right == "" || lr.Conflicts != 1 || len(lr.Steps) != 2 {
		t.Fatalf("unexpected lane result: %+v", lr)
	}

	// Cancellation stops slow mock lanes promptly.
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = RunParallelLanes(ctx, left, right, config.ProviderProfile{}, Request{
		Messages: []llm.ChatMessage{{Role: "user", Content: "hi"}},
		Factory: func(p config.ProviderProfile, secret string) (llm.Provider, error) {
			return &recordingProvider{name: p.ID, reply: "slow", delayMs: 2000}, nil
		},
	}, nil)
	if err == nil {
		t.Fatal("expected cancellation error")
	}
	if time.Since(start) > time.Second {
		t.Fatalf("cancellation took too long: %v", time.Since(start))
	}
}

func TestRunOrchestratedMessageShapeAndAttachments(t *testing.T) {
	var implMsgs []llm.ChatMessage
	var planAtts, implAtts []llm.Attachment
	ks := config.NewMemoryKeyring()
	_ = ks.Set("p1", "k1")
	_ = ks.Set("p2", "k2")

	profiles := []config.ProviderProfile{
		{ID: "p1", Name: "gemini-plan", Provider: "gemini", Model: "gem-plan", Roles: []string{"plan"}, KeySource: "keyring"},
		{ID: "p2", Name: "claude-impl", Provider: "anthropic", Model: "sonnet-impl", Roles: []string{"implement"}, KeySource: "keyring"},
	}
	atts := []llm.Attachment{
		{Name: "doc.pdf", MIMEType: "application/pdf", Data: []byte("pdf")},
		{Name: "shot.png", MIMEType: "image/png", Data: []byte("png")},
	}
	res, err := RunOrchestrated(context.Background(), Request{
		Query:       "implement feature x",
		System:      "base system",
		Messages:    []llm.ChatMessage{{Role: "user", Content: "implement feature x"}},
		Attachments: atts,
		Profiles:    profiles,
		Secrets:     ks,
		Mode:        "auto",
		Factory: func(p config.ProviderProfile, secret string) (llm.Provider, error) {
			if p.ID == "p1" {
				return &recordingProvider{
					name:  "gemini",
					reply: "- step A\n- step B",
					onCall: func(req llm.Request) {
						planAtts = req.Attachments
					},
				}, nil
			}
			return &recordingProvider{
				name:  "anthropic",
				reply: "implemented",
				onCall: func(req llm.Request) {
					implMsgs = req.Messages
					implAtts = req.Attachments
				},
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("RunOrchestrated: %v", err)
	}
	if len(implMsgs) == 0 || implMsgs[len(implMsgs)-1].Role != "user" {
		t.Fatalf("implement messages must end on user turn, got: %+v", implMsgs)
	}
	if !strings.Contains(implMsgs[len(implMsgs)-1].Content, "step A") {
		t.Fatalf("plan text missing from trailing user turn: %q", implMsgs[len(implMsgs)-1].Content)
	}
	if len(planAtts) != 2 {
		t.Fatalf("gemini plan step should receive both pdf and image, got %d", len(planAtts))
	}
	if len(implAtts) != 1 || implAtts[0].MIMEType != "image/png" {
		t.Fatalf("anthropic implement step should keep only image attachment, got %+v", implAtts)
	}
	if len(res.Warnings) != 1 ||
		!strings.Contains(res.Warnings[0], "doc.pdf") ||
		!strings.Contains(res.Warnings[0], "implement") ||
		!strings.Contains(res.Warnings[0], "anthropic") ||
		strings.Contains(res.Warnings[0], "gemini") {
		t.Fatalf("expected single PDF skip warning for anthropic implement step, got %+v", res.Warnings)
	}
	if res.Model != "anthropic" {
		t.Fatalf("expected res.Model from implement response, got %q", res.Model)
	}

	// Parallel lanes must also warn when a non-Gemini lane drops a PDF (and stay silent for Gemini).
	lr, err := RunParallelLanes(context.Background(), profiles[0], profiles[1], config.ProviderProfile{}, Request{
		Query:       "compare",
		Messages:    []llm.ChatMessage{{Role: "user", Content: "compare"}},
		Attachments: atts,
		Secrets:     ks,
		Factory: func(p config.ProviderProfile, secret string) (llm.Provider, error) {
			if p.ID == "p1" {
				return &recordingProvider{name: "gemini", reply: "left"}, nil
			}
			return &recordingProvider{name: "anthropic", reply: "right"}, nil
		},
	}, nil)
	if err != nil {
		t.Fatalf("RunParallelLanes: %v", err)
	}
	if len(lr.Warnings) != 1 || !strings.Contains(lr.Warnings[0], "doc.pdf") || !strings.Contains(lr.Warnings[0], "right") || !strings.Contains(lr.Warnings[0], "anthropic") {
		t.Fatalf("expected single PDF skip warning for right anthropic lane, got %+v", lr.Warnings)
	}
}

func TestRunOrchestratedPlanFailureFallback(t *testing.T) {
	var implCalls atomic.Int32
	ks := config.NewMemoryKeyring()
	_ = ks.Set("p1", "k1")
	_ = ks.Set("p2", "k2")

	profiles := []config.ProviderProfile{
		{ID: "p1", Name: "bad-plan", Provider: "mock", Model: "m1", Roles: []string{"plan"}, KeySource: "keyring"},
		{ID: "p2", Name: "good-impl", Provider: "mock", Model: "m2", Roles: []string{"implement"}, KeySource: "keyring"},
	}
	res, err := RunOrchestrated(context.Background(), Request{
		Query:    "implement fallback",
		Messages: []llm.ChatMessage{{Role: "user", Content: "implement fallback"}},
		Profiles: profiles,
		Secrets:  ks,
		Mode:     "auto",
		Factory: func(p config.ProviderProfile, secret string) (llm.Provider, error) {
			if p.ID == "p1" {
				return &recordingProvider{name: "bad", err: errors.New("plan 500")}, nil
			}
			return &recordingProvider{name: "good", reply: "fallback answer", calls: &implCalls}, nil
		},
	})
	if err != nil {
		t.Fatalf("expected fallback on plan error, got: %v", err)
	}
	if res.Answer != "fallback answer" || implCalls.Load() != 1 {
		t.Fatalf("unexpected fallback result: answer=%q calls=%d", res.Answer, implCalls.Load())
	}
	if !strings.Contains(res.ReasoningSummary, "plan unavailable") {
		t.Fatalf("expected fallback note in summary, got %q", res.ReasoningSummary)
	}
}

func TestRunParallelLanesMergeAndBlockAlign(t *testing.T) {
	blocks := AlignLaneBlocks("header\ninserted\nline1\nline2", "header\nline1\nline2")
	var conflicts int
	for _, b := range blocks {
		if b.Left != b.Right && strings.TrimSpace(b.Left) != "" && strings.TrimSpace(b.Right) != "" {
			conflicts++
		}
	}
	if conflicts != 0 {
		t.Fatalf("LCS alignment should not turn pure insertion into conflict, got %d (%+v)", conflicts, blocks)
	}

	left := config.ProviderProfile{ID: "l", Name: "left-m", Provider: "mock", Model: "m1", KeySource: "env"}
	right := config.ProviderProfile{ID: "r", Name: "right-m", Provider: "mock", Model: "m2", KeySource: "env"}
	merger := config.ProviderProfile{ID: "m", Name: "merger", Provider: "mock", Model: "m3", KeySource: "env"}

	lr, err := RunParallelLanes(context.Background(), left, right, merger, Request{
		Query:    "compare",
		Messages: []llm.ChatMessage{{Role: "user", Content: "compare"}},
		Factory: func(p config.ProviderProfile, secret string) (llm.Provider, error) {
			switch p.ID {
			case "l":
				return &recordingProvider{name: "l", reply: "left answer"}, nil
			case "r":
				return &recordingProvider{name: "r", reply: "right answer"}, nil
			default:
				return &recordingProvider{name: "m", reply: "llm merged answer"}, nil
			}
		},
	}, nil)
	if err != nil {
		t.Fatalf("RunParallelLanes with merger: %v", err)
	}
	if lr.Center != "llm merged answer" || len(lr.Steps) != 3 {
		t.Fatalf("expected LLM merge output and 3 steps, got center=%q steps=%+v", lr.Center, lr.Steps)
	}
}
