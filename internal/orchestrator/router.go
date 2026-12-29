package orchestrator

import (
	"context"
	"fmt"
	"sort"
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
	InTokens  int    `json:"in_tokens"`
}

// Result is the output of an orchestrated run.
type Result struct {
	Answer           string      `json:"answer"`
	Plan             string      `json:"plan,omitempty"`
	Review           string      `json:"review,omitempty"`
	Model            string      `json:"model,omitempty"`
	Steps            []StepTrace `json:"steps"`
	ReasoningSummary string      `json:"reasoning_summary,omitempty"`
	Warnings         []string    `json:"warnings,omitempty"`
}

// LaneResult is the output of a parallel lane run.
type LaneResult struct {
	Left      string      `json:"left"`
	Right     string      `json:"right"`
	Center    string      `json:"center"`
	Conflicts int         `json:"conflicts"`
	Steps     []StepTrace `json:"steps"`
	Warnings  []string    `json:"warnings,omitempty"`
}

// ProviderFactory builds an llm.Provider from a profile + secret.
type ProviderFactory func(p config.ProviderProfile, secret string) (llm.Provider, error)

// Request is the input to an orchestrated run.
type Request struct {
	Query        string
	System       string
	Messages     []llm.ChatMessage
	Attachments  []llm.Attachment
	MaxTokens    int
	ExplicitRole string
	Profiles     []config.ProviderProfile
	Factory      ProviderFactory
	Secrets      config.SecretStore
	Mode         string
	MergeProfile config.ProviderProfile
	OnEvent      func(lane, status string)
}

func baseMessages(req Request) []llm.ChatMessage {
	if len(req.Messages) > 0 {
		return req.Messages
	}
	if strings.TrimSpace(req.Query) != "" {
		return []llm.ChatMessage{{Role: "user", Content: req.Query}}
	}
	return nil
}

// attachmentsFor keeps PDF inline data only for Gemini; image parts are supported everywhere.
// Returns the original slice without copying when nothing is dropped.
func attachmentsFor(stepLabel, providerName string, atts []llm.Attachment) ([]llm.Attachment, []string) {
	if len(atts) == 0 || strings.EqualFold(providerName, "gemini") {
		return atts, nil
	}
	var (
		out      []llm.Attachment
		warnings []string
		dropped  bool
	)
	for i, a := range atts {
		if a.MIMEType == "application/pdf" {
			if !dropped {
				dropped = true
				out = make([]llm.Attachment, i, len(atts)-1)
				copy(out, atts[:i])
			}
			warnings = append(warnings, fmt.Sprintf("skipped PDF %s for %s (%s): inline PDF requires Gemini", a.Name, stepLabel, providerName))
			continue
		}
		if dropped {
			out = append(out, a)
		}
	}
	if !dropped {
		return atts, nil
	}
	if len(out) == 0 {
		return nil, warnings
	}
	return out, warnings
}

func appendUniqueWarnings(dst *[]string, items []string) {
	for _, w := range items {
		exists := false
		for _, cur := range *dst {
			if cur == w {
				exists = true
				break
			}
		}
		if !exists {
			*dst = append(*dst, w)
		}
	}
}

func appendInstruction(system, extra string) string {
	if strings.TrimSpace(system) == "" {
		return extra
	}
	return system + "\n\n" + extra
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
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	msgs := baseMessages(req)

	singleCall := func(pickRole string) (Result, error) {
		prof, ok := PickProfile(req.Profiles, pickRole)
		if !ok {
			return res, fmt.Errorf("no provider profile available")
		}
		prov, err := req.Factory(prof, resolveSecret(prof, req.Secrets))
		if err != nil {
			return res, err
		}
		keptAtts, attWarnings := attachmentsFor(role, prov.Name(), req.Attachments)
		start := time.Now()
		resp, err := prov.Generate(ctx, llm.Request{
			Model:       prof.Model,
			System:      req.System,
			Messages:    msgs,
			Attachments: keptAtts,
			MaxTokens:   maxTokens,
			Temperature: 0.2,
		})
		if err != nil {
			return res, err
		}
		appendUniqueWarnings(&res.Warnings, attWarnings)
		model := resp.Model
		if model == "" {
			model = prof.Model
		}
		res.Answer = resp.Content
		res.Model = model
		res.Steps = append(res.Steps, StepTrace{
			Role:      role,
			Profile:   prof.Name,
			Model:     model,
			LatencyMs: time.Since(start).Milliseconds(),
			Tokens:    resp.OutTokens,
			InTokens:  resp.InTokens,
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

	fallbackSingle := func() (Result, error) {
		sr, serr := singleCall(RoleImplement)
		if serr == nil {
			sr.ReasoningSummary += " (plan unavailable, ran single model)"
		}
		return sr, serr
	}

	// Step 1: plan (failure falls back to single-shot instead of aborting the turn)
	planProv, err := req.Factory(planProf, resolveSecret(planProf, req.Secrets))
	if err != nil {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		return fallbackSingle()
	}
	planAtts, planWarnings := attachmentsFor(RolePlan, planProv.Name(), req.Attachments)
	start := time.Now()
	planResp, err := planProv.Generate(ctx, llm.Request{
		Model:       planProf.Model,
		System:      appendInstruction(req.System, "Planning step: produce a crisp 3-6 bullet plan for the user's task. Do not write code or diffs yet."),
		Messages:    msgs,
		Attachments: planAtts,
		MaxTokens:   500,
		Temperature: 0.2,
	})
	if err != nil || strings.TrimSpace(planResp.Content) == "" {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		return fallbackSingle()
	}
	appendUniqueWarnings(&res.Warnings, planWarnings)
	res.Plan = planResp.Content
	res.Steps = append(res.Steps, StepTrace{
		Role:      RolePlan,
		Profile:   planProf.Name,
		Model:     planProf.Model,
		LatencyMs: time.Since(start).Milliseconds(),
		Tokens:    planResp.OutTokens,
		InTokens:  planResp.InTokens,
	})

	// Step 2: implement — fold plan into the trailing user turn so messages end on
	// a user instruction (Anthropic prefill / Gemini trailing-model turns break otherwise).
	implProv, err := req.Factory(implProf, resolveSecret(implProf, req.Secrets))
	if err != nil {
		return res, err
	}
	implMsgs := append([]llm.ChatMessage{}, msgs...)
	planBlock := "\n\n## Plan (from planning step — follow it to implement)\n" + strings.TrimSpace(planResp.Content) +
		"\n\nImplement the task now following this plan and all formatting instructions. Do not just repeat the plan."
	if n := len(implMsgs); n > 0 && implMsgs[n-1].Role == "user" {
		implMsgs[n-1].Content += planBlock
	} else {
		implMsgs = append(implMsgs, llm.ChatMessage{Role: "user", Content: "Task: " + req.Query + planBlock})
	}
	implAtts, implWarnings := attachmentsFor(RoleImplement, implProv.Name(), req.Attachments)
	start = time.Now()
	implResp, err := implProv.Generate(ctx, llm.Request{
		Model:       implProf.Model,
		System:      req.System,
		Messages:    implMsgs,
		Attachments: implAtts,
		MaxTokens:   maxTokens,
		Temperature: 0.2,
	})
	if err != nil {
		return res, err
	}
	appendUniqueWarnings(&res.Warnings, implWarnings)
	res.Answer = implResp.Content
	res.Model = implResp.Model
	if res.Model == "" {
		res.Model = implProf.Model
	}
	implTrace := StepTrace{
		Role:      RoleImplement,
		Profile:   implProf.Name,
		Model:     implProf.Model,
		LatencyMs: time.Since(start).Milliseconds(),
		Tokens:    implResp.OutTokens,
		InTokens:  implResp.InTokens,
	}
	if implResp.Model != "" {
		implTrace.Model = implResp.Model
	}
	res.Steps = append(res.Steps, implTrace)

	// Step 3: optional review if a distinct review profile exists and reply has a diff.
	if strings.Contains(implResp.Content, "```diff") || strings.Contains(implResp.Content, "--- ") {
		reviewProf, reviewOk := PickProfile(req.Profiles, RoleReview)
		if reviewOk && reviewProf.ID != implProf.ID && reviewProf.ID != planProf.ID {
			if revProv, err := req.Factory(reviewProf, resolveSecret(reviewProf, req.Secrets)); err == nil {
				start = time.Now()
				if revResp, err := revProv.Generate(ctx, llm.Request{
					Model:  reviewProf.Model,
					System: appendInstruction(req.System, "Reviewer step: check the proposed change for logic bugs and risks briefly."),
					Messages: []llm.ChatMessage{{
						Role:    "user",
						Content: "Review this proposed change. Be brief (bullets), or reply OK if solid.\n\n" + implResp.Content,
					}},
					MaxTokens:   350,
					Temperature: 0.2,
				}); err == nil {
					res.Review = revResp.Content
					res.Steps = append(res.Steps, StepTrace{
						Role:      RoleReview,
						Profile:   reviewProf.Name,
						Model:     reviewProf.Model,
						LatencyMs: time.Since(start).Milliseconds(),
						Tokens:    revResp.OutTokens,
						InTokens:  revResp.InTokens,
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
	rawEvent := onEvent
	if rawEvent == nil {
		rawEvent = req.OnEvent
	}
	var evMu sync.Mutex
	safeEvent := func(lane, status string) {
		if rawEvent != nil {
			evMu.Lock()
			rawEvent(lane, status)
			evMu.Unlock()
		}
	}
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	msgs := baseMessages(req)

	var (
		lr       LaneResult
		wg       sync.WaitGroup
		mu       sync.Mutex
		leftErr  error
		rightErr error
	)

	runLane := func(prof config.ProviderProfile, label string) {
		defer wg.Done()
		safeEvent(label, "running")
		prov, err := factory(prof, resolveSecret(prof, req.Secrets))
		if err == nil {
			laneAtts, laneWarnings := attachmentsFor(label, prov.Name(), req.Attachments)
			var resp llm.Response
			start := time.Now()
			resp, err = prov.Generate(ctx, llm.Request{
				Model:       prof.Model,
				System:      req.System,
				Messages:    msgs,
				Attachments: laneAtts,
				MaxTokens:   maxTokens,
				Temperature: 0.2,
			})
			if err == nil {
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
					InTokens:  resp.InTokens,
				})
				appendUniqueWarnings(&lr.Warnings, laneWarnings)
				mu.Unlock()
				safeEvent(label, "done")
				return
			}
		}
		safeEvent(label, "error")
		mu.Lock()
		if label == "left" {
			leftErr = err
		} else {
			rightErr = err
		}
		mu.Unlock()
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
	if ctx.Err() != nil {
		return lr, ctx.Err()
	}
	sort.Slice(lr.Steps, func(i, j int) bool { return lr.Steps[i].Role < lr.Steps[j].Role })

	// Block-aligned deterministic merge (never interleaves conflicting blocks).
	lr.Center, lr.Conflicts = autoMergeLines(lr.Left, lr.Right)

	// Optional LLM merge when a merge profile is supplied; falls back on error.
	if mergeProfile.Provider != "" {
		safeEvent("merge", "running")
		merged := ""
		if mProv, err := factory(mergeProfile, resolveSecret(mergeProfile, req.Secrets)); err == nil {
			start := time.Now()
			if mResp, mErr := mProv.Generate(ctx, llm.Request{
				Model:       mergeProfile.Model,
				System:      "You are a merge editor. Combine the two candidate answers into one coherent best answer. Never interleave conflicting blocks; keep code/diffs syntactically valid. Output only the merged answer.",
				Messages:    []llm.ChatMessage{{Role: "user", Content: "Task:\n" + req.Query + "\n\n=== CANDIDATE A ===\n" + lr.Left + "\n\n=== CANDIDATE B ===\n" + lr.Right}},
				MaxTokens:   maxTokens,
				Temperature: 0.2,
			}); mErr == nil && strings.TrimSpace(mResp.Content) != "" {
				merged = mResp.Content
				lr.Steps = append(lr.Steps, StepTrace{
					Role:      "merge",
					Profile:   mergeProfile.Name,
					Model:     mergeProfile.Model,
					LatencyMs: time.Since(start).Milliseconds(),
					Tokens:    mResp.OutTokens,
					InTokens:  mResp.InTokens,
				})
			}
		}
		if ctx.Err() != nil {
			return lr, ctx.Err()
		}
		if merged != "" {
			lr.Center = merged
			safeEvent("merge", "done")
		} else {
			safeEvent("merge", "error")
		}
	}
	return lr, nil
}

// LaneBlock is one aligned unit between two lane outputs.
type LaneBlock struct {
	Left  string
	Right string
}

func splitLaneLines(s string) []string {
	trimmed := strings.TrimRight(s, "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

// AlignLaneBlocks aligns two answers with LCS so an inserted block on one side
// doesn't shift-align unrelated lines into false line-by-line conflicts.
func AlignLaneBlocks(left, right string) []LaneBlock {
	ll := splitLaneLines(left)
	rl := splitLaneLines(right)
	n, m := len(ll), len(rl)
	if n == 0 && m == 0 {
		return nil
	}
	// shortcut: O(n*m) LCS table; falls back to positional pairing above 4M cells.
	if n*m > 4_000_000 {
		limit := n
		if m > limit {
			limit = m
		}
		blocks := make([]LaneBlock, 0, limit)
		for i := 0; i < limit; i++ {
			var b LaneBlock
			if i < n {
				b.Left = ll[i]
			}
			if i < m {
				b.Right = rl[i]
			}
			blocks = append(blocks, b)
		}
		return blocks
	}
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if ll[i] == rl[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var blocks []LaneBlock
	var lBuf, rBuf []string
	flush := func() {
		if len(lBuf) == 0 && len(rBuf) == 0 {
			return
		}
		blocks = append(blocks, LaneBlock{Left: strings.Join(lBuf, "\n"), Right: strings.Join(rBuf, "\n")})
		lBuf, rBuf = nil, nil
	}
	for i, j := 0, 0; i < n || j < m; {
		if i < n && j < m && ll[i] == rl[j] {
			flush()
			blocks = append(blocks, LaneBlock{Left: ll[i], Right: rl[j]})
			i++
			j++
			continue
		}
		if j >= m || (i < n && dp[i+1][j] >= dp[i][j+1]) {
			lBuf = append(lBuf, ll[i])
			i++
		} else {
			rBuf = append(rBuf, rl[j])
			j++
		}
	}
	flush()
	return blocks
}

func autoMergeLines(left, right string) (string, int) {
	blocks := AlignLaneBlocks(left, right)
	out := make([]string, 0, len(blocks))
	conflicts := 0
	for _, b := range blocks {
		switch {
		case b.Left == b.Right:
			out = append(out, b.Left)
		case strings.TrimSpace(b.Left) == "":
			out = append(out, b.Right)
		case strings.TrimSpace(b.Right) == "":
			out = append(out, b.Left)
		default:
			conflicts++
			out = append(out, b.Left)
		}
	}
	return strings.Join(out, "\n"), conflicts
}
