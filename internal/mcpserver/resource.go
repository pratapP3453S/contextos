package mcpserver

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/pratapP3453S/contextos/internal/parser"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// SitemapResourceURI is the URI of the read-only repository sitemap resource.
const SitemapResourceURI = "cos://sitemap"

// registerResource adds the read-only cos://sitemap resource.
func registerResource(srv *mcp.Server, e *engine) {
	srv.AddResource(&mcp.Resource{
		URI:         SitemapResourceURI,
		Name:        "sitemap",
		Title:       "ContextOS sitemap",
		Description: "Repository overview: active branch, HEAD SHA, frameworks, directory file counts, symbols, edges and ADR count.",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		unlock, err := e.lockReadyForSession(ctx, req.Session)
		if err != nil {
			return nil, err
		}
		defer unlock()
		payload, err := e.sitemapPayload(ctx)
		if err != nil {
			return nil, err
		}
		b, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return nil, err
		}
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{{
				URI:      SitemapResourceURI,
				MIMEType: "application/json",
				Text:     string(b),
			}},
		}, nil
	})
}

type sitemapDir struct {
	Path  string `json:"path"`
	Files int    `json:"files"`
}

// sitemapPayload builds the sitemap JSON object.
func (e *engine) sitemapPayload(ctx context.Context) (map[string]any, error) {
	files, err := e.db.ListFileHashes(ctx, e.branch.ID)
	if err != nil {
		return nil, err
	}
	dirCount := map[string]int{}
	for p := range files {
		dir := "."
		if i := strings.LastIndex(p, "/"); i >= 0 {
			dir = p[:i]
		}
		dirCount[dir]++
	}
	dirs := make([]sitemapDir, 0, len(dirCount))
	for d, n := range dirCount {
		dirs = append(dirs, sitemapDir{Path: d, Files: n})
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].Path < dirs[j].Path })

	filePaths := make([]string, 0, len(files))
	for p := range files {
		filePaths = append(filePaths, p)
	}
	arch := parser.DetectArchitecture(e.repoRoot, filePaths)
	fwSet := map[string]bool{}
	for _, fw := range parser.DetectFrameworks(e.repoRoot) {
		fwSet[fw] = true
	}
	for _, ws := range arch.Workspaces {
		for _, fw := range ws.Frameworks {
			fwSet[fw] = true
		}
	}
	frameworks := make([]string, 0, len(fwSet))
	for fw := range fwSet {
		frameworks = append(frameworks, fw)
	}
	sort.Strings(frameworks)

	symbols, _ := e.db.CountSymbols(ctx, e.branch.ID)
	edges, _ := e.db.CountEdges(ctx, e.branch.ID)
	adrs, _ := e.db.CountMemoryNotes(ctx, "adr")
	wikiDocs, _ := e.db.CountMemoryNotes(ctx, "wiki_doc")
	return map[string]any{
		"branch":        e.branch.Name,
		"head_sha":      e.branch.HeadSHA,
		"patterns":      arch.Patterns,
		"workspaces":    arch.Workspaces,
		"role_map":      arch.RoleMap,
		"frameworks":    frameworks,
		"dirs":          dirs,
		"total_files":   len(files),
		"total_symbols": symbols,
		"total_edges":   edges,
		"adr_count":     adrs,
		"wiki_doc_count": wikiDocs,
	}, nil
}
