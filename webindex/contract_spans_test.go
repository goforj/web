package webindex

import (
	"encoding/json"
	"testing"
)

// TestCanonicalObjectSpans requires independently encoded, unique members at the requested depth.
func TestCanonicalObjectSpans(t *testing.T) {
	first := map[string]any{"nested": map[string]any{"n": 1}, "escaped": "a{\"\nb"}
	second := map[string]any{"nested": map[string]any{"n": 2}}
	doc := map[string]any{"operations": []any{first, second, second}, "paths": map[string]any{"/x": map[string]any{"get": first}}}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		indent string
		value  any
		want   bool
	}{
		{"    ", first, true}, {"    ", second, false}, {"      ", first, true}, {"      ", second, false}, {"", first, false},
	} {
		_, ok := checkedContractSpan(data, canonicalObjectSpans(data, len(tc.indent)), tc.value, tc.indent)
		if ok != tc.want {
			t.Fatalf("depth %d, value %v: found %v, want %v", len(tc.indent), tc.value, ok, tc.want)
		}
	}
}
