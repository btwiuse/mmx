package options

import "fmt"

// BoolTrue / BoolFalse enumerate acceptable spellings for boolean flag values.
var boolTrue = newSet("true", "1", "yes", "on")
var boolFalse = newSet("false", "0", "no", "off")

type flagSet struct{ m map[string]struct{} }

func newSet(items ...string) *flagSet {
	s := &flagSet{m: map[string]struct{}{}}
	for _, x := range items {
		s.m[x] = struct{}{}
	}
	return s
}

func (s *flagSet) has(v string) bool { _, ok := s.m[v]; return ok }

// ParseError signals a malformed flag value. Distinct from "unknown flag" so
// callers can render a targeted message at the offending token.
type ParseError struct {
	Flag  string
	Value string
	Err   string
}

func (e *ParseError) Error() string {
	if e.Value == "" {
		return fmt.Sprintf("flag %s: %s", e.Flag, e.Err)
	}
	return fmt.Sprintf("flag %s=%q: %s", e.Flag, e.Value, e.Err)
}
