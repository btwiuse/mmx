// Package quota implements the `mmx quota` resource.
package quota

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/cmdhelpers"
	"github.com/btwiuse/mmx/mmx/internal/config"
	"github.com/btwiuse/mmx/mmx/internal/errs"
	"github.com/btwiuse/mmx/mmx/internal/output"
	"github.com/btwiuse/mmx/mmx/internal/quota"
)

// NewCmd returns the `mmx quota` resource command with subcommands.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:               "quota",
		Short:             "Usage quotas (show)",
		PersistentPreRunE: cmdhelpers.AuthPreRun("quota"),
	}
	cmd.AddCommand(newShowCmd())
	return cmd
}

func newShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Display Token Plan usage and remaining quotas",
		Long: `Display Token Plan usage and remaining quotas.

Examples:
  mmx quota show
  mmx quota show --output json
  mmx quota show --quiet`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runShow(cmd.Context(), cmd)
		},
	}
}

// runShow fetches quota (or balance for sk-api-* keys) and renders it in
// either text or JSON mode. In `--quiet` mode the output is tab-separated
// for easy piping.
func runShow(ctx context.Context, cmd *cobra.Command) error {
	cfg, err := resolveRunConfig(cmd)
	if err != nil {
		return err
	}
	if cfg.DryRun {
		fmt.Println("Would fetch quota information.")
		return nil
	}
	if !cfg.HasCredential() {
		return errs.New(errs.Auth,
			"no credentials configured; run `mmx auth login` first")
	}

	body, err := quota.Fetch(ctx, cfg)
	if err != nil {
		return err
	}

	switch output.Detect(cfg.Output) {
	case output.ModeJSON:
		return renderJSON(body)
	default:
		return renderText(cmd, cfg, body)
	}
}

// renderJSON dumps the raw response back; for QuotaResponse it's a
// `model_remains` array plus `base_resp`, for AccountBalanceResponse it's
// the balance fields.
func renderJSON(body any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(body)
}

func renderText(cmd *cobra.Command, cfg *config.Resolved, body any) error {
	quiet, _ := cmd.Root().PersistentFlags().GetBool("quiet")
	if quiet {
		if q, ok := body.(quota.QuotaResponse); ok {
			quota.RenderQuiet(os.Stdout, q)
			return nil
		}
		// Balance has no --quiet form; fall through to plain.
	}

	w := io.Writer(os.Stdout)
	switch b := body.(type) {
	case quota.AccountBalanceResponse:
		quota.RenderBalance(w, b)
	case quota.QuotaResponse:
		quota.RenderQuota(w, b)
	default:
		return errors.New("unexpected response shape from quota.Fetch")
	}
	return nil
}

// resolveRunConfig copies the cobra PersistentFlags into a config.Flags and
// returns the resolved runtime Config. Caller owns the resolved cfg; it is
// the only input the quota HTTP request needs.
func resolveRunConfig(cmd *cobra.Command) (*config.Resolved, error) {
	getString := func(name string) string {
		if cmd == nil {
			return ""
		}
		if cmd.Root() != nil {
			if v, err := cmd.Root().PersistentFlags().GetString(name); err == nil {
				return v
			}
		}
		if v, err := cmd.Flags().GetString(name); err == nil {
			return v
		}
		return ""
	}
	getInt := func(name string) int {
		if cmd == nil {
			return 0
		}
		if cmd.Root() != nil {
			if v, err := cmd.Root().PersistentFlags().GetInt(name); err == nil {
				return v
			}
		}
		return 0
	}
	getBool := func(name string) bool {
		if cmd == nil {
			return false
		}
		if cmd.Root() != nil {
			if f := cmd.Root().PersistentFlags().Lookup(name); f != nil && f.Value.Type() == "bool" {
				if v, err := cmd.Root().PersistentFlags().GetBool(name); err == nil {
					return v
				}
			}
		}
		return false
	}

	return config.Resolve(config.Flags{
		APIKey:         getString("api-key"),
		Region:         getString("region"),
		BaseURL:        getString("base-url"),
		Output:         getString("output"),
		Timeout:        getInt("timeout"),
		Quiet:          getBool("quiet"),
		Verbose:        getBool("verbose"),
		NoColor:        getBool("no-color"),
		DryRun:         getBool("dry-run"),
		NonInteractive: getBool("non-interactive"),
	})
}
