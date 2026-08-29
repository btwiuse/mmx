// Package update implements the `mmx update` resource.
package update

import (
	"fmt"

	"github.com/spf13/cobra"
)

// NewCmd returns the `mmx update` resource command with subcommands.
func NewCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "update",
		Short: "Update mmx to a newer version",
		Long: `Update mmx to a newer version.

Examples:
  mmx update`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUpdate()
		},
	}
}

func runUpdate() error {
	// Upstream `update` is informational: it just tells users how to pull a
	// newer binary. The Go binary is typically installed via `go install`
	// or built from this checkout, so we surface both routes. Future
	// work could wire this to a real self-update path (releases on
	// GitHub, source-build helper, etc.).
	msg := `mmx (Go port) update not yet wired.

Recommended paths:

  # install the latest release
  go install github.com/btwiuse/mmx/cmd/mmx@latest

  # or rebuild from this checkout
  git pull && go build -o $(which mmx) ./cmd/mmx

Current version: run 'mmx --version' to see it.
`
	fmt.Print(msg)
	return nil
}
