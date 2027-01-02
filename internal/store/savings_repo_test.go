package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestWeeklyTokenSavings(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	// Ignores non-saving events.
	if err := db.RecordTokenSavings(ctx, "mcp", 500, 300); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordTokenSavings(ctx, "mcp", 200, 1000); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordTokenSavings(ctx, "cli", 300, 900); err != nil {
		t.Fatal(err)
	}

	ws, err := db.GetWeeklyTokenSavings(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if ws.Queries != 2 || ws.SavedTokens != 1400 || ws.BaselineTokens != 1900 {
		t.Fatalf("unexpected weekly savings: %+v", ws)
	}
	if ws.SavedPct < 73 || ws.SavedPct > 74 {
		t.Fatalf("expected ~73.7%% saved, got %.2f%%", ws.SavedPct)
	}
}
