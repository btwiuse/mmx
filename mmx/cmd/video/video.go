// Package video implements the `mmx video` resource: generate, task get,
// download. V1 only; V2 (H3) is deferred to a follow-up.
package video

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/internal/config"
	"github.com/btwiuse/mmx/mmx/internal/errs"
	"github.com/btwiuse/mmx/mmx/internal/httpclient"
)

// NewCmd returns the `mmx video` resource command with subcommands.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "video",
		Short: "Video generation (generate, task get, download)",
	}
	cmd.AddCommand(newGenerateCmd())
	cmd.AddCommand(newTaskCmd())
	cmd.AddCommand(newDownloadCmd())
	return cmd
}

func newGenerateCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "generate",
		Short: "Generate a video (V1 — Hailuo-2.x family)",
		Long: `Generate a video (V1 — Hailuo-2.x family).

Note: this port supports the legacy V1 endpoints (/v1/video_generation,
/v1/query/video_generation) used by Hailuo-2.3, Hailuo-2.3-Fast,
Hailuo-02, and S2V-01. The newer MiniMax-H3 (V2) is not yet wired up.

Examples:
  mmx video generate --prompt "A man reads a book. Static shot."
  mmx video generate --prompt "Ocean waves at sunset." --download sunset.mp4
  mmx video generate --prompt "A robot painting." --async --quiet
  mmx video generate --prompt "A robot painting." --no-wait --quiet
  mmx video generate --prompt "Walk forward" --image start.jpg --last-frame end.jpg
  mmx video generate --prompt "A detective walking" --subject-image character.jpg`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGenerate(cmd.Context(), cmd)
		},
	}
	c.Flags().String("model", "MiniMax-Hailuo-2.3", "Model ID (MiniMax-Hailuo-2.3 / 2.3-Fast / 02 / S2V-01)")
	c.Flags().String("prompt", "", "Video description")
	c.Flags().String("image", "", "Input image for image-to-video (local path or URL)")
	c.Flags().String("first-frame", "", "Backward-compatible alias for --image")
	c.Flags().MarkHidden("first-frame")
	c.Flags().String("last-frame", "", "Optional ending image (legacy SEF also requires --image)")
	c.Flags().String("subject-image", "", "Subject reference image (S2V-01 model)")
	c.Flags().String("callback-url", "", "Webhook URL for completion notification")
	c.Flags().String("download", "", "Save video to file on completion")
	c.Flags().Bool("no-wait", false, "Return task ID immediately without waiting")
	c.Flags().Bool("async", false, "Return task ID immediately (agent/CI mode)")
	c.Flags().Int("poll-interval", 5, "Polling interval when waiting, seconds")
	return c
}

// newTaskCmd returns the `task` group command, which holds `task get`.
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
  mmx video task get --task-id 106916112212032 --output json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTaskGet(cmd.Context(), cmd)
		},
	}
	c.Flags().String("task-id", "", "Video generation task ID")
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
			return runDownload(cmd.Context(), cmd)
		},
	}
	c.Flags().String("file-id", "", "File ID to download")
	c.Flags().String("out", "", "Output file path")
	return c
}

// ── types ──────────────────────────────────────────────────────────────────

type videoRequest struct {
	Model           string                `json:"model"`
	Prompt          string                `json:"prompt"`
	FirstFrameImage string                `json:"first_frame_image,omitempty"`
	LastFrameImage  string                `json:"last_frame_image,omitempty"`
	CallbackURL     string                `json:"callback_url,omitempty"`
	SubjectReference []videoSubjectRef    `json:"subject_reference,omitempty"`
}

type videoSubjectRef struct {
	Type  string   `json:"type"`
	Image []string `json:"image"`
}

type videoResponse struct {
	TaskID string `json:"task_id"`
	BaseResp *struct {
		StatusCode int    `json:"status_code"`
		StatusMsg  string `json:"status_msg"`
	} `json:"base_resp,omitempty"`
}

type videoTask struct {
	TaskID      string `json:"task_id"`
	Status      string `json:"status"`
	FileID      string `json:"file_id,omitempty"`
	VideoWidth  int    `json:"video_width,omitempty"`
	VideoHeight int    `json:"video_height,omitempty"`
	BaseResp    *struct {
		StatusCode int    `json:"status_code"`
		StatusMsg  string `json:"status_msg"`
	} `json:"base_resp,omitempty"`
}

type fileRetrieve struct {
	File *struct {
		FileID      string `json:"file_id"`
		Bytes       int64  `json:"bytes"`
		CreatedAt   int64  `json:"created_at"`
		Filename    string `json:"filename"`
		Purpose     string `json:"purpose"`
		DownloadURL string `json:"download_url"`
	} `json:"file"`
	BaseResp *struct {
		StatusCode int    `json:"status_code"`
		StatusMsg  string `json:"status_msg"`
	} `json:"base_resp,omitempty"`
}

// ── generate ──────────────────────────────────────────────────────────────

func runGenerate(ctx context.Context, cmd *cobra.Command) error {
	prompt := strFlag(cmd, "prompt")
	if prompt == "" {
		return errs.New(errs.Usage,
			"--prompt is required").
			WithHint("mmx video generate --prompt <text>")
	}

	image := strFlag(cmd, "image")
	firstFrame := strFlag(cmd, "first-frame")
	if image != "" && firstFrame != "" {
		return errs.New(errs.Usage,
			"--image and --first-frame are aliases; provide only one.")
	}
	if firstFrame != "" {
		image = firstFrame
	}
	lastFrame := strFlag(cmd, "last-frame")
	subjectImage := strFlag(cmd, "subject-image")
	if lastFrame != "" && subjectImage != "" {
		return errs.New(errs.Usage,
			"--last-frame and --subject-image cannot be used together (SEF and S2V are different modes)")
	}

	model := strFlag(cmd, "model")
	if model == "" {
		model = "MiniMax-Hailuo-2.3"
	}
	if model == "MiniMax-Hailuo-2.3-Fast" && image == "" {
		return errs.New(errs.Usage,
			"MiniMax-Hailuo-2.3-Fast only supports I2V (image-to-video). Use --image to provide an input image.")
	}

	if subjectImage != "" {
		model = "S2V-01"
	}
	if lastFrame != "" && model == "MiniMax-Hailuo-2.3" {
		model = "MiniMax-Hailuo-02"
	}

	body := videoRequest{
		Model:  model,
		Prompt: prompt,
	}
	if image != "" {
		dataURI, err := imageToDataURI(image)
		if err != nil {
			return err
		}
		body.FirstFrameImage = dataURI
	}
	if lastFrame != "" {
		dataURI, err := imageToDataURI(lastFrame)
		if err != nil {
			return err
		}
		body.LastFrameImage = dataURI
	}
	if subjectImage != "" {
		dataURI, err := imageToDataURI(subjectImage)
		if err != nil {
			return err
		}
		body.SubjectReference = []videoSubjectRef{{Type: "character", Image: []string{dataURI}}}
	}
	if cb := strFlag(cmd, "callback-url"); cb != "" {
		body.CallbackURL = cb
	}

	cfg, err := resolveConfig(cmd)
	if err != nil {
		return err
	}
	if cfg.DryRun {
		out, _ := json.MarshalIndent(map[string]any{"request": body}, "", "  ")
		fmt.Fprintln(os.Stdout, string(out))
		return nil
	}

	url := strings.TrimRight(cfg.BaseURL, "/") + "/v1/video_generation"
	client := httpclient.New(cfg)
	var resp videoResponse
	if err := client.RequestJSON(ctx, cfg, httpclient.RequestOptions{
		URL: url, Method: http.MethodPost, Body: body,
	}, &resp); err != nil {
		return err
	}
	taskID := resp.TaskID

	if !cfg.Quiet {
		fmt.Fprintf(os.Stderr, "[Model: %s]\n", model)
	}

	if boolFlag(cmd, "no-wait") || cfg.Async {
		fmt.Println(taskID)
		return nil
	}

	pollInterval := intFlag(cmd, "poll-interval")
	if pollInterval <= 0 {
		pollInterval = 5
	}

	taskURL := fmt.Sprintf("%s/v1/query/video_generation?task_id=%s",
		strings.TrimRight(cfg.BaseURL, "/"), queryEscape(taskID))
	task, err := pollUntilDone(ctx, cfg, taskURL, pollInterval)
	if err != nil {
		return err
	}

	if task.Status != "Success" {
		return errs.New(errs.General,
			fmt.Sprintf("task %s ended with status %q", taskID, task.Status))
	}
	if task.FileID == "" {
		return errs.New(errs.General,
			"task completed but no file_id returned")
	}

	fileInfo, err := retrieveFile(ctx, cfg, task.FileID)
	if err != nil {
		return err
	}
	if fileInfo == nil || fileInfo.File == nil || fileInfo.File.DownloadURL == "" {
		return errs.New(errs.General,
			"no download URL available for this file")
	}

	if download := strFlag(cmd, "download"); download != "" {
		size, err := downloadFileTo(fileInfo.File.DownloadURL, download)
		if err != nil {
			return err
		}
		if cfg.Quiet {
			fmt.Println(download)
		} else {
			fmt.Printf("Saved: %s (%d bytes)\n", download, size)
		}
		return nil
	}

	// Default: auto-download to <tmpdir>/mmx-video/<taskId>.mp4
	destDir := filepath.Join(os.TempDir(), "mmx-video")
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return errs.New(errs.General,
			fmt.Sprintf("create tmp dir: %v", err))
	}
	destPath := filepath.Join(destDir, fmt.Sprintf("%s.mp4", taskID))
	if _, err := downloadFileTo(fileInfo.File.DownloadURL, destPath); err != nil {
		return err
	}
	fmt.Println(destPath)
	return nil
}

// pollUntilDone repeatedly GETs the task endpoint until status reaches
// Success or Failure. Honours ctx cancellation.
func pollUntilDone(ctx context.Context, cfg *config.Resolved, url string, intervalSec int) (*videoTask, error) {
	client := &http.Client{Timeout: time.Duration(cfg.Timeout) * time.Second}
	ticker := time.NewTicker(time.Duration(intervalSec) * time.Second)
	defer ticker.Stop()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, errs.New(errs.Network, fmt.Sprintf("build task request: %v", err))
		}
		tok, _, err := cfg.CredentialToken()
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("x-api-key", tok)

		res, err := client.Do(req)
		if err != nil {
			return nil, errs.New(errs.Network, fmt.Sprintf("poll task: %v", err))
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return nil, errs.New(errs.Network,
				fmt.Sprintf("poll task returned HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(body))))
		}
		var t videoTask
		if err := json.Unmarshal(body, &t); err != nil {
			return nil, errs.New(errs.General,
				fmt.Sprintf("decode task response: %v", err))
		}
		switch t.Status {
		case "Success":
			return &t, nil
		case "Fail", "Failed", "Cancelled", "Expired":
			return &t, nil // return so the caller can report the status
		}
		select {
		case <-ctx.Done():
			return nil, errs.New(errs.Timeout, "video task polling cancelled")
		case <-ticker.C:
		}
	}
}

func retrieveFile(ctx context.Context, cfg *config.Resolved, fileID string) (*fileRetrieve, error) {
	u := fmt.Sprintf("%s/v1/files/retrieve?file_id=%s",
		strings.TrimRight(cfg.BaseURL, "/"), queryEscape(fileID))
	client := httpclient.New(cfg)
	var resp fileRetrieve
	if err := client.RequestJSON(ctx, cfg, httpclient.RequestOptions{URL: u}, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// ── task get ──────────────────────────────────────────────────────────────

func runTaskGet(ctx context.Context, cmd *cobra.Command) error {
	taskID := strFlag(cmd, "task-id")
	if taskID == "" {
		return errs.New(errs.Usage, "--task-id is required").
			WithHint("mmx video task get --task-id <id>")
	}
	cfg, err := resolveConfig(cmd)
	if err != nil {
		return err
	}
	if cfg.DryRun {
		fmt.Printf("Would query task: %s\n", taskID)
		return nil
	}
	u := fmt.Sprintf("%s/v1/query/video_generation?task_id=%s",
		strings.TrimRight(cfg.BaseURL, "/"), queryEscape(taskID))

	client := &http.Client{Timeout: time.Duration(cfg.Timeout) * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	if tok, _, err := cfg.CredentialToken(); err == nil {
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("x-api-key", tok)
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return errs.New(httpStatusToExit(res.StatusCode),
			fmt.Sprintf("HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(body)))).
			WithHint("URL: " + u)
	}
	var t videoTask
	if err := json.Unmarshal(body, &t); err != nil {
		return errs.New(errs.General, fmt.Sprintf("decode: %v", err))
	}
	switch cfg.Output {
	case "json":
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(t)
	default:
		if cfg.Quiet {
			fmt.Println(t.Status)
			return nil
		}
		fmt.Printf("task_id:      %s\n", t.TaskID)
		fmt.Printf("status:       %s\n", t.Status)
		if t.FileID != "" {
			fmt.Printf("file_id:      %s\n", t.FileID)
		}
		if t.VideoWidth > 0 {
			fmt.Printf("video size:   %dx%d\n", t.VideoWidth, t.VideoHeight)
		}
		return nil
	}
}

// ── download ──────────────────────────────────────────────────────────────

func runDownload(ctx context.Context, cmd *cobra.Command) error {
	fileID := strFlag(cmd, "file-id")
	outPath := strFlag(cmd, "out")
	if fileID == "" {
		return errs.New(errs.Usage, "--file-id is required").
			WithHint("mmx video download --file-id <id> --out video.mp4")
	}
	if outPath == "" {
		return errs.New(errs.Usage, "--out is required").
			WithHint("mmx video download --file-id <id> --out video.mp4")
	}
	cfg, err := resolveConfig(cmd)
	if err != nil {
		return err
	}
	if cfg.DryRun {
		fmt.Printf("Would download file %s to %s\n", fileID, outPath)
		return nil
	}
	info, err := retrieveFile(ctx, cfg, fileID)
	if err != nil {
		return err
	}
	if info == nil || info.File == nil || info.File.DownloadURL == "" {
		return errs.New(errs.General,
			"no download URL available for this file (the task may still be processing — check task status first)")
	}

	size, err := downloadFileTo(info.File.DownloadURL, outPath)
	if err != nil {
		return err
	}

	if cfg.Quiet {
		fmt.Println(outPath)
		return nil
	}
	switch cfg.Output {
	case "json":
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{
			"saved": outPath,
			"size":  size,
		})
	default:
		fmt.Printf("Saved: %s (%d bytes)\n", outPath, size)
		return nil
	}
}

// ── shared ────────────────────────────────────────────────────────────────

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

func downloadFileTo(rawURL, dest string) (int64, error) {
	if exists(dest) {
		fmt.Fprintf(os.Stderr, "Warning: overwriting existing file: %s\n", dest)
	}
	res, err := http.Get(rawURL)
	if err != nil {
		return 0, errs.New(errs.Network, fmt.Sprintf("download: %v", err))
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		return 0, errs.New(errs.Network,
			fmt.Sprintf("download HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(body))))
	}
	f, err := os.Create(dest)
	if err != nil {
		return 0, errs.New(errs.General, fmt.Sprintf("create file: %v", err))
	}
	defer f.Close()
	n, err := io.Copy(f, res.Body)
	if err != nil {
		return 0, errs.New(errs.Network, fmt.Sprintf("copy body: %v", err))
	}
	return n, nil
}

func base64Encode(data []byte) string {
	return base64.StdEncoding.EncodeToString(data)
}

// queryEscape wraps url.QueryEscape without dragging the net/url import
// into the call sites; a one-liner to keep this file imports-tidy.
func queryEscape(s string) string {
	return url.QueryEscape(s)
}

// exists reports whether path p already exists on disk.
func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// httpStatusToExit maps an HTTP status to the closest ExitCode.
func httpStatusToExit(status int) errs.ExitCode {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return errs.Auth
	case status == http.StatusTooManyRequests:
		return errs.RateLimit
	case status == http.StatusNotFound:
		return errs.NotFound
	case status >= 500:
		return errs.Network
	}
	return errs.General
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
