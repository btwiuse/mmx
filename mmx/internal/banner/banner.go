// Package banner renders the MiniMax CLI brand mark — a six-row
// ASCII "MiniMax" logo colored with a pink→orange row gradient when
// stderr is attached to a terminal. Mirrors the JS mmx-cli logo
// rendering in js/src/registry.ts:175-202.
//
// The banner is used as the leading block of the root command's help
// output, so it shows up whenever a user types `mmx` with no
// arguments (or `mmx --help`). Non-TTY writers and the
// `--no-color` / `NO_COLOR` conventions are honored — see [ShouldRender].
package banner

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// Logo matches the six-row "MiniMax" block art in
// js/src/registry.ts:177-184. Keep it in sync with the JS reference.
var Logo = []string{
	"███╗   ███╗███╗   ███╗██╗  ██╗",
	"████╗ ████║████╗ ████║╚██╗██╔╝",
	"██╔████╔██║██╔████╔██║ ╚███╔╝ ",
	"██║╚██╔╝██║██║╚██╔╝██║ ██╔██╗ ",
	"██║ ╚═╝ ██║██║ ╚═╝ ██║██╔╝ ██╗",
	"╚═╝     ╚═╝╚═╝     ╚═╝╚═╝  ╚═╝",
}

// Gradient matches the MiniMax brand gradient in js/src/registry.ts:185-192:
// #F0177A (pink) → #FA7B2A (orange), one RGB triple per logo row.
var Gradient = [][3]int{
	{240, 23, 122},
	{242, 43, 106},
	{244, 63, 90},
	{246, 83, 74},
	{248, 103, 58},
	{250, 123, 42},
}

// ShouldRender reports whether color/banner should be emitted on w.
// Returns false when stdout is not a TTY, when NO_COLOR is in the
// environment, or when noColor is true (the --no-color flag).
//
// Mirrors the JS `out.isTTY` check and the upstream mmx-cli's
// NO_COLOR convention in js/src/utils/color.ts.
func ShouldRender(w io.Writer, noColor bool) bool {
	if noColor {
		return false
	}
	if _, ok := os.LookupEnv("NO_COLOR"); ok {
		return false
	}
	return isTerminal(w)
}

// Render writes the banner to w. Each row gets a 24-bit ANSI color
// sequence from [Gradient] when color is enabled; otherwise the raw
// block is written, one row per line. A leading blank line is always
// emitted so the banner doesn't butt up against any preceding text.
//
// The returned error is the first write error encountered (typically
// io.EOF for a closed pipe); callers can ignore it in the common
// `help() → stderr` case.
func Render(w io.Writer, color bool) error {
	_, _ = fmt.Fprintln(w)
	for i, row := range Logo {
		if color && i < len(Gradient) {
			r, g, b := Gradient[i][0], Gradient[i][1], Gradient[i][2]
			if _, err := fmt.Fprintf(w, "\x1b[1;38;2;%d;%d;%dm%s\x1b[0m\n", r, g, b, row); err != nil {
				return err
			}
			continue
		}
		if _, err := fmt.Fprintf(w, "%s\n", row); err != nil {
			return err
		}
	}
	return nil
}

// Plain returns the banner as a string with each row joined by
// newline characters, no leading or trailing blank line, no color.
// Useful for embedding in cobra's `Long` field — the leading newline
// in the rendered help already separates Long from any preceding
// banner we emit above it.
func Plain() string {
	return strings.Join(Logo, "\n")
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}