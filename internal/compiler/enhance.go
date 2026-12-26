package compiler

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/pratapP3453S/contextos/internal/llm"
)

// EnhancedQuery is the result of the optional cheap first-pass prompt sharpener.
type EnhancedQuery struct {
	Query   string   `json:"rewritten_query"`
	Targets []string `json:"targets"`
}

// EnhanceQuery runs one small LLM pass to turn a vague / zero-anchor query
// into exact search keywords + likely repo paths using .cos/sitemap.json.
// Callers must invoke this ONLY when local lookup found 0 anchors.
func EnhanceQuery(ctx context.Context, provider llm.Provider, model, repoRoot, rawQuery string) (EnhancedQuery, bool) {
	if provider == nil || strings.TrimSpace(rawQuery) == "" {
		return EnhancedQuery{}, false
	}
	sitemapBytes, err := os.ReadFile(filepath.Join(repoRoot, ".cos", "sitemap.json"))
	sitemap := strings.TrimSpace(string(sitemapBytes))
	if err != nil || sitemap == "" {
		sitemap = "{}"
	}
	if len(sitemap) > 3000 {
		sitemap = sitemap[:3000]
	}

	prompt := "Repo sitemap:\n" + sitemap + "\n\nUser query:\n" + rawQuery +
		"\n\nReturn ONLY strict JSON: {\"rewritten_query\":\"concise technical query\",\"targets\":[\"path1\",\"path2\"]}"
	resp, err := provider.Generate(ctx, llm.Request{
		Model:       model,
		System:      "Rewrite vague coding queries into exact repo search terms and likely file paths. Return JSON only.",
		Messages:    []llm.ChatMessage{{Role: "user", Content: prompt}},
		MaxTokens:   250,
		Temperature: 0,
	})
	if err != nil {
		return EnhancedQuery{}, false
	}
	raw := stripCodeFence(resp.Content)
	var eq EnhancedQuery
	if err := json.Unmarshal([]byte(raw), &eq); err != nil {
		return EnhancedQuery{}, false
	}
	eq.Query = strings.TrimSpace(eq.Query)
	if eq.Query == "" && len(eq.Targets) == 0 {
		return EnhancedQuery{}, false
	}
	if eq.Query == "" {
		eq.Query = rawQuery
	}
	return eq, true
}

func stripCodeFence(s string) string {
	t := strings.TrimSpace(s)
	if strings.HasPrefix(t, "```") {
		if nl := strings.IndexByte(t, '\n'); nl >= 0 {
			t = t[nl+1:]
		}
		if end := strings.LastIndex(t, "```"); end >= 0 {
			t = t[:end]
		}
	}
	return strings.TrimSpace(t)
}
