package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunSetRequiresKey(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	cmd := newSetCmd()
	if err := runSet(cmd, nil); err == nil {
		t.Error("expected error for missing --key")
	}
}

func TestRunSetRejectsInvalidKey(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	cmd := newSetCmd()
	_ = cmd.Flags().Set("key", "bogus")
	_ = cmd.Flags().Set("value", "x")
	if err := runSet(cmd, nil); err == nil {
		t.Error("expected error for unknown key")
	}
}

func TestRunSetValidatesRegion(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	cmd := newSetCmd()
	_ = cmd.Flags().Set("key", "region")
	_ = cmd.Flags().Set("value", "us-east")
	if err := runSet(cmd, nil); err == nil {
		t.Error("expected error for invalid region")
	}
}

func TestRunSetValidatesOutput(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	cmd := newSetCmd()
	_ = cmd.Flags().Set("key", "output")
	_ = cmd.Flags().Set("value", "yaml")
	if err := runSet(cmd, nil); err == nil {
		t.Error("expected error for invalid output")
	}
}

func TestRunSetHappyPathPersists(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	cmd := newSetCmd()
	_ = cmd.Flags().Set("key", "proxy")
	_ = cmd.Flags().Set("value", "http://127.0.0.1:7890")
	// resolveConfig needs api-key + region in env; for set we don't
	// require credentials, but the persistent-flag read happens anyway.
	_ = os.Setenv("MINIMAX_API_KEY", "sk-fake")
	t.Cleanup(func() { os.Unsetenv("MINIMAX_API_KEY") })

	if err := runSet(cmd, nil); err != nil {
		t.Fatalf("runSet: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(d, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "127.0.0.1:7890") {
		t.Errorf("proxy not persisted: %s", data)
	}
}

func TestRunShowWithEmptyConfig(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	cmd := newShowCmd()
	if err := runShow(cmd); err != nil {
		t.Fatalf("runShow: %v", err)
	}
}

func TestRedactForOutput(t *testing.T) {
	got := redactForOutput("api_key", "sk-cp-EXAMPLEEXAMPLEEXAMPLE")
	if got == "sk-cp-EXAMPLEEXAMPLEEXAMPLE" {
		t.Error("api_key should be masked")
	}
	got = redactForOutput("region", "global")
	if got != "global" {
		t.Errorf("non-secret keys should pass through: %v", got)
	}
}
