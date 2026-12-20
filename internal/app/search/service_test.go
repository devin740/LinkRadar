package search

import (
	"strings"
	"testing"
)

func TestKeyword(t *testing.T) {
	for _, n := range []int{1, 40, 41, 60, 61} {
		if SafeKeyword(strings.Repeat("测", n)) != (n <= 60) {
			t.Error(n)
		}
	}
	for _, s := range []string{"https://example.org/?password=123", "magnet:?xt=urn:btih:x", "a token=private", strings.Repeat("a", 40)} {
		if SafeKeyword(s) {
			t.Error("sensitive keyword")
		}
	}
}
