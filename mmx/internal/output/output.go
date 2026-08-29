// Package output renders command output in either text or JSON.
// Mirrors the dual-mode behavior of mmx-cli's output/* modules.
package output

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// Mode picks the rendering strategy.
type Mode string

const (
	ModeText Mode = "text"
	ModeJSON Mode = "json"
)

// JSON writes v as indented JSON to the chosen writer (or stdout when nil).
func JSON(v any) error {
	return json.NewEncoder(os.Stdout).Encode(v)
}

// JSONIndent writes v as indented JSON to the chosen writer.
func JSONIndent(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// Printf passes through to fmt.Fprintf on stdout.
func Printf(format string, args ...any) {
	fmt.Fprintf(os.Stdout, format, args...)
}

// Errorf writes to stderr (used by handlers when error != nil).
func Errorf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format, args...)
}

// Println writes a line of text to stdout.
func Println(args ...any) {
	fmt.Fprintln(os.Stdout, args...)
}
