package compiler

import (
	"strings"
	"testing"
)

func TestResponseStyleHint(t *testing.T) {
	cases := []struct {
		query string
		want  string
	}{
		{"does jwt expire? one word answer", "ONE word"},
		{"explain pi in one line", "ONE concise line"},
		{"how does auth work? short answer", "short"},
		{"explain workflow point wise", "bullet"},
		{"give me a summary of dms", "summary"},
		{"why is this index used?", "direct answer"},
		{"explain the whole module", "concise and scannable"},
	}
	for _, tc := range cases {
		got := ResponseStyleHint(tc.query)
		if !strings.Contains(got, tc.want) {
			t.Errorf("ResponseStyleHint(%q) = %q, want substring %q", tc.query, got, tc.want)
		}
	}
}
