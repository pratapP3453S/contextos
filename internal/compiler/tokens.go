package compiler

import (
	"sync"

	"github.com/pkoukk/tiktoken-go"
)

// TokenEstimator is a token count with an exactness flag.
type TokenEstimator struct {
	Tokens int
	Exact  bool
}

var (
	encOnce sync.Once
	enc     *tiktoken.Tiktoken
	encErr  error
)

// CountTokens counts tokens with tiktoken cl100k_base when available.
// It falls back to a length estimate when the BPE table cannot be loaded.
func CountTokens(text string) TokenEstimator {
	if text == "" {
		return TokenEstimator{Tokens: 0, Exact: true}
	}
	encOnce.Do(func() {
		enc, encErr = tiktoken.GetEncoding("cl100k_base")
	})
	if encErr != nil || enc == nil {
		return TokenEstimator{Tokens: (len(text) + 3) / 4, Exact: false}
	}
	return TokenEstimator{Tokens: len(enc.Encode(text, nil, nil)), Exact: true}
}
