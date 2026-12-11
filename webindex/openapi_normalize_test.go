package webindex

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

// TestNormalizeOpenAPIJSONValueParity verifies that common schema values keep the exact JSON decoder semantics.
func TestNormalizeOpenAPIJSONValueParity(t *testing.T) {
	var nested any = "edge"
	for range 33 {
		nested = []any{nested}
	}
	cycle := map[string]any{}
	cycle["self"] = cycle
	values := []any{true, nil, []any{}, []any(nil), []string{}, []string(nil), map[string]any(nil), map[string]any{},
		map[string]any{"properties": map[string]any{"title": map[string]any{"type": "string"}}, "required": []string{"title"}}, nested, cycle,
		map[string]any{"number": uint64(1<<63 + 1)}, json.Number("1e1000"), json.Number("invalid"),
		string([]byte{0xff}), map[string]any{string([]byte{0xff}): true}, []string{string([]byte{0xff})}, make(chan int)}
	for i, value := range values {
		var want any
		encoded, oracleErr := json.Marshal(value)
		if oracleErr == nil {
			decoder := json.NewDecoder(bytes.NewReader(encoded))
			decoder.UseNumber()
			oracleErr = decoder.Decode(&want)
		}
		got, err := normalizeOpenAPIJSONValue(value)
		if (oracleErr != nil) != (err != nil) || !reflect.DeepEqual(got, want) {
			t.Fatalf("case %d mismatch: value %T, errors %v and %v", i, value, err, oracleErr)
		}
	}
}
