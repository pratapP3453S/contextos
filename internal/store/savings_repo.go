package store

import (
	"context"
	"time"
)

// WeeklyTokenSavings aggregates real tokens saved over a rolling window.
type WeeklyTokenSavings struct {
	Queries        int     `json:"queries"`
	UsedTokens     int     `json:"used_tokens"`
	BaselineTokens int     `json:"baseline_tokens"`
	SavedTokens    int     `json:"saved_tokens"`
	SavedPct       float64 `json:"saved_pct"`
}

func ensureSavingsTable(ctx context.Context, d *DB) error {
	_, err := d.SQL.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS token_savings_log (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    source          TEXT NOT NULL DEFAULT '',
    used_tokens     INTEGER NOT NULL DEFAULT 0,
    baseline_tokens INTEGER NOT NULL DEFAULT 0,
    saved_tokens    INTEGER NOT NULL DEFAULT 0,
    created_at      INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_token_savings_created ON token_savings_log(created_at DESC);`)
	return err
}

// RecordTokenSavings persists one real context-packing saving event.
// Ignores events with no positive saving so totals never inflate.
func (d *DB) RecordTokenSavings(ctx context.Context, source string, usedTokens, baselineTokens int) error {
	if usedTokens < 0 || baselineTokens <= usedTokens {
		return nil
	}
	if err := ensureSavingsTable(ctx, d); err != nil {
		return err
	}
	saved := baselineTokens - usedTokens
	_, err := d.SQL.ExecContext(ctx,
		`INSERT INTO token_savings_log(source, used_tokens, baseline_tokens, saved_tokens, created_at) VALUES(?, ?, ?, ?, ?)`,
		source, usedTokens, baselineTokens, saved, time.Now().UnixMilli(),
	)
	return err
}

// GetWeeklyTokenSavings returns real cumulative token savings since sinceUnixMs.
// When sinceUnixMs <= 0, defaults to the last 7 days.
func (d *DB) GetWeeklyTokenSavings(ctx context.Context, sinceUnixMs int64) (WeeklyTokenSavings, error) {
	var out WeeklyTokenSavings
	if sinceUnixMs <= 0 {
		sinceUnixMs = time.Now().Add(-7 * 24 * time.Hour).UnixMilli()
	}
	if err := ensureSavingsTable(ctx, d); err != nil {
		return out, err
	}
	err := d.SQL.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(used_tokens), 0), COALESCE(SUM(baseline_tokens), 0), COALESCE(SUM(saved_tokens), 0)
		 FROM token_savings_log WHERE created_at >= ?`,
		sinceUnixMs,
	).Scan(&out.Queries, &out.UsedTokens, &out.BaselineTokens, &out.SavedTokens)
	if err != nil {
		return out, err
	}
	if out.BaselineTokens > 0 {
		out.SavedPct = (float64(out.SavedTokens) / float64(out.BaselineTokens)) * 100
	}
	return out, nil
}
