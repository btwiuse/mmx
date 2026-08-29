// Package authjson is a tiny helper used by mmx/internal/auth to decode
// JSON responses without pulling in encoding/json across the boundary.
// Kept private (no external consumers) to match the parent layout.
package auth

import (
	"encoding/json"
	"io"
)

// jsonDecode decodes JSON from r into v, returning the first error.
func jsonDecode(r io.Reader, v any) error {
	return json.NewDecoder(r).Decode(v)
}
