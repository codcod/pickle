package main

import "testing"

// `go install` and `just build` report the tag with its v, a release without it.
func TestResolveVersion(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	for stamped, want := range map[string]string{"1.8.0": "1.8.0", "v1.8.0": "1.8.0", "v1.8.0-2-gabc1234": "1.8.0-2-gabc1234"} {
		version = stamped
		if got := resolveVersion(); got != want {
			t.Errorf("stamped %q: got %q, want %q", stamped, got, want)
		}
	}
}
