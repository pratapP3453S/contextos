package wiki

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func writeTestKnowledge(t *testing.T, repo string, pk ProjectKnowledge) {
	t.Helper()
	cosWiki := filepath.Join(repo, ".cos", "wiki")
	if err := os.MkdirAll(cosWiki, 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := json.MarshalIndent(pk, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cosWiki, "knowledge.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSharedSummaryCacheAndDeltaEnrich(t *testing.T) {
	repo := t.TempDir()
	pk := ProjectKnowledge{
		Name: "demo",
		Modules: []ModuleKnowledge{{
			Name:       "billing",
			Slug:       "billing",
			FileCount:  2,
			Roles:      []string{"service"},
			KeyFiles:   []string{"billing/charge.go"},
			TopSymbols: []string{"Charge"},
		}},
	}
	writeTestKnowledge(t, repo, pk)

	// Pre-populate team-shared cache with matching content hash.
	hash := moduleStructuralHash(pk.Modules[0])
	if err := SaveSharedSummaryEntry(repo, SharedSummaryEntry{
		Module:      "billing",
		Slug:        "billing",
		ContentHash: hash,
		CommitSHA:   "abc1234",
		Summary:     "- Handles customer charges.",
		Provider:    "openrouter",
		Model:       "quick-m",
		UpdatedAt:   time.Now().UTC().Format(time.RFC3339),
	}); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	var lastPrompt string
	fake := func(ctx context.Context, sys, prompt string) (string, error) {
		calls.Add(1)
		lastPrompt = prompt
		return "- Handles customer charges and refunds.", nil
	}

	// Matching hash hits shared cache -> 0 AI calls!
	st1, err := EnrichWiki(context.Background(), nil, repo, "openrouter", "quick-m", fake, EnrichOptions{MaxModules: 5})
	if err != nil {
		t.Fatal(err)
	}
	if st1.CacheHits != 1 || st1.Updated != 0 || calls.Load() != 0 {
		t.Fatalf("expected 1 cache hit and 0 AI calls, got stats=%+v calls=%d", st1, calls.Load())
	}

	// Modify module symbol -> hash changes -> delta prompt uses previous summary + diff.
	pk.Modules[0].TopSymbols = append(pk.Modules[0].TopSymbols, "Refund")
	writeTestKnowledge(t, repo, pk)
	st2, err := EnrichWiki(context.Background(), nil, repo, "openrouter", "quick-m", fake, EnrichOptions{
		MaxModules:   5,
		CommitSHA:    "def5678",
		DiffByModule: map[string]string{"billing": "+func Refund() {}"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if st2.Updated != 1 || calls.Load() != 1 {
		t.Fatalf("expected 1 delta update, got stats=%+v calls=%d", st2, calls.Load())
	}
	if !strings.Contains(lastPrompt, "Previous summary:") || !strings.Contains(lastPrompt, "+func Refund() {}") {
		t.Fatalf("expected delta prompt with previous summary and diff, got:\n%s", lastPrompt)
	}
	e, ok := LookupSharedSummary(repo, "billing", moduleStructuralHash(pk.Modules[0]))
	if !ok || e.CommitSHA != "def5678" {
		t.Fatalf("shared cache not updated with new commit SHA: %+v ok=%v", e, ok)
	}
}

func TestContentAddressedShardsParallelDevsAndLegacyFallback(t *testing.T) {
	repo := t.TempDir()
	pk := ProjectKnowledge{
		Name: "demo",
		Modules: []ModuleKnowledge{{
			Name: "billing", Slug: "billing", FileCount: 2, TopSymbols: []string{"Charge"},
		}},
	}
	writeTestKnowledge(t, repo, pk)
	hashA := "aaaa111122223333"
	hashB := "bbbb444455556666"

	// Two parallel devs modify the same module differently -> distinct shards, zero conflict.
	if err := SaveSharedSummaryEntry(repo, SharedSummaryEntry{
		Module: "billing", Slug: "billing", ContentHash: hashA,
		Summary: "- Dev A billing.", Provider: "mock", UpdatedAt: "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	if err := SaveSharedSummaryEntry(repo, SharedSummaryEntry{
		Module: "billing", Slug: "billing", ContentHash: hashB,
		Summary: "- Dev B billing.", Provider: "mock", UpdatedAt: "2026-01-02T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}

	// Both exact hashes resolve cleanly with zero cross-overwrite!
	if a, ok := LookupSharedSummary(repo, "billing", hashA); !ok || a.Summary != "- Dev A billing." {
		t.Fatalf("hashA lookup failed: %+v ok=%v", a, ok)
	}
	if b, ok := LookupSharedSummary(repo, "billing", hashB); !ok || b.Summary != "- Dev B billing." {
		t.Fatalf("hashB lookup failed: %+v ok=%v", b, ok)
	}

	// Identical (hash, summary) skips rewrite so UpdatedAt does not churn Git diffs.
	if err := SaveSharedSummaryEntry(repo, SharedSummaryEntry{
		Module: "billing", Slug: "billing", ContentHash: hashA,
		Summary: "- Dev A billing.", Provider: "mock", UpdatedAt: "2099-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	if a, ok := LookupSharedSummary(repo, "billing", hashA); !ok || a.UpdatedAt != "2026-01-01T00:00:00Z" {
		t.Fatalf("expected unchanged shard to skip timestamp churn, got %+v", a)
	}

	// Conflicted/corrupted shard does not crash lookup or load; PruneWiki cleans stale + bad shards.
	badShard := filepath.Join(summariesDir(repo), "billing-deadbeef0000.json")
	if err := os.WriteFile(badShard, []byte("<<<<<<< HEAD\n{bad json\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := LookupSharedSummary(repo, "billing", "deadbeef0000"); ok {
		t.Fatal("expected conflicted shard to be ignored safely")
	}
	removed, err := PruneWiki(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 3 {
		t.Fatalf("expected 3 stale/conflicted shards pruned, got %v", removed)
	}

	// Legacy summaries.json fallback still works.
	legacy := SharedSummaryCache{
		Version: 1,
		Entries: map[string]SharedSummaryEntry{
			"legacy": {Module: "legacy", Slug: "legacy", ContentHash: "cccc999900001111", Summary: "- Legacy summary.", Provider: "mock"},
		},
	}
	b, _ := json.Marshal(legacy)
	if err := os.WriteFile(sharedCachePath(repo), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ok := LookupSharedSummary(repo, "legacy", "cccc999900001111"); !ok || got.Summary != "- Legacy summary." {
		t.Fatalf("legacy fallback failed: %+v ok=%v", got, ok)
	}
}

func TestAutoBudgetAndQueueCoalesce(t *testing.T) {
	repo := t.TempDir()
	if !CanSpendAutoTokens(repo, 100) {
		t.Fatal("fresh budget should allow spend")
	}
	RecordAutoTokensSpent(repo, 100, 100)
	if CanSpendAutoTokens(repo, 100) {
		t.Fatal("exhausted budget should block spend")
	}

	var mu sync.Mutex
	var batches [][]string
	var active, maxActive atomic.Int32
	done := make(chan struct{}, 4)

	q := NewAutoEnrichQueue(30*time.Millisecond, 2, func(ctx context.Context, job AutoEnrichJob) error {
		cur := active.Add(1)
		for {
			prev := maxActive.Load()
			if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
		mu.Lock()
		batches = append(batches, job.Modules)
		mu.Unlock()
		active.Add(-1)
		done <- struct{}{}
		return nil
	})
	defer q.Stop()

	q.Enqueue([]string{"a", "b"}, "sha1", nil)
	q.Enqueue([]string{"b", "c"}, "sha2", nil) // coalesces duplicate "b"

	<-done
	<-done
	mu.Lock()
	defer mu.Unlock()
	if maxActive.Load() != 1 {
		t.Fatalf("expected single-flight concurrency 1, got %d", maxActive.Load())
	}
	if len(batches) != 2 || len(batches[0]) != 2 || len(batches[1]) != 1 {
		t.Fatalf("expected batches [a,b] and [c], got %+v", batches)
	}
}
