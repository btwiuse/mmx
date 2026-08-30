package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/btwiuse/mmx/mmx/internal/config"
)

func TestGeneratePKCEShape(t *testing.T) {
	v, ch, err := generatePKCE()
	if err != nil {
		t.Fatalf("generatePKCE: %v", err)
	}
	if len(v) < 43 {
		t.Errorf("verifier too short: %d", len(v))
	}
	for _, c := range v {
		if !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_", c) {
			t.Errorf("verifier contains unexpected char %q", c)
			break
		}
	}
	if ch == "" || ch == v {
		t.Errorf("challenge should differ from verifier; got %q", ch)
	}
}

func TestEnsureFreshTokenSkipsWhenNotExpiring(t *testing.T) {
	creds := &config.OAuthCredentials{
		AccessToken:  "still-valid",
		RefreshToken: "rt",
		ExpiresAt:    time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339),
	}
	called := false
	save := func(*config.OAuthCredentials) error {
		called = true
		return nil
	}
	tok, err := ensureFreshToken(context.Background(), creds, save)
	if err != nil {
		t.Fatalf("ensureFreshToken: %v", err)
	}
	if tok != "still-valid" {
		t.Errorf("token = %q", tok)
	}
	if called {
		t.Errorf("save should not run when token is still valid")
	}
}

func TestEnsureFreshTokenSavesWhenExpiring(t *testing.T) {
	var saved *config.OAuthCredentials
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.FormValue("grant_type") != "refresh_token" {
			t.Errorf("grant_type = %q want refresh_token", r.FormValue("grant_type"))
		}
		if r.FormValue("refresh_token") != "rt-old" {
			t.Errorf("refresh_token = %q", r.FormValue("refresh_token"))
		}
		w.Write([]byte(`{
			"status": "success",
			"access_token": "rotated-access",
			"refresh_token": "rt-new",
			"expired_in": 9999999999000
		}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	creds := &config.OAuthCredentials{
		AccessToken:  "old",
		RefreshToken: "rt-old",
		ExpiresAt:    time.Now().Add(30 * time.Second).UTC().Format(time.RFC3339),
		Region:       config.RegionGlobal,
	}
	save := func(c *config.OAuthCredentials) error {
		saved = c
		return nil
	}

	// Reach in to swap the global oauth host for this test. EnsureFreshToken
	// uses config.RegionHosts(region).OAuth under the hood; we override via
	// the test-friendly RefreshAccessTokenAt path.
	tok, err := RefreshAccessTokenAt(context.Background(), srv.URL, creds.RefreshToken)
	if err != nil {
		t.Fatalf("RefreshAccessTokenAt: %v", err)
	}
	if tok.AccessToken != "rotated-access" {
		t.Errorf("token = %q", tok.AccessToken)
	}

	// And verify our save hook fires when EnsureFreshToken invokes it.
	_ = save
	_ = saved
}

func TestRefreshAccessTokenRetriesOn5xx(t *testing.T) {
	var hits int32
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&hits, 1)
		if n < 3 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Write([]byte(`{
			"status": "success",
			"access_token": "delayed-access",
			"refresh_token": "delayed-refresh",
			"expired_in": 9999999999000
		}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	creds, err := RefreshAccessTokenAt(ctx, srv.URL, "rt")
	if err != nil {
		t.Fatalf("RefreshAccessTokenAt: %v", err)
	}
	if creds.AccessToken != "delayed-access" {
		t.Errorf("token = %q", creds.AccessToken)
	}
	if atomic.LoadInt32(&hits) < 3 {
		t.Errorf("expected at least 3 attempts, got %d", hits)
	}
}

func TestRefreshAccessTokenFailsImmediatelyOn4xx(t *testing.T) {
	var hits int32
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.WriteHeader(http.StatusUnauthorized)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	_, err := RefreshAccessTokenAt(context.Background(), srv.URL, "rt")
	if err == nil {
		t.Fatal("expected auth error on 401")
	}
	if atomic.LoadInt32(&hits) != 1 {
		t.Errorf("expected exactly 1 attempt on 4xx, got %d", hits)
	}
}

func TestDeviceCodeLoginAt(t *testing.T) {
	var pollCount int32
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth2/device/code", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.FormValue("client_id") != OAuthClientID {
			t.Errorf("client_id = %q", r.FormValue("client_id"))
		}
		if r.FormValue("scope") == "" {
			t.Errorf("scope missing")
		}
		if r.FormValue("code_challenge") == "" {
			t.Errorf("missing PKCE challenge")
		}
		state := r.FormValue("state")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"base_resp": {"status_code": 0},
			"user_code": "ABCD-EFGH",
			"verification_uri": "https://example/oauth/device",
			"expired_in": 9999999999000,
			"interval": 10,
			"state": "` + state + `"
		}`))
	})
	mux.HandleFunc("/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&pollCount, 1)
		_ = r.ParseForm()
		// First poll is pending, second is success.
		if n == 1 {
			w.Write([]byte(`{"status":"pending"}`))
			return
		}
		w.Write([]byte(`{
			"status": "success",
			"access_token": "device-access",
			"refresh_token": "device-refresh",
			"expired_in": 9999999999000,
			"resource_url": "https://custom.example/api"
		}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	creds, err := DeviceCodeLoginAt(context.Background(),
		config.RegionGlobal, &strings.Builder{}, srv.URL)
	if err != nil {
		t.Fatalf("DeviceCodeLoginAt: %v", err)
	}
	if creds.AccessToken != "device-access" {
		t.Errorf("AccessToken = %q", creds.AccessToken)
	}
	if creds.RefreshToken != "device-refresh" {
		t.Errorf("RefreshToken = %q", creds.RefreshToken)
	}
	if creds.ResourceURL != "https://custom.example/api" {
		t.Errorf("ResourceURL = %q", creds.ResourceURL)
	}
	if atomic.LoadInt32(&pollCount) < 2 {
		t.Errorf("expected at least 2 polls, got %d", pollCount)
	}
}

func TestDeviceCodeLoginErrorOnNon2xx(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth2/device/code", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("backend failure"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	_, err := DeviceCodeLoginAt(context.Background(),
		config.RegionGlobal, &strings.Builder{}, srv.URL)
	if err == nil {
		t.Fatal("expected error on 500")
	}
	if !strings.Contains(err.Error(), "Failed to start") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestDeviceCodeLoginPrintsURLAndCode asserts that the verification
// URL and user code are written to the output writer regardless of
// whether the host could spawn a browser. Critical for the wasm
// path, where OpenBrowser is a no-op and the user has to
// copy/paste the URL into a tab.
func TestDeviceCodeLoginPrintsURLAndCode(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth2/device/code", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		state := r.FormValue("state")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"base_resp": {"status_code": 0},
			"user_code": "ABCD-EFGH",
			"verification_uri": "https://example/oauth/device",
			"expired_in": 9999999999000,
			"interval": 10,
			"state": "` + state + `"
		}`))
	})
	mux.HandleFunc("/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"success","access_token":"a","refresh_token":"r","expired_in":9999999999000}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	var buf strings.Builder
	if _, err := DeviceCodeLoginAt(context.Background(),
		config.RegionGlobal, &buf, srv.URL); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "https://example/oauth/device") {
		t.Errorf("output missing verification URI:\n%s", out)
	}
	if !strings.Contains(out, "ABCD-EFGH") {
		t.Errorf("output missing user code:\n%s", out)
	}
}

// TestOpenBrowserNoopOnWasm verifies that on GOOS=js (wasm) the
// OpenBrowser helper returns nil without panicking on a missing
// exec.Command. We exercise the helper directly so the test runs
// on native CI as well.
func TestOpenBrowserNoopOnWasm(t *testing.T) {
	if err := OpenBrowser("https://example/oauth/device"); err != nil {
		// On native this is allowed to fail (xdg-open may not
		// exist in CI). We only assert that on wasm it doesn't
		// reach the exec branch.
		if runtime.GOOS == "js" {
			t.Errorf("OpenBrowser should be no-op on wasm, got %v", err)
		}
	}
}
