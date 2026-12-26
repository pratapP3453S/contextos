package parser

import (
	"fmt"
	"strings"
	"time"

	"github.com/pratapP3453S/contextos/internal/store"
	tree_sitter "github.com/tree-sitter/go-tree-sitter"
)

// ParseFile parses one source file and returns a store record.
// CPU-only: it does not touch the database. Unsupported languages (e.g. md)
// return a record with the hash and size only.
func ParseFile(relPath, lang string, src []byte) (store.ParsedFileRecord, error) {
	rec := store.ParsedFileRecord{
		Path:        relPath,
		Language:    lang,
		ContentHash: HashBytes(src),
		SizeBytes:   int64(len(src)),
		TokenCount:  ApproxTokens(string(src)),
		IndexedAt:   time.Now().UnixMilli(),
	}
	if lang == "md" {
		return rec, nil
	}
	rule, ok := GrammarFor(lang)
	if !ok {
		return rec, fmt.Errorf("unsupported language %q", lang)
	}
	parser := tree_sitter.NewParser()
	defer parser.Close()
	if err := parser.SetLanguage(rule.LangFn()); err != nil {
		return rec, err
	}
	tree := parser.Parse(src, nil)
	if tree == nil {
		return rec, fmt.Errorf("parse failed for %s", relPath)
	}
	defer tree.Close()
	root := tree.RootNode()
	if root == nil {
		return rec, nil
	}

	lines := strings.Split(string(src), "\n")
	edgeSeen := map[string]bool{}
	addEdge := func(srcIdx int, kind, raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		key := fmt.Sprintf("%d|%s|%s", srcIdx, kind, raw)
		if edgeSeen[key] {
			return
		}
		edgeSeen[key] = true
		rec.Edges = append(rec.Edges, store.ParsedEdgeRecord{
			SrcSymbolLocalIdx: srcIdx,
			EdgeKind:          kind,
			DstRawName:        raw,
		})
	}

	var walk func(n *tree_sitter.Node, parentIdx int, scope string)
	walk = func(n *tree_sitter.Node, parentIdx int, scope string) {
		if n == nil {
			return
		}
		kindStr := n.Kind()
		curIdx := parentIdx
		curScope := scope

		if symKind, isSym := rule.SymbolKinds[kindStr]; isSym {
			if name := extractName(n, src); name != "" {
				text := nodeText(n, src)
				startLine := int(n.StartPosition().Row) + 1
				endLine := int(n.EndPosition().Row) + 1
				qname := name
				if curScope != "" {
					qname = curScope + "." + name
				}
				sig := extractSignature(text, lang)
				doc := precedingComments(lines, startLine-1)
				idx := len(rec.Symbols)
				rec.Symbols = append(rec.Symbols, store.ParsedSymbolRecord{
					LocalIdx:       idx,
					ParentLocalIdx: parentIdx,
					Name:           name,
					QualifiedName:  qname,
					Kind:           symKind,
					Signature:      sig,
					Docstring:      doc,
					StartLine:      startLine,
					EndLine:        endLine,
					SigTokens:      ApproxTokens(sig),
					BodyTokens:     ApproxTokens(text),
					BodyHash:       HashBytes([]byte(text)),
				})
				curIdx = idx
				curScope = qname
			}
		} else if rule.ImportNodes[kindStr] {
			raw := collapseSpace(nodeText(n, src))
			isImport := true
			if rule.RubyRequires && kindStr == "call" {
				isImport = strings.HasPrefix(strings.TrimSpace(raw), "require")
			}
			if isImport {
				addEdge(-1, "imports", raw)
			} else if rule.CallNodes[kindStr] {
				if call := extractCallName(n, src); call != "" {
					addEdge(curIdx, "calls", call)
				}
			}
		} else if rule.CallNodes[kindStr] {
			if call := extractCallName(n, src); call != "" {
				addEdge(curIdx, "calls", call)
			}
		}

		count := n.ChildCount()
		for i := uint(0); i < count; i++ {
			walk(n.Child(i), curIdx, curScope)
		}
	}

	walk(root, -1, "")

	// If the file has a syntax error, keep what we extracted; sync continues.
	return rec, nil
}

func nodeText(n *tree_sitter.Node, src []byte) string {
	start, end := n.StartByte(), n.EndByte()
	if start > end || int(end) > len(src) {
		return ""
	}
	return string(src[start:end])
}

var nameNodeKinds = map[string]bool{
	"identifier":           true,
	"type_identifier":      true,
	"field_identifier":     true,
	"namespace_identifier": true,
	"simple_identifier":    true,
	"const_identifier":     true,
	"property_identifier":  true,
	"constant":             true,
}

func extractName(n *tree_sitter.Node, src []byte) string {
	if c := n.ChildByFieldName("name"); c != nil {
		if s := strings.TrimSpace(nodeText(c, src)); s != "" {
			return s
		}
	}
	// Sometimes the name is a field on a child (e.g. Go type_declaration -> type_spec).
	count := n.NamedChildCount()
	for i := uint(0); i < count; i++ {
		c := n.NamedChild(i)
		if c == nil {
			continue
		}
		if nameNodeKinds[c.Kind()] {
			if s := strings.TrimSpace(nodeText(c, src)); s != "" {
				return s
			}
		}
	}
	// Fallback: first name-like descendant.
	for i := uint(0); i < count; i++ {
		c := n.NamedChild(i)
		if c == nil {
			continue
		}
		if nameNodeKinds[c.Kind()] {
			continue
		}
		// check one level down only for common wrappers
		if nc := c.NamedChildCount(); nc > 0 && nc <= 4 {
			for j := uint(0); j < nc; j++ {
				g := c.NamedChild(j)
				if g != nil && nameNodeKinds[g.Kind()] {
					return strings.TrimSpace(nodeText(g, src))
				}
			}
		}
	}
	return ""
}

func extractSignature(text, lang string) string {
	s := strings.TrimSpace(text)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if i := strings.IndexByte(s, '{'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	s = collapseSpace(s)
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

func collapseSpace(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	return strings.TrimSpace(s)
}

func precedingComments(lines []string, startLineIdx int) string {
	var collected []string
	for i := startLineIdx - 1; i >= 0 && len(collected) < 3; i-- {
		t := strings.TrimSpace(lines[i])
		if t == "" {
			break
		}
		if isCommentLine(t) {
			collected = append(collected, t)
		} else {
			break
		}
	}
	// reverse
	for i, j := 0, len(collected)-1; i < j; i, j = i+1, j-1 {
		collected[i], collected[j] = collected[j], collected[i]
	}
	doc := strings.Join(collected, "\n")
	if len(doc) > 500 {
		doc = doc[:500]
	}
	return doc
}

func isCommentLine(t string) bool {
	for _, p := range []string{"//", "#", "/*", "*", "--", `"""`, "'''"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return strings.HasSuffix(t, "*/")
}

func extractCallName(n *tree_sitter.Node, src []byte) string {
	var raw string
	if c := n.ChildByFieldName("function"); c != nil {
		raw = nodeText(c, src)
	} else if c := n.ChildByFieldName("name"); c != nil {
		raw = nodeText(c, src)
	} else if c := n.ChildByFieldName("method"); c != nil {
		raw = nodeText(c, src)
	} else if c := n.NamedChild(0); c != nil {
		raw = nodeText(c, src)
	}
	if raw == "" {
		raw = nodeText(n, src)
	}
	raw = collapseSpace(raw)
	// Keep only the last segment of a qualified/selector expression.
	for _, sep := range []string{"->", "::", "."} {
		if i := strings.LastIndex(raw, sep); i >= 0 {
			raw = raw[i+len(sep):]
		}
	}
	if i := strings.IndexByte(raw, '('); i >= 0 {
		raw = raw[:i]
	}
	raw = strings.TrimSpace(raw)
	if len(raw) > 120 {
		raw = raw[:120]
	}
	return raw
}
