// Package mmx implements the mmx CLI: a Go port of the mmx-cli TypeScript
// reference at https://github.com/MiniMax-AI/cli.
//
// Use NewRootCommand to obtain the cobra command tree, then run it via
// charm.land/fang/v2 (see cmd/mmx).
package mmx

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"charm.land/fang/v2"

	"github.com/btwiuse/mmx/mmx/cmd/auth"
	"github.com/btwiuse/mmx/mmx/cmd/config"
	"github.com/btwiuse/mmx/mmx/cmd/file"
	"github.com/btwiuse/mmx/mmx/cmd/image"
	"github.com/btwiuse/mmx/mmx/cmd/quota"
	"github.com/btwiuse/mmx/mmx/cmd/search"
	"github.com/btwiuse/mmx/mmx/cmd/speech"
	"github.com/btwiuse/mmx/mmx/cmd/text"
	"github.com/btwiuse/mmx/mmx/cmd/update"
	"github.com/btwiuse/mmx/mmx/cmd/video"
	"github.com/btwiuse/mmx/mmx/cmd/vision"
	"github.com/btwiuse/mmx/mmx/internal/banner"
	"github.com/btwiuse/mmx/mmx/internal/errs"
	"github.com/btwiuse/mmx/mmx/internal/options"
	"github.com/btwiuse/mmx/mmx/internal/output"
)

// Version matches CLI_VERSION in mmx-cli/src/version.ts. It's a `var`
// (not const) so the linker can override it via -ldflags "-X"; the
// release pipeline stamps both this symbol and the one in
// mmx/internal/version/package.go.
var Version = "1.0.22"

// NewRootCommand returns the cobra command tree for the mmx CLI.
//
// Mirrors the resource layout in mmx-cli/src/registry.ts:
// auth, text, speech, image, video, search, vision, quota, config, file, update.
func NewRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:           "mmx <resource> <command> [flags]",
		Short:         "CLI for the MiniMax AI Platform",
		Long:          "mmx is a Go port of the mmx-cli reference for the MiniMax AI Platform.\nGenerate text, speech, images, and video; search the web; describe images;\nmanage files; query quota; configure auth and regions.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	root.AddCommand(auth.NewCmd())
	root.AddCommand(text.NewCmd())
	root.AddCommand(speech.NewCmd())
	root.AddCommand(image.NewCmd())
	root.AddCommand(video.NewCmd())
	root.AddCommand(search.NewCmd())
	root.AddCommand(vision.NewCmd())
	root.AddCommand(quota.NewCmd())
	root.AddCommand(config.NewCmd())
	root.AddCommand(file.NewCmd())
	root.AddCommand(update.NewCmd())

	// Auto-forward single-child resources (e.g. `mmx quota` → `mmx
	// quota show`, `mmx image` → `mmx image generate`). Mirrors
	// js/src/registry.ts:94. Without this, those commands would
	// either show help (exit 0) or hit a "missing subcommand" error
	// instead of triggering the auth check / API call.
	for _, sub := range root.Commands() {
		autoForwardSingleChild(sub)
	}

	// Attach the upstream GLOBAL_OPTIONS as persistent flags on the root.
	// Cobra propagates persistent flags downward automatically, so every
	// subcommand accepts --api-key, --region, etc. without any extra wiring.
	for _, def := range options.GlobalOptions {
		bindGlobalFlag(root, def)
	}

	// Allow unknown flags so we match JS's lenient parser. JS treats
	// `--bogus` as a no-op rather than a hard error; with this
	// whitelist set, cobra does the same — the auth check still
	// fires later and the user sees the no-creds / API error rather
	// than a flag-parsing error.
	setLenient := func(fs *pflag.FlagSet) {
		fs.ParseErrorsWhitelist.UnknownFlags = true
	}
	setLenient(root.PersistentFlags())
	setLenient(root.Flags())
	// Each leaf has its own flag set; walk the tree and whitelist
	// every one so leaves inherit lenient parsing.
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		setLenient(c.PersistentFlags())
		setLenient(c.Flags())
		for _, ch := range c.Commands() {
			walk(ch)
		}
	}
	for _, sub := range root.Commands() {
		walk(sub)
	}

	// Intercept flag-parsing errors so we can return ExitCode.USAGE
	// (=2) instead of cobra's default 1. JS throws ExitCode.USAGE for
	// every flag error.
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return errs.New(errs.Usage, err.Error())
	})

	return root
}

// autoForwardSingleChild wires a resource's RunE so that calling
// the resource with no subcommand dispatches to its single child.
// Mirrors the JS single-child forwarding in registry.ts:94.
//
// We carry over global-flag values that were explicitly set on the
// parent invocation (e.g. `--region cn`) so the forwarded child
// sees the same context. PersistentPreRunE on the child fires
// normally — that's how `mmx quota` ends up going through the auth
// check just like `mmx quota show`.
//
// Multi-child resources get a "missing subcommand" RunE that returns
// ExitCode.USAGE so the shell sees exit 2 — matches the JS
// behaviour of throwing CLIError("Unknown command", ExitCode.USAGE).
func autoForwardSingleChild(c *cobra.Command) {
	if c.RunE != nil {
		return
	}
	children := c.Commands()
	if len(children) == 1 {
		autoForwardToOnlyChild(c, children[0])
		return
	}
	if len(children) > 1 {
		c.RunE = func(cmd *cobra.Command, args []string) error {
			names := make([]string, 0, len(children))
			for _, ch := range children {
				names = append(names, ch.Name())
			}
			return errs.New(errs.Usage,
				fmt.Sprintf("Unknown command: mmx %s\n\nAvailable commands: %s",
					cmd.Name(), strings.Join(names, ", "))).
				WithHint(fmt.Sprintf("mmx %s --help", cmd.Name()))
		}
	}
}

// autoForwardToOnlyChild is the single-child case: invoke the only
// child's RunE directly, propagating global flags and any
// PersistentPreRunE the child has installed (e.g. cmdhelpers.AuthPreRun
// so the no-credentials check still fires before per-flag validation,
// matching JS's ensureAuth flow).
func autoForwardToOnlyChild(c *cobra.Command, child *cobra.Command) {
	if child.RunE == nil {
		return
	}
	c.RunE = func(cmd *cobra.Command, args []string) error {
		// Propagate any global flags the user set on the resource
		// invocation to the child so the forwarded call sees them.
		cmd.Root().PersistentFlags().VisitAll(func(f *pflag.Flag) {
			if !f.Changed {
				return
			}
			if child.PersistentFlags().Lookup(f.Name) != nil {
				return
			}
			if child.Flags().Lookup(f.Name) != nil {
				return
			}
			switch f.Value.Type() {
			case "bool":
				v, _ := cmd.Root().PersistentFlags().GetBool(f.Name)
				_ = child.PersistentFlags().Set(f.Name, boolToStr(v))
			default:
				v, _ := cmd.Root().PersistentFlags().GetString(f.Name)
				_ = child.PersistentFlags().Set(f.Name, v)
			}
		})

		// Propagate the parent's context to the child. Without this
		// the child sees a nil context (cobra normally does this
		// during ExecuteC, but we're calling child.RunE directly to
		// bypass the cobra dispatch and the child's own cobra wiring).
		parentCtx := cmd.Context()
		if parentCtx == nil {
			parentCtx = context.Background()
		}
		child.SetContext(parentCtx)

		// Fire the child's PersistentPreRunE chain manually so the
		// auth check (and any other pre-run hooks) still run. This
		// mirrors the JS behaviour where ensureAuth fires before
		// command logic, regardless of whether the user typed the
		// resource directly or via its subcommand.
		walk := child
		for walk != nil {
			if walk.PersistentPreRunE != nil {
				if err := walk.PersistentPreRunE(child, args); err != nil {
					return err
				}
			}
			walk = walk.Parent()
			if walk == nil || walk == cmd.Root() {
				break
			}
		}
		// Also fire the root's PersistentPreRunE if set (defensive).
		if cmd.Root().PersistentPreRunE != nil {
			if err := cmd.Root().PersistentPreRunE(child, args); err != nil {
				return err
			}
		}

		return child.RunE(child, args)
	}
}

// boolToStr renders a bool flag value as the string cobra/pflag's
// Set expects.
func boolToStr(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

// Execute runs the cobra tree through fang and returns the exit code
// the process should report. Callers (cmd/mmx) typically write
// os.Exit(Execute(ctx)).
//
// Errors are rendered as the upstream {error:{code,message,hint}}
// envelope when --output json is set or stdout is not a TTY.
// Otherwise fang's styled ERROR box is used. fang's ErrorHandler is
// responsible for the print; Execute just returns the exit code.
func Execute(ctx context.Context) int {
	root := NewRootCommand()

	// Pre-emit the MiniMax brand mark before fang renders help so the
	// banner appears at the very top of any help-displaying invocation
	// (`mmx`, `mmx --help`, `mmx -h`). We render it ourselves instead
	// of putting it in root.Long because fang's [charm.land/fang/v2]
	// would run the banner through lipgloss's PaddingLeft, breaking
	// the block-art column alignment. Mirrors the JS render in
	// js/src/registry.ts:175-202.
	maybePrintBanner(root, os.Args[1:])

	err := fang.Execute(ctx, root,
		fang.WithVersion(Version),
		fang.WithErrorHandler(jsonAwareErrorHandler(root)),
	)
	if err != nil {
		// Remap cobra's plain-text usage errors (unknown command,
		// unknown flag, etc.) into *errs.CLIError with Exit=Usage so
		// the exit code matches upstream mmx-cli (ExitCode.USAGE=2).
		return int(errs.Code(remapCobraError(err)))
	}
	return 0
}

// maybePrintBanner emits the brand mark to root's stdout when the
// current invocation is going to render help. We only fire when at
// least one of these is true:
//   - args contains `--help` or `-h`
//   - args leaves no positional verb for cobra to dispatch (empty
//     `mmx`, or only flags like `mmx --region cn`)
//
// non-help invocations (e.g. `mmx auth login`) get no banner, matching
// JS behavior where the brand mark only appears on the root help
// page.
//
// We also skip the banner when `--output json` is set — the user has
// explicitly asked for machine-readable output, so the brand mark
// would only get in the way of jq pipelines.
func maybePrintBanner(root *cobra.Command, args []string) {
	if wantsJSON(args) {
		return
	}
	// Asking for the version explicitly bypasses the banner too;
	// fang handles --version / -v by exiting with just the version
	// string, mirroring js/src/main.ts:39-42.
	for _, a := range args {
		if a == "--version" || a == "-v" {
			return
		}
	}
	if !helpWillRender(root, args) {
		return
	}
	noColor := false
	for _, a := range args {
		if a == "--no-color" {
			noColor = true
			break
		}
	}
	w := os.Stdout
	_ = banner.Render(w, banner.ShouldRender(w, noColor))
}

// helpWillRender returns true when cobra will end up showing the
// root command's help for this invocation. We only print the banner
// on root help — js/src/registry.ts:146-173 only invokes the brand
// mark from printRootHelp, which is reached when
// `commandPath.length === 0`. Subcommand help (e.g. `mmx auth --help`)
// goes through printCommandHelp in JS, which omits the banner.
//
// We re-parse args through cobra's flag set so that values consumed
// by flags (e.g. `--region cn`'s "cn") don't get mistaken for positional
// verbs. This mirrors what cobra itself sees at execute-time, so our
// prediction stays in sync with the actual auto-help decision.
//
// The banner fires whenever no positional verb reaches cobra — that
// catches `mmx`, `mmx --help`, `mmx --region cn`, and friends. Any
// non-empty post-parse positional list means a subcommand is being
// addressed (or being helped), so we stay quiet.
func helpWillRender(root *cobra.Command, args []string) bool {
	fs := cloneFlagSet(root)
	err := fs.Parse(args)
	if err == pflag.ErrHelp {
		// `--help` / `-h` was consumed by the root flag set. Cobra's
		// flag-walk-up would otherwise find it on the root, so the help
		// page that renders is the root one — which IS the page that
		// should carry the banner. Empty positional list confirms this.
		return len(fs.Args()) == 0
	}
	if err != nil {
		// Real flag parse failure (unknown flag, missing value, etc.)
		// will surface as a usage error later; treat it as help-worthy
		// so the user still gets the brand mark on the diagnostic page.
		return true
	}
	return len(fs.Args()) == 0
}

// cloneFlagSet returns a shallow copy of root's flag set so we can run
// [pflag.FlagSet.Parse] against it without mutating the live flag
// values that fang.Execute will observe. We don't actually need the
// flag values here — only the post-parse positional argument list.
//
// We pipe Parse's automatic Usage printout to io.Discard because
// pflag.PrintDefaults otherwise writes its own help block to stderr
// on any parse failure (including `ErrHelp` from `--help`), which
// would race with the real help output we eventually emit.
func cloneFlagSet(root *cobra.Command) *pflag.FlagSet {
	src := root.Flags()
	dst := pflag.NewFlagSet(root.Name(), pflag.ContinueOnError)
	dst.ParseErrorsWhitelist.UnknownFlags = true
	dst.SetOutput(io.Discard)
	src.VisitAll(func(f *pflag.Flag) {
		dst.AddFlag(f)
	})
	return dst
}

// wantsJSON reports whether the user asked for JSON output. We treat
// `--output json` as a hard signal that the caller is scripting the
// CLI and shouldn't get ASCII art injected into the output stream.
func wantsJSON(args []string) bool {
	for i, a := range args {
		if a != "--output" && a != "-o" {
			continue
		}
		if i+1 < len(args) && strings.EqualFold(args[i+1], "json") {
			return true
		}
	}
	// Also support --output=json / -o=json
	for _, a := range args {
		if !strings.HasPrefix(a, "--output=") && !strings.HasPrefix(a, "-o=") {
			continue
		}
		val := a[strings.IndexByte(a, '=')+1:]
		if strings.EqualFold(val, "json") {
			return true
		}
	}
	return false
}

// bindGlobalFlag adds a single OptionDef as a persistent flag on cmd.
func bindGlobalFlag(cmd *cobra.Command, def options.OptionDef) {
	fs := cmd.PersistentFlags()
	name, usage := splitFlag(def.Flag, def.Description)
	if placeholder := placeholderOf(def.Flag); placeholder != "" {
		// Fang renders "--name" then the description without the value
		// placeholder; upstream mmx-cli's help puts it on the same row.
		// Fold the placeholder into the first line of the description so
		// the rendered help stays useful.
		usage = fmt.Sprintf("<%s> %s", placeholder, usage)
	}

	switch {
	case def.Type == options.Array:
		fs.StringSlice(name, nil, usage)
	case def.Type == options.Number:
		fs.Int(name, 0, usage)
	case def.IsBoolean():
		fs.Bool(name, false, usage)
	default:
		fs.String(name, "", usage)
	}
	if def.Hidden && cmd.Flag(name) != nil {
		cmd.Flag(name).Hidden = true
	}
}

// placeholderOf returns the bare "<value>" or "[value]" placeholder text
// from an OptionDef.Flag (e.g. "--api-key <key>" → "key"). Returns "" when
// no placeholder is present (boolean flag).
func placeholderOf(flag string) string {
	for _, open := range []string{"<", "["} {
		start := strings.Index(flag, open)
		end := -1
		switch open {
		case "<":
			end = strings.Index(flag, ">")
		case "[":
			end = strings.Index(flag, "]")
		}
		if start >= 0 && end > start {
			return flag[start+1 : end]
		}
	}
	return ""
}

// splitFlag strips leading dashes and any "<value>" / "[value]" placeholders
// from an OptionDef.Flag, returning the bare flag name (e.g. "--api-key <key>"
// → "api-key").
func splitFlag(flag, desc string) (name, usage string) {
	name = flag
	for len(name) > 0 && name[0] == '-' {
		name = name[1:]
	}
	// Drop "<value>" / "[value]" placeholders that come after the name.
	for _, sep := range []string{" <", " ["} {
		if i := strings.Index(name, sep); i >= 0 {
			name = name[:i]
		}
	}
	return name, desc
}

// jsonAwareErrorHandler returns a fang.ErrorHandler that renders CLI
// errors as the upstream JSON envelope when --output is json or
// stdout is piped, and falls back to fang's default (boxed) style
// otherwise.
//
// Errors whose text starts with one of cobra's "usage error"
// prefixes (unknown command / unknown flag / flag needs an argument
// / etc.) are remapped to *errs.CLIError with Exit=Usage so the
// exit code matches upstream mmx-cli (which uses ExitCode.USAGE=2).
func jsonAwareErrorHandler(root *cobra.Command) fang.ErrorHandler {
	return func(w io.Writer, styles fang.Styles, err error) {
		mode := jsonMode(root)
		mapped := remapCobraError(err)
		if mode == output.ModeJSON {
			_ = output.WriteCLIError(w, mode, mapped)
			return
		}
		fang.DefaultErrorHandler(w, styles, mapped)
	}
}

// remapCobraError wraps cobra's plain-text usage errors in a
// *errs.CLIError with Exit=Usage so the shell sees exit code 2
// instead of the cobra-default 1. Mirrors the JS heuristic of
// ExitCode.USAGE for parse failures.
func remapCobraError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := err.(*errs.CLIError); ok {
		return err
	}
	msg := err.Error()
	for _, prefix := range []string{
		"unknown command",
		"unknown flag",
		"unknown shorthand flag",
		"flag needs an argument",
		"invalid argument",
		"no such flag",
	} {
		if strings.HasPrefix(msg, prefix) {
			return errs.New(errs.Usage, msg)
		}
	}
	return err
}

// jsonMode returns ModeJSON when --output was set to "json" on any
// command in the chain or when stdout is not a TTY.
func jsonMode(root *cobra.Command) output.Mode {
	if root == nil {
		return output.ModeText
	}
	v, _ := root.Flags().GetString("output")
	return output.Detect(v)
}
