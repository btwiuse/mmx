// Package quota implements the `mmx quota` resource.
package quota

import (
	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/cmdhelpers"
)

func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "quota",
		Short: "Usage quotas (show)",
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
  mmx quota show --output json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdhelpers.Err("quota show")
		},
	}
}
