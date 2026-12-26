package parser

import (
	"fmt"

	"github.com/cespare/xxhash/v2"
)

// HashBytes returns the xxHash64 of b as a 16-char hex string.
func HashBytes(b []byte) string {
	return fmt.Sprintf("%016x", xxhash.Sum64(b))
}

// ApproxTokens estimates tokens as roughly 4 characters each.
func ApproxTokens(s string) int {
	return (len(s) + 3) / 4
}
