package webindex

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
)

// contractSpan identifies a complete canonical JSON value in a particular artifact generation.
type contractSpan struct {
	Start int
	End   int
}

// canonicalObjectSpans indexes objects at a single indentation depth in one linear pass.
// A caller independently encodes its expected value before accepting a location.
// Duplicate objects are ambiguous and always fall back to contract discovery.
func canonicalObjectSpans(data []byte, depth int) map[[sha256.Size]byte]contractSpan {
	spans := make(map[[sha256.Size]byte]contractSpan)
	start := -1
	offset := 0
	for len(data) > offset {
		end := bytes.IndexByte(data[offset:], '\n')
		if end < 0 {
			end = len(data)
		} else {
			end += offset
		}
		line := data[offset:end]
		content := bytes.TrimLeft(line, " ")
		if len(line)-len(content) == depth && len(content) > 0 {
			if content[0] == '}' && start >= 0 {
				limit := offset + depth + 1
				digest := sha256.Sum256(data[start:limit])
				if _, found := spans[digest]; found {
					spans[digest] = contractSpan{}
				} else {
					spans[digest] = contractSpan{Start: start, End: limit}
				}
				start = -1
			} else if content[len(content)-1] == '{' {
				start = end - 1
			} else {
				start = -1
			}
		}
		offset = end + 1
	}
	return spans
}

// checkedContractSpan binds a serialized offset to the exact canonical operation emitted by the indexer.
func checkedContractSpan(data []byte, spans map[[sha256.Size]byte]contractSpan, value any, indent string) (contractSpan, bool) {
	encoded, err := json.MarshalIndent(value, indent, "  ")
	if err != nil {
		return contractSpan{}, false
	}
	span := spans[sha256.Sum256(encoded)]
	return span, span.Start >= 0 && span.Start < span.End && span.End <= len(data) && bytes.Equal(data[span.Start:span.End], encoded)
}
