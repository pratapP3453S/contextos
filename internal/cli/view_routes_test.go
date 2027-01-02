package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadViewAPILinks(t *testing.T) {
	repo := t.TempDir()
	mustWrite := func(rel, body string) {
		p := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("backend/orders.controller.ts", `
@Controller('api/orders')
export class OrdersController {
  @Get(':id')
  getOne() {}
}
`)
	mustWrite("frontend/orders.ts", "export const loadOrder = (id: string) => fetch(`/api/orders/${id}`);\n")
	mustWrite("svc/health.go", `mux.HandleFunc("GET /health", handleHealth)`)
	mustWrite("web/health.js", `axios.get("/health")`)

	links, mermaid := loadViewAPILinks(repo, []string{
		"backend/orders.controller.ts",
		"frontend/orders.ts",
		"svc/health.go",
		"web/health.js",
	})
	matched := 0
	for _, l := range links {
		if l.Matched {
			matched++
		}
	}
	if matched != 2 {
		t.Fatalf("expected 2 matched API links, got %d (%+v)", matched, links)
	}
	if !strings.Contains(mermaid, "flowchart LR") || !strings.Contains(mermaid, "/api/orders/:param") {
		t.Fatalf("unexpected API mermaid:\n%s", mermaid)
	}
}
