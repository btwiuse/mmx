// Package video implements the `mmx video` resource: generate, task get, download.
package video

import (
	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/cmdhelpers"
)

func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "video",
		Short: "Video generation (generate, task get, download)",
	}
	cmd.AddCommand(newGenerateCmd())
	cmd.AddCommand(newTaskCmd()) // parent for `task get`
	cmd.AddCommand(newDownloadCmd())
	return cmd
}

func newGenerateCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "generate",
		Short: "Generate a video via the MiniMax Video API",
		Long: `Generate a video.

V2:    MiniMax-H3 (text/image/video/audio content, 2K)
T2V:   Hailuo-2.3
I2V:   Hailuo-2.3 (default) / Hailuo-2.3-Fast (fast mode, requires --image)
SEF:   Hailuo-02 (requires --image and --last-frame)
S2V:   S2V-01 (requires --subject-image)

Examples:
  mmx video generate --prompt "A man reads a book. Static shot."
  mmx video generate --prompt "Ocean waves at sunset." --download sunset.mp4
  mmx video generate --prompt "A robot painting." --async --quiet
  mmx video generate --prompt "A robot painting." --no-wait --quiet
  mmx video generate --model MiniMax-H3 --prompt "Ocean waves at sunset"
  mmx video generate --model MiniMax-H3 --prompt "The subject walks forward" --image start.jpg
  mmx video generate --model MiniMax-H3 --prompt "Keep the same character" --reference-image character.png --reference-video motion.mp4
  mmx video generate --prompt "Walk forward" --image start.jpg --last-frame end.jpg
  mmx video generate --prompt "A detective walking" --subject-image character.jpg`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdhelpers.Err("video generate")
		},
	}
	c.Flags().String("model", "MiniMax-Hailuo-2.3", "Model ID")
	c.Flags().String("prompt", "", "Video description")
	c.Flags().String("image", "", "Input image for image-to-video (local path or URL)")
	c.Flags().String("first-frame", "", "Backward-compatible alias for --image")
	c.Flags().MarkHidden("first-frame")
	c.Flags().String("last-frame", "", "Optional ending image (legacy SEF also requires --image; H3 supports alone)")
	c.Flags().String("subject-image", "", "Subject reference image for character consistency. Switches to S2V-01 model")
	c.Flags().StringSlice("reference-image", nil, "H3 reference image (repeatable)")
	c.Flags().StringSlice("reference-video", nil, "H3 reference video (repeatable)")
	c.Flags().StringSlice("reference-audio", nil, "H3 reference audio (repeatable)")
	c.Flags().Int("duration", 5, "Output duration in seconds (H3: 4..15)")
	c.Flags().String("ratio", "", "H3 aspect ratio: adaptive, 21:9, 16:9, 4:3, 1:1, 3:4, 9:16")
	c.Flags().String("callback-url", "", "Webhook URL for completion notification")
	c.Flags().String("download", "", "Save video to file on completion")
	c.Flags().Bool("no-wait", false, "Return task ID immediately without waiting")
	c.Flags().Bool("async", false, "Return task ID immediately (agent/CI mode)")
	c.Flags().Int("poll-interval", 5, "Polling interval when waiting, seconds")
	return c
}

// newTaskCmd returns the `task` group command, which holds `task get` (and
// its kebab alias `task-get`).
func newTaskCmd() *cobra.Command {
	task := &cobra.Command{
		Use:   "task",
		Short: "Video task operations",
	}
	task.AddCommand(newTaskGetCmd())
	return task
}

func newTaskGetCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "get",
		Short: "Query video task status",
		Long: `Query video task status.

Examples:
  mmx video task get --task-id 106916112212032
  mmx video task get --task-id 106916112212032 --output json
  mmx video task get --task-id 424010985738629 --model MiniMax-H3 --output json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdhelpers.Err("video task get")
		},
	}
	c.Flags().String("task-id", "", "Video generation task ID")
	c.Flags().String("model", "", "Use MiniMax-H3 for Video Generation V2 tasks")
	return c
}

func newDownloadCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "download",
		Short: "Download a completed video by file ID",
		Long: `Download a completed video by file ID.

Examples:
  mmx video download --file-id 176844028768320 --out video.mp4
  mmx video download --file-id 176844028768320 --out video.mp4 --quiet`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdhelpers.Err("video download")
		},
	}
	c.Flags().String("file-id", "", "File ID to download")
	c.Flags().String("out", "", "Output file path")
	return c
}
