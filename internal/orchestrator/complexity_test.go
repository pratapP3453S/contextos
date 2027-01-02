package orchestrator

import "testing"

func TestClassifyComplexityStructuralBeatsVagueWording(t *testing.T) {
	// Even a vague "fix this" prompt on a high-fan-in [AVOID] target routes to high/plan.
	d := ClassifyComplexity(ComplexitySignals{
		Query:          "fix this",
		MaxCallers:     8,
		ModulesTouched: 1,
		HasAvoid:       true,
	})
	if d.Effort != "high" || d.Role != "plan" {
		t.Fatalf("expected high/plan, got %+v", d)
	}

	// Multi-module change -> high/plan.
	d2 := ClassifyComplexity(ComplexitySignals{Query: "update field", ModulesTouched: 3})
	if d2.Effort != "high" || d2.Role != "plan" {
		t.Fatalf("expected high/plan for multi-module, got %+v", d2)
	}

	// Simple read-only question with low blast radius -> low/quick.
	d3 := ClassifyComplexity(ComplexitySignals{Query: "explain what Login does", MaxCallers: 1, ModulesTouched: 1})
	if d3.Effort != "low" || d3.Role != "quick" {
		t.Fatalf("expected low/quick, got %+v", d3)
	}

	// Standard edit -> medium/implement.
	d4 := ClassifyComplexity(ComplexitySignals{Query: "add phone validation", MaxCallers: 2, ModulesTouched: 1})
	if d4.Effort != "medium" || d4.Role != "implement" {
		t.Fatalf("expected medium/implement, got %+v", d4)
	}
}
