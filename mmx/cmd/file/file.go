// Package file implements the `mmx file` resource: upload, list, delete.
package file

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/cmdhelpers"
	"github.com/btwiuse/mmx/mmx/internal/config"
	"github.com/btwiuse/mmx/mmx/internal/errs"
	"github.com/btwiuse/mmx/mmx/internal/httpclient"
	"github.com/btwiuse/mmx/mmx/internal/output"
)

// NewCmd returns the `mmx file` resource command with subcommands.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:               "file",
		Short:             "File storage (upload, list, delete)",
		PersistentPreRunE: cmdhelpers.AuthPreRun("file"),
	}
	cmd.AddCommand(newUploadCmd())
	cmd.AddCommand(newListCmd())
	cmd.AddCommand(newDeleteCmd())
	return cmd
}

func newUploadCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "upload",
		Short: "Upload a file to MiniMax storage",
		Long: `Upload a file to MiniMax storage.

Examples:
  mmx file upload --file doc.pdf
  mmx file upload --file image.png --purpose vision`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUpload(cmd.Context(), cmd)
		},
	}
	c.Flags().String("file", "", "Local path to the file")
	c.Flags().String("purpose", "retrieval", "File purpose")
	return c
}

func newListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List uploaded files in MiniMax storage",
		Long: `List uploaded files in MiniMax storage.

Examples:
  mmx file list
  mmx file list --output json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runList(cmd.Context(), cmd)
		},
	}
}

func newDeleteCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "delete",
		Short: "Delete an uploaded file from MiniMax storage",
		Long: `Delete an uploaded file from MiniMax storage.

Examples:
  mmx file delete --file-id 123456789`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDelete(cmd.Context(), cmd)
		},
	}
	c.Flags().String("file-id", "", "ID of the file to delete")
	return c
}

// ── types ──────────────────────────────────────────────────────────────────

type fileUploadResponse struct {
	File *fileInfo `json:"file"`
}

type fileInfo struct {
	FileID    flexID  `json:"file_id"`
	Bytes     int64   `json:"bytes"`
	CreatedAt int64   `json:"created_at"`
	Filename  string  `json:"filename"`
	Purpose   string  `json:"purpose"`
}

type fileListResponse struct {
	Files []fileListEntry `json:"files"`
}

type fileListEntry struct {
	FileID    flexID  `json:"file_id"`
	Bytes     int64   `json:"bytes"`
	CreatedAt int64   `json:"created_at"`
	Filename  string  `json:"filename"`
	Purpose   string  `json:"purpose"`
}

type fileDeleteResponse struct {
	FileID flexID `json:"file_id"`
}

// flexID accepts either a JSON number or a JSON string for IDs. The
// upstream API has historically returned numeric IDs for uploaded
// files (e.g. 436248302702888) and string IDs for other endpoints;
// we round-trip the original shape so JSON output matches upstream
// byte-for-byte (file upload emits a number, file delete emits a
// string, etc.).
type flexID struct {
	text     string
	numeric  bool
	isString bool
}

func (f *flexID) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || string(data) == "null" {
		*f = flexID{}
		return nil
	}
	if data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*f = flexID{text: s, isString: true}
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(data, &n); err != nil {
		return err
	}
	*f = flexID{text: n.String(), numeric: true}
	return nil
}

func (f flexID) MarshalJSON() ([]byte, error) {
	if f.numeric {
		return json.Marshal(json.Number(f.text))
	}
	return json.Marshal(f.text)
}

func (f flexID) String() string { return f.text }

// ── upload ────────────────────────────────────────────────────────────────

func runUpload(ctx context.Context, cmd *cobra.Command) error {
	filePath := strFlag(cmd, "file")
	if filePath == "" {
		return errs.New(errs.Usage, "--file is required").
			WithHint("mmx file upload --file <path>")
	}
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		return errs.New(errs.NotFound, fmt.Sprintf("file not found: %v", err))
	}
	if _, err := os.Stat(absPath); err != nil {
		return errs.New(errs.NotFound, fmt.Sprintf("file not found: %v", err))
	}
	purpose := strFlag(cmd, "purpose")
	if purpose == "" {
		purpose = "retrieval"
	}

	cfg, err := resolveConfig(cmd)
	if err != nil {
		return err
	}
	if cfg.DryRun {
		out, _ := json.MarshalIndent(map[string]any{"request": map[string]any{
			"file": absPath, "purpose": purpose,
		}}, "", "  ")
		fmt.Fprintln(os.Stdout, string(out))
		return nil
	}

	url := strings.TrimRight(cfg.BaseURL, "/") + "/v1/files/upload"
	body, contentType, err := buildMultipart("file", absPath, "purpose", purpose)
	if err != nil {
		return err
	}

	tok, _, err := cfg.CredentialToken()
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	if config.IsSecretKey(tok) {
		req.Header.Set("x-api-key", tok)
	} else {
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	client := &http.Client{Timeout: time.Duration(cfg.Timeout) * time.Second}
	if cfg.Verbose {
		fmt.Fprintf(os.Stderr, "> POST %s\n", url)
	}
	res, err := client.Do(req)
	if err != nil {
		return errs.New(errs.Network, fmt.Sprintf("upload: %v", err))
	}
	defer res.Body.Close()
	if cfg.Verbose {
		fmt.Fprintf(os.Stderr, "< %s\n", res.Status)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		return errs.New(httpStatusToExit(res.StatusCode),
			fmt.Sprintf("upload HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(body))))
	}
	var resp fileUploadResponse
	if err := json.NewDecoder(res.Body).Decode(&resp); err != nil {
		return errs.New(errs.General, fmt.Sprintf("decode upload: %v", err))
	}

	if cfg.Quiet {
		if resp.File != nil {
			fmt.Println(resp.File.FileID)
		}
		return nil
	}
	switch output.Detect(cfg.Output) {
	case output.ModeJSON:
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(resp.File)
	}
	if resp.File != nil {
		fmt.Printf("file_id:  %s\n", resp.File.FileID)
		fmt.Printf("filename: %s\n", resp.File.Filename)
		fmt.Printf("bytes:    %d\n", resp.File.Bytes)
		fmt.Printf("purpose:  %s\n", resp.File.Purpose)
	}
	return nil
}

// buildMultipart assembles a multipart body with file + extra text fields.
func buildMultipart(fileField, filePath string, textPairs ...string) (io.Reader, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for i := 0; i+1 < len(textPairs); i += 2 {
		if err := w.WriteField(textPairs[i], textPairs[i+1]); err != nil {
			return nil, "", err
		}
	}
	f, err := os.Open(filePath)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	fw, err := w.CreateFormFile(fileField, filepath.Base(filePath))
	if err != nil {
		return nil, "", err
	}
	if _, err := io.Copy(fw, f); err != nil {
		return nil, "", err
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return &buf, w.FormDataContentType(), nil
}

// ── list ──────────────────────────────────────────────────────────────────

func runList(ctx context.Context, cmd *cobra.Command) error {
	cfg, err := resolveConfig(cmd)
	if err != nil {
		return err
	}
	if cfg.DryRun {
		fmt.Println("Would list uploaded files.")
		return nil
	}
	url := strings.TrimRight(cfg.BaseURL, "/") + "/v1/files/list"
	client := httpclient.New(cfg)
	var resp fileListResponse
	if err := client.RequestJSON(ctx, cfg, httpclient.RequestOptions{URL: url}, &resp); err != nil {
		return err
	}
	files := resp.Files

	switch output.Detect(cfg.Output) {
	case output.ModeJSON:
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(resp)
	}
	if cfg.Quiet {
		for _, f := range files {
			fmt.Println(f.FileID)
		}
		return nil
	}
	if len(files) == 0 {
		fmt.Println("No files found.")
		return nil
	}
	fmt.Printf("%-26s %-40s %-12s %10s  %s\n",
		"FILE_ID", "FILENAME", "PURPOSE", "BYTES", "CREATED")
	for _, f := range files {
		fmt.Printf("%-26s %-40s %-12s %10d  %s\n",
			f.FileID,
			truncate(f.Filename, 40),
			f.Purpose,
			f.Bytes,
			time.Unix(f.CreatedAt, 0).UTC().Format("2006-01-02 15:04"))
	}
	return nil
}

// ── delete ────────────────────────────────────────────────────────────────

func runDelete(ctx context.Context, cmd *cobra.Command) error {
	fileID := strFlag(cmd, "file-id")
	if fileID == "" {
		return errs.New(errs.Usage, "--file-id is required").
			WithHint("mmx file delete --file-id <id>")
	}
	cfg, err := resolveConfig(cmd)
	if err != nil {
		return err
	}
	if cfg.DryRun {
		fmt.Printf("Would delete file: %s\n", fileID)
		return nil
	}
	// Upstream sends file_id as a number; we accept either form here.
	bodyMap := map[string]any{}
	if n, err := strconv.ParseInt(fileID, 10, 64); err == nil {
		bodyMap["file_id"] = n
	} else {
		bodyMap["file_id"] = fileID
	}

	url := strings.TrimRight(cfg.BaseURL, "/") + "/v1/files/delete"
	client := httpclient.New(cfg)
	var resp fileDeleteResponse
	if err := client.RequestJSON(ctx, cfg, httpclient.RequestOptions{
		URL: url, Method: http.MethodPost, Body: bodyMap,
	}, &resp); err != nil {
		return err
	}

	if cfg.Quiet {
		fmt.Println("deleted")
		return nil
	}
	switch output.Detect(cfg.Output) {
	case output.ModeJSON:
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{"file_id": resp.FileID, "deleted": true})
	}
	fmt.Printf("file_id: %s\n", resp.FileID)
	fmt.Println("deleted: yes")
	return nil
}

// ── helpers ──────────────────────────────────────────────────────────────

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

func httpStatusToExit(status int) errs.ExitCode {
	return errs.FromHTTPStatus(status)
}

// _ = url.QueryEscape kept here so we don't lose the import if we add
// a future helper that uses it.
var _ = url.QueryEscape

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
