package auth

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/internal/config"
	"github.com/btwiuse/mmx/mmx/internal/errs"
)

// runStatusPure is the pure-data variant of runStatus: it reads config and
// returns the report so tests can assert on it without invoking cobra. It
// matches the behavior of buildStatusReport + the JSON rendering.
func runStatusPure() statusReport {
	flags := config.Flags{Output: "json"}
	cfg, err := config.Resolve(flags)
	if err != nil || cfg == nil {
		return statusReport{}
	}
	return buildStatusReport(cfg)
}

func TestStatusEmpty(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)

	report := runStatusPure()
	if report.Method != "none" {
		t.Errorf("Method: got %q want none", report.Method)
	}
	if report.Source != "missing" {
		t.Errorf("Source: got %q want missing", report.Source)
	}
}

func TestStatusAPIKey(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)

	if err := config.WriteFile(config.File{
		APIKey: "sk-cp-thisisalongtoken",
		Region: config.RegionGlobal,
	}); err != nil {
		t.Fatal(err)
	}

	report := runStatusPure()
	if report.Method != "api-key" {
		t.Errorf("Method: got %q want api-key", report.Method)
	}
	if report.Source != "config.json" {
		t.Errorf("Source: %q", report.Source)
	}
	if !strings.HasPrefix(report.Key, "sk-c") {
		t.Errorf("Key mask: %q", report.Key)
	}
	if report.Region != config.RegionGlobal {
		t.Errorf("Region: %q", report.Region)
	}
}

func TestStatusOAuth(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)

	if err := config.WriteFile(config.File{
		Region: config.RegionCN,
		OAuth: &config.OAuthCredentials{
			AccessToken:  "oauth-access-token-very-long-yes",
			RefreshToken: "rt",
			ExpiresAt:    "2099-01-01T00:00:00Z",
			Region:       config.RegionCN,
			Account:      "user@example.com",
			ResourceURL:  "https://api.minimaxi.com",
		},
	}); err != nil {
		t.Fatal(err)
	}

	report := runStatusPure()
	if report.Method != "oauth" {
		t.Errorf("Method: %q", report.Method)
	}
	if report.OAuth == nil {
		t.Fatal("OAuth section should be populated")
	}
	if report.OAuth.Account != "user@example.com" {
		t.Errorf("OAuth.Account: %q", report.OAuth.Account)
	}
	if report.OAuth.ResourceURL != "https://api.minimaxi.com" {
		t.Errorf("OAuth.ResourceURL: %q", report.OAuth.ResourceURL)
	}
}

func TestStatusJSONRenders(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	if err := config.WriteFile(config.File{
		APIKey: "sk-cp-thisisalongtoken",
		Region: config.RegionCN,
	}); err != nil {
		t.Fatal(err)
	}
	// Redirect stdout to a buffer, run the JSON branch, restore.
	orig := os.Stdout
	defer func() { os.Stdout = orig }()
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Drive buildStatusReport + JSON encoding via the JSON branch.
	report := runStatusPure()
	if err := json.NewEncoder(w).Encode(report); err != nil {
		w.Close()
		t.Fatal(err)
	}
	w.Close()
	out := readAll(t, r)
	if !strings.Contains(out, `"method":"api-key"`) {
		t.Errorf("JSON missing method, got: %s", out)
	}
	if !strings.Contains(out, `"source":"config.json"`) {
		t.Errorf("JSON missing source, got: %s", out)
	}
}

func readAll(t *testing.T, r *os.File) string {
	t.Helper()
	buf := make([]byte, 8192)
	n, err := r.Read(buf)
	if err != nil && err.Error() != "EOF" {
		t.Fatal(err)
	}
	return string(buf[:n])
}

func TestStatusRunRendersText(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	if err := config.WriteFile(config.File{
		APIKey: "sk-cp-thisisalongtoken",
		Region: config.RegionGlobal,
	}); err != nil {
		t.Fatal(err)
	}

	// Replace stdout/stderr with pipes, exercise runStatus, and check
	// that the rendered output contains the expected lines.
	stdoutOrig, stderrOrig := os.Stdout, os.Stderr
	defer func() { os.Stdout = stdoutOrig; os.Stderr = stderrOrig }()
	r1, w1, _ := os.Pipe()
	r2, w2, _ := os.Pipe()
	os.Stdout = w1
	os.Stderr = w2

	cmd := &cobra.Command{Use: "status"}
	err := runStatus(cmd)
	w1.Close()
	w2.Close()
	if err != nil {
		t.Fatalf("runStatus: %v", err)
	}
	out := readAll(t, r1) + readAll(t, r2)
	if !strings.Contains(out, "Method:") || !strings.Contains(out, "api-key") {
		t.Errorf("rendered output missing expected text:\n%s", out)
	}
}

func TestLogoutClearsCredentials(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	if err := config.WriteFile(config.File{
		APIKey: "sk-cp-thisisalongtoken",
		Region: config.RegionGlobal,
	}); err != nil {
		t.Fatal(err)
	}
	if err := runLogout(); err != nil {
		t.Fatal(err)
	}
	got := config.LoadFile()
	if got.APIKey != "" {
		t.Errorf("APIKey should be cleared: %q", got.APIKey)
	}
	if got.Region != config.RegionGlobal {
		t.Errorf("Region should be untouched: %q", got.Region)
	}
}

// TestStatusExitsNonZeroWithoutCreds asserts the JS parity
// behaviour: `mmx auth status` exits errs.Auth (3) when no
// credentials are configured, even in text mode. JSON consumers
// see the upstream {error:{code,message,hint}} envelope.
func TestStatusExitsNonZeroWithoutCreds(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	cmd := &cobra.Command{Use: "status"}
	err := runStatus(cmd)
	if err == nil {
		t.Fatal("expected non-nil error when no credentials configured")
	}
	ce, ok := err.(*errs.CLIError)
	if !ok {
		t.Fatalf("expected *errs.CLIError, got %T: %v", err, err)
	}
	if ce.Exit != errs.Auth {
		t.Errorf("Exit = %d, want errs.Auth(3)", ce.Exit)
	}
}
