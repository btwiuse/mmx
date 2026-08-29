// Package update implements the `mmx update` resource.
package update

import (
	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/cmdhelpers"
)

func NewCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "update",
		Short: "Update mmx to a newer version",
		Long: `Update mmx to a newer version.

Examples:
  mmx update`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdhelpers.Err("update")
		},
	}
}
