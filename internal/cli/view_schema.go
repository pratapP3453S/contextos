package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/pratapP3453S/contextos/internal/graph"
	"github.com/pratapP3453S/contextos/internal/store"
)

// ViewColumn is one column parsed from a real SQL CREATE TABLE statement.
type ViewColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
	PK   bool   `json:"pk,omitempty"`
	FK   string `json:"fk,omitempty"` // referenced table name if declared
}

// ViewTable is one SQL table parsed deterministically from repo files.
type ViewTable struct {
	Name    string       `json:"name"`
	File    string       `json:"file"`
	Columns []ViewColumn `json:"columns,omitempty"`
}

// ViewFlowStep is one real caller -> callee step from the AST call graph.
type ViewFlowStep struct {
	From     string `json:"from"`
	FromFile string `json:"from_file"`
	To       string `json:"to"`
	ToFile   string `json:"to_file"`
	Line     int    `json:"line,omitempty"`
}

// ViewFlow is a real traced call sequence starting from an entry symbol.
type ViewFlow struct {
	Entry   string         `json:"entry"`
	File    string         `json:"file"`
	Steps   []ViewFlowStep `json:"steps"`
	Mermaid string         `json:"mermaid"`
}

var (
	reCreateTable = regexp.MustCompile(`(?is)CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?(?:"?[\w]+"?\.)?"?([\w]+)"?\s*\(([^;]*?)\)\s*;`)
	reReferences  = regexp.MustCompile(`(?i)\bREFERENCES\s+(?:"?[\w]+"?\.)?"?([\w]+)"?`)
	reColDef      = regexp.MustCompile(`^\s*"?([A-Za-z_][A-Za-z0-9_]*)"?\s+([A-Za-z][A-Za-z0-9_()]*)`)
)

func loadViewSchema(repo string, files []string) ([]ViewTable, string) {
	seen := map[string]bool{}
	var tables []ViewTable
	scanned := 0
	for _, rel := range files {
		if scanned >= 250 {
			break
		}
		ext := strings.ToLower(filepath.Ext(rel))
		if ext != ".sql" && ext != ".go" && ext != ".ts" && ext != ".js" && ext != ".py" {
			continue
		}
		lower := strings.ToLower(rel)
		if ext != ".sql" && !strings.Contains(lower, "schema") && !strings.Contains(lower, "migrat") {
			continue
		}
		scanned++
		raw, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(rel)))
		if err != nil || len(raw) > 512*1024 {
			continue
		}
		content := string(raw)
		if !strings.Contains(strings.ToUpper(content), "CREATE TABLE") {
			continue
		}
		for _, m := range reCreateTable.FindAllStringSubmatch(content, -1) {
			name := strings.TrimSpace(m[1])
			if name == "" || seen[strings.ToLower(name)] {
				continue
			}
			seen[strings.ToLower(name)] = true
			vt := ViewTable{Name: name, File: rel}
			for _, rawLine := range strings.Split(m[2], ",") {
				line := strings.TrimSpace(rawLine)
				if line == "" {
					continue
				}
				upper := strings.ToUpper(line)
				if strings.HasPrefix(upper, "PRIMARY KEY") || strings.HasPrefix(upper, "UNIQUE") ||
					strings.HasPrefix(upper, "FOREIGN KEY") || strings.HasPrefix(upper, "CONSTRAINT") ||
					strings.HasPrefix(upper, "CHECK") || strings.HasPrefix(upper, "--") {
					if fk := reReferences.FindStringSubmatch(line); len(fk) > 1 {
						// Attach table-level FK to a matching column if present.
						vt.Columns = append(vt.Columns, ViewColumn{Name: "fk", Type: "ref", FK: fk[1]})
					}
					continue
				}
				cm := reColDef.FindStringSubmatch(line)
				if len(cm) < 3 {
					continue
				}
				col := ViewColumn{
					Name: cm[1],
					Type: cm[2],
					PK:   strings.Contains(upper, "PRIMARY KEY"),
				}
				if fk := reReferences.FindStringSubmatch(line); len(fk) > 1 {
					col.FK = fk[1]
				}
				vt.Columns = append(vt.Columns, col)
				if len(vt.Columns) >= 24 {
					break
				}
			}
			tables = append(tables, vt)
			if len(tables) >= 40 {
				break
			}
		}
	}
	sort.Slice(tables, func(i, j int) bool { return tables[i].Name < tables[j].Name })
	return tables, buildMermaidER(tables)
}

func buildMermaidER(tables []ViewTable) string {
	if len(tables) == 0 {
		return ""
	}
	tableSet := map[string]string{}
	for _, t := range tables {
		tableSet[strings.ToLower(t.Name)] = t.Name
	}
	var sb strings.Builder
	sb.WriteString("erDiagram\n")
	var rels []string
	relSeen := map[string]bool{}
	for _, t := range tables {
		sb.WriteString(fmt.Sprintf("  %s {\n", t.Name))
		for _, c := range t.Columns {
			if c.Type == "ref" {
				if target, ok := tableSet[strings.ToLower(c.FK)]; ok {
					key := t.Name + "->" + target
					if !relSeen[key] {
						relSeen[key] = true
						rels = append(rels, fmt.Sprintf("  %s }o--|| %s : references\n", t.Name, target))
					}
				}
				continue
			}
			keyTag := ""
			if c.PK {
				keyTag = " PK"
			} else if c.FK != "" {
				keyTag = " FK"
			}
			sb.WriteString(fmt.Sprintf("    %s %s%s\n", c.Type, c.Name, keyTag))
			if c.FK != "" {
				if target, ok := tableSet[strings.ToLower(c.FK)]; ok {
					key := t.Name + "->" + target
					if !relSeen[key] {
						relSeen[key] = true
						rels = append(rels, fmt.Sprintf("  %s }o--|| %s : %s\n", t.Name, target, c.Name))
					}
				}
			}
		}
		sb.WriteString("  }\n")
	}
	for _, r := range rels {
		sb.WriteString(r)
	}
	return sb.String()
}

func loadViewFlows(ctx context.Context, db *store.DB, branchID string) []ViewFlow {
	gd, err := db.LoadBranchGraph(ctx, branchID)
	if err != nil {
		return nil
	}
	cg := graph.Build(gd)
	type adjEdge struct {
		toID int64
		line int
	}
	outEdges := map[int64][]adjEdge{}
	for _, e := range gd.Edges {
		if e.Kind == "calls" && e.SrcSymbolID != 0 && e.DstSymbolID != 0 && e.SrcSymbolID != e.DstSymbolID {
			outEdges[e.SrcSymbolID] = append(outEdges[e.SrcSymbolID], adjEdge{toID: e.DstSymbolID})
		}
	}
	if len(outEdges) == 0 {
		return nil
	}
	symsByID := map[int64]store.GraphSymbol{}
	for _, s := range gd.Symbols {
		symsByID[s.ID] = s
	}
	filesByID := map[int64]string{}
	for _, f := range gd.Files {
		filesByID[f.ID] = filepath.ToSlash(f.Path)
	}
	_ = cg

	// Pick symbols with the richest outgoing call edges as trace roots.
	type cand struct {
		id  int64
		deg int
	}
	var cands []cand
	for sid, list := range outEdges {
		if _, ok := symsByID[sid]; ok {
			cands = append(cands, cand{id: sid, deg: len(list)})
		}
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].deg != cands[j].deg {
			return cands[i].deg > cands[j].deg
		}
		return symsByID[cands[i].id].Name < symsByID[cands[j].id].Name
	})
	if len(cands) > 20 {
		cands = cands[:20]
	}

	var flows []ViewFlow
	for _, c := range cands {
		root := symsByID[c.id]
		var steps []ViewFlowStep
		visited := map[int64]bool{root.ID: true}
		type qItem struct {
			id    int64
			depth int
		}
		q := []qItem{{id: root.ID, depth: 0}}
		for len(q) > 0 && len(steps) < 12 {
			cur := q[0]
			q = q[1:]
			if cur.depth >= 3 {
				continue
			}
			fromSym := symsByID[cur.id]
			for _, ae := range outEdges[cur.id] {
				toSym, ok := symsByID[ae.toID]
				if !ok {
					continue
				}
				steps = append(steps, ViewFlowStep{
					From:     fromSym.Name,
					FromFile: filesByID[fromSym.FileID],
					To:       toSym.Name,
					ToFile:   filesByID[toSym.FileID],
					Line:     toSym.StartLine,
				})
				if !visited[toSym.ID] {
					visited[toSym.ID] = true
					q = append(q, qItem{id: toSym.ID, depth: cur.depth + 1})
				}
				if len(steps) >= 12 {
					break
				}
			}
		}
		if len(steps) == 0 {
			continue
		}
		flows = append(flows, ViewFlow{
			Entry:   root.Name,
			File:    filesByID[root.FileID],
			Steps:   steps,
			Mermaid: buildMermaidSequence(steps),
		})
	}
	return flows
}

func buildMermaidSequence(steps []ViewFlowStep) string {
	var sb strings.Builder
	sb.WriteString("sequenceDiagram\n")
	for _, st := range steps {
		from := cleanMermaidID(st.From)
		to := cleanMermaidID(st.To)
		sb.WriteString(fmt.Sprintf("  %s->>%s: calls\n", from, to))
	}
	return sb.String()
}

func cleanMermaidID(s string) string {
	r := strings.NewReplacer(".", "_", ":", "_", " ", "_", "-", "_", "/", "_")
	out := r.Replace(strings.TrimSpace(s))
	if out == "" {
		return "sym"
	}
	return out
}
