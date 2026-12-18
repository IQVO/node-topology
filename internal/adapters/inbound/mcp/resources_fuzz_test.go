package mcp

import (
	"strings"
	"testing"
)

// FuzzParseServiceAreaURI: an accepted URI names a non-empty postal prefix without a slash and rebuilds to the same
// URI, so what a client sends is exactly what was parsed; everything else is an error that returns no prefix.
func FuzzParseServiceAreaURI(f *testing.F) {
	for _, s := range []string{
		"", "warehouse://node-topology/service-areas/013", "warehouse://node-topology/service-areas/", "warehouse://node-topology/service-areas",
		"warehouse://node-topology/service-areas/a/b", "warehouse://node-topology/service-areas//", "http://node-topology/service-areas/013",
		"warehouse://node-topology/service-areas/\x00", "warehouse://node-topology/service-areas/013?x=1",
	} {
		f.Add(s)
	}
	const scheme = "warehouse://node-topology/service-areas/"
	f.Fuzz(func(t *testing.T, uri string) {
		prefix, err := parseServiceAreaURI(uri)
		if err != nil {
			if prefix != "" {
				t.Fatalf("parseServiceAreaURI(%q) returned %q together with an error", uri, prefix)
			}
			return
		}
		if prefix == "" || strings.Contains(prefix, "/") {
			t.Fatalf("parseServiceAreaURI(%q) accepted the unusable prefix %q", uri, prefix)
		}
		if scheme+prefix != uri {
			t.Fatalf("parseServiceAreaURI(%q) = %q, which rebuilds to %q", uri, prefix, scheme+prefix)
		}
	})
}
