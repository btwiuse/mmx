// Package auth implements the `mmx auth` resource: login, status, refresh, logout.
package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	internalauth "github.com/btwiuse/mmx/mmx/internal/auth"
	"github.com/btwiuse/mmx/mmx/internal/config"
	"github.com/btwiuse/mmx/mmx/internal/errs"
)

func init() {
	// Wire OAuth token refresh into the config subsystem so any command
	// that calls cfg.CredentialToken() transparently rotates an expiring
	// access_token. The save hook persists refreshed credentials back to
	// ~/.mmx/config.json so subsequent calls see the new token.
	config.SetOAuthRefresher(internalauth.EnsureFreshToken, saveOAuthCreds)
}

// saveOAuthCreds is the persistence hook passed to the refresher. It
// reads the file, swaps in the refreshed oauth block, and writes the
// result back.
func saveOAuthCreds(file *config.File, creds *config.OAuthCredentials) error {
	if file == nil {
		return errs.New(errs.General, "saveOAuthCreds: nil file")
	}
	file.OAuth = creds
	return config.WriteFile(*file)
}

var _ = fmt.Fprint // keep fmt available as the package grows

// NewCmd returns the `mmx auth` resource command with its subcommands.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "Authentication (login, status, refresh, logout)",
	}
	cmd.AddCommand(newLoginCmd())
	cmd.AddCommand(newStatusCmd())
	cmd.AddCommand(newRefreshCmd())
	cmd.AddCommand(newLogoutCmd())
	return cmd
}

func newLoginCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "login",
		Short: "Authenticate via OAuth or API key",
		Long: `Authenticate via OAuth or API key.

Examples:
  mmx auth login
  mmx auth login --api-key sk-cp-xxxxx
  mmx auth login --recommend
  mmx auth login --recommend --region=global
  mmx auth login --recommend --region=cn`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runLogin(cmd.Context(), cmd)
		},
	}
	c.Flags().String("api-key", "", "Skip the menu and save this API key directly")
	c.Flags().Bool("recommend", false, "Skip the menu, go straight to OAuth (combine with --region= to skip the region picker)")
	return c
}

func newStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show current authentication state",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStatus(cmd)
		},
	}
}

func newRefreshCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "refresh",
		Short: "Refresh the OAuth access token",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRefresh(cmd.Context())
		},
	}
}

func newLogoutCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Clear stored credentials",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runLogout()
		},
	}
}

// ── status ─────────────────────────────────────────────────────────────────

type statusReport struct {
	Method    string        `json:"method"`
	Source    string        `json:"source"`
	Key       string        `json:"key,omitempty"`
	OAuth     *oauthStatus  `json:"oauth,omitempty"`
	Region    config.Region `json:"region"`
	BaseURL   string        `json:"base_url"`
	Account   string        `json:"account,omitempty"`
	Config    string        `json:"config_file"`
	Timestamp string        `json:"timestamp"`
}

type oauthStatus struct {
	Account     string `json:"account,omitempty"`
	ResourceURL string `json:"resource_url,omitempty"`
	ExpiresAt   string `json:"expires_at,omitempty"`
	Region      string `json:"region,omitempty"`
	Masked      string `json:"access_token,omitempty"`
}

func runStatus(cmd *cobra.Command) error {
	_, cfg, err := resolveRunConfig(cmd)
	if err != nil {
		return err
	}
	report := buildStatusReport(cfg)

	if cfg.Output == "json" {
		// JSON output mode: signal the empty state via the standard
		// {error:{code,message,hint}} envelope so consumers can
		// distinguish "not logged in" from a successful empty read.
		if report.Method == "none" {
			return errs.New(errs.Auth, "no credentials configured; run `mmx auth login` first").
				WithHint("mmx auth login              Choose MiniMax OAuth (Global/China) or paste an API key\n  mmx auth login --api-key    Save an API key directly")
		}
		return json.NewEncoder(os.Stdout).Encode(report)
	}
	if report.Method == "none" {
		// Text mode: return the error so fang renders its ERROR box
		// and we exit 3 (errs.Auth). Avoids duplicating the message
		// to stderr ourselves.
		return errs.New(errs.Auth, "no credentials configured; run `mmx auth login` first").
			WithHint("mmx auth login              Choose MiniMax OAuth (Global/China) or paste an API key\n  mmx auth login --api-key    Save an API key directly")
	}
	fmt.Printf("Method:        %s\n", report.Method)
	if report.Source != "" {
		fmt.Printf("Source:        %s\n", report.Source)
	}
	if report.Key != "" {
		fmt.Printf("Key:           %s\n", report.Key)
	}
	if report.OAuth != nil {
		fmt.Printf("Account:       %s\n", report.OAuth.Account)
		fmt.Printf("Access Token:  %s\n", report.OAuth.Masked)
		if report.OAuth.ExpiresAt != "" {
			fmt.Printf("Expires:       %s\n", report.OAuth.ExpiresAt)
		}
		if report.OAuth.Region != "" {
			fmt.Printf("OAuth Region:  %s\n", report.OAuth.Region)
		}
		if report.OAuth.ResourceURL != "" {
			fmt.Printf("Resource URL:  %s\n", report.OAuth.ResourceURL)
		}
	}
	fmt.Printf("Region:        %s\n", report.Region)
	fmt.Printf("Base URL:      %s\n", report.BaseURL)
	fmt.Printf("Config file:   %s\n", report.Config)
	return nil
}

func buildStatusReport(cfg *config.Resolved) statusReport {
	r := statusReport{
		Region:    config.RegionGlobal,
		BaseURL:   config.RegionHosts(config.RegionGlobal).API,
		Config:    config.ConfigPath(),
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	}
	file := config.LoadFile()
	if file.Region != "" {
		r.Region = file.Region
	}
	r.BaseURL = config.RegionHosts(r.Region).API

	switch {
	case cfg.APIKey != "":
		r.Method, r.Source, r.Key = "api-key", "flag", config.MaskToken(cfg.APIKey)
	case cfg.OAuth != nil && cfg.OAuth.AccessToken != "":
		r.Method = "oauth"
		r.Source = "config.json"
		r.OAuth = &oauthStatus{
			Account:     cfg.OAuth.Account,
			ResourceURL: cfg.OAuth.ResourceURL,
			ExpiresAt:   cfg.OAuth.ExpiresAt,
			Region:      string(cfg.OAuth.Region),
			Masked:      config.MaskToken(cfg.OAuth.AccessToken),
		}
		if cfg.OAuth.Account != "" {
			r.Account = cfg.OAuth.Account
		}
	case cfg.FileAPIKey != "":
		r.Method, r.Source, r.Key = "api-key", "config.json", config.MaskToken(cfg.FileAPIKey)
	default:
		r.Method, r.Source = "none", "missing"
	}
	return r
}

// ── login ──────────────────────────────────────────────────────────────────

func runLogin(ctx context.Context, cmd *cobra.Command) error {
	apiKey, _ := cmd.Flags().GetString("api-key")
	region, _ := cmd.Flags().GetString("region")
	recommend, _ := cmd.Flags().GetBool("recommend")

	if apiKey != "" {
		return persistAPIKey(ctx, apiKey, region)
	}

	// No --api-key → fall through to OAuth device flow. The flow opens
	// a browser and waits for the user, which is incompatible with
	// --non-interactive / CI usage. Match upstream mmx-cli (which
	// throws ExitCode.USAGE here) so scripts fail fast instead of
	// hanging on a browser launch.
	nonInteractive, _ := cmd.Flags().GetBool("non-interactive")
	if nonInteractive {
		return errs.New(errs.Usage,
			"--api-key is required in non-interactive mode.").
			WithHint("mmx auth login --api-key sk-xxxxx")
	}
	_ = recommend // accepted for CLI parity, current implementation has
	// no menu so the flag is a no-op the same way it is when both --api-key
	// and --region are absent.

	// No --region + interactive → default to global so the device-code
	// login is immediately runnable. Honour --region when explicit.
	chosenRegion := config.RegionGlobal
	if region != "" {
		chosenRegion = config.Region(region)
		if err := config.ValidateRegion(chosenRegion); err != nil {
			return err
		}
	}

	creds, err := internalauth.DeviceCodeLogin(ctx, chosenRegion, os.Stderr)
	if err != nil {
		return err
	}

	cfg := config.LoadFile()
	cfg.APIKey = "" // OAuth and api_key are mutually exclusive
	cfg.Region = chosenRegion
	cfg.OAuth = creds
	if cfg.OAuth.ResourceURL == "" {
		// Fall back to the regional default if the auth server didn't
		// return a per-account host override.
		cfg.BaseURL = config.RegionHosts(chosenRegion).API
	}
	if err := config.WriteFile(cfg); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Logged in successfully.\n")
	fmt.Fprintf(os.Stderr, "Credentials saved to %s\n", config.ConfigPath())
	fmt.Printf("✓ OAuth login saved (region=%s)\n", chosenRegion)
	return nil
}

func persistAPIKey(ctx context.Context, apiKey, explicitRegion string) error {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return errs.New(errs.Usage, "API key cannot be empty")
	}

	if config.IsSecretKey(apiKey) {
		return persistSecretKey(ctx, apiKey, explicitRegion)
	}

	region, err := resolveRegion(ctx, apiKey, explicitRegion)
	if err != nil {
		return err
	}
	if err := config.ValidateRegion(region); err != nil {
		return err
	}

	// Probe once more on the chosen region to fail loud on a wrong key.
	probe := config.ProbeRegion(ctx, config.RegionHosts(region).API, apiKey)
	switch probe {
	case config.ProbeAuthorized:
		// proceed
	case config.ProbeUnauthorized:
		return errs.New(errs.Auth,
			"API key validation failed. Check that the key is valid and belongs to a Token Plan.")
	case config.ProbeUnreachable:
		fmt.Fprintf(os.Stderr,
			"Warning: could not reach the %s API endpoint.\n"+
				"Saving the region anyway; requests may fail until validation succeeds.\n",
			region)
	case config.ProbeInconclusive:
		fmt.Fprintf(os.Stderr,
			"Warning: %s API endpoint returned an inconclusive response.\n",
			region)
	}

	cfg := config.LoadFile()
	cfg.APIKey = apiKey
	cfg.Region = region
	cfg.OAuth = nil // OAuth and api_key are mutually exclusive
	if err := config.WriteFile(cfg); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "API key saved to %s\n", config.ConfigPath())
	fmt.Printf("✓ Token Plan API key saved (region=%s)\n", region)
	return nil
}

// resolveRegion selects the region to use for a non-secret key. An explicit
// flag (or env MINIMAX_REGION) wins; otherwise we probe both regions.
func resolveRegion(ctx context.Context, apiKey, explicit string) (config.Region, error) {
	if explicit != "" {
		return config.Region(explicit), nil
	}
	return config.DetectRegion(ctx, apiKey)
}

func persistSecretKey(ctx context.Context, apiKey, explicitRegion string) error {
	hits := map[config.Region]bool{}
	for _, r := range config.AllRegions {
		ok, err := probeSecretKey(ctx, config.RegionHosts(r).API, apiKey)
		if err == nil && ok {
			hits[r] = true
		}
	}
	region := config.Region(explicitRegion)
	if region == "" {
		for _, r := range config.AllRegions {
			if hits[r] {
				region = r
				break
			}
		}
	}
	if region == "" {
		return errs.New(errs.Auth,
			"API key validation failed. Check that the key is valid and belongs to an API secret key.")
	}
	if err := config.ValidateRegion(region); err != nil {
		return err
	}
	cfg := config.LoadFile()
	cfg.APIKey = apiKey
	cfg.Region = region
	cfg.OAuth = nil
	if err := config.WriteFile(cfg); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "API key saved to %s\n", config.ConfigPath())
	fmt.Printf("✓ Secret API key saved (region=%s)\n", region)
	return nil
}

func probeSecretKey(ctx context.Context, baseURL, apiKey string) (bool, error) {
	u := strings.TrimRight(baseURL, "/") + "/account/query_balance"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return false, nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return false, nil
	}
	var data struct {
		BaseResp *struct {
			StatusCode int `json:"status_code"`
		} `json:"base_resp"`
	}
	if err := json.NewDecoder(res.Body).Decode(&data); err != nil {
		return false, err
	}
	return data.BaseResp != nil && data.BaseResp.StatusCode == 0, nil
}

// ── logout ─────────────────────────────────────────────────────────────────

// ── logout / refresh ─────────────────────────────────────────────────────

func runLogout() error {
	cfg := config.LoadFile()
	cfg.APIKey = ""
	cfg.OAuth = nil
	if err := config.WriteFile(cfg); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Cleared credentials at %s\n", config.ConfigPath())
	return nil
}

// runRefresh forces a refresh of the OAuth access token. Useful when the
// user knows the token is about to expire (e.g. before a long batch job)
// and wants the error to surface immediately rather than mid-request.
func runRefresh(ctx context.Context) error {
	cfg := config.LoadFile()
	if cfg.OAuth == nil || cfg.OAuth.RefreshToken == "" {
		return errs.New(errs.Auth,
			"No OAuth credentials on file. Run `mmx auth login` to authenticate via OAuth.")
	}
	region := cfg.OAuth.Region
	if region == "" {
		region = cfg.Region
	}
	if region == "" {
		region = config.RegionGlobal
	}
	fresh, err := internalauth.RefreshAccessToken(ctx, region, cfg.OAuth.RefreshToken)
	if err != nil {
		return err
	}
	updated := *cfg.OAuth
	updated.AccessToken = fresh.AccessToken
	if fresh.RefreshToken != "" {
		updated.RefreshToken = fresh.RefreshToken
	}
	updated.ExpiresAt = fresh.ExpiresAt
	if fresh.ResourceURL != "" {
		updated.ResourceURL = fresh.ResourceURL
	}
	updated.Region = region
	cfg.OAuth = &updated
	if err := config.WriteFile(cfg); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Refreshed OAuth tokens (region=%s).\n", region)
	fmt.Fprintf(os.Stderr, "Expires: %s\n", fresh.ExpiresAt)
	return nil
}

// ── Run-time flag → Config glue ────────────────────────────────────────────

// resolveRunConfig pulls the cobra PersistentFlags into a config.Flags, runs
// config.Resolve, and writes back the (resolved) region when detection
// produced a fresh value. Centralized so every auth subcommand sees the
// same view.
func resolveRunConfig(cmd *cobra.Command) (config.Flags, *config.Resolved, error) {
	f := extractFlags(cmd)
	cfg, err := config.Resolve(f)
	if err != nil {
		return f, nil, err
	}
	if cfg.NeedsRegionDetection {
		// Best effort — surface the detected region; do not abort login on
		// network blips here. The save happens inside the login path itself.
		f.Region = string(cfg.Region)
	}
	return f, cfg, nil
}

// extractFlags copies the (command-tree-wide) persistent flag values into a
// config.Flags struct.
func extractFlags(cmd *cobra.Command) config.Flags {
	stringOf := func(name string) string {
		if cmd == nil {
			return ""
		}
		if cmd.Root() != nil {
			if v, err := cmd.Root().PersistentFlags().GetString(name); err == nil {
				return v
			}
		}
		if v, err := cmd.Flags().GetString(name); err == nil {
			return v
		}
		if v, err := cmd.PersistentFlags().GetString(name); err == nil {
			return v
		}
		return ""
	}
	intOf := func(name string) int {
		if cmd == nil {
			return 0
		}
		if cmd.Root() != nil {
			if v, err := cmd.Root().PersistentFlags().GetInt(name); err == nil {
				return v
			}
		}
		if v, err := cmd.Flags().GetInt(name); err == nil {
			return v
		}
		return 0
	}

	return config.Flags{
		APIKey:         stringOf("api-key"),
		Region:         stringOf("region"),
		BaseURL:        stringOf("base-url"),
		Output:         stringOf("output"),
		Timeout:        intOf("timeout"),
		Quiet:          boolOf(cmd, "quiet"),
		Verbose:        boolOf(cmd, "verbose"),
		NoColor:        boolOf(cmd, "no-color"),
		DryRun:         boolOf(cmd, "dry-run"),
		NonInteractive: boolOf(cmd, "non-interactive"),
	}
}

func stringOf(v any) string { //nolint:unused
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func intOf(v any) int { //nolint:unused
	switch x := v.(type) {
	case int:
		return x
	case int32:
		return int(x)
	case int64:
		return int(x)
	case float64:
		return int(x)
	}
	return 0
}

func boolOf(cmd *cobra.Command, name string) bool {
	if cmd == nil {
		return false
	}
	if cmd.Root() != nil {
		if f := cmd.Root().PersistentFlags().Lookup(name); f != nil && f.Value.Type() == "bool" {
			if v, err := cmd.Root().PersistentFlags().GetBool(name); err == nil {
				return v
			}
		}
	}
	if f := cmd.Flags().Lookup(name); f != nil && f.Value.Type() == "bool" {
		if v, err := cmd.Flags().GetBool(name); err == nil {
			return v
		}
	}
	return false
}
