package mmx

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/btwiuse/mmx/mmx/internal/errs"
	"github.com/btwiuse/mmx/mmx/internal/output"
)

// TestAuthLoginNonInteractiveRejectsBrowserLaunch verifies that
// `mmx auth login --non-interactive` without --api-key exits with
// errs.Usage (exit code 2) instead of opening a browser. Mirrors
// upstream mmx-cli's behavior in js/src/auth/setup.ts.
func TestAuthLoginNonInteractiveRejectsBrowserLaunch(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	root := NewRootCommand()
	root.SetArgs([]string{"auth", "login", "--non-interactive"})
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	err := root.Execute()
	if err == nil {
		t.Fatal("expected error when --non-interactive is set without --api-key")
	}
	ce, ok := err.(*errs.CLIError)
	if !ok {
		t.Fatalf("expected *errs.CLIError, got %T: %v", err, err)
	}
	if ce.Exit != errs.Usage {
		t.Errorf("Exit = %d, want errs.Usage(2)", ce.Exit)
	}
}

// TestAutoForwardSingleChild verifies that calling a single-child
// resource (e.g. `mmx quota`) dispatches to its only leaf
// (e.g. `mmx quota show`). Mirrors the JS single-child forwarding
// in registry.ts:94.
func TestAutoForwardSingleChild(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	root := NewRootCommand()
	root.SetArgs([]string{"quota"})
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	err := root.Execute()
	// quota show needs creds; we should get the canonical auth error.
	if err == nil {
		t.Fatal("expected error from forwarded quota show (no creds)")
	}
	ce, ok := err.(*errs.CLIError)
	if !ok {
		t.Fatalf("expected *errs.CLIError, got %T: %v", err, err)
	}
	if ce.Exit != errs.Auth {
		t.Errorf("Exit = %d, want errs.Auth(3) (forwarded to child)", ce.Exit)
	}
}

// TestAutoForwardPropagatesContext verifies that the auto-forward
// RunE sets a non-nil context on the child before invoking it.
// Without this, http.NewRequestWithContext panics with "net/http:
// nil Context" because cobra only sets c.ctx for the dispatched
// command, not for the sibling we re-dispatch to.
func TestAutoForwardPropagatesContext(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	root := NewRootCommand()
	root.SetArgs([]string{"image"})
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	// Image forwards to image generate, which then errors on
	// --prompt being missing. The key check is that we don't see
	// "net/http: nil Context" anywhere.
	err := root.Execute()
	if err == nil {
		t.Fatal("expected error (missing --prompt)")
	}
	if strings.Contains(err.Error(), "nil Context") {
		t.Errorf("auto-forward dropped context: %v", err)
	}
}

// TestMultiChildResourceUnknownCommand verifies that multi-child
// resources (text, video, etc.) return errs.Usage when called with
// no subcommand. Mirrors JS's "Unknown command" path.
func TestMultiChildResourceUnknownCommand(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	for _, name := range []string{"text", "video", "auth"} {
		t.Run(name, func(t *testing.T) {
			root := NewRootCommand()
			root.SetArgs([]string{name})
			root.SetOut(io.Discard)
			root.SetErr(io.Discard)
			err := root.Execute()
			if err == nil {
				t.Fatalf("mmx %s: expected error for missing subcommand", name)
			}
			ce, ok := err.(*errs.CLIError)
			if !ok {
				t.Fatalf("expected *errs.CLIError, got %T: %v", err, err)
			}
			if ce.Exit != errs.Usage {
				t.Errorf("mmx %s: Exit = %d, want errs.Usage(2)", name, ce.Exit)
			}
		})
	}
}

// TestUnknownTopLevelReturnsUsage verifies that running
// `mmx bogus-command` exits with errs.Usage (exit code 2), matching
// JS's ExitCode.USAGE for unknown commands.
func TestUnknownTopLevelReturnsUsage(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	root := NewRootCommand()
	root.SetArgs([]string{"definitely-not-a-real-command"})
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	err := root.Execute()
	if err == nil {
		t.Fatal("expected error for unknown command")
	}
	// The test calls root.Execute() directly (not via mmx.Execute
	// / fang), so the remap isn't applied automatically — apply
	// it here so we can assert the same exit code as the production
	// path.
	mapped := remapCobraError(err)
	ce, ok := mapped.(*errs.CLIError)
	if !ok {
		t.Fatalf("expected *errs.CLIError, got %T: %v", mapped, mapped)
	}
	if ce.Exit != errs.Usage {
		t.Errorf("Exit = %d, want errs.Usage(2)", ce.Exit)
	}
}

// TestLenientFlagParsing verifies that unknown flags do not error
// (matches JS's lenient parser). The auth check still fires
// afterwards, so the user sees a clear no-credentials message.
func TestLenientFlagParsing(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	root := NewRootCommand()
	root.SetArgs([]string{"text", "chat", "--bogus", "--message", "x"})
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	err := root.Execute()
	if err == nil {
		t.Fatal("expected error (auth) after lenient flag parsing")
	}
	ce, ok := err.(*errs.CLIError)
	if !ok {
		t.Fatalf("expected *errs.CLIError, got %T: %v", err, err)
	}
	if ce.Exit != errs.Auth {
		t.Errorf("Exit = %d, want errs.Auth(3) (auth fires after lenient parse)", ce.Exit)
	}
}

// TestRemapCobraErrorUnknownCommand ensures the cobra text-error
// remap produces an *errs.CLIError with Exit=Usage.
func TestRemapCobraErrorUnknownCommand(t *testing.T) {
	plain := &plainErr{msg: `unknown command "bogus" for "mmx"`}
	mapped := remapCobraError(plain)
	ce, ok := mapped.(*errs.CLIError)
	if !ok {
		t.Fatalf("expected *errs.CLIError, got %T", mapped)
	}
	if ce.Exit != errs.Usage {
		t.Errorf("Exit = %d, want errs.Usage(2)", ce.Exit)
	}
}

type plainErr struct{ msg string }

func (e *plainErr) Error() string { return e.msg }

// TestWriteCLIErrorJSONEnvelope sanity-checks that the error
// envelope written to stderr matches the upstream JS shape. The
// end-to-end path (root.Execute → fang → error handler) is
// exercised manually; this isolates the rendering.
func TestWriteCLIErrorJSONEnvelope(t *testing.T) {
	var buf bytes.Buffer
	err := errs.New(errs.Auth, "no credentials").WithHint("run mmx auth login")
	if err := output.WriteCLIError(&buf, output.ModeJSON, err); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"error"`) {
		t.Errorf("missing error envelope: %s", buf.String())
	}
	if !strings.Contains(buf.String(), `"code": 3`) {
		t.Errorf("missing code:3: %s", buf.String())
	}
}

// _ = output.ModeJSON — silence unused-import if unused.
var _ = output.ModeJSON

func TestWantsBanner(t *testing.T) {
	// helpWillRender answers "is the invocation going to land on the
	// root command's help page?" — `--version` / `-v` are handled in a
	// separate pre-check inside maybePrintBanner (see
	// [TestBannerSuppressedByVersion]).
	cases := []struct {
		name string
		args []string
		want bool
	}{
		{"no args", nil, true},
		{"empty slice", []string{}, true},
		{"only flags", []string{"--region", "cn", "--no-color"}, true},
		{"help long", []string{"--help"}, true},
		{"help short", []string{"-h"}, true},
		{"help with flag", []string{"--region", "cn", "--help"}, true},
		{"auth login verb", []string{"auth", "login"}, false},
		{"single verb", []string{"quota"}, false},
		{"auth --help (subcommand)", []string{"auth", "--help"}, false},
		{"auth -h (subcommand)", []string{"auth", "-h"}, false},
		{"version long", []string{"--version"}, true},
		{"version short", []string{"-v"}, true},
		{"version with verb", []string{"update", "--version"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := helpWillRender(NewRootCommand(), tc.args); got != tc.want {
				t.Errorf("helpWillRender(%v) = %v, want %v", tc.args, got, tc.want)
			}
		})
	}
}

// TestBannerSuppressedByVersion exercises maybePrintBanner directly
// (not helpWillRender) so we can verify that --version / -v disable
// the banner before the help-predictor even runs.
func TestBannerSuppressedByVersion(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"version long", []string{"--version"}},
		{"version short", []string{"-v"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			old := os.Stdout
			os.Stdout = w
			defer func() { os.Stdout = old }()
			maybePrintBanner(NewRootCommand(), tc.args)
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			out, _ := io.ReadAll(r)
			if len(out) > 0 {
				t.Errorf("banner shown for %v: %q", tc.args, out)
			}
		})
	}
}

func TestWantsJSON(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want bool
	}{
		{"no output flag", nil, false},
		{"output json two-arg", []string{"--output", "json"}, true},
		{"output JSON uppercase", []string{"--output", "JSON"}, true},
		{"output json equals", []string{"--output=json"}, true},
		{"output text", []string{"--output", "text"}, false},
		{"-o json short", []string{"-o", "json"}, true},
		{"-o=json equals", []string{"-o=json"}, true},
		{"unrelated flag", []string{"--quiet"}, false},
		{"output json mid-flags", []string{"--region", "cn", "--output", "json"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := wantsJSON(tc.args); got != tc.want {
				t.Errorf("wantsJSON(%v) = %v, want %v", tc.args, got, tc.want)
			}
		})
	}
}
