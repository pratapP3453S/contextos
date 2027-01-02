package orchestrator

import (
	"fmt"
	"strings"
)

// ComplexitySignals combines real structural repo signals with lightweight prompt cues
// so vague prompts like "fix this" on high-risk files still route accurately (0 AI tokens).
type ComplexitySignals struct {
	Query          string
	MaxCallers     int
	ModulesTouched int
	HasAvoid       bool
}

// ComplexityDecision is the deterministic effort and role recommendation.
type ComplexityDecision struct {
	Effort string // low | medium | high
	Role   string // quick | implement | plan
	Reason string
}

// ClassifyComplexity chooses an effort level and role using structural signals first
// and lightweight wording cues second.
func ClassifyComplexity(s ComplexitySignals) ComplexityDecision {
	var reasons []string
	if s.HasAvoid {
		reasons = append(reasons, "[AVOID] lesson on target")
	}
	if s.MaxCallers >= 5 {
		reasons = append(reasons, fmt.Sprintf("%d downstream callers", s.MaxCallers))
	}
	if s.ModulesTouched >= 3 {
		reasons = append(reasons, fmt.Sprintf("%d modules touched", s.ModulesTouched))
	}
	if len(reasons) > 0 {
		return ComplexityDecision{
			Effort: "high",
			Role:   "plan",
			Reason: strings.Join(reasons, ", "),
		}
	}

	q := strings.ToLower(strings.TrimSpace(s.Query))
	for _, kw := range []string{"architect", "migrate", "redesign", "security", "auth", "refactor entire", "schema", "concurrency", "deadlock", "race condition"} {
		if strings.Contains(q, kw) {
			return ComplexityDecision{
				Effort: "high",
				Role:   "plan",
				Reason: "high-impact task (" + kw + ")",
			}
		}
	}
	for _, kw := range []string{"explain", "what is", "where is", "how does", "short answer", "one line", "summary", "list "} {
		if strings.Contains(q, kw) && s.MaxCallers <= 2 && s.ModulesTouched <= 1 {
			return ComplexityDecision{
				Effort: "low",
				Role:   "quick",
				Reason: "read-only question",
			}
		}
	}
	return ComplexityDecision{
		Effort: "medium",
		Role:   "implement",
		Reason: "standard scoped task",
	}
}
