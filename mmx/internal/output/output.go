// Package output renders command output in either text or JSON.
// Mirrors the dual-mode behavior of mmx-cli's output/* modules.
package output

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/btwiuse/mmx/mmx/internal/errs"
)

// Mode picks the rendering strategy.
type Mode string

const (
	ModeText Mode = "text"
	ModeJSON Mode = "json"
)

// ErrorEnvelope matches upstream mmx-cli's error shape:
//
//	{ "error": { "code": <int>, "message": "...", "hint": "..." } }
type ErrorEnvelope struct {
	Error ErrorBody `json:"error"`
}

// ErrorBody is the inner payload.
type ErrorBody struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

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

// WriteError prints a CLIError envelope. When mode is ModeJSON the
// payload is encoded as {error:{code,message,hint}} on the chosen
// writer (default stderr, matching JS). When mode is ModeText the
// payload goes through fmt.Fprintln on the same writer with a plain
// "Error: <message>" prefix.
//
// hint is optional; an empty string omits the hint field.
func WriteError(w io.Writer, mode Mode, code int, message, hint string) error {
	if w == nil {
		w = os.Stderr
	}
	if mode == ModeJSON {
		env := ErrorEnvelope{Error: ErrorBody{Code: code, Message: message, Hint: hint}}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(env)
	}
	if hint == "" {
		fmt.Fprintf(w, "Error: %s\n", message)
	} else {
		fmt.Fprintf(w, "Error: %s\nHint: %s\n", message, hint)
	}
	return nil
}

// WriteCLIError is the convenience wrapper for *errs.CLIError.
func WriteCLIError(w io.Writer, mode Mode, err error) error {
	if err == nil {
		return nil
	}
	code := int(errs.Code(err))
	var msg, hint string
	if ce, ok := err.(*errs.CLIError); ok {
		msg = ce.Message
		hint = ce.Hint
	} else {
		msg = err.Error()
	}
	return WriteError(w, mode, code, msg, hint)
}

// Detect returns the rendering mode for a given --output flag value.
// When the flag is empty or "text" we still escalate to ModeJSON if
// stdout is not a TTY — matching the JS upstream `_(e.output)` rule
// that pipes get JSON by default.
//
// When the flag is explicitly "json" we honor it regardless of TTY,
// so users can pipe through `jq` from a real terminal.
func Detect(flagValue string) Mode {
	v := strings.TrimSpace(strings.ToLower(flagValue))
	if v == "json" {
		return ModeJSON
	}
	if v == "text" {
		return ModeText
	}
	if isStdoutPiped() {
		return ModeJSON
	}
	return ModeText
}

func isStdoutPiped() bool {
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice == 0
}
