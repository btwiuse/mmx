package config

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCredentialTokenRefreshesExpiredOAuth(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)

	// Write a config with an OAuth block whose access_token is about to
	// expire (within RefreshBufferMs = 5min).
	if err := WriteFile(File{
		OAuth: &OAuthCredentials{
			AccessToken:  "old-access",
			RefreshToken: "rt-old",
			ExpiresAt:    time.Now().Add(1 * time.Minute).UTC().Format(time.RFC3339),
			Region:       RegionGlobal,
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Build a fake OAuth refresh endpoint.
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Write([]byte(`{
			"status": "success",
			"access_token": "new-access",
			"refresh_token": "rt-new",
			"expired_in": 9999999999000,
			"resource_url": "https://custom.example/api"
		}`))
	}))
	defer srv.Close()

	// Wire a stub refresher that simulates an OAuth token rotation by
	// rewriting the saved file in the manner of internal/auth.
	t.Setenv("MMX_BASE_URL", "https://example.com")

	refreshCalls := 0
	stubRefresh := func(ctx context.Context, creds *OAuthCredentials, save func(*OAuthCredentials) error) (string, error) {
		refreshCalls++
		if creds.RefreshToken != "rt-old" {
			t.Errorf("unexpected refresh token %q", creds.RefreshToken)
		}
		// Pretend to talk to the upstream server; here we just construct
		// a fresh credential struct and persist via the save hook.
		fresh := &OAuthCredentials{
			AccessToken:  "rotated-access",
			RefreshToken: "rt-rotated",
			ExpiresAt:    time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339),
			Region:       creds.Region,
		}
		if save == nil {
			return fresh.AccessToken, errors.New("save hook missing")
		}
		if err := save(fresh); err != nil {
			return "", err
		}
		return fresh.AccessToken, nil
	}
	SetOAuthRefresher(stubRefresh, saveOAuthTest)

	cfg, err := Resolve(Flags{})
	if err != nil {
		t.Fatal(err)
	}
	token, source, err := cfg.CredentialToken()
	if err != nil {
		t.Fatalf("CredentialToken: %v", err)
	}
	if token != "rotated-access" {
		t.Errorf("token = %q, want rotated-access", token)
	}
	if source != "oauth" {
		t.Errorf("source = %q, want oauth", source)
	}
	if refreshCalls != 1 {
		t.Errorf("refresh called %d times, want 1", refreshCalls)
	}

	// Persisted file should now contain the rotated values.
	data, _ := os.ReadFile(filepath.Join(d, "config.json"))
	if !contains(data, "rotated-access") {
		t.Errorf("persisted file does not contain rotated token: %s", data)
	}
}

// saveOAuthTest is the test save hook. Writes the new OAuthCredentials
// into the file and persists.
func saveOAuthTest(file *File, creds *OAuthCredentials) error {
	if file == nil {
		return errors.New("nil file")
	}
	file.OAuth = creds
	return WriteFile(*file)
}

// contains is a tiny helper for byte slice substring checks.
func contains(haystack []byte, needle string) bool {
	return len(haystack) >= len(needle) && stringContains(string(haystack), needle)
}

func stringContains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
