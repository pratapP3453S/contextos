package orchestrator

import (
	"context"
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
