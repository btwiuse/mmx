// Package search implements the `mmx search` resource.
package search

import (
	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/cmdhelpers"
)

func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "search",
		Short: "Web search (query)",
	}
	cmd.AddCommand(newQueryCmd())
	return cmd
}

func newQueryCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "query",
		Short: "Search the web via MiniMax",
		Long: `Search the web via MiniMax.

Note: the underlying /v1/coding_plan/search API returns at most 10
results per call and does not currently support pagination, so
refining your --q is the only way to see different results.

Examples:
  mmx search query --q "MiniMax AI"
  mmx search query --q "latest news" --output json`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdhelpers.Err("search query")
		},
	}
	c.Flags().String("q", "", "Search query string")
	c.Flags().String("query", "", "Alias for --q")
	c.Flags().MarkHidden("query")
	return c
}
