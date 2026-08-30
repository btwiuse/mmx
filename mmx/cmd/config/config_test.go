package config

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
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

func TestExportSchemaSkipsSensitiveResources(t *testing.T) {
	// When no --command is given, mmx-cli filters out auth, config,
	// and update commands — they're not safe to expose to a
	// tool-calling agent. The filter lives in runExportSchema via
	// collectSchema; here we exercise it via a stub root so the
	// cobra-walking path runs end-to-end.
	schemas := runExportSchemaCollect(t)
	seen := map[string]bool{}
	for _, s := range schemas {
		seen[s.Name] = true
	}
	for _, banned := range []string{
		"mmx_auth_login", "mmx_auth_logout", "mmx_auth_refresh", "mmx_auth_status",
		"mmx_config_show", "mmx_config_set", "mmx_config_export-schema", "mmx_update",
	} {
		if seen[banned] {
			t.Errorf("export-schema includes %q but upstream filters it out by default", banned)
		}
	}
}

func TestExportSchemaNamesAreMmxPrefixed(t *testing.T) {
	schemas := runExportSchemaCollect(t)
	if len(schemas) == 0 {
		t.Fatal("no schemas returned")
	}
	for _, s := range schemas {
		if !strings.HasPrefix(s.Name, "mmx_") {
			t.Errorf("schema name %q missing mmx_ prefix", s.Name)
		}
	}
}

func TestExportSchemaHasInputSchema(t *testing.T) {
	schemas := runExportSchemaCollect(t)
	for _, s := range schemas {
		if s.InputSchema.Type != "object" {
			t.Errorf("%s: input_schema.type = %q, want object", s.Name, s.InputSchema.Type)
		}
		if s.InputSchema.Properties == nil {
			t.Errorf("%s: input_schema.properties is nil", s.Name)
		}
	}
}

// runExportSchemaCollect runs the live runExportSchema against a
// minimal cobra root that mirrors the shape of the real mmx tree.
// We attach a few placeholder subcommands so the cobra-walking path
// has something to enumerate; the assertions don't depend on the
// specific commands, just on the format.
func runExportSchemaCollect(t *testing.T) []exportSchemaFn {
	t.Helper()
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)

	root := &cobra.Command{Use: "mmx"}
	root.PersistentFlags().String("output", "", "")
	root.PersistentFlags().Bool("quiet", false, "")

	// A "tool" subcommand with --quiet and --output mirrors what the
	// real commands look like; it lets the walker find at least one
	// leaf.
	tool := &cobra.Command{
		Use:   "tool",
		Short: "A sample tool",
		RunE: func(cmd *cobra.Command, args []string) error { return nil },
	}
	tool.Flags().String("prompt", "", "Prompt text")
	tool.Flags().Bool("dry-run", false, "Dry run")
	root.AddCommand(tool)

	// An auth-shaped resource that should be filtered out (since its
	// parent name matches a banned resource).
	auth := &cobra.Command{Use: "auth", Short: "auth"}
	auth.AddCommand(&cobra.Command{
		Use:   "login",
		Short: "login",
		RunE:  func(cmd *cobra.Command, args []string) error { return nil },
	})
	root.AddCommand(auth)

	sub := newExportSchemaCmd()
	root.AddCommand(sub)

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	origStdout := os.Stdout
	os.Stdout = w
	t.Cleanup(func() { os.Stdout = origStdout })

	done := make(chan struct{})
	var buf bytes.Buffer
	go func() {
		_, _ = io.Copy(&buf, r)
		close(done)
	}()

	if err := sub.ParseFlags([]string{"--quiet"}); err != nil {
		w.Close()
		<-done
		t.Fatalf("parse: %v", err)
	}
	if err := runExportSchema(sub); err != nil {
		w.Close()
		<-done
		t.Fatalf("export-schema: %v", err)
	}
	w.Close()
	<-done

	var out []exportSchemaFn
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v\n%s", err, buf.String())
	}
	return out
}
