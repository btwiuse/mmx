package text

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

// ── bubbline-only code: completer + editor fallback ──────────────────────

func TestReplAutoCompleteMatchesSlashPrefix(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		want   []string // any of these may appear in matches
		noWant []string // none of these should appear
	}{
		{
			name:   "no slash returns nothing",
			input:  "hello world",
			noWant: []string{"/exit", "/help", "/clear"},
		},
		{
			name:  "slash alone returns all",
			input: "/",
			want:  []string{"/exit", "/help", "/clear", "/system", "/model", "/save", "/history"},
		},
		{
			name:  "slash e narrows to /exit",
			input: "/e",
			want:  []string{"/exit"},
			noWant: []string{"/help", "/clear", "/system"},
		},
		{
			name:   "no match returns nil",
			input:  "/zzz",
			noWant: []string{"/exit", "/help"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			row := []rune(tc.input)
			_, comp := replAutoComplete([][]rune{row}, 0, len(row))
			// When the input isn't a slash, replAutoComplete returns
			// (msg, nil). When it is, it returns either nil (no match)
			// or a non-nil Completions.
			if !strings.HasPrefix(tc.input, "/") {
				if comp != nil {
					t.Fatalf("expected nil completions for non-slash input, got %#v", comp)
				}
				return
			}
			if comp == nil {
				if len(tc.want) > 0 {
					t.Fatalf("expected matches %v, got nil", tc.want)
				}
				return
			}
			if comp.NumCategories() == 0 {
				t.Fatal("completions have no categories")
			}
			var got []string
			for c := 0; c < comp.NumCategories(); c++ {
				for i := 0; i < comp.NumEntries(c); i++ {
					got = append(got, comp.Entry(c, i).Title())
				}
			}
			for _, w := range tc.want {
				if !contains(got, w) {
					t.Errorf("completion list %v missing %q", got, w)
				}
			}
			for _, nw := range tc.noWant {
				if contains(got, nw) {
					t.Errorf("completion list %v should not contain %q", got, nw)
				}
			}
		})
	}
}

func TestReplAutoCompleteIgnoresOutOfRangeRow(t *testing.T) {
	// line=-1 must return nil rather than panic.
	_, comp := replAutoComplete([][]rune{{'/'}}, -1, 1)
	if comp != nil {
		t.Fatalf("expected nil, got %v", comp)
	}
	// line >= len(entireInput) must return nil rather than panic.
	_, comp = replAutoComplete([][]rune{{'/'}}, 5, 1)
	if comp != nil {
		t.Fatalf("expected nil, got %v", comp)
	}
}

func TestScannerReplEditorReadsLinesAndEOF(t *testing.T) {
	// Swap stdin for a buffer that yields three lines, then EOF.
	orig := os.Stdin
	defer func() { os.Stdin = orig }()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdin = r
	go func() {
		_, _ = w.Write([]byte("hello\nworld\n"))
		_ = w.Close()
	}()

	ed := newScannerReplEditor()
	defer ed.Close()

	got1, err := ed.ReadLine()
	if err != nil || got1 != "hello" {
		t.Fatalf("line 1 = (%q, %v), want (hello, nil)", got1, err)
	}
	got2, err := ed.ReadLine()
	if err != nil || got2 != "world" {
		t.Fatalf("line 2 = (%q, %v), want (world, nil)", got2, err)
	}

	_, err = ed.ReadLine()
	if !errors.Is(err, io.EOF) {
		t.Fatalf("expected io.EOF, got %v", err)
	}
}

func TestScannerReplEditorAddHistoryIsNoop(t *testing.T) {
	ed := newScannerReplEditor()
	// Should not panic; no observable side effect on ReadLine.
	ed.AddHistory("anything")
}

func TestNewReplLineEditorPicksScannerWhenNotATty(t *testing.T) {
	// In a test process, stdin/stdout are typically pipes to the test
	// runner, not TTYs. term.IsTerminal returns false there, so the
	// bubbline path is never taken — we should get the scanner impl.
	ed, err := newReplLineEditor()
	if err != nil {
		t.Fatal(err)
	}
	defer ed.Close()
	if _, ok := ed.(*scannerReplEditor); !ok {
		t.Fatalf("expected *scannerReplEditor, got %T", ed)
	}
}

// ── helpers ──────────────────────────────────────────────────────────────

func contains(haystack []string, needle string) bool {
	for _, h := range haystack {
		if h == needle {
			return true
		}
	}
	return false
}

// ── runReplReadLoop integration via scannerReplEditor ────────────────────

func TestRunReplReadLoopSlashExit(t *testing.T) {
	orig := os.Stdin
	defer func() { os.Stdin = orig }()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdin = r
	go func() {
		_, _ = w.Write([]byte("/exit\n"))
		_ = w.Close()
	}()

	ed := newScannerReplEditor()
	state := fakeREPLState()
	called := false
	stream := func(line string) error {
		called = true
		return nil
	}

	out := captureStdout(t, func() {
		if err := runReplReadLoop(ed, state, stream); err != nil {
			t.Errorf("expected clean exit, got %v", err)
		}
	})
	if called {
		t.Error("stream should not be called for slash commands")
	}
	if !strings.Contains(out, "Goodbye") {
		t.Errorf("expected farewell, got %q", out)
	}
}

func TestRunReplReadLoopDispatchesNonSlash(t *testing.T) {
	orig := os.Stdin
	defer func() { os.Stdin = orig }()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdin = r
	go func() {
		_, _ = w.Write([]byte("hello there\n/exit\n"))
		_ = w.Close()
	}()

	ed := newScannerReplEditor()
	state := fakeREPLState()

	var got []string
	stream := func(line string) error {
		got = append(got, line)
		return nil
	}

	if err := runReplReadLoop(ed, state, stream); err != nil {
		t.Fatalf("loop exited with error: %v", err)
	}
	if len(got) != 1 || got[0] != "hello there" {
		t.Fatalf("stream called with %v, want [\"hello there\"]", got)
	}
}

func TestRunReplReadLoopSkipsEmptyLines(t *testing.T) {
	orig := os.Stdin
	defer func() { os.Stdin = orig }()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdin = r
	go func() {
		_, _ = w.Write([]byte("\n   \n\t\n/exit\n"))
		_ = w.Close()
	}()

	ed := newScannerReplEditor()
	called := 0
	stream := func(line string) error {
		called++
		return nil
	}

	if err := runReplReadLoop(ed, fakeREPLState(), stream); err != nil {
		t.Fatal(err)
	}
	if called != 0 {
		t.Errorf("stream should not be called for blank input, got %d calls", called)
	}
}

func TestRunReplReadLoopPropagatesStreamErrors(t *testing.T) {
	orig := os.Stdin
	defer func() { os.Stdin = orig }()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdin = r
	go func() {
		_, _ = w.Write([]byte("trigger\n/exit\n"))
		_ = w.Close()
	}()

	ed := newScannerReplEditor()
	myErr := errors.New("boom")
	stream := func(line string) error {
		return myErr
	}

	// Errors from the stream callback are non-fatal — the loop prints
	// them and continues. /exit still terminates cleanly.
	if err := runReplReadLoop(ed, fakeREPLState(), stream); err != nil {
		t.Fatalf("loop should swallow stream errors, got %v", err)
	}
}