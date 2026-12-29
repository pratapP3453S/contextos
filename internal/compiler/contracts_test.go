package compiler

import (
	"testing"

	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/store"
)

func TestIsContractPath(t *testing.T) {
	for _, yes := range []string{
		"internal/store/schema.go",
		"db/schema.sql",
		"prisma/schema.prisma",
		"api/user.proto",
		"web/types.ts",
		"web/env.d.ts",
		"internal/auth/interfaces.go",
	} {
		if !isContractPath(yes) {
			t.Errorf("expected %q to be detected as contract path", yes)
		}
	}
	for _, no := range []string{
		"internal/auth/handler.go",
		"internal/auth/service_test.go",
		"web/app.tsx",
		"README.md",
	} {
		if isContractPath(no) {
			t.Errorf("expected %q NOT to be detected as contract path", no)
		}
	}
}

func TestContractFileIDsScopedToTouchedDirs(t *testing.T) {
	cg := &graph.CodeGraph{
		FilesByID: map[int64]store.GraphFile{
			1: {ID: 1, Path: "internal/store/db.go"},
			2: {ID: 2, Path: "internal/store/schema.go"},
			3: {ID: 3, Path: "internal/other/schema.go"}, // untouched dir
			4: {ID: 4, Path: "internal/store/helper.go"}, // not a contract
		},
	}
	got := contractFileIDsForTouchedDirs(cg, map[string]bool{"internal/store": true}, map[int64]bool{1: true}, 4)
	if len(got) != 1 || got[0] != 2 {
		t.Fatalf("expected only internal/store/schema.go (id 2), got %v", got)
	}
}

func TestPackContractFirstPinsSignaturesWithoutDowngradingAnchors(t *testing.T) {
	cg := &graph.CodeGraph{
		FilesByID: map[int64]store.GraphFile{
			1: {ID: 1, Path: "internal/store/service.go"},
			2: {ID: 2, Path: "internal/store/schema.go"},
			3: {ID: 3, Path: "internal/store/helper.go"},
		},
	}
	cands := []ContextCandidate{
		{ItemKind: "file", FileID: 1, DisplayRef: "internal/store/service.go", Priority: 100, FullTokens: 200, SigTokens: 40, FullText: "full-anchor", SignatureText: "sig-anchor"},
		{ItemKind: "file", FileID: 3, DisplayRef: "internal/store/helper.go", Priority: 75, FullTokens: 600, SigTokens: 120, FullText: "full-helper", SignatureText: "sig-helper"},
		{ItemKind: "file", FileID: 2, DisplayRef: "internal/store/schema.go", Priority: 85, FullTokens: 400, SigTokens: 50, FullText: "full-schema", SignatureText: "sig-schema"},
	}
	symKinds := map[int64]string{}

	// Budget 420: 15% cap = 63 tok -> schema.go fits as signature (50 tok) first;
	// remaining 370 tok (333 after PackGreedy's 10% reserve) packs anchor service.go in FULL (200) and helper as signature (120).
	packed, used := packContractFirst(cands, 420, symKinds, cg)
	if used > 420 {
		t.Fatalf("budget exceeded: %d > 420", used)
	}
	if len(packed) != 3 {
		t.Fatalf("expected 3 packed items, got %+v", packed)
	}
	byRef := map[string]PackedItem{}
	for _, p := range packed {
		byRef[p.Candidate.DisplayRef] = p
	}
	if byRef["internal/store/schema.go"].IncludeMode != "signature" {
		t.Fatalf("expected schema.go pinned in signature mode, got %+v", byRef["internal/store/schema.go"])
	}
	if byRef["internal/store/service.go"].IncludeMode != "full" {
		t.Fatalf("expected anchor service.go kept full, got %+v", byRef["internal/store/service.go"])
	}

	// Anchor contract (Priority >= 100) must NOT be forced into signature mode.
	anchorContract := []ContextCandidate{
		{ItemKind: "file", FileID: 2, DisplayRef: "internal/store/schema.go", Priority: 100, FullTokens: 120, SigTokens: 30, FullText: "full-schema", SignatureText: "sig-schema"},
	}
	p2, _ := packContractFirst(anchorContract, 400, symKinds, cg)
	if len(p2) != 1 || p2[0].IncludeMode != "full" {
		t.Fatalf("expected anchor contract packed in full, got %+v", p2)
	}
}
