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

// SharedSummaryEntry is one compact, git-diffable record in .cos/wiki/summaries.json.
// Keying by (slug, content_hash) lets teammates reuse summaries for 0 tokens when
// unchanged modules match after a pull or branch switch.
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

// SharedSummaryCache is the team-shareable cache stored at .cos/wiki/summaries.json.
type SharedSummaryCache struct {
	Version int                           `json:"version"`
	Entries map[string]SharedSummaryEntry `json:"entries"`
}

func sharedCachePath(repoRoot string) string {
	return filepath.Join(repoRoot, ".cos", "wiki", "summaries.json")
}

// LoadSharedSummaryCache reads .cos/wiki/summaries.json (returns an empty cache if absent).
func LoadSharedSummaryCache(repoRoot string) SharedSummaryCache {
	var c SharedSummaryCache
	c.Version = 1
	c.Entries = map[string]SharedSummaryEntry{}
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

// SaveSharedSummaryEntry upserts a compact summary record into .cos/wiki/summaries.json
// with deterministic sorted keys so git diffs across teammates stay minimal.
func SaveSharedSummaryEntry(repoRoot string, entry SharedSummaryEntry) error {
	if strings.TrimSpace(entry.Slug) == "" || strings.TrimSpace(entry.Summary) == "" {
		return nil
	}
	c := LoadSharedSummaryCache(repoRoot)
	c.Entries[entry.Slug] = entry

	keys := make([]string, 0, len(c.Entries))
	for k := range c.Entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	ordered := make(map[string]SharedSummaryEntry, len(keys))
	for _, k := range keys {
		ordered[k] = c.Entries[k]
	}
	c.Entries = ordered

	if err := os.MkdirAll(filepath.Dir(sharedCachePath(repoRoot)), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	_, err = writeIfChanged(sharedCachePath(repoRoot), string(b)+"\n")
	return err
}

// LookupSharedSummary returns a cached summary only when the structural content_hash matches.
func LookupSharedSummary(repoRoot, slug, contentHash string) (SharedSummaryEntry, bool) {
	if slug == "" || contentHash == "" {
		return SharedSummaryEntry{}, false
	}
	c := LoadSharedSummaryCache(repoRoot)
	e, ok := c.Entries[slug]
	if !ok || e.ContentHash != contentHash || strings.TrimSpace(e.Summary) == "" {
		return SharedSummaryEntry{}, false
	}
	return e, true
}

// HydrateSharedSummaries materializes hash-matching entries from the team-shared
// .cos/wiki/summaries.json into local .cos/wiki/summaries/<slug>.md files, .state.json,
// and SQLite memory_notes/memory_fts at 0 AI tokens.
func HydrateSharedSummaries(ctx context.Context, db *store.DB, repoRoot string) int {
	cache := LoadSharedSummaryCache(repoRoot)
	if len(cache.Entries) == 0 {
		return 0
	}
	pk, ok := LoadKnowledge(repoRoot)
	if !ok || len(pk.Modules) == 0 {
		return 0
	}
	st := loadSummaryState(repoRoot)
	hydrated := 0
	for _, m := range pk.Modules {
		h := moduleStructuralHash(m)
		entry, ok := cache.Entries[m.Slug]
		if !ok || entry.ContentHash != h || strings.TrimSpace(entry.Summary) == "" {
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
