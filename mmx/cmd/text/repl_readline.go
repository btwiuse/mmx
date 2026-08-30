// bubbline-based line editor for the `mmx text repl` command.
//
// Provides raw-mode readline semantics (arrow-key navigation,
// backspace, history navigation, optional tab-completion of slash
// commands) when stdin is a TTY. Falls back to plain bufio.Scanner
// when stdin is not a TTY, so the REPL remains usable in scripts
// and CI.
//
// This file is modeled after hush's bubblineReadEvalPrintLoop in
// ../hush/repl.go: same `github.com/justwasm/bubbline` API,
// same ErrInterrupted / ErrTerminated semantics.
package text

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/cursor"
	"github.com/justwasm/bubbline"
	"github.com/justwasm/bubbline/editline"
	"golang.org/x/term"
)

// replLineEditor is a small abstraction over bubbline so the REPL loop
// can ask for the next line without caring whether bubbline is in raw
// mode (TTY) or we're reading line-by-line from stdin (piped).
//
// One method, one return value (line, err). EOF / SIGTERM are
// signalled via bubbline.ErrTerminated and io.EOF so callers can
// distinguish "user typed /exit" from "stdin closed".
type replLineEditor interface {
	// ReadLine blocks until the user submits a line, or an error
	// (EOF, ErrInterrupted, ErrTerminated) is returned.
	ReadLine() (string, error)
	// AddHistory records a non-empty line for up-arrow recall.
	AddHistory(line string)
	// Close releases any resources held by the editor (no-op for
	// the simple implementation).
	Close()
}

// replPrompt is the string rendered before each input. Keep it short
// to match the width the previous bufio.Scanner version used.
const replPrompt = "> "

// replSlashCommands is the list of slash-commands offered by tab
// completion. Keep in sync with handleReplSlash below.
var replSlashCommands = []string{
	"/exit",
	"/quit",
	"/help",
	"/clear",
	"/system",
	"/model",
	"/save",
	"/history",
}

// bubblineReplEditor is the bubbline-backed implementation used when
// stdin is a TTY. It uses CursorStatic (no blink) and exposes a
// MinimalHelp footer so users discover Ctrl-C / Ctrl-D / arrow keys.
type bubblineReplEditor struct {
	m *bubbline.Editor
}

// newBubblineReplEditor wires the bubbline editor with history loading
// from ~/.mmx/history, an AutoCompleteFn that suggests slash-commands
// when the user presses Tab on a line starting with "/", and a static
// cursor (no blink) so the prompt doesn't flicker.
func newBubblineReplEditor() (*bubblineReplEditor, error) {
	m := bubbline.New()
	m.ShowHelp = true
	m.CursorMode = cursor.CursorStatic
	m.Prompt = replPrompt

	// Load + auto-save history. Errors are non-fatal — missing or
	// unreadable history files just leave the user with no
	// recalled entries.
	if home, err := os.UserHomeDir(); err == nil {
		histFile := filepath.Join(home, ".mmx", "history")
		_ = m.LoadHistory(histFile)
		m.SetAutoSaveHistory(histFile, true)
	}

	m.AutoComplete = replAutoComplete

	return &bubblineReplEditor{m: m}, nil
}

func (e *bubblineReplEditor) ReadLine() (string, error) {
	val, err := e.m.GetLine()
	if err != nil {
		// bubbline returns ErrTerminated on SIGTERM, EOF on
		// exhausted stdin, and ErrInterrupted on Ctrl+C (SIGINT
		// while editing a single line).
		return "", err
	}
	return val, nil
}

func (e *bubblineReplEditor) AddHistory(line string) {
	if line == "" {
		return
	}
	// bubbline.AddHistory returns an error from SaveHistory when
	// auto-save is enabled and the file write fails. The user has
	// already submitted the line by the time we'd surface the
	// error, so silently drop the error.
	_ = e.m.AddHistory(line)
}

func (e *bubblineReplEditor) Close() {
	e.m.Close()
}

// replAutoComplete is the bubbline AutoCompleteFn. It only triggers
// completion when the current line begins with "/" (slash-command),
// otherwise it returns no completions and bubbline falls back to its
// default behaviour (which is a no-op for our case).
//
// The signature mirrors hush.hushAutoComplete in ../hush/repl.go:
// entireInput is the full multi-line buffer, line is the row index,
// col is the cursor column within that row. We flatten the input back
// to a string and check the first non-whitespace rune.
func replAutoComplete(entireInput [][]rune, line, col int) (string, editline.Completions) {
	if line < 0 || line >= len(entireInput) {
		return "", nil
	}
	row := entireInput[line]
	if len(row) == 0 || row[0] != '/' {
		return "", nil
	}
	// Build the prefix the user has typed so far (cursor-relative).
	prefix := string(row[:min(col, len(row))])

	// Find the matching candidates from replSlashCommands.
	matches := []string{}
	for _, c := range replSlashCommands {
		if strings.HasPrefix(c, prefix) {
			matches = append(matches, c)
		}
	}
	if len(matches) == 0 {
		return "", nil
	}

	// Replace the entire word (from start of row up to col) with
	// the completion. start = 0 (row start), end = col.
	return "", editline.SimpleWordsCompletion(matches, "slash commands", col, 0, col)
}

// scannerReplEditor is the simple bufio.Scanner-backed fallback used
// when stdin is not a TTY (piped input, CI, scripts). It deliberately
// avoids bubbline so we don't try to put a non-TTY file descriptor
// into raw mode.
type scannerReplEditor struct {
	scanner *bufio.Scanner
}

func newScannerReplEditor() *scannerReplEditor {
	s := bufio.NewScanner(os.Stdin)
	s.Buffer(make([]byte, 0, 64*1024), 1<<20)
	return &scannerReplEditor{scanner: s}
}

func (e *scannerReplEditor) ReadLine() (string, error) {
	if !e.scanner.Scan() {
		if err := e.scanner.Err(); err != nil {
			return "", err
		}
		return "", io.EOF
	}
	return e.scanner.Text(), nil
}

func (e *scannerReplEditor) AddHistory(string) {}

func (e *scannerReplEditor) Close() {}

// newReplLineEditor picks the right editor for the runtime context.
// A bubbline-backed editor is used only when stdin is a TTY AND stdout
// is a TTY (so the prompt renders correctly). Anywhere else, we fall
// back to the scanner implementation.
func newReplLineEditor() (replLineEditor, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return newScannerReplEditor(), nil
	}
	return newBubblineReplEditor()
}

// runReplReadLoop drives the input loop, dispatching each line through
// handleReplLine. Errors from the editor are mapped to either:
//   - graceful exit (EOF, ErrTerminated): returns nil
//   - per-line interruption (ErrInterrupted): prints ^C, loops
//   - any other error: returned as-is
//
// Extracted from runRepl so the bubbline-specific plumbing (history,
// autocomplete, bubbletea program) lives in one place while the rest
// of the REPL loop stays focused on slash-commands + API streaming.
func runReplReadLoop(editor replLineEditor, state *replState, stream func(string) error) error {
	for {
		line, err := editor.ReadLine()
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, bubbline.ErrTerminated) {
				// Empty stdin or SIGTERM: end the session cleanly.
				fmt.Println()
				fmt.Println("Goodbye!")
				return nil
			}
			if errors.Is(err, bubbline.ErrInterrupted) {
				// Ctrl+C while editing a single line: clear it
				// and show ^C for muscle-memory parity with bash,
				// then continue the loop.
				fmt.Println("^C")
				continue
			}
			return err
		}

		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		editor.AddHistory(line)

		// Slash-commands short-circuit the API call. handleReplSlash
		// returns true when the user wants to exit.
		if strings.HasPrefix(line, "/") {
			exit, err := handleReplSlash(state, line)
			if err != nil {
				return err
			}
			if exit {
				fmt.Println("Goodbye!")
				return nil
			}
			continue
		}

		if err := stream(line); err != nil {
			fmt.Fprintf(os.Stderr, "[error] %v\n", err)
		}
	}
}