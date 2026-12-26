package orchestrator

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/pratapP3453S/contextos/internal/config"
	"github.com/pratapP3453S/contextos/internal/llm"
)

// Role constants.
const (
	RoleDefault   = "default"
	RolePlan      = "plan"
	RoleImplement = "implement"
	RoleReview    = "review"
	RoleQuick     = "quick"
)

// ValidRoles lists all supported roles.
var ValidRoles = []string{RoleDefault, RolePlan, RoleImplement, RoleReview, RoleQuick}

// StepTrace records one step of an orchestrated run.
type StepTrace struct {
	Role      string `json:"role"`
	Profile   string `json:"profile"`
	Model     string `json:"model"`
	LatencyMs int64  `json:"latency_ms"`
	Tokens    int    `json:"tokens"`
}

// Result is the output of an orchestrated run.
type Result struct {
	Answer           string      `json:"answer"`
	Plan             string      `json:"plan,omitempty"`
	Review           string      `json:"review,omitempty"`
	Steps            []StepTrace `json:"steps"`
	ReasoningSummary string      `json:"reasoning_summary,omitempty"`
}

// LaneResult is the output of a parallel lane run.
type LaneResult struct {
	Left      string      `json:"left"`
	Right     string      `json:"right"`
	Center    string      `json:"center"`
	Conflicts int         `json:"conflicts"`
	Steps     []StepTrace `json:"steps"`
}

// ProviderFactory builds an llm.Provider from a profile + secret.
type ProviderFactory func(p config.ProviderProfile, secret string) (llm.Provider, error)

// Request is the input to an orchestrated run.
type Request struct {
	Query        string
	System       string
	Messages     []llm.ChatMessage
	MaxTokens    int
	ExplicitRole string
	Profiles     []config.ProviderProfile
	Factory      ProviderFactory
	Secrets      config.SecretStore
	Mode         string
	MergeProfile config.ProviderProfile
	OnEvent      func(lane, status string)
}

// ClassifyTaskRole picks a role deterministically from a query.
func ClassifyTaskRole(query, explicitRole string) string {
	if strings.TrimSpace(explicitRole) != "" {
		r := strings.ToLower(strings.TrimSpace(explicitRole))
		for _, v := range ValidRoles {
			if r == v {
				return v
			}
		}
	}
	lower := strings.ToLower(strings.TrimSpace(query))
	if lower == "" {
		return RoleDefault
	}
	for _, w := range []string{"plan", "design", "architect", "approach", "strategy", "break down"} {
		if strings.Contains(lower, w) {
			return RolePlan
		}
	}
	for _, w := range []string{"review", "audit", "bug", "security", "check diff"} {
		if strings.Contains(lower, w) {
			return RoleReview
		}
	}
	for _, w := range []string{"what is", "explain briefly", "why"} {
		if strings.Contains(lower, w) {
			return RoleQuick
		}
	}
	for _, w := range []string{"implement", "add ", "fix ", "refactor", "write ", "create ", "update ", "patch"} {
		if strings.Contains(lower, w) {
			return RoleImplement
		}
	}
	if len(strings.Fields(lower)) <= 3 {
		return RoleQuick
	}
	return RoleDefault
}

// PickProfile selects a profile for a role, preferring IsDefault on ties and
// falling back to default role / IsDefault / first profile.
func PickProfile(profiles []config.ProviderProfile, role string) (config.ProviderProfile, bool) {
	if len(profiles) == 0 {
		return config.ProviderProfile{}, false
	}
	var matches []config.ProviderProfile
	for _, p := range profiles {
		for _, r := range p.Roles {
			if strings.EqualFold(r, role) {
				matches = append(matches, p)
				break
			}
		}
	}
	if len(matches) > 0 {
		for _, p := range matches {
			if p.IsDefault {
				return p, true
			}
		}
		return matches[0], true
	}
	for _, p := range profiles {
		for _, r := range p.Roles {
			if strings.EqualFold(r, RoleDefault) {
				return p, true
			}
		}
	}
	for _, p := range profiles {
		if p.IsDefault {
			return p, true
		}
	}
	return profiles[0], true
}

func resolveSecret(prof config.ProviderProfile, ks config.SecretStore) string {
	secret, err := config.ResolveSecret(prof, ks)
	if err != nil {
		return ""
	}
	return secret
}

// RunOrchestrated runs plan -> implement (-> optional review) when mode is
// "auto", task role is "implement", and a distinct plan profile exists.
// Otherwise it makes a single call to the best matching profile.
func RunOrchestrated(ctx context.Context, req Request) (Result, error) {
	var res Result
	if req.Factory == nil {
		return res, fmt.Errorf("no provider factory available")
	}
	if len(req.Profiles) == 0 {
		return res, fmt.Errorf("no provider profile available")
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "auto"
	}
	role := ClassifyTaskRole(req.Query, req.ExplicitRole)

	singleCall := func(pickRole string) (Result, error) {
		prof, ok := PickProfile(req.Profiles, pickRole)
		if !ok {
			return res, fmt.Errorf("no provider profile available")
		}
		prov, err := req.Factory(prof, resolveSecret(prof, req.Secrets))
		if err != nil {
			return res, err
		}
		start := time.Now()
		resp, err := prov.Generate(ctx, llm.Request{
			Model:     prof.Model,
			System:    req.System,
			Messages:  req.Messages,
			MaxTokens: req.MaxTokens,
		})
		if err != nil {
			return res, err
		}
		res.Answer = resp.Content
		res.Steps = append(res.Steps, StepTrace{
			Role:      role,
			Profile:   prof.Name,
			Model:     prof.Model,
			LatencyMs: time.Since(start).Milliseconds(),
			Tokens:    resp.OutTokens,
		})
		res.ReasoningSummary = FormatStepPill(res.Steps)
		return res, nil
	}

	if mode != "auto" || role != RoleImplement {
		return singleCall(role)
	}

	planProf, planOk := PickProfile(req.Profiles, RolePlan)
	implProf, implOk := PickProfile(req.Profiles, RoleImplement)
	if !planOk || !implOk || planProf.ID == implProf.ID {
		return singleCall(RoleImplement)
	}

	// Step 1: plan
	planProv, err := req.Factory(planProf, resolveSecret(planProf, req.Secrets))
	if err != nil {
		return res, err
	}
	start := time.Now()
	planResp, err := planProv.Generate(ctx, llm.Request{
		Model:     planProf.Model,
		System:    "You are a planning assistant. Produce a crisp 3-6 bullet plan.",
		Messages:  req.Messages,
		MaxTokens: 500,
	})
	if err != nil {
		return res, err
	}
	res.Plan = planResp.Content
	res.Steps = append(res.Steps, StepTrace{
		Role:      RolePlan,
		Profile:   planProf.Name,
		Model:     planProf.Model,
		LatencyMs: time.Since(start).Milliseconds(),
		Tokens:    planResp.OutTokens,
	})

	// Step 2: implement (receives plan output)
	implProv, err := req.Factory(implProf, resolveSecret(implProf, req.Secrets))
	if err != nil {
		return res, err
	}
	implMsgs := append([]llm.ChatMessage{}, req.Messages...)
	implMsgs = append(implMsgs, llm.ChatMessage{Role: "assistant", Content: "Plan:\n" + planResp.Content})
	start = time.Now()
	implResp, err := implProv.Generate(ctx, llm.Request{
		Model:     implProf.Model,
		System:    req.System,
		Messages:  implMsgs,
		MaxTokens: req.MaxTokens,
	})
	if err != nil {
		return res, err
	}
	res.Answer = implResp.Content
	res.Steps = append(res.Steps, StepTrace{
		Role:      RoleImplement,
		Profile:   implProf.Name,
		Model:     implProf.Model,
		LatencyMs: time.Since(start).Milliseconds(),
		Tokens:    implResp.OutTokens,
	})

	// Step 3: optional review if a distinct review profile exists and reply has a diff.
	if strings.Contains(implResp.Content, "```diff") || strings.Contains(implResp.Content, "--- ") {
		reviewProf, reviewOk := PickProfile(req.Profiles, RoleReview)
		if reviewOk && reviewProf.ID != implProf.ID && reviewProf.ID != planProf.ID {
			if revProv, err := req.Factory(reviewProf, resolveSecret(reviewProf, req.Secrets)); err == nil {
				start = time.Now()
				if revResp, err := revProv.Generate(ctx, llm.Request{
					Model:     reviewProf.Model,
					System:    "You are a reviewer. Check logic and risks briefly.",
					Messages:  []llm.ChatMessage{{Role: "user", Content: implResp.Content}},
					MaxTokens: 350,
				}); err == nil {
					res.Review = revResp.Content
					res.Steps = append(res.Steps, StepTrace{
						Role:      RoleReview,
						Profile:   reviewProf.Name,
						Model:     reviewProf.Model,
						LatencyMs: time.Since(start).Milliseconds(),
						Tokens:    revResp.OutTokens,
					})
				}
			}
		}
	}

	res.ReasoningSummary = FormatStepPill(res.Steps)
	return res, nil
}

// FormatStepPill formats step traces as "plan: claude-plan → implement: work-gemini".
func FormatStepPill(steps []StepTrace) string {
	parts := make([]string, 0, len(steps))
	for _, st := range steps {
		parts = append(parts, fmt.Sprintf("%s: %s", st.Role, st.Profile))
	}
	return strings.Join(parts, " → ")
}

// RunParallelLanes runs left and right lanes concurrently with clean cancellation.
func RunParallelLanes(ctx context.Context, leftProf, rightProf, mergeProfile config.ProviderProfile, req Request, onEvent func(lane, status string)) (LaneResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	factory := req.Factory
	if factory == nil {
		factory = func(p config.ProviderProfile, secret string) (llm.Provider, error) {
			return llm.NewMockProvider(), nil
		}
	}
	if onEvent == nil {
		onEvent = req.OnEvent
	}

	var (
		lr       LaneResult
		wg       sync.WaitGroup
		mu       sync.Mutex
		leftErr  error
		rightErr error
	)

	runLane := func(prof config.ProviderProfile, label string) {
		defer wg.Done()
		if onEvent != nil {
			onEvent(label, "running")
		}
		prov, err := factory(prof, resolveSecret(prof, req.Secrets))
		if err != nil {
			if onEvent != nil {
				onEvent(label, "error")
			}
			mu.Lock()
			if label == "left" {
				leftErr = err
			} else {
				rightErr = err
			}
			mu.Unlock()
			return
		}
		start := time.Now()
		resp, err := prov.Generate(ctx, llm.Request{
			Model:     prof.Model,
			System:    req.System,
			Messages:  req.Messages,
			MaxTokens: req.MaxTokens,
		})
		if err != nil {
			if onEvent != nil {
				onEvent(label, "error")
			}
			mu.Lock()
			if label == "left" {
				leftErr = err
			} else {
				rightErr = err
			}
			mu.Unlock()
			return
		}
		mu.Lock()
		if label == "left" {
			lr.Left = resp.Content
		} else {
			lr.Right = resp.Content
		}
		lr.Steps = append(lr.Steps, StepTrace{
			Role:      label,
			Profile:   prof.Name,
			Model:     prof.Model,
			LatencyMs: time.Since(start).Milliseconds(),
			Tokens:    resp.OutTokens,
		})
		mu.Unlock()
		if onEvent != nil {
			onEvent(label, "done")
		}
	}

	wg.Add(2)
	go runLane(leftProf, "left")
	go runLane(rightProf, "right")
	wg.Wait()

	if leftErr != nil {
		return lr, leftErr
	}
	if rightErr != nil {
		return lr, rightErr
	}

	// Build center merged result (auto-combine identical lines, mark differences).
	lr.Center, lr.Conflicts = autoMergeLines(lr.Left, lr.Right)
	_ = mergeProfile
	return lr, nil
}

func autoMergeLines(left, right string) (string, int) {
	ll := strings.Split(strings.TrimRight(left, "\n"), "\n")
	rl := strings.Split(strings.TrimRight(right, "\n"), "\n")
	max := len(ll)
	if len(rl) > max {
		max = len(rl)
	}
	var out []string
	conflicts := 0
	for i := 0; i < max; i++ {
		var l, r string
		if i < len(ll) {
			l = ll[i]
		}
		if i < len(rl) {
			r = rl[i]
		}
		switch {
		case l == r:
			out = append(out, l)
		case strings.TrimSpace(l) == "":
			out = append(out, r)
		case strings.TrimSpace(r) == "":
			out = append(out, l)
		default:
			conflicts++
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n"), conflicts
}
