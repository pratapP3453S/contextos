package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadViewSchemaAndERMermaid(t *testing.T) {
	repo := t.TempDir()
	sql := `
CREATE TABLE users (
  id BIGINT PRIMARY KEY,
  email TEXT NOT NULL
);

CREATE TABLE orders (
  id BIGINT PRIMARY KEY,
  user_id BIGINT REFERENCES users(id),
  total NUMERIC
);
`
	sqlPath := filepath.Join(repo, "db", "schema.sql")
	if err := os.MkdirAll(filepath.Dir(sqlPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sqlPath, []byte(sql), 0o644); err != nil {
		t.Fatal(err)
	}

	tables, er := loadViewSchema(repo, []string{"db/schema.sql"})
	if len(tables) != 2 {
		t.Fatalf("expected 2 tables, got %d (%+v)", len(tables), tables)
	}
	if !strings.Contains(er, "erDiagram") || !strings.Contains(er, "orders }o--|| users") {
		t.Fatalf("unexpected erDiagram:\n%s", er)
	}
}

func TestBuildMermaidSequence(t *testing.T) {
	seq := buildMermaidSequence([]ViewFlowStep{
		{From: "Handler.Serve", To: "Service.Run"},
		{From: "Service.Run", To: "Repo.Save"},
	})
	if !strings.Contains(seq, "sequenceDiagram") || !strings.Contains(seq, "Handler_Serve->>Service_Run") {
		t.Fatalf("unexpected sequenceDiagram:\n%s", seq)
	}
}
