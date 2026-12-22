package main

import (
	"strings"
	"testing"
)

// TestPrefixFlagRefusesWhatNoRouteCanMatch: the CLI reads the archive directly
// as well as through the API, so -prefix is checked here and not only there.
// The refusal comes before any connection, which is why no server is needed.
func TestPrefixFlagRefusesWhatNoRouteCanMatch(t *testing.T) {
	for name, run := range map[string]func([]string) error{
		"routes": cmdQueryRoutes, "ls prefixes": cmdQueryLSPrefixes,
	} {
		for _, bad := range []string{"notaprefix", "10.77.1.5", "10.77.1.5/24"} {
			err := run([]string{"-prefix", bad})
			if err == nil || !strings.HasPrefix(err.Error(), "-prefix ") {
				t.Errorf("%s -prefix %s: error %v, want one that names -prefix", name, bad, err)
			}
		}
	}
}
