package banner

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestLogoMatchesJS(t *testing.T) {
	// Sanity-check the ASCII block matches the JS reference in
	// js/src/registry.ts:177-184. Drift here would silently change the
	// brand mark — keep it pinned.
	want := []string{
		"███╗   ███╗███╗   ███╗██╗  ██╗",
		"████╗ ████║████╗ ████║╚██╗██╔╝",
		"██╔████╔██║██╔████╔██║ ╚███╔╝ ",
		"██║╚██╔╝██║██║╚██╔╝██║ ██╔██╗ ",
		"██║ ╚═╝ ██║██║ ╚═╝ ██║██╔╝ ██╗",
		"╚═╝     ╚═╝╚═╝     ╚═╝╚═╝  ╚═╝",
	}
	if len(Logo) != len(want) {
		t.Fatalf("Logo has %d rows, want %d", len(Logo), len(want))
	}
	for i := range want {
		if Logo[i] != want[i] {
			t.Errorf("Logo[%d] = %q, want %q", i, Logo[i], want[i])
		}
	}
}

func TestGradientRowCount(t *testing.T) {
	// fang's lipgloss renders each row with its own color; missing
	// gradient entries would fall back to plain (no-color) text and
	// break the brand look. The gradient must cover every logo row.
	if len(Gradient) != len(Logo) {
		t.Errorf("Gradient has %d entries, want %d (one per logo row)",
			len(Gradient), len(Logo))
	}
}

func TestRenderPlainWritesAllRows(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, false); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for i, row := range Logo {
		if !strings.Contains(out, row) {
			t.Errorf("row %d missing from plain output: %q", i, row)
		}
	}
}

func TestRenderColorEmits24BitAnts(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, true); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "\x1b[1;38;2;240;23;122m") {
		t.Errorf("expected row 1's brand-pink ANSI sequence in color output: %q", out)
	}
	if !strings.Contains(out, "\x1b[1;38;2;250;123;42m") {
		t.Errorf("expected row 6's brand-orange ANSI sequence in color output: %q", out)
	}
	// Every row should reset, otherwise lipgloss will leak color into
	// anything that comes after.
	if !strings.HasSuffix(strings.TrimRight(out, "\n"), "\x1b[0m") {
		t.Errorf("expected final row to end with ANSI reset: %q", out)
	}
}

func TestShouldRenderHonoursNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	if !ShouldRender(os.Stdout, false) && isTerminal(os.Stdout) {
		t.Skip("stdout isn't a TTY in this environment; skipping positive case")
	}
	if ShouldRender(os.Stdout, true) {
		t.Error("ShouldRender(os.Stdout, noColor=true) = true, want false")
	}
}

func TestShouldRenderHonoursNO_COLOR(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	if ShouldRender(os.Stdout, false) {
		t.Error("ShouldRender with NO_COLOR set = true, want false")
	}
}

func TestPlainJoinsRowsWithNewlines(t *testing.T) {
	got := Plain()
	want := strings.Join(Logo, "\n")
	if got != want {
		t.Errorf("Plain() =\n%q\nwant\n%q", got, want)
	}
	// Plain must NOT include color escapes; it's used as plain text
	// downstream.
	if strings.Contains(got, "\x1b[") {
		t.Errorf("Plain() leaked ANSI escapes: %q", got)
	}
}