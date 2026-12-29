package wiki

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pratapP3453S/contextos/internal/store"
)

// DefaultAutoDailyTokenBudget caps automatic background wiki enrichment tokens per UTC day.
const DefaultAutoDailyTokenBudget = 50_000

// DefaultAutoDebounce coalesces rapid saves/commits into one tiny background batch.
const DefaultAutoDebounce = 6 * time.Second

// DefaultAutoBatchCap limits how many stale modules are summarized per automatic batch.
const DefaultAutoBatchCap = 3

// SharedSummaryEntry is one compact, git-diffable record stored per (module, content_hash)
// at .cos/wiki/summaries/<slug>-<hash12>.json so parallel developers never conflict.
type SharedSummaryEntry struct {
	Module      string `json:"module"`
	Slug        string `json:"slug"`
	ContentHash string `json:"content_hash"`
	CommitSHA   string `json:"commit_sha,omitempty"`
	Summary     string `json:"summary"`
	Provider    string `json:"provider"`
	Model       string `json:"model,omitempty"`
	UpdatedAt   string `json:"updated_at"`
}

// SharedSummaryCache is the aggregated view of per-module shards (plus legacy
// .cos/wiki/summaries.json when present).
type SharedSummaryCache struct {
	Version int                           `json:"version"`
	Entries map[string]SharedSummaryEntry `json:"entries"`
}

func sharedCachePath(repoRoot string) string {
	return filepath.Join(repoRoot, ".cos", "wiki", "summaries.json")
}

func shortContentHash(contentHash string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(contentHash)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			if b.Len() >= 12 {
				break
			}
		}
	}
	return b.String()
}

func sharedShardPath(repoRoot, slug, contentHash string) string {
	slug = strings.TrimSpace(slug)
	if slug == "" || strings.ContainsAny(slug, `/\`) {
		return ""
	}
	if h := shortContentHash(contentHash); h != "" {
		return filepath.Join(summariesDir(repoRoot), slug+"-"+h+".json")
	}
	return filepath.Join(summariesDir(repoRoot), slug+".json")
}

func readSharedShard(path string) (SharedSummaryEntry, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return SharedSummaryEntry{}, false
	}
	var e SharedSummaryEntry
	if err := json.Unmarshal(raw, &e); err != nil {
		// Gracefully ignore corrupted or Git-conflicted shards so sync/enrich can recover.
		return SharedSummaryEntry{}, false
	}
	if strings.TrimSpace(e.Slug) == "" || strings.TrimSpace(e.Summary) == "" {
		return SharedSummaryEntry{}, false
	}
	return e, true
}

func loadLegacySharedCache(repoRoot string) SharedSummaryCache {
	c := SharedSummaryCache{Version: 1, Entries: map[string]SharedSummaryEntry{}}
	raw, err := os.ReadFile(sharedCachePath(repoRoot))
	if err != nil {
		return c
	}
	_ = json.Unmarshal(raw, &c)
	if c.Entries == nil {
		c.Entries = map[string]SharedSummaryEntry{}
	}
	if c.Version <= 0 {
		c.Version = 1
	}
	return c
}

// LoadSharedSummaryCache reads legacy .cos/wiki/summaries.json (if present) and
// overlays all valid .cos/wiki/summaries/*.json shards (newest UpdatedAt wins per slug).
func LoadSharedSummaryCache(repoRoot string) SharedSummaryCache {
	c := loadLegacySharedCache(repoRoot)
	dirEntries, err := os.ReadDir(summariesDir(repoRoot))
	if err != nil {
		return c
	}
	var shards []SharedSummaryEntry
	for _, de := range dirEntries {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".json") || strings.HasPrefix(de.Name(), "_") {
			continue
		}
		if e, ok := readSharedShard(filepath.Join(summariesDir(repoRoot), de.Name())); ok {
			shards = append(shards, e)
		}
	}
	sort.SliceStable(shards, func(i, j int) bool {
		if shards[i].UpdatedAt != shards[j].UpdatedAt {
			return shards[i].UpdatedAt < shards[j].UpdatedAt
		}
		return shards[i].ContentHash < shards[j].ContentHash
	})
	for _, e := range shards {
		c.Entries[e.Slug] = e
	}
	return c
}

// SaveSharedSummaryEntry atomically writes one content-addressed shard file at
// .cos/wiki/summaries/<slug>-<hash12>.json. Identical (hash, summary) entries
// are skipped so teammates never incur timestamp-only Git diffs.
func SaveSharedSummaryEntry(repoRoot string, entry SharedSummaryEntry) error {
	if strings.TrimSpace(entry.Slug) == "" || strings.TrimSpace(entry.Summary) == "" {
		return nil
	}
	shard := sharedShardPath(repoRoot, entry.Slug, entry.ContentHash)
	if shard == "" {
		return nil
	}
	if existing, ok := readSharedShard(shard); ok &&
		existing.ContentHash == entry.ContentHash &&
		strings.TrimSpace(existing.Summary) == strings.TrimSpace(entry.Summary) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(shard), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return err
	}
	_, err = writeIfChanged(shard, string(b)+"\n")
	return err
}

// LookupSharedSummary checks the exact content-addressed shard file in O(1)
// (falling back to legacy summaries.json) and returns it only on an exact content_hash match.
func LookupSharedSummary(repoRoot, slug, contentHash string) (SharedSummaryEntry, bool) {
	if slug == "" || contentHash == "" {
		return SharedSummaryEntry{}, false
	}
	if shard := sharedShardPath(repoRoot, slug, contentHash); shard != "" {
		if e, ok := readSharedShard(shard); ok && e.Slug == slug && e.ContentHash == contentHash {
			return e, true
		}
	}
	// Fallback: scan any shard whose slug matches in case hash format differed, then legacy cache.
	if dirEntries, err := os.ReadDir(summariesDir(repoRoot)); err == nil {
		for _, de := range dirEntries {
			if de.IsDir() || !strings.HasSuffix(de.Name(), ".json") || !strings.HasPrefix(de.Name(), slug) {
				continue
			}
			if e, ok := readSharedShard(filepath.Join(summariesDir(repoRoot), de.Name())); ok &&
				e.Slug == slug && e.ContentHash == contentHash {
				return e, true
			}
		}
	}
	c := loadLegacySharedCache(repoRoot)
	e, ok := c.Entries[slug]
	if !ok || e.ContentHash != contentHash || strings.TrimSpace(e.Summary) == "" {
		return SharedSummaryEntry{}, false
	}
	return e, true
}

// HydrateSharedSummaries materializes exact hash-matching entries from
// .cos/wiki/summaries/<slug>-<hash12>.json (or legacy summaries.json) into local
// .cos/wiki/summaries/<slug>.md files, .state.json, and SQLite memory_notes/memory_fts at 0 AI tokens.
func HydrateSharedSummaries(ctx context.Context, db *store.DB, repoRoot string) int {
	pk, ok := LoadKnowledge(repoRoot)
	if !ok || len(pk.Modules) == 0 {
		return 0
	}
	st := loadSummaryState(repoRoot)
	hydrated := 0
	for _, m := range pk.Modules {
		h := moduleStructuralHash(m)
		entry, ok := LookupSharedSummary(repoRoot, m.Slug, h)
		if !ok {
			continue
		}
		sumPath := filepath.Join(summariesDir(repoRoot), m.Slug+".md")
		if st.Hashes[m.Slug] == h {
			if _, err := os.Stat(sumPath); err == nil {
				continue
			}
		}
		if _, err := SaveModuleSummaryAtCommit(ctx, db, repoRoot, m.Name, entry.Summary, entry.Provider, entry.Model, entry.CommitSHA); err == nil {
			hydrated++
		}
	}
	return hydrated
}

// AutoBudget tracks daily token spend for automatic background wiki enrichment.
type AutoBudget struct {
	DayUTC   string `json:"day_utc"`
	Used     int    `json:"used"`
	DailyCap int    `json:"daily_cap"`
}

func autoBudgetPath(repoRoot string) string {
	return filepath.Join(repoRoot, ".cos", "wiki", ".auto-budget.json")
}

func loadAutoBudget(repoRoot string, dailyCap int) AutoBudget {
	if dailyCap <= 0 {
		dailyCap = DefaultAutoDailyTokenBudget
	}
	today := time.Now().UTC().Format("2006-01-02")
	b := AutoBudget{DayUTC: today, DailyCap: dailyCap}
	raw, err := os.ReadFile(autoBudgetPath(repoRoot))
	if err != nil {
		return b
	}
	var saved AutoBudget
	if json.Unmarshal(raw, &saved) == nil && saved.DayUTC == today {
		b.Used = saved.Used
	}
	return b
}

// CanSpendAutoTokens returns true when the daily background budget still has room.
func CanSpendAutoTokens(repoRoot string, dailyCap int) bool {
	b := loadAutoBudget(repoRoot, dailyCap)
	return b.Used < b.DailyCap
}

// RecordAutoTokensSpent records background enrichment tokens consumed today (UTC).
func RecordAutoTokensSpent(repoRoot string, tokens, dailyCap int) {
	if tokens <= 0 {
		return
	}
	b := loadAutoBudget(repoRoot, dailyCap)
	b.Used += tokens
	if err := os.MkdirAll(filepath.Dir(autoBudgetPath(repoRoot)), 0o755); err != nil {
		return
	}
	if raw, err := json.MarshalIndent(b, "", "  "); err == nil {
		_ = os.WriteFile(autoBudgetPath(repoRoot), raw, 0o644)
	}
}

// AutoEnrichJob describes one coalesced background enrichment batch.
type AutoEnrichJob struct {
	Modules   []string
	CommitSHA string
	Diffs     map[string]string
}

// AutoEnrichRunner executes one debounced, single-flight batch.
type AutoEnrichRunner func(ctx context.Context, job AutoEnrichJob) error

// AutoEnrichQueue debounces rapid commits/syncs, enforces max concurrency 1,
// caps batch size, and backs off exponentially on provider errors.
type AutoEnrichQueue struct {
	mu           sync.Mutex
	debounce     time.Duration
	batchCap     int
	runner       AutoEnrichRunner
	pending      []string
	pendingSet   map[string]bool
	pendingDiffs map[string]string
	lastSHA      string
	timer        *time.Timer
	running      bool
	failCount    int
	nextAllowed  time.Time
	nowFn        func() time.Time
	stopped      bool
	ctx          context.Context
	cancel       context.CancelFunc
}

// NewAutoEnrichQueue creates a background debounced queue with single-flight protection.
func NewAutoEnrichQueue(debounce time.Duration, batchCap int, runner AutoEnrichRunner) *AutoEnrichQueue {
	if debounce <= 0 {
		debounce = DefaultAutoDebounce
	}
	if batchCap <= 0 {
		batchCap = DefaultAutoBatchCap
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &AutoEnrichQueue{
		debounce:     debounce,
		batchCap:     batchCap,
		runner:       runner,
		pendingSet:   map[string]bool{},
		pendingDiffs: map[string]string{},
		nowFn:        time.Now,
		ctx:          ctx,
		cancel:       cancel,
	}
}

// Enqueue adds touched modules (touch-first priority) and schedules a debounced flush.
func (q *AutoEnrichQueue) Enqueue(modules []string, commitSHA string, diffs map[string]string) {
	if q == nil || q.runner == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.stopped {
		return
	}
	added := false
	for _, m := range modules {
		m = strings.TrimSpace(m)
		if m == "" || q.pendingSet[m] {
			continue
		}
		q.pendingSet[m] = true
		q.pending = append(q.pending, m)
		added = true
	}
	if commitSHA != "" {
		q.lastSHA = commitSHA
	}
	for k, v := range diffs {
		if strings.TrimSpace(v) != "" {
			q.pendingDiffs[k] = v
		}
	}
	if !added && len(q.pending) == 0 {
		return
	}
	q.scheduleLocked(q.debounce)
}

func (q *AutoEnrichQueue) scheduleLocked(delay time.Duration) {
	if q.stopped {
		return
	}
	if wait := time.Until(q.nextAllowed); wait > delay {
		delay = wait
	}
	if q.timer != nil {
		q.timer.Stop()
	}
	q.timer = time.AfterFunc(delay, q.flush)
}

func (q *AutoEnrichQueue) flush() {
	q.mu.Lock()
	if q.stopped || q.running || len(q.pending) == 0 {
		q.mu.Unlock()
		return
	}
	if now := q.nowFn(); now.Before(q.nextAllowed) {
		q.scheduleLocked(q.nextAllowed.Sub(now))
		q.mu.Unlock()
		return
	}
	limit := q.batchCap
	if len(q.pending) < limit {
		limit = len(q.pending)
	}
	batch := append([]string(nil), q.pending[:limit]...)
	q.pending = q.pending[limit:]
	for _, m := range batch {
		delete(q.pendingSet, m)
	}
	diffs := make(map[string]string, len(q.pendingDiffs))
	for k, v := range q.pendingDiffs {
		diffs[k] = v
		delete(q.pendingDiffs, k)
	}
	job := AutoEnrichJob{
		Modules:   batch,
		CommitSHA: q.lastSHA,
		Diffs:     diffs,
	}
	q.running = true
	ctx := q.ctx
	q.mu.Unlock()

	err := q.runner(ctx, job)

	q.mu.Lock()
	q.running = false
	if err != nil && ctx.Err() == nil {
		q.failCount++
		backoff := 30 * time.Second << (q.failCount - 1)
		if backoff > 15*time.Minute {
			backoff = 15 * time.Minute
		}
		q.nextAllowed = q.nowFn().Add(backoff)
	} else if err == nil {
		q.failCount = 0
		q.nextAllowed = time.Time{}
	}
	if len(q.pending) > 0 && !q.stopped {
		q.scheduleLocked(q.debounce)
	}
	q.mu.Unlock()
}

// Stop cancels pending timers and the queue context cleanly.
func (q *AutoEnrichQueue) Stop() {
	if q == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.stopped = true
	if q.timer != nil {
		q.timer.Stop()
		q.timer = nil
	}
	q.cancel()
}
