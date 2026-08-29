// Package vision implements the `mmx vision` resource.
package vision

import (
	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/cmdhelpers"
)

func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "vision",
		Short: "Image understanding (describe)",
	}
	cmd.AddCommand(newDescribeCmd())
	return cmd
}

func newDescribeCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "describe",
		Short: "Describe an image using MiniMax VLM",
		Long: `Describe an image using MiniMax VLM.

Examples:
  mmx vision describe --image photo.jpg
  mmx vision describe --image https://example.com/photo.jpg --prompt "What breed is this dog?"
  mmx vision describe --file-id file-123456789 --prompt "Extract the text"`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdhelpers.Err("vision describe")
		},
	}
	c.Flags().String("image", "", "Local image path or URL (base64 encoded automatically)")
	c.Flags().String("file-id", "", "Pre-uploaded file ID (skips base64 conversion)")
	c.Flags().String("prompt", "Describe the image.", "Question about the image")
	return c
}
