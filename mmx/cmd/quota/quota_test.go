package quota

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/internal/config"
)

func TestRunShowWithoutCredentials(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)

	// Without --api-key and an empty config.json, runShow should fail
	// with a friendly auth error. Mirrors upstream behavior.
	stdoutOrig, stderrOrig := os.Stdout, os.Stderr
	defer func() { os.Stdout = stdoutOrig; os.Stderr = stderrOrig }()
	stdoutR, stdoutW, _ := os.Pipe()
	stderrR, stderrW, _ := os.Pipe()
	os.Stdout = stdoutW
	os.Stderr = stderrW

	cmd := &cobra.Command{Use: "show"}
	err := runShow(t.Context(), cmd)
	stdoutW.Close()
	stderrW.Close()
	if err == nil {
		t.Fatal("expected error when no credentials are configured")
	}
	if !strings.Contains(err.Error(), "credentials") {
		t.Errorf("unexpected error: %v", err)
	}
	out := readAll(stdoutR) + readAll(stderrR)
	if !strings.Contains(out, "credentials") {
		// Stderr printouts from cmds may surface this; not strictly required.
		t.Logf("output was: %q", out)
	}
}

func TestResolveFlagsClampsBaseURL(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)

	// Reading flags from a cobra command with no persistent flags yields
	// the on-disk defaults.
	if err := config.WriteFile(config.File{Region: config.RegionCN}); err != nil {
		t.Fatal(err)
	}
	resolved, err := resolveRunConfig(&cobra.Command{Use: "show"})
	if err != nil {
		t.Fatalf("resolveRunConfig: %v", err)
	}
	if resolved.Region != config.RegionCN {
		t.Errorf("Region: %q", resolved.Region)
	}
	if resolved.BaseURL != config.RegionHosts(config.RegionCN).API {
		t.Errorf("BaseURL: %q", resolved.BaseURL)
	}
}

func readAll(r io.Reader) string {
	buf := make([]byte, 8192)
	n, err := r.Read(buf)
	if err != nil && err.Error() != "EOF" {
		return ""
	}
	return string(buf[:n])
}
