// Package vision implements the `mmx vision` resource.
package vision

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/cmdhelpers"
	"github.com/btwiuse/mmx/mmx/internal/config"
	"github.com/btwiuse/mmx/mmx/internal/errs"
	"github.com/btwiuse/mmx/mmx/internal/httpclient"
)

// NewCmd returns the `mmx vision` resource command with subcommands.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:               "vision",
		Short:             "Image understanding (describe)",
		PersistentPreRunE: cmdhelpers.AuthPreRun("vision"),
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
			return runDescribe(cmd.Context(), cmd, args)
		},
	}
	c.Flags().String("image", "", "Local image path or URL (base64 encoded automatically)")
	c.Flags().String("file-id", "", "Pre-uploaded file ID (skips base64 conversion)")
	c.Flags().String("prompt", "Describe the image.", "Question about the image")
	return c
}

// ── types ──────────────────────────────────────────────────────────────────

type vlmResponse struct {
	Content string `json:"content"`
}

func runDescribe(ctx context.Context, cmd *cobra.Command, args []string) error {
	image := strFlag(cmd, "image")
	if image == "" && len(args) > 0 {
		image = args[0]
	}
	fileID := strFlag(cmd, "file-id")
	prompt := strFlag(cmd, "prompt")
	if prompt == "" {
		prompt = "Describe the image."
	}

	// Auth check first — matches upstream JS where "No credentials
	// found" (exit 3) wins over per-flag validation (exit 2) when
	// both apply.
	cfg, err := resolveConfig(cmd)
	if err != nil {
		return err
	}

	if image != "" && fileID != "" {
		return errs.New(errs.Usage,
			"Conflicting arguments: cannot provide both --image and --file-id")
	}
	if image == "" && fileID == "" {
		return errs.New(errs.Usage,
			"Missing required argument. Must provide either --image or --file-id.").
			WithHint("mmx vision describe --image <path> OR --file-id <id>")
	}

	body := map[string]any{"prompt": prompt}
	if cfg.DryRun {
		if fileID != "" {
			body["file_id"] = fileID
		} else {
			body["image"] = image
		}
		out, _ := json.MarshalIndent(map[string]any{"request": body}, "", "  ")
		fmt.Fprintln(os.Stdout, string(out))
		return nil
	}

	if fileID != "" {
		body["file_id"] = fileID
	} else {
		imageURL, err := imageToDataURI(image)
		if err != nil {
			return err
		}
		body["image_url"] = imageURL
	}

	url := strings.TrimRight(cfg.BaseURL, "/") + "/v1/coding_plan/vlm"
	client := httpclient.New(cfg)
	var resp vlmResponse
	if err := client.RequestJSON(ctx, cfg, httpclient.RequestOptions{
		URL: url, Method: http.MethodPost, Body: body,
	}, &resp); err != nil {
		return err
	}

	switch cfg.Output {
	case "json":
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(resp)
	default:
		fmt.Println(resp.Content)
		return nil
	}
}

func imageToDataURI(pathOrURL string) (string, error) {
	if pathOrURL == "" {
		return "", errs.New(errs.Usage, "empty image path/URL")
	}
	if strings.HasPrefix(pathOrURL, "http://") || strings.HasPrefix(pathOrURL, "https://") {
		return pathOrURL, nil
	}
	data, err := os.ReadFile(pathOrURL)
	if err != nil {
		return "", errs.New(errs.NotFound, fmt.Sprintf("read image file: %v", err))
	}
	return "data:image/jpeg;base64," + base64Encode(data), nil
}

func base64Encode(data []byte) string {
	return base64.StdEncoding.EncodeToString(data)
}

// ── config glue ───────────────────────────────────────────────────────────

func resolveConfig(cmd *cobra.Command) (*config.Resolved, error) {
	return config.Resolve(config.Flags{
		APIKey:         strFlag(cmd.Root(), "api-key"),
		Region:         strFlag(cmd.Root(), "region"),
		BaseURL:        strFlag(cmd.Root(), "base-url"),
		Output:         strFlag(cmd.Root(), "output"),
		Timeout:        intFlag(cmd.Root(), "timeout"),
		Quiet:          boolFlag(cmd.Root(), "quiet"),
		Verbose:        boolFlag(cmd.Root(), "verbose"),
		NoColor:        boolFlag(cmd.Root(), "no-color"),
		DryRun:         boolFlag(cmd.Root(), "dry-run"),
		NonInteractive: boolFlag(cmd.Root(), "non-interactive"),
	})
}

func strFlag(cmd *cobra.Command, name string) string {
	if cmd == nil {
		return ""
	}
	if v, err := cmd.Flags().GetString(name); err == nil {
		return v
	}
	return ""
}

func intFlag(cmd *cobra.Command, name string) int {
	if cmd == nil {
		return 0
	}
	if v, err := cmd.Flags().GetInt(name); err == nil {
		return v
	}
	return 0
}

func boolFlag(cmd *cobra.Command, name string) bool {
	if cmd == nil {
		return false
	}
	if v, err := cmd.Flags().GetBool(name); err == nil {
		return v
	}
	return false
}

// _ = http.MethodPost — silence unused-import warning.
var _ = http.MethodPost
