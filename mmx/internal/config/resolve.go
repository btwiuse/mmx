package config

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/btwiuse/mmx/mmx/internal/errs"
)

// refreshHook is the signature internal/auth provides to refresh-and-save
// OAuth tokens. config stores one slot (set via SetOAuthRefresher at
// process startup) so the auth package can break the import cycle.
type refreshHook func(
	ctx context.Context,
	creds *OAuthCredentials,
	save func(*OAuthCredentials) error,
) (string, error)

// globalRefresher holds the active refresh hook. nil when the auth
// package hasn't initialised it.
var (
	globalRefresher       refreshHook
	globalRefresherSave    func(*File, *OAuthCredentials) error
)

// SetOAuthRefresher registers the auth package's EnsureFreshToken + save
// hook so subsequent CredentialToken calls transparently rotate
// expiring OAuth tokens. Called once from mmx/internal/auth at init.
func SetOAuthRefresher(
	refresh refreshHook,
	save func(file *File, creds *OAuthCredentials) error,
) {
	globalRefresher = refresh
	globalRefresherSave = save
}

// getOAuthRefresher returns the registered (refresh, save) tuple. save
// adapts the auth-package's signature (it operates on the auth internal
// file struct) into a save hook that only takes the OAuthCredentials.
func getOAuthRefresher() (
	refresh func(ctx context.Context, creds *OAuthCredentials, save func(*OAuthCredentials) error) (string, error),
	save func(*OAuthCredentials) error,
	ok bool,
) {
	if globalRefresher == nil {
		return nil, nil, false
	}
	return globalRefresher, func(c *OAuthCredentials) error {
		file := LoadFile()
		return globalRefresherSave(&file, c)
	}, true
}

// Resolved is the runtime configuration. It is recomputed from flags + file
// before every command, mirroring mmx-cli's loadConfig function.
//
// Field semantics match upstream:
//   - APIKey:    the --api-key flag value, when supplied (overrides everything).
//   - FileAPIKey:the api_key persisted in config.json.
//   - Region:    explicit flag > env MINIMAX_REGION > file.region > global.
//   - BaseURL:   explicit flag > env MINIMAX_BASE_URL > file.base_url > file.oauth.resource_url > RegionHosts[region].API.
//   - Output:    "text" (default) | "json" (driven by --output).
//   - Timeout:   --timeout / env / file / 300 seconds default.
//   - Quiet / Verbose / NoColor / DryRun / NonInteractive: pass-through flags.
type Resolved struct {
	APIKey     string
	FileAPIKey string

	Region Region
	BaseURL string

	Output             string
	Timeout            int
	Proxy              string
	DefaultTextModel   string
	DefaultSpeechModel string
	DefaultVideoModel  string

	OAuth *OAuthCredentials

	Quiet          bool
	Verbose        bool
	NoColor        bool
	DryRun         bool
	NonInteractive bool
	Async          bool

	NeedsRegionDetection bool
	ConfigPath           string
}

// Flags is the subset of command-line options relevant to config resolution.
type Flags struct {
	APIKey         string
	Region         string
	BaseURL        string
	Output         string
	Timeout        int
	Quiet          bool
	Verbose        bool
	NoColor        bool
	DryRun         bool
	NonInteractive bool

	// Async is read from MINIMAX_ASYNC (CLI flag wire-up happens in
	// individual commands; we expose it here so background commands like
	// `video generate --async` don't have to reach into the env directly).
	Async bool
}

// Resolve builds a Resolved from file + flags + env. Mirrors
// loadConfig() in mmx-cli/src/config/loader.ts.
func Resolve(flags Flags) (*Resolved, error) {
	file := LoadFile()

	explicitRegion := flags.Region
	if explicitRegion == "" {
		explicitRegion = os.Getenv("MINIMAX_REGION")
	}
	if explicitRegion != "" {
		if err := ValidateRegion(Region(explicitRegion)); err != nil {
			return nil, err
		}
	}

	cachedRegion := file.Region
	region := explicitRegion
	if region == "" {
		region = string(cachedRegion)
	}
	if region == "" {
		region = string(RegionGlobal)
	}

	apiKey := flags.APIKey
	if apiKey == "" {
		apiKey = os.Getenv("MINIMAX_API_KEY")
	}

	activeKey := apiKey
	if activeKey == "" {
		activeKey = file.APIKey
	}
	needsRegionDetection := explicitRegion == "" &&
		(cachedRegion == "" || (activeKey != "" && activeKey != file.APIKey))

	baseURL := flags.BaseURL
	if baseURL == "" {
		baseURL = os.Getenv("MINIMAX_BASE_URL")
	}
	if baseURL == "" {
		baseURL = file.BaseURL
	}
	if baseURL == "" && file.OAuth != nil {
		baseURL = file.OAuth.ResourceURL
	}
	if baseURL == "" {
		baseURL = RegionHosts(Region(region)).API
	}

	output := normalizeOutput(flags.Output)
	if output == "" {
		output = normalizeOutput(os.Getenv("MINIMAX_OUTPUT"))
	}
	if output == "" {
		output = normalizeOutput(file.Output)
	}
	// Leave output empty when nothing explicitly set it; downstream
	// rendering (e.g. output.Detect) decides text vs json based on the
	// --output flag, TTY state, and other signals.

	timeout := flags.Timeout
	if timeout == 0 {
		if env := os.Getenv("MINIMAX_TIMEOUT"); env != "" {
			if v, err := strconv.Atoi(env); err == nil && v > 0 {
				timeout = v
			}
		}
	}
	if timeout == 0 {
		timeout = file.Timeout
	}
	if timeout == 0 {
		timeout = 300
	}

	cfg := &Resolved{
		APIKey:     apiKey,
		FileAPIKey: file.APIKey,
		Region:     Region(region),
		BaseURL:    baseURL,
		Output:     output,
		Timeout:    timeout,
		Proxy:      file.Proxy,

		DefaultTextModel:   file.DefaultTextModel,
		DefaultSpeechModel: file.DefaultSpeechModel,
		DefaultVideoModel:  file.DefaultVideoModel,

		OAuth: file.OAuth,

		Quiet:          flags.Quiet,
		Verbose:        flags.Verbose,
		NoColor:        flags.NoColor || os.Getenv("NO_COLOR") != "" || !termIsTTY(),
		DryRun:         flags.DryRun,
		NonInteractive: flags.NonInteractive,
		Async:          os.Getenv("MINIMAX_ASYNC") == "1",

		NeedsRegionDetection: needsRegionDetection,
		ConfigPath:           ConfigPath(),
	}
	return cfg, nil
}

// HasCredential reports whether the resolved config carries a usable
// credential (--api-key flag, file api_key, or oauth token).
func (c *Resolved) HasCredential() bool {
	if c.APIKey != "" {
		return true
	}
	if c.FileAPIKey != "" {
		return true
	}
	if c.OAuth != nil && c.OAuth.AccessToken != "" {
		return true
	}
	return false
}

// CredentialToken returns the bearer token to use for the next request,
// along with a short tag describing the source. Mirrors resolveCredential()
// in js/src/auth/resolver.ts.
//
// Order: --api-key > oauth access_token (refreshed if needed) > file api_key.
//
// For OAuth, this method transparently refreshes an expired access token
// (within RefreshBufferMs of expiry) and persists the rotated credentials
// via internalauth.EnsureFreshToken. The refresh helper is wired lazily
// via SetOAuthRefresher to avoid an import cycle (config → auth →
// auth depends on config). When no refresher has been registered
// (eg. unit tests or the binary hasn't been through mmx.auth yet) we
// return the possibly-stale token rather than failing.
func (c *Resolved) CredentialToken() (token, source string, err error) {
	return c.credentialToken(context.Background())
}

// credentialToken is the context-aware inner.
func (c *Resolved) credentialToken(ctx context.Context) (token, source string, err error) {
	if c.APIKey != "" {
		return c.APIKey, "flag", nil
	}
	if c.OAuth != nil && c.OAuth.AccessToken != "" {
		tok, save, ok := getOAuthRefresher()
		if ok {
			fresh, err := tok(ctx, c.OAuth, save)
			if err != nil {
				return "", "", err
			}
			return fresh, "oauth", nil
		}
		// No refresher wired (eg. test scenario). Return the cached token;
		// callers can still detect expiry via their own auth handlers.
		return c.OAuth.AccessToken, "oauth", nil
	}
	if c.FileAPIKey != "" {
		return c.FileAPIKey, "config.json", nil
	}
	return "", "", errs.New(errs.Auth,
		"No credentials found.").
		WithHint(buildNoCredentialsHint(c.ConfigPath))
}

// buildNoCredentialsHint mirrors the upstream JS message so users see
// the same remediation steps regardless of binary. Tells them where
// we looked, how to log in, and how to pass a key directly.
func buildNoCredentialsHint(configPath string) string {
	if configPath == "" {
		configPath = "~/.mmx/config.json"
	}
	return "Looked for credentials in: " + configPath + "\n" +
		"Log in:          mmx auth login\n" +
		"Pass per-call:   --api-key sk-xxxxx\n" +
		"Or set env var:  MMX_CONFIG_DIR=/path/to/.mmx"
}

// CredentialTokenWithRefresh returns a valid access token, refreshing the
// OAuth one when it's within 5 minutes of expiry. The save hook persists
// refreshed tokens so subsequent callers see the new values.
//
// The split is awkward but mirrors upstream: js/src/auth/resolver.ts does
// the refresh-and-persist dance via ensureFreshToken, while plain
// CredentialToken is for fast paths where staleness is acceptable.
func (c *Resolved) CredentialTokenWithRefresh(
	ctx context.Context,
	refresh func(ctx context.Context, creds *OAuthCredentials, save func(*OAuthCredentials) error) (string, error),
	save func(*OAuthCredentials) error,
) (token, source string, err error) {
	if c.APIKey != "" {
		return c.APIKey, "flag", nil
	}
	if c.OAuth != nil && c.OAuth.AccessToken != "" {
		if refresh == nil {
			return c.OAuth.AccessToken, "oauth", nil
		}
		tok, err := refresh(ctx, c.OAuth, save)
		if err != nil {
			return "", "", err
		}
		return tok, "oauth", nil
	}
	if c.FileAPIKey != "" {
		return c.FileAPIKey, "config.json", nil
	}
	return "", "", errs.New(errs.Auth,
		"No credentials found.").
		WithHint(buildNoCredentialsHint(c.ConfigPath))
}

// AuthStyle reports whether to use Authorization: Bearer (default) or
// the x-api-key header. Reserved for secret-style keys (sk-api-…) used by
// specific billing endpoints in upstream; most callers should ignore it.
func (c *Resolved) AuthStyle() string {
	if IsSecretKey(c.EffectiveToken()) {
		return "x-api-key"
	}
	return "bearer"
}

// EffectiveToken returns the credential token if any, "" otherwise.
func (c *Resolved) EffectiveToken() string {
	if c.APIKey != "" {
		return c.APIKey
	}
	if c.OAuth != nil && c.OAuth.AccessToken != "" {
		return c.OAuth.AccessToken
	}
	return c.FileAPIKey
}

func normalizeOutput(s string) string {
	// Empty/invalid values surface as "" so the caller can chain to the
	// next fallback; only canonical "json" or "text" are non-empty.
	switch strings.ToLower(s) {
	case "json":
		return "json"
	case "text":
		return "text"
	}
	return ""
}

func termIsTTY() bool {
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

// String renders a compact representation, useful when debugging flag load.
func (c *Resolved) String() string {
	return fmt.Sprintf("Resolved{region=%s base=%s output=%s timeout=%d}",
		c.Region, c.BaseURL, c.Output, c.Timeout)
}
