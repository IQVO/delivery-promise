package mcp

import (
	"strings"
	"testing"
)

// FuzzParseBooksURI: an accepted URI names a non-empty node and a non-empty date without a slash and rebuilds to the
// same URI, so what a client sends is exactly what was parsed; everything else is an error that carries no ids.
func FuzzParseBooksURI(f *testing.F) {
	for _, s := range []string{
		"", "promise://books/N-1/2026-10-22", "promise://books/", "promise://books//", "promise://books/N-1/", "promise://books//2026-10-22",
		"promise://books/a/b/c", "http://books/N-1/2026-10-22", "promise://books/N-1", "promise://books/\x00/\x00",
	} {
		f.Add(s)
	}
	const scheme = "promise://books/"
	f.Fuzz(func(t *testing.T, uri string) {
		node, date, err := parseBooksURI(uri)
		if err != nil {
			if node != "" || date != "" {
				t.Fatalf("parseBooksURI(%q) returned %q, %q together with an error", uri, node, date)
			}
			return
		}
		if node == "" || date == "" || strings.Contains(node, "/") || strings.Contains(date, "/") {
			t.Fatalf("parseBooksURI(%q) accepted the unusable %q, %q", uri, node, date)
		}
		if scheme+node+"/"+date != uri {
			t.Fatalf("parseBooksURI(%q) = %q, %q, which rebuilds to %q", uri, node, date, scheme+node+"/"+date)
		}
	})
}
