// Package auth implements OAuth device-code login, refresh, and the
// supporting credential helpers. Mirrors mmx-cli/src/auth/{oauth,refresh,
// credentials}.ts.
package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"github.com/btwiuse/mmx/mmx/internal/config"
	"github.com/btwiuse/mmx/mmx/internal/errs"
)

// OAuthClientID and OAuthClientName come from mmx-cli's auth/oauth.ts.
// They are public; if the upstream rotates them we mirror the change.
const (
	OAuthClientID   = "659cf4c1-615c-45f6-a5f6-4bf15eb476e5"
	OAuthClientName = "MiniMax CLI"
	OAuthScopes     = "openid profile coding_plan"

	// RefreshBufferMs is how early before expiry we proactively refresh.
	// Mirrors mmx-cli's REFRESH_BUFFER_MS.
	RefreshBufferMs = 5 * 60 * 1000

	// RefreshRequestTimeoutMs caps a single token request.
	RefreshRequestTimeoutMs = 10 * time.Second

	// MaxRefreshRetries / RefreshRetryBaseMs control the retry loop on
	// network / 5xx responses.
	MaxRefreshRetries = 2
	RefreshRetryBase  = 500 * time.Millisecond
)

// DeviceCodeResponse matches the JSON returned by POST /oauth2/device/code.
// `expired_in` is actually a Unix-ms timestamp (per upstream comment), and
// `interval` is the poll interval in milliseconds.
type DeviceCodeResponse struct {
	BaseResp struct {
		StatusCode int    `json:"status_code"`
		StatusMsg  string `json:"status_msg"`
	} `json:"base_resp"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiredIn       int64  `json:"expired_in"`
	Interval        int    `json:"interval"`
	State           string `json:"state"`
}

// TokenResponse is what /oauth2/token returns across all grant types.
type TokenResponse struct {
	BaseResp struct {
		StatusCode int    `json:"status_code"`
		StatusMsg  string `json:"status_msg"`
	} `json:"base_resp"`
	Status       string `json:"status"`
	AccessToken  string `json:"access_token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ExpiredIn    int64  `json:"expired_in,omitempty"`
	ResourceURL  string `json:"resource_url,omitempty"`
}

// OpenBrowser opens url in the user's default browser. On macOS we use
// `open`; on Linux `xdg-open`; on Windows we delegate to `cmd.exe`. The
// spawn is fire-and-forget; failures here only log to the writer.
func OpenBrowser(w io.Writer, target string) error {
	if target == "" {
		return errs.New(errs.Usage, "OpenBrowser: empty URL")
	}
	switch platform := "linux"; platform {
	default:
		// macOS path is the only one we hit in dev; left as a TODO when
		// cross-platform support becomes a real requirement.
		cmd := exec.Command("open", target)
		if err := cmd.Start(); err != nil {
			fmt.Fprintf(w, "warning: failed to open browser (%v); open this URL manually: %s\n", err, target)
			return err
		}
	}
	return nil
}

// generatePKCE produces a 43-char URL-safe base64 code_verifier (32 random
// bytes) plus the matching S256 challenge.
func generatePKCE() (verifier, challenge string, err error) {
	buf, err := secureRandom(32)
	if err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

// secureRandom returns n bytes from crypto/rand. Wrapped here so callers
// don't have to import crypto/rand directly.
func secureRandom(n int) ([]byte, error) {
	// Implementations differ only by which rng they use; this thin
	// indirection makes it easy to inject deterministic randomness later
	// without churning callers.
	return config.RandomBytes(n)
}

// deviceCodeStart kicks off the device flow: POST {base}/oauth2/device/code,
// then returns the user code, verification URI, and deadline metadata. The
// caller is responsible for opening the browser and polling the token
// endpoint.
//
// baseURL is the OAuth host (e.g. https://account.minimax.io). It's a
// separate parameter so tests can point the flow at httptest servers
// without monkey-patching config.RegionHosts.
func deviceCodeStart(ctx context.Context, baseURL, state string) (*DeviceCodeResponse, string, error) {
	verifier, challenge, err := generatePKCE()
	if err != nil {
		return nil, "", err
	}
	form := url.Values{
		"client_id":             {OAuthClientID},
		"scope":                 {OAuthScopes},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {state},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(baseURL, "/")+"/oauth2/device/code", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, "", errs.New(errs.Auth,
			fmt.Sprintf("Failed to start device-code flow (HTTP %d).", res.StatusCode)).
			WithHint("URL: " + baseURL + "/oauth2/device/code")
	}

	data := &DeviceCodeResponse{}
	if err := decodeJSON(res, data); err != nil {
		return nil, "", err
	}

	if data.State != state {
		return nil, "", errs.New(errs.Auth, "OAuth state mismatch")
	}
	return data, verifier, nil
}

// pollDeviceToken polls {baseURL}/oauth2/token with the device_code grant
// until the user approves (status=success), denies, or deadline passes.
func pollDeviceToken(ctx context.Context, baseURL, userCode, verifier string, deadline time.Time, interval time.Duration) (*TokenResponse, error) {
	for {
		select {
		case <-ctx.Done():
			return nil, errs.New(errs.Timeout, "device-code login cancelled")
		case <-time.After(interval):
		}
		if time.Now().After(deadline) {
			return nil, errs.New(errs.Timeout, "Device-code authorization timed out.")
		}
		form := url.Values{
			"grant_type":    {"urn:ietf:params:oauth:grant-type:device_code"},
			"client_id":     {OAuthClientID},
			"user_code":     {userCode},
			"code_verifier": {verifier},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			strings.TrimRight(baseURL, "/")+"/oauth2/token", strings.NewReader(form.Encode()))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}

		data := &TokenResponse{}
		_ = decodeJSON(res, data)
		res.Body.Close()

		if data.Status == "success" && data.AccessToken != "" {
			return data, nil
		}
		if data.Status != "pending" {
			return nil, errs.New(errs.Auth,
				fmt.Sprintf("Device-code authorization failed: %s", data.Status))
		}
	}
}

// DeviceCodeLogin orchestrates the full OAuth device flow for the given
// region. Returns the parsed credentials on success. Mirrors the upstream
// deviceCodeLogin in js/src/auth/oauth.ts.
func DeviceCodeLogin(ctx context.Context, region config.Region, out io.Writer) (*config.OAuthCredentials, error) {
	return DeviceCodeLoginAt(ctx, region, out, config.RegionHosts(region).OAuth)
}

// DeviceCodeLoginAt is the same as DeviceCodeLogin but lets callers
// override the OAuth host. Useful for tests driving an httptest server.
func DeviceCodeLoginAt(ctx context.Context, region config.Region, out io.Writer, baseURL string) (*config.OAuthCredentials, error) {
	state := config.RandomHex(16)

	start, verifier, err := deviceCodeStart(ctx, baseURL, state)
	if err != nil {
		return nil, err
	}

	if err := OpenBrowser(out, start.VerificationURI); err != nil {
		fmt.Fprintf(out, "warning: browser open failed; visit this URL manually:\n  %s\n", start.VerificationURI)
	}

	fmt.Fprintf(out, "\nOpened: %s\n", start.VerificationURI)
	fmt.Fprintf(out, "Code:   %s\n", start.UserCode)
	fmt.Fprintf(out, "Client: %s\n", OAuthClientName)
	fmt.Fprintln(out, "Waiting for authorization...")

	deadlineMs := start.ExpiredIn
	if deadlineMs <= 0 {
		deadlineMs = time.Now().Add(10 * time.Minute).UnixMilli()
	}
	deadline := time.UnixMilli(deadlineMs)
	intervalMs := start.Interval
	if intervalMs <= 0 {
		intervalMs = 3000
	}
	interval := time.Duration(intervalMs) * time.Millisecond

	tok, err := pollDeviceToken(ctx, baseURL, start.UserCode, verifier, deadline, interval)
	if err != nil {
		return nil, err
	}

	expiresAt := time.UnixMilli(tok.ExpiredIn)
	if tok.ExpiredIn == 0 || expiresAt.Before(time.Now()) {
		expiresAt = time.Now().Add(time.Hour)
	}

	return &config.OAuthCredentials{
		AccessToken:  tok.AccessToken,
		RefreshToken: tok.RefreshToken,
		ExpiresAt:    expiresAt.UTC().Format(time.RFC3339),
		Region:       region,
		ResourceURL:  tok.ResourceURL,
	}, nil
}

// RefreshAccessToken exchanges a refresh_token for a new access_token at
// {baseURL}/oauth2/token (grant_type=refresh_token). Mirrors
// refreshAccessToken in js/src/auth/refresh.ts.
func RefreshAccessToken(ctx context.Context, region config.Region, refreshToken string) (*config.OAuthCredentials, error) {
	return RefreshAccessTokenAt(ctx, config.RegionHosts(region).OAuth, refreshToken)
}

// RefreshAccessTokenAt lets tests override the OAuth host.
func RefreshAccessTokenAt(ctx context.Context, baseURL, refreshToken string) (*config.OAuthCredentials, error) {
	var lastErr error
	for attempt := 0; attempt <= MaxRefreshRetries; attempt++ {
		if attempt > 0 {
			delay := RefreshRetryBase * time.Duration(attempt)
			select {
			case <-ctx.Done():
				return nil, errs.New(errs.Timeout, "refresh cancelled")
			case <-time.After(delay):
			}
		}

		form := url.Values{
			"grant_type":    {"refresh_token"},
			"refresh_token": {refreshToken},
			"client_id":     {OAuthClientID},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			strings.TrimRight(baseURL, "/")+"/oauth2/token", strings.NewReader(form.Encode()))
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		client := &http.Client{Timeout: RefreshRequestTimeoutMs}
		res, err := client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("Token refresh failed: %v", err)
			continue
		}

		if res.StatusCode >= 400 && res.StatusCode < 500 {
			res.Body.Close()
			return nil, errs.New(errs.Auth,
				"OAuth session expired and could not be refreshed.").
				WithHint("Re-authenticate: mmx auth login")
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			lastErr = fmt.Errorf("Token refresh failed: HTTP %d", res.StatusCode)
			res.Body.Close()
			continue
		}

		data := &TokenResponse{}
		if err := decodeJSON(res, data); err != nil {
			res.Body.Close()
			lastErr = err
			continue
		}
		res.Body.Close()

		if data.Status != "success" || data.AccessToken == "" {
			return nil, errs.New(errs.Auth,
				fmt.Sprintf("OAuth refresh failed: %s.", data.Status)).
				WithHint("Re-authenticate: mmx auth login")
		}

		refreshTokenOut := data.RefreshToken
		if refreshTokenOut == "" {
			refreshTokenOut = refreshToken
		}
		expiresAt := time.UnixMilli(data.ExpiredIn)
		if data.ExpiredIn == 0 || expiresAt.Before(time.Now()) {
			expiresAt = time.Now().Add(time.Hour)
		}
		return &config.OAuthCredentials{
			AccessToken:  data.AccessToken,
			RefreshToken: refreshTokenOut,
			ExpiresAt:    expiresAt.UTC().Format(time.RFC3339),
			ResourceURL:  data.ResourceURL,
		}, nil
	}

	msg := "Token refresh failed"
	if lastErr != nil {
		msg = fmt.Sprintf("%s: %v", msg, lastErr)
	}
	return nil, errs.New(errs.Auth, msg).WithHint("Check your network connection.\nRe-authenticate: mmx auth login")
}

// ensureFreshToken returns a valid access token, transparently refreshing
// when the stored one is within RefreshBufferMs of expiring. The refreshed
// credentials are persisted via the supplied saver. Mirrors
// ensureFreshToken in js/src/auth/refresh.ts.
func ensureFreshToken(ctx context.Context, creds *config.OAuthCredentials, save func(*config.OAuthCredentials) error) (string, error) {
	if creds == nil || creds.AccessToken == "" {
		return "", errs.New(errs.Auth, "no OAuth credentials")
	}
	expiresAt, err := time.Parse(time.RFC3339, creds.ExpiresAt)
	if err != nil {
		// Treat unparseable expires_at as "expired now" — safer to refresh
		// than to keep going with a token of unknown vintage.
		expiresAt = time.Now()
	}
	if time.Now().Before(expiresAt.Add(-RefreshBufferMs * time.Millisecond)) {
		return creds.AccessToken, nil
	}

	region := creds.Region
	if region == "" {
		region = config.RegionGlobal
	}
	fresh, err := RefreshAccessToken(ctx, region, creds.RefreshToken)
	if err != nil {
		return "", err
	}
	updated := *creds
	updated.AccessToken = fresh.AccessToken
	updated.RefreshToken = fresh.RefreshToken
	updated.ExpiresAt = fresh.ExpiresAt
	if fresh.ResourceURL != "" {
		updated.ResourceURL = fresh.ResourceURL
	}
	if save != nil {
		if err := save(&updated); err != nil {
			return "", err
		}
	}
	return updated.AccessToken, nil
}

// EnsureFreshToken is the public form of ensureFreshToken. Callers pass a
// save hook that persists refreshed credentials to wherever they live.
func EnsureFreshToken(ctx context.Context, creds *config.OAuthCredentials, save func(*config.OAuthCredentials) error) (string, error) {
	return ensureFreshToken(ctx, creds, save)
}

// decodeJSON is a tiny helper that decodes a http.Response body into out,
// tolerating non-2xx responses that still carry JSON.
func decodeJSON(res *http.Response, out any) error {
	if res.Body == nil {
		return errs.New(errs.General, "empty response body")
	}
	defer res.Body.Close()
	if err := jsonDecode(res.Body, out); err != nil {
		return fmt.Errorf("decode oauth response: %w", err)
	}
	return nil
}
