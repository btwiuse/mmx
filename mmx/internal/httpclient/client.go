// Package httpclient wraps net/http with helpers shaped after the upstream
// JS client: explicit auth style, JSON encode/decode, verbose logging,
// and translation of API error envelopes into CLI errors.
package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/btwiuse/mmx/mmx/internal/config"
	"github.com/btwiuse/mmx/mmx/internal/errs"
)

// UserAgent identifies the Go port to upstream servers.
const UserAgent = "mmx-go/1.0"

// Client is a thin wrapper that lets us centralize timeout, transport,
// and auth-style handling.
type Client struct {
	HTTP *http.Client
}

// New builds a Client with the default Go transport. Configured proxies are
// read from cfg.Proxy / env vars by the caller (we leave room for swapping
// in a custom transport later).
func New(cfg *config.Resolved) *Client {
	return &Client{
		HTTP: &http.Client{
			Timeout: time.Duration(cfg.Timeout) * time.Second,
		},
	}
}

// RequestOptions configures a single HTTP request.
type RequestOptions struct {
	URL       string
	Method    string
	Body      any
	Headers   map[string]string
	NoAuth    bool
	AuthStyle string // "bearer" (default) or "x-api-key"
	Timeout   time.Duration
}

// Do issues a request and returns the raw *http.Response. It does not interpret
// base_resp / error envelopes; use RequestJSON for that.
func (c *Client) Do(ctx context.Context, cfg *config.Resolved, opts RequestOptions) (*http.Response, error) {
	method := opts.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{
		"User-Agent": UserAgent,
		"Accept":     "application/json",
	}
	for k, v := range opts.Headers {
		headers[k] = v
	}

	var body io.Reader
	if opts.Body != nil {
		switch b := opts.Body.(type) {
		case []byte:
			body = bytes.NewReader(b)
		case string:
			body = strings.NewReader(b)
		case io.Reader:
			body = b
		default:
			data, err := json.Marshal(opts.Body)
			if err != nil {
				return nil, fmt.Errorf("marshal body: %w", err)
			}
			body = bytes.NewReader(data)
			if headers["Content-Type"] == "" {
				headers["Content-Type"] = "application/json"
			}
		}
	}

	if !opts.NoAuth {
		token, source, err := cfg.CredentialToken()
		if err != nil {
			return nil, err
		}
		authStyle := opts.AuthStyle
		if authStyle == "" {
			authStyle = cfg.AuthStyle()
		}
		switch authStyle {
		case "x-api-key":
			headers["x-api-key"] = token
		default:
			headers["Authorization"] = "Bearer "+token
		}
		if cfg.Verbose {
			fmt.Fprintf(os.Stderr, "> %s %s\n> Auth(%s): %s…\n", method, opts.URL, source, redactToken(token))
		}
	}

	req, err := http.NewRequestWithContext(ctx, method, opts.URL, body)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if cfg.Verbose {
		fmt.Fprintf(os.Stderr, "< %s %s\n", res.Status, opts.URL)
	}
	return res, nil
}

// RequestJSON issues a request, parses JSON, and inspects the base_resp
// envelope for non-zero status codes (which become *errs.CLIError).
func (c *Client) RequestJSON(ctx context.Context, cfg *config.Resolved, opts RequestOptions, out any) error {
	res, err := c.Do(ctx, cfg, opts)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return errorFromResponse(res, opts.URL)
	}

	if out == nil {
		return nil
	}

	dec := json.NewDecoder(res.Body)
	// Don't fail on unknown fields — upstream's API surface evolves
	// independently of our DTOs. Strict decoding caused a regression with
	// /v1/get_voice which added `created_time` between mmx-cli releases.
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("decode %s response: %w", opts.URL, err)
	}

	// Probe for the upstream envelope. Use reflection-lite via map copy.
	if m, ok := out.(*map[string]any); ok {
		if br, has := (*m)["base_resp"].(map[string]any); has {
			if code, ok := br["status_code"].(float64); ok && code != 0 {
				return envelopeError(res.StatusCode, br, opts.URL)
			}
		}
	}
	return nil
}

func errorFromResponse(res *http.Response, url string) error {
	var raw map[string]any
	body, _ := io.ReadAll(io.LimitReader(res.Body, 64*1024))
	_ = json.Unmarshal(body, &raw)
	if br, ok := raw["base_resp"].(map[string]any); ok {
		if code, ok := br["status_code"].(float64); ok && code != 0 {
			return envelopeError(res.StatusCode, br, url)
		}
	}
	return httpStatusError(res.StatusCode, body, url)
}

func envelopeError(status int, br map[string]any, url string) error {
	code := int(br["status_code"].(float64))
	msg, _ := br["status_msg"].(string)
	if msg == "" {
		msg = fmt.Sprintf("API error %d", code)
	}
	exit := errs.General
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden || code == 1008:
		exit = errs.Auth
	case status == http.StatusTooManyRequests:
		exit = errs.RateLimit
	case status == http.StatusNotFound || code == 1004 || code == 1011:
		exit = errs.NotFound
	}
	return errs.New(exit, msg).WithHint("URL: " + url)
}

func httpStatusError(status int, body []byte, url string) error {
	exit := errs.General
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		exit = errs.Auth
	case status == http.StatusTooManyRequests:
		exit = errs.RateLimit
	case status == http.StatusNotFound:
		exit = errs.NotFound
	case status >= 500:
		exit = errs.Network
	}
	msg := fmt.Sprintf("HTTP %d", status)
	if len(body) > 0 {
		msg += ": " + truncate(string(body), 256)
	}
	return errs.New(exit, msg).WithHint("URL: " + url)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func redactToken(t string) string {
	if len(t) <= 12 {
		return "<redacted>"
	}
	return t[:4] + "…" + t[len(t)-4:]
}

// URL joins a base path onto baseURL with safe fragment/encoding behavior.
func URL(base, path string) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	ref, err := url.Parse(path)
	if err != nil {
		return "", err
	}
	return u.ResolveReference(ref).String(), nil
}
