package config

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// captureStderr redirects os.Stderr during fn, returning whatever was
// written. Used by tests that intentionally log warnings.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	orig := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stderr = w
	done := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, r)
		done <- buf.String()
	}()
	fn()
	_ = w.Close()
	os.Stderr = orig
	return <-done
}

// withConfigDir swaps MMX_CONFIG_DIR for the duration of fn, restoring
// the original environment on cleanup. The temp directory is removed
// after fn returns.
func withConfigDir(t *testing.T, fn func(dir string)) {
	t.Helper()
	dir := t.TempDir()
	orig, had := os.LookupEnv("MMX_CONFIG_DIR")
	os.Setenv("MMX_CONFIG_DIR", dir)
	t.Cleanup(func() {
		if had {
			os.Setenv("MMX_CONFIG_DIR", orig)
		} else {
			os.Unsetenv("MMX_CONFIG_DIR")
		}
	})
	fn(dir)
}

func TestWriteAndReadRoundTrip(t *testing.T) {
	withConfigDir(t, func(dir string) {
		cfg := File{
			APIKey:  "sk-cp-EXAMPLEEXAMPLEEXAMPLE",
			Region:  RegionCN,
			BaseURL: "https://api.minimaxi.com",
			Output:  "json",
			Timeout: 600,
			OAuth: &OAuthCredentials{
				AccessToken:  "test-access",
				RefreshToken: "test-refresh",
				ExpiresAt:    "2099-01-01T00:00:00Z",
				Region:       RegionGlobal,
				Account:      "user@example.com",
			},
			DefaultTextModel: "MiniMax-M3",
		}
		if err := WriteFile(cfg); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		path := filepath.Join(dir, "config.json")
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("expected config.json at %s: %v", path, err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Errorf("config.json mode = %o, want 600", got)
		}
		got := LoadFile()
		if got.APIKey != cfg.APIKey {
			t.Errorf("APIKey round-trip: got %q, want %q", got.APIKey, cfg.APIKey)
		}
		if got.Region != cfg.Region {
			t.Errorf("Region round-trip: got %q, want %q", got.Region, cfg.Region)
		}
		if got.OAuth == nil || got.OAuth.AccessToken != "test-access" {
			t.Errorf("OAuth round-trip: %+v", got.OAuth)
		}
		if got.DefaultTextModel != "MiniMax-M3" {
			t.Errorf("DefaultTextModel: %q", got.DefaultTextModel)
		}
	})
}

func TestWriteClearsOAuth(t *testing.T) {
	withConfigDir(t, func(dir string) {
		cfg := File{
			APIKey: "sk-cp-EXAMPLE",
			Region: RegionGlobal,
			OAuth: &OAuthCredentials{
				AccessToken:  "a",
				RefreshToken: "b",
				ExpiresAt:    "2099-01-01T00:00:00Z",
			},
		}
		if err := WriteFile(cfg); err != nil {
			t.Fatalf("first write: %v", err)
		}
		// OAuth is mutually exclusive with api_key.
		cfg.OAuth = nil
		if err := WriteFile(cfg); err != nil {
			t.Fatalf("second write: %v", err)
		}
		got := LoadFile()
		if got.OAuth != nil {
			t.Errorf("expected OAuth cleared, got %+v", got.OAuth)
		}
	})
}

func TestReadMissingFile(t *testing.T) {
	withConfigDir(t, func(dir string) {
		got := LoadFile()
		if got.APIKey != "" || got.Region != "" {
			t.Errorf("expected zero File for missing file, got %+v", got)
		}
	})
}

func TestReadCorruptFile(t *testing.T) {
	withConfigDir(t, func(dir string) {
		_ = os.WriteFile(filepath.Join(dir, "config.json"), []byte("{not json"), 0o600)
		warning := captureStderr(t, func() {
			got := LoadFile()
			if got.APIKey != "" {
				t.Errorf("expected zero File for corrupt file, got %+v", got)
			}
		})
		if !strings.Contains(warning, "Warning") {
			t.Errorf("missing warning to stderr, got %q", warning)
		}
	})
}

func TestResolveDefaultsToGlobal(t *testing.T) {
	withConfigDir(t, func(dir string) {
		cfg, err := Resolve(Flags{})
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if cfg.Region != RegionGlobal {
			t.Errorf("Region default: got %q, want global", cfg.Region)
		}
		if cfg.BaseURL != RegionHosts(RegionGlobal).API {
			t.Errorf("BaseURL default: got %q, want %q",
				cfg.BaseURL, RegionHosts(RegionGlobal).API)
		}
		if cfg.Timeout != 300 {
			t.Errorf("Timeout default: got %d, want 300", cfg.Timeout)
		}
		// Output is intentionally left empty when no flag/env/file
		// sets it — callers (output.Detect) decide text vs json from
		// the flag value and TTY state.
		if cfg.Output != "" {
			t.Errorf("Output default: got %q, want \"\"", cfg.Output)
		}
	})
}

func TestResolveExplicitRegionValidates(t *testing.T) {
	withConfigDir(t, func(dir string) {
		_, err := Resolve(Flags{Region: string(Region("xx"))})
		if err == nil {
			t.Fatal("expected invalid region error")
		}
	})
}

func TestResolveReadsFileRegion(t *testing.T) {
	withConfigDir(t, func(dir string) {
		_ = WriteFile(File{Region: RegionCN, Output: "json", Timeout: 99})
		cfg, err := Resolve(Flags{})
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if cfg.Region != RegionCN {
			t.Errorf("Region: %q", cfg.Region)
		}
		if cfg.BaseURL != RegionHosts(RegionCN).API {
			t.Errorf("BaseURL: %q", cfg.BaseURL)
		}
		if cfg.Output != "json" {
			t.Errorf("Output: %q", cfg.Output)
		}
		if cfg.Timeout != 99 {
			t.Errorf("Timeout: %d", cfg.Timeout)
		}
	})
}

func TestResolveBaseURLPrecedence(t *testing.T) {
	withConfigDir(t, func(dir string) {
		// file.base_url < flag --base-url
		_ = WriteFile(File{BaseURL: "https://file.example.com"})
		cfg, err := Resolve(Flags{BaseURL: "https://flag.example.com"})
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if cfg.BaseURL != "https://flag.example.com" {
			t.Errorf("BaseURL precedence: %q", cfg.BaseURL)
		}
	})
}

func TestResolveEnvOverrides(t *testing.T) {
	withConfigDir(t, func(dir string) {
		// file value present; env should override.
		_ = WriteFile(File{Region: RegionCN})
		t.Setenv("MINIMAX_REGION", string(RegionGlobal))
		cfg, err := Resolve(Flags{})
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if cfg.Region != RegionGlobal {
			t.Errorf("Region: %q", cfg.Region)
		}
	})
}

func TestResolveFlagOverridesEnvAndFile(t *testing.T) {
	withConfigDir(t, func(dir string) {
		_ = WriteFile(File{Region: RegionGlobal})
		t.Setenv("MINIMAX_REGION", string(RegionGlobal))
		cfg, err := Resolve(Flags{Region: string(RegionCN)})
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if cfg.Region != RegionCN {
			t.Errorf("Region: %q", cfg.Region)
		}
	})
}

func TestResolveEnvAPIKeyAdoptedWhenFlagAbsent(t *testing.T) {
	withConfigDir(t, func(dir string) {
		t.Setenv("MINIMAX_API_KEY", "sk-env-key")
		cfg, err := Resolve(Flags{})
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if cfg.APIKey != "sk-env-key" {
			t.Errorf("APIKey: %q", cfg.APIKey)
		}
		// Effective token should also surface it.
		if got := cfg.EffectiveToken(); got != "sk-env-key" {
			t.Errorf("EffectiveToken: %q", got)
		}
	})
}

func TestCredentialTokenPriority(t *testing.T) {
	withConfigDir(t, func(dir string) {
		// file has api_key + oauth; flag api-key wins.
		_ = WriteFile(File{
			APIKey: "sk-file",
			OAuth: &OAuthCredentials{
				AccessToken:  "oauth-token",
				RefreshToken: "rt",
				ExpiresAt:    "2099-01-01T00:00:00Z",
			},
		})
		cfg, err := Resolve(Flags{APIKey: "sk-flag"})
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		token, source, err := cfg.CredentialToken()
		if err != nil {
			t.Fatalf("CredentialToken: %v", err)
		}
		if token != "sk-flag" || source != "flag" {
			t.Errorf("flag should win, got token=%q source=%q", token, source)
		}
	})
}

func TestCredentialTokenOAuthOverFileAPIKey(t *testing.T) {
	withConfigDir(t, func(dir string) {
		_ = WriteFile(File{
			APIKey: "sk-file",
			OAuth: &OAuthCredentials{
				AccessToken:  "oauth-token",
				RefreshToken: "rt",
				ExpiresAt:    "2099-01-01T00:00:00Z",
			},
		})
		cfg, err := Resolve(Flags{})
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		token, source, err := cfg.CredentialToken()
		if err != nil {
			t.Fatalf("CredentialToken: %v", err)
		}
		if token != "oauth-token" || source != "oauth" {
			t.Errorf("oauth should beat file api-key, got token=%q source=%q", token, source)
		}
	})
}

func TestCredentialTokenRequiresSomething(t *testing.T) {
	withConfigDir(t, func(dir string) {
		cfg, err := Resolve(Flags{})
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if cfg.HasCredential() {
			t.Fatalf("HasCredential should be false")
		}
		if _, _, err := cfg.CredentialToken(); err == nil {
			t.Errorf("expected error from empty config")
		}
	})
}

func TestIsSecretKey(t *testing.T) {
	cases := []struct {
		key  string
		want bool
	}{
		{"sk-cp-abc", false},
		{"sk-api-abc", true},
		{"", false},
	}
	for _, c := range cases {
		if got := IsSecretKey(c.key); got != c.want {
			t.Errorf("IsSecretKey(%q) = %v, want %v", c.key, got, c.want)
		}
	}
}

func TestMaskToken(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", "<empty>"},
		{"short", "<invalid>"},
		{"abcdefghijkl", "abcd…ijkl"},
		{"sk-cp-verylongtoken", "sk-c…oken"},
	}
	for _, c := range cases {
		if got := MaskToken(c.in); got != c.want {
			t.Errorf("MaskToken(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
