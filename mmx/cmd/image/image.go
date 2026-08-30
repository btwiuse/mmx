// Package image implements the `mmx image` resource.
package image

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/cmdhelpers"
	"github.com/btwiuse/mmx/mmx/internal/config"
	"github.com/btwiuse/mmx/mmx/internal/errs"
	"github.com/btwiuse/mmx/mmx/internal/httpclient"
)

// NewCmd returns the `mmx image` resource command with subcommands.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:               "image",
		Short:             "Image generation (generate)",
		PersistentPreRunE: cmdhelpers.AuthPreRun("image"),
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
			return runGenerate(cmd.Context(), cmd, args)
		},
	}
	c.Flags().String("prompt", "", "Image description")
	c.Flags().String("aspect-ratio", "", "Aspect ratio (e.g. 16:9, 1:1). Ignored if --width and --height are both specified")
	c.Flags().Int("n", 1, "Number of images to generate")
	c.Flags().Int64("seed", 0, "Random seed for reproducible generation")
	c.Flags().Int("width", 0, "Custom width in pixels (range [512, 2048], multiple of 8). Only for image-01 model")
	c.Flags().Int("height", 0, "Custom height in pixels (range [512, 2048], multiple of 8). Only for image-01 model")
	c.Flags().Bool("prompt-optimizer", false, "Automatically optimize the prompt before generation")
	c.Flags().Bool("aigc-watermark", false, "Embed AI-generated content watermark in the output image")
	c.Flags().String("subject-ref", "", "Subject reference for character consistency. Format: type=character,image=path-or-url")
	c.Flags().String("out", "", "Save image to exact file path (single image only)")
	c.Flags().String("response-format", "url", "Response format: url (download), base64 (embed)")
	c.Flags().String("out-dir", ".", "Download images to directory")
	c.Flags().String("out-prefix", "image", "Filename prefix")
	return c
}

// ── request / response types ─────────────────────────────────────────────

type imageRequest struct {
	Model           string             `json:"model"`
	Prompt          string             `json:"prompt"`
	AspectRatio     string             `json:"aspect_ratio,omitempty"`
	N               int                `json:"n,omitempty"`
	Seed            *int64             `json:"seed,omitempty"`
	Width           *int               `json:"width,omitempty"`
	Height          *int               `json:"height,omitempty"`
	PromptOptimizer bool               `json:"prompt_optimizer,omitempty"`
	AIGCWatermark   bool               `json:"aigc_watermark,omitempty"`
	ResponseFormat  string             `json:"response_format,omitempty"`
	SubjectReference []imageSubjectRef `json:"subject_reference,omitempty"`
}

type imageSubjectRef struct {
	Type      string `json:"type"`
	ImageURL  string `json:"image_url,omitempty"`
	ImageFile string `json:"image_file,omitempty"`
}

type imageResponse struct {
	Data imageData `json:"data"`
}

type imageData struct {
	ImageURLs    []string `json:"image_urls,omitempty"`
	ImageBase64  []string `json:"image_base64,omitempty"`
	TaskID       string   `json:"task_id"`
	SuccessCount int      `json:"success_count"`
	FailedCount  int      `json:"failed_count"`
}

// ── run ───────────────────────────────────────────────────────────────────

func runGenerate(ctx context.Context, cmd *cobra.Command, args []string) error {
	prompt := strFlag(cmd, "prompt")
	if prompt == "" && len(args) > 0 {
		prompt = strings.Join(args, " ")
	}
	if prompt == "" {
		return errs.New(errs.Usage, "--prompt is required").
			WithHint("mmx image generate --prompt <text>")
	}

	width := intFlag(cmd, "width")
	height := intFlag(cmd, "height")
	if (width > 0) != (height > 0) {
		return errs.New(errs.Usage,
			"--width and --height must be specified together")
	}
	if width > 0 {
		if err := validateSize("width", width); err != nil {
			return err
		}
	}
	if height > 0 {
		if err := validateSize("height", height); err != nil {
			return err
		}
	}

	outPath := strFlag(cmd, "out")
	n := intFlag(cmd, "n")
	if outPath != "" && n > 1 {
		return errs.New(errs.Usage,
			"--out cannot be used with --n > 1. Use --out-dir instead.")
	}

	responseFormat := strings.ToLower(strFlag(cmd, "response-format"))
	if responseFormat != "url" && responseFormat != "base64" {
		return errs.New(errs.Usage,
			fmt.Sprintf("--response-format must be 'url' or 'base64', got %q", responseFormat))
	}

	cfg, err := resolveConfig(cmd)
	if err != nil {
		return err
	}

	body := imageRequest{
		Model:          "image-01",
		Prompt:         prompt,
		N:              n,
		ResponseFormat: responseFormat,
	}
	if width > 0 && height > 0 {
		w, h := width, height
		body.Width = &w
		body.Height = &h
	} else if ar := strFlag(cmd, "aspect-ratio"); ar != "" {
		body.AspectRatio = ar
	}
	if seed := int64Flag(cmd, "seed"); seed > 0 {
		body.Seed = &seed
	}
	if boolFlag(cmd, "prompt-optimizer") {
		body.PromptOptimizer = true
	}
	if boolFlag(cmd, "aigc-watermark") {
		body.AIGCWatermark = true
	}
	if ref := strFlag(cmd, "subject-ref"); ref != "" {
		body.SubjectReference = []imageSubjectRef{parseSubjectRef(ref)}
	}

	if cfg.DryRun {
		out, _ := json.MarshalIndent(map[string]any{"request": body}, "", "  ")
		fmt.Fprintln(os.Stdout, string(out))
		return nil
	}

	url := strings.TrimRight(cfg.BaseURL, "/") + "/v1/image_generation"
	client := httpclient.New(cfg)

	var resp imageResponse
	if err := client.RequestJSON(ctx, cfg, httpclient.RequestOptions{
		URL: url, Method: http.MethodPost, Body: body,
	}, &resp); err != nil {
		return err
	}

	if !cfg.Quiet {
		fmt.Fprintf(os.Stderr, "[Model: image-01]\n")
	}

	saved, err := persistImages(&resp, responseFormat,
		outPath,
		strFlag(cmd, "out-dir"),
		strFlag(cmd, "out-prefix"),
	)
	if err != nil {
		return err
	}

	switch cfg.Output {
	case "json":
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{
			"id":            resp.Data.TaskID,
			"saved":         saved,
			"success_count": resp.Data.SuccessCount,
			"failed_count":  resp.Data.FailedCount,
		})
	default:
		if cfg.Quiet {
			for _, p := range saved {
				fmt.Println(p)
			}
			return nil
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{
			"id":            resp.Data.TaskID,
			"saved":         saved,
			"success_count": resp.Data.SuccessCount,
			"failed_count":  resp.Data.FailedCount,
		})
	}
}

// persistImages writes the generated images to disk. With --out we
// always write the first image (or fail loudly if there are zero), and
// --out is mutually exclusive with --n > 1 (enforced up front). Without
// --out we write every image to <out-dir>/<prefix>_<NNN>.jpg.
func persistImages(resp *imageResponse, responseFormat, outPath, outDir, prefix string) ([]string, error) {
	if outPath != "" {
		dest, err := writeSingleImage(resp, responseFormat, outPath)
		if err != nil {
			return nil, err
		}
		return []string{dest}, nil
	}

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, errs.New(errs.General,
			fmt.Sprintf("create out-dir %s: %v", outDir, err))
	}

	if prefix == "" {
		prefix = "image"
	}

	var saved []string
	switch responseFormat {
	case "base64":
		for i, b64 := range resp.Data.ImageBase64 {
			dest := filepath.Join(outDir, fmt.Sprintf("%s_%03d.jpg", prefix, i+1))
			if err := writeBase64File(b64, dest); err != nil {
				return nil, err
			}
			saved = append(saved, dest)
		}
	default:
		for i, url := range resp.Data.ImageURLs {
			dest := filepath.Join(outDir, fmt.Sprintf("%s_%03d.jpg", prefix, i+1))
			if err := downloadToFile(url, dest); err != nil {
				return nil, err
			}
			saved = append(saved, dest)
		}
	}
	return saved, nil
}

func writeSingleImage(resp *imageResponse, responseFormat, outPath string) (string, error) {
	switch responseFormat {
	case "base64":
		if len(resp.Data.ImageBase64) == 0 {
			return "", errs.New(errs.General,
				"API returned no image data")
		}
		return outPath, writeBase64File(resp.Data.ImageBase64[0], outPath)
	default:
		if len(resp.Data.ImageURLs) == 0 {
			return "", errs.New(errs.General,
				"API returned no image URLs")
		}
		return outPath, downloadToFile(resp.Data.ImageURLs[0], outPath)
	}
}

func writeBase64File(b64, dest string) error {
	if exists(dest) {
		fmt.Fprintf(os.Stderr, "Warning: overwriting existing file: %s\n", dest)
	}
	data, err := decodeBase64(b64)
	if err != nil {
		return errs.New(errs.General,
			fmt.Sprintf("decode base64 image: %v", err))
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return errs.New(errs.General,
			fmt.Sprintf("write image: %v", err))
	}
	return nil
}

func downloadToFile(rawURL, dest string) error {
	if exists(dest) {
		fmt.Fprintf(os.Stderr, "Warning: overwriting existing file: %s\n", dest)
	}
	resp, err := http.Get(rawURL)
	if err != nil {
		return errs.New(errs.Network,
			fmt.Sprintf("download image: %v", err))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return errs.New(errs.Network,
			fmt.Sprintf("image download HTTP %d", resp.StatusCode))
	}
	f, err := os.Create(dest)
	if err != nil {
		return errs.New(errs.General,
			fmt.Sprintf("create image file: %v", err))
	}
	defer f.Close()
	if _, err := io.Copy(f, resp.Body); err != nil {
		return errs.New(errs.Network,
			fmt.Sprintf("write image body: %v", err))
	}
	return nil
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func decodeBase64(s string) ([]byte, error) {
	// Strip data URL prefix if present: "data:image/png;base64,<data>"
	if i := strings.Index(s, ";base64,"); i >= 0 {
		s = s[i+len(";base64,"):]
	}
	// Try standard alphabet first, then URL-safe as a fallback for
	// payloads that came in via the subject-ref local-file path.
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return nil, errs.New(errs.General, "invalid base64 image payload")
}

// base64Std wraps base64.StdEncoding.EncodeToString for compact call sites.
func base64Std(data []byte) string {
	return base64.StdEncoding.EncodeToString(data)
}

func parseSubjectRef(s string) imageSubjectRef {
	parts := strings.Split(s, ",")
	ref := imageSubjectRef{Type: "character"}
	for _, p := range parts {
		eq := strings.Index(p, "=")
		if eq == -1 {
			continue
		}
		key := p[:eq]
		val := p[eq+1:]
		switch key {
		case "type":
			ref.Type = val
		case "image":
			if strings.HasPrefix(val, "http") {
				ref.ImageURL = val
			} else if path, err := filepath.Abs(val); err == nil {
				if _, statErr := os.Stat(path); statErr == nil {
					data, err := os.ReadFile(path)
					if err == nil {
						ref.ImageFile = "data:image/jpeg;base64," + base64Std(data)
					}
				}
			}
		}
	}
	return ref
}

func validateSize(name string, value int) error {
	if value < 512 || value > 2048 {
		return errs.New(errs.Usage,
			fmt.Sprintf("--%s must be between 512 and 2048, got %d", name, value))
	}
	if value%8 != 0 {
		return errs.New(errs.Usage,
			fmt.Sprintf("--%s must be a multiple of 8, got %d", name, value))
	}
	return nil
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

func int64Flag(cmd *cobra.Command, name string) int64 {
	if cmd == nil {
		return 0
	}
	if v, err := cmd.Flags().GetInt64(name); err == nil {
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

// strconv.Itoa(...).PadLeft(...) — Go's strconv doesn't have PadLeft; tiny
// wrapper here so the filename generation matches upstream's
// "001, 002, 003" zero-padded form.
func init() {
	// PadLeft is just a wrapper around fmt.Sprintf at use-site.
}
