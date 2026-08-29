// Package image implements the `mmx image` resource.
package image

import (
	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/cmdhelpers"
)

func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "image",
		Short: "Image generation (generate)",
	}
	cmd.AddCommand(newGenerateCmd())
	return cmd
}

func newGenerateCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "generate",
		Short: "Generate images (image-01 / image-01-live)",
		Long: `Generate images (image-01 / image-01-live).

Examples:
  mmx image generate --prompt "A cat in a spacesuit on Mars" --aspect-ratio 16:9
  mmx image generate --prompt "Logo design" --n 3 --out-dir ./generated/
  mmx image generate --prompt "Mountain landscape" --quiet
  mmx image generate --prompt "A castle" --seed 42
  mmx image generate --prompt "Wide landscape" --width 1920 --height 1080
  mmx image generate --prompt "sunset" --prompt-optimizer --aigc-watermark
  mmx image generate --prompt "A cat" --out /tmp/cat.jpg
  mmx image generate --prompt "A cat" --response-format base64`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdhelpers.Err("image generate")
		},
	}
	c.Flags().String("prompt", "", "Image description")
	c.Flags().String("aspect-ratio", "", "Aspect ratio (e.g. 16:9, 1:1). Ignored if --width and --height are both specified")
	c.Flags().Int("n", 1, "Number of images to generate")
	c.Flags().Int64("seed", 0, "Random seed for reproducible generation")
	c.Flags().Int("width", 0, "Custom width in pixels (range [512, 2048], multiple of 8). Only for image-01 model. Overrides --aspect-ratio")
	c.Flags().Int("height", 0, "Custom height in pixels (range [512, 2048], multiple of 8). Only for image-01 model. Overrides --aspect-ratio")
	c.Flags().Bool("prompt-optimizer", false, "Automatically optimize the prompt before generation")
	c.Flags().Bool("aigc-watermark", false, "Embed AI-generated content watermark in the output image")
	c.Flags().String("subject-ref", "", "Subject reference for character consistency. Format: type=character,image=path-or-url")
	c.Flags().String("out", "", "Save image to exact file path (single image only)")
	c.Flags().String("response-format", "url", "Response format: url (download), base64 (embed)")
	c.Flags().String("out-dir", ".", "Download images to directory")
	c.Flags().String("out-prefix", "image", "Filename prefix")
	return c
}
