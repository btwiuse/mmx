// Package config implements the `mmx config` resource.
package config

import (
	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/cmdhelpers"
)

func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "CLI configuration (show, set, export-schema)",
	}
	cmd.AddCommand(newShowCmd())
	cmd.AddCommand(newSetCmd())
	cmd.AddCommand(newExportSchemaCmd())
	return cmd
}

func newShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Display current configuration",
		Long: `Display current configuration.

Examples:
  mmx config show
  mmx config show --output json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdhelpers.Err("config show")
		},
	}
}

func newSetCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "set --key <key> --value <value>",
		Short: "Set a config value",
		Long: `Set a config value.

Examples:
  mmx config set --key output --value json
  mmx config set --key timeout --value 600
  mmx config set --key proxy --value http://127.0.0.1:7890
  mmx config set --key base_url --value https://api-uw.minimax.io`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdhelpers.Err("config set")
		},
	}
	c.Flags().String("key", "", "Config key (region, base_url, output, timeout, api_key, proxy, default_text_model, default_speech_model, default_video_model)")
	c.Flags().String("value", "", "Value to set")
	return c
}

func newExportSchemaCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "export-schema",
		Short: "Export CLI command(s) as Anthropic/OpenAI-compatible JSON tool schemas",
		Long: `Export all (or one) CLI command(s) as Anthropic/OpenAI-compatible JSON tool schemas.

When --command is omitted, commands starting with "auth ", "config ", or
"update" are filtered out.

Examples:
  mmx config export-schema
  mmx config export-schema --command "video generate"`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdhelpers.Err("config export-schema")
		},
	}
	c.Flags().String("command", "", "Export schema for a specific command only (e.g. \"image generate\")")
	return c
}
