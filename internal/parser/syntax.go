package parser

import (
	tree_sitter "github.com/tree-sitter/go-tree-sitter"
)

// SyntaxErrorLine parses src with the grammar for lang and reports whether the
// syntax tree contains an error, with the first 1-based line of that error.
func SyntaxErrorLine(lang string, src []byte) (line int, hasError bool, err error) {
	rule, ok := GrammarFor(lang)
	if !ok {
		return 0, false, nil
	}
	p := tree_sitter.NewParser()
	defer p.Close()
	if err := p.SetLanguage(rule.LangFn()); err != nil {
		return 0, false, err
	}
	tree := p.Parse(src, nil)
	if tree == nil {
		return 0, false, nil
	}
	defer tree.Close()
	root := tree.RootNode()
	if root == nil || !root.HasError() {
		return 0, false, nil
	}
	if l, ok := firstErrorLine(root); ok {
		return l, true, nil
	}
	return int(root.StartPosition().Row) + 1, true, nil
}

func firstErrorLine(n *tree_sitter.Node) (int, bool) {
	if n == nil {
		return 0, false
	}
	if n.IsError() || n.IsMissing() {
		return int(n.StartPosition().Row) + 1, true
	}
	if !n.HasError() {
		return 0, false
	}
	count := n.ChildCount()
	for i := uint(0); i < count; i++ {
		if l, ok := firstErrorLine(n.Child(i)); ok {
			return l, true
		}
	}
	return 0, false
}
