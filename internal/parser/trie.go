package parser

import (
	"sort"
	"strings"
	"sync"

	iradix "github.com/hashicorp/go-immutable-radix/v2"
	"github.com/pratapP3453S/contextos/internal/store"
)

// SymbolTrie is a thread-safe prefix index of symbols.
type SymbolTrie struct {
	mu   sync.RWMutex
	tree *iradix.Tree[[]store.SymbolTrieRow]
}

// NewSymbolTrie creates an empty trie.
func NewSymbolTrie() *SymbolTrie {
	return &SymbolTrie{tree: iradix.New[[]store.SymbolTrieRow]()}
}

// ReplaceAll replaces all trie entries with rows.
func (t *SymbolTrie) ReplaceAll(rows []store.SymbolTrieRow) {
	tree := iradix.New[[]store.SymbolTrieRow]()
	// Group rows by lowercase qualified name and short name.
	add := func(key string, row store.SymbolTrieRow) {
		key = strings.ToLower(key)
		if key == "" {
			return
		}
		existing, ok := tree.Get([]byte(key))
		if !ok {
			tree, _, _ = tree.Insert([]byte(key), []store.SymbolTrieRow{row})
			return
		}
		dup := false
		for _, e := range existing {
			if e.ID == row.ID {
				dup = true
				break
			}
		}
		if dup {
			return
		}
		next := append(append([]store.SymbolTrieRow{}, existing...), row)
		tree, _, _ = tree.Insert([]byte(key), next)
	}
	for _, r := range rows {
		add(r.QualifiedName, r)
		if !strings.EqualFold(r.Name, r.QualifiedName) {
			add(r.Name, r)
		}
	}
	t.mu.Lock()
	t.tree = tree
	t.mu.Unlock()
}

// SearchPrefix returns up to limit symbols whose key starts with prefix.
func (t *SymbolTrie) SearchPrefix(prefix string, limit int) []store.SymbolTrieRow {
	if limit <= 0 {
		limit = 10
	}
	t.mu.RLock()
	tree := t.tree
	t.mu.RUnlock()

	var out []store.SymbolTrieRow
	seen := map[int64]bool{}
	it := tree.Root().Iterator()
	key := strings.ToLower(prefix)
	it.SeekPrefix([]byte(key))
	for k, v, ok := it.Next(); ok; k, v, ok = it.Next() {
		_ = k
		if len(k) < len(key) || !strings.HasPrefix(string(k), key) {
			break
		}
		for _, row := range v {
			if seen[row.ID] {
				continue
			}
			seen[row.ID] = true
			out = append(out, row)
			if len(out) >= limit {
				return out
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].QualifiedName) < strings.ToLower(out[j].QualifiedName)
	})
	return out
}

// GetExact returns exact matches for a qualified name (case-insensitive).
func (t *SymbolTrie) GetExact(qname string) []store.SymbolTrieRow {
	t.mu.RLock()
	defer t.mu.RUnlock()
	v, ok := t.tree.Get([]byte(strings.ToLower(qname)))
	if !ok {
		return nil
	}
	return append([]store.SymbolTrieRow{}, v...)
}
