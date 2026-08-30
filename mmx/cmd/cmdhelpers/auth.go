// Package cmdhelpers holds tiny utilities shared by every `mmx/cmd/*`
// resource package.
package cmdhelpers

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/internal/config"
	"github.com/btwiuse/mmx/mmx/internal/errs"
)

// Err returns a placeholder error used by stub commands.
func Err(path string) error {
	return fmt.Errorf("not implemented: %s", path)
}

// noAuthSetup lists commands that own their own auth surface (or
// don't need a key). Mirrors the NO_AUTH_SETUP list in
// js/src/main.ts. Everything else goes through ensureAuth before the
// command runs, so missing-credentials errors fire before any
// per-flag validation.
var noAuthSetup = map[string]bool{
	"auth login":           true,
	"auth logout":          true,
	"auth status":          true, // handled inside runStatus for friendly body
	"config show":          true,
	"config set":           true,
	"config export-schema": true,
	"update":               true,
}

// RequiresAuth returns true when the named command needs a
// credential check before running.
func RequiresAuth(commandPath string) bool {
	return !noAuthSetup[commandPath]
}

// NoCredentialsError is the canonical "no credentials configured"
// error in the upstream mmx-cli shape. cmdauth package wraps this in
// a PersistentPreRunE.
func NoCredentialsError(hint string) error {
	return errs.New(errs.Auth, "no credentials configured; run `mmx auth login` first").
		WithHint(hint)
}

// AuthPreRun returns a cobra PersistentPreRunE that enforces the
// "no credentials" check before any command logic runs. Mirrors the
// JS ensureAuth() flow in js/src/main.ts so missing-credentials
// errors (exit code 3) win over per-flag validation (exit code 2).
//
// --dry-run bypasses the check so users can preview request bodies
// without authenticating (matches the JS behaviour when an --api-key
// is on the command line, but Go is more lenient: dry-run alone is
// enough).
//
// Each resource's NewCmd() wires this into the resource root with
// the appropriate resource-name prefix; leaf commands inherit it.
func AuthPreRun(resource string) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, _ []string) error {
		// Build the command path (e.g. "vision describe") so we can
		// skip the check for NO_AUTH_SETUP entries.
		path := cmd.Name()
		for p := cmd.Parent(); p != nil && p.Name() != ""; p = p.Parent() {
			path = p.Name() + " " + path
		}
		if !RequiresAuth(path) {
			return nil
		}

		// If this command has subcommands and the call landed here
		// without selecting one (i.e. cobra is about to run this
		// command's own RunE, not a child's), let the RunE handle
		// the missing-subcommand error first. We detect this by
		// checking that the user's input had exactly the resource
		// name plus global flags.
		if len(cmd.Commands()) > 0 {
			return nil
		}

		// --dry-run bypasses the auth check (Go is more permissive
		// than JS here — dry-run should work even without creds so
		// users can preview the request body).
		if v, _ := cmd.Flags().GetBool("dry-run"); v {
			if rp, _ := cmd.Root().Flags().GetBool("dry-run"); rp {
				return nil
			}
		}

		// Build the same Resolved shape runXxx uses. The PersistentPreRun
		// fires before command-specific flags are populated, but the
		// credentials check only depends on global flags (api-key,
		// region, base-url) which are already on the root.
		flags := config.Flags{}
		if v, err := cmd.Root().Flags().GetString("api-key"); err == nil {
			flags.APIKey = v
		}
		if v, err := cmd.Root().Flags().GetString("region"); err == nil {
			flags.Region = v
		}
		if v, err := cmd.Root().Flags().GetString("base-url"); err == nil {
			flags.BaseURL = v
		}
		if v, err := cmd.Root().Flags().GetString("output"); err == nil {
			flags.Output = v
		}
		if v, err := cmd.Root().Flags().GetBool("quiet"); err == nil {
			flags.Quiet = v
		}
		if v, err := cmd.Root().Flags().GetBool("verbose"); err == nil {
			flags.Verbose = v
		}
		if v, err := cmd.Root().Flags().GetBool("no-color"); err == nil {
			flags.NoColor = v
		}
		if v, err := cmd.Root().Flags().GetBool("dry-run"); err == nil {
			flags.DryRun = v
		}
		if v, err := cmd.Root().Flags().GetInt("timeout"); err == nil {
			flags.Timeout = v
		}
		if v, err := cmd.Root().Flags().GetBool("non-interactive"); err == nil {
			flags.NonInteractive = v
		}

		cfg, err := config.Resolve(flags)
		if err != nil {
			return err
		}
		// CredentialToken surfaces the canonical auth error when
		// nothing is configured.
		_, _, err = cfg.CredentialToken()
		return err
	}
}
