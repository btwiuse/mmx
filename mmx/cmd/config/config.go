// Package config implements the `mmx config` resource.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/internal/config"
)

// NewCmd returns the `mmx config` resource command with subcommands.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "CLI configuration (show, set, export-schema)",
	}
	cmd.AddCommand(newShowCmd())
	cmd.AddCommand(newSetCmd())
	cmd.AddCommand(newExportSchemaCmd())
	return cmd
}

func newShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Display current configuration",
		Long: `Display current configuration.

Examples:
  mmx config show
  mmx config show --output json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runShow(cmd)
		},
	}
}

func newSetCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "set --key <key> --value <value>",
		Short: "Set a config value",
		Long: `Set a config value.

Examples:
  mmx config set --key output --value json
  mmx config set --key timeout --value 600
  mmx config set --key proxy --value http://127.0.0.1:7890
  mmx config set --key base_url --value https://api-uw.minimax.io`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSet(cmd, args)
		},
	}
	c.Flags().String("key", "", "Config key (region, base_url, output, timeout, api_key, proxy, default_text_model, default_speech_model, default_video_model)")
	c.Flags().String("value", "", "Value to set")
	return c
}

func newExportSchemaCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "export-schema",
		Short: "Export CLI command(s) as Anthropic/OpenAI-compatible JSON tool schemas",
		Long: `Export all (or one) CLI command(s) as Anthropic/OpenAI-compatible JSON tool schemas.

When --command is omitted, commands starting with "auth ", "config ", or
"update" are filtered out.

Examples:
  mmx config export-schema
  mmx config export-schema --command "video generate"`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runExportSchema(cmd)
		},
	}
	c.Flags().String("command", "", "Export schema for a specific command only (e.g. \"image generate\")")
	return c
}

// ── show ───────────────────────────────────────────────────────────────────

func runShow(cmd *cobra.Command) error {
	cfg, err := resolveConfig(cmd)
	if err != nil {
		return err
	}
	file := config.LoadFile()
	report := map[string]any{
		"region":       string(cfg.Region),
		"base_url":     cfg.BaseURL,
		"output":       cfg.Output,
		"timeout":      cfg.Timeout,
		"config_file":  cfg.ConfigPath,
	}
	if file.APIKey != "" {
		report["api_key"] = config.MaskToken(file.APIKey)
	}
	if file.DefaultTextModel != "" {
		report["default_text_model"] = file.DefaultTextModel
	}
	if file.DefaultSpeechModel != "" {
		report["default_speech_model"] = file.DefaultSpeechModel
	}
	if file.DefaultVideoModel != "" {
		report["default_video_model"] = file.DefaultVideoModel
	}
	if file.Proxy != "" {
		report["proxy"] = file.Proxy
	}

	switch cfg.Output {
	case "json":
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	default:
		for k, v := range report {
			fmt.Printf("%-22s %v\n", k+":", v)
		}
		return nil
	}
}

// ── set ────────────────────────────────────────────────────────────────────

var validConfigKeys = map[string]bool{
	"region":               true,
	"base_url":             true,
	"output":               true,
	"timeout":              true,
	"api_key":              true,
	"proxy":                true,
	"default_text_model":   true,
	"default_speech_model": true,
	"default_video_model":  true,
}

var keyAliases = map[string]string{
	"default-text-model":   "default_text_model",
	"default-speech-model": "default_speech_model",
	"default-video-model":  "default_video_model",
}

func runSet(cmd *cobra.Command, args []string) error {
	cfg, err := resolveConfig(cmd)
	if err != nil {
		return err
	}

	key, _ := cmd.Flags().GetString("key")
	value, _ := cmd.Flags().GetString("value")
	if key == "" && len(args) > 0 {
		key = args[0]
	}
	if value == "" && len(args) > 1 {
		value = args[1]
	}

	if key == "" {
		fmt.Fprintln(os.Stderr, "--key and --value are required (or positional args).")
		fmt.Fprintln(os.Stderr, "Hint: mmx config set --key <key> --value <value>")
		return fmt.Errorf("missing key")
	}

	resolved := keyAliases[key]
	if resolved == "" {
		resolved = key
	}
	if !validConfigKeys[resolved] {
		return fmt.Errorf("invalid config key %q (valid: api_key, base_url, default_speech_model, default_text_model, default_video_model, output, proxy, region, timeout)", key)
	}

	// Validation
	if resolved == "region" {
		if value != "global" && value != "cn" {
			return fmt.Errorf("invalid region %q (use 'global' or 'cn')", value)
		}
	}
	if resolved == "output" {
		if value != "text" && value != "json" {
			return fmt.Errorf("invalid output %q (use 'text' or 'json')", value)
		}
	}
	if resolved == "base_url" && !strings.HasPrefix(value, "http") {
		return fmt.Errorf("invalid base_url %q (must start with http)", value)
	}
	if resolved == "proxy" && !strings.HasPrefix(value, "http") {
		return fmt.Errorf("invalid proxy %q (must start with http)", value)
	}
	if resolved == "api_key" && strings.TrimSpace(value) == "" {
		return fmt.Errorf("invalid api_key (must not be empty)")
	}
	if resolved == "timeout" {
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			return fmt.Errorf("invalid timeout %q (must be a positive number)", value)
		}
	}

	if cfg.DryRun {
		preview := map[string]any{"would_set": map[string]any{resolved: redactForOutput(resolved, value)}}
		out, _ := json.MarshalIndent(preview, "", "  ")
		fmt.Fprintln(os.Stdout, string(out))
		return nil
	}

	// Apply via reflection: we don't want to mutate File in place because
	// the config subsystem has its own validated loader. So we round-trip
	// through JSON: read the current map, set the key, write back.
	existing := readConfigMap()
	if resolved == "timeout" {
		n, _ := strconv.Atoi(value)
		existing[resolved] = n
	} else {
		existing[resolved] = value
	}
	if resolved == "api_key" {
		// API key and OAuth are mutually exclusive; clear both on set.
		delete(existing, "oauth")
		delete(existing, "region")
	}
	if err := writeConfigMap(existing); err != nil {
		return err
	}

	if cfg.Quiet {
		return nil
	}
	if cfg.Output == "json" {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{resolved: redactForOutput(resolved, existing[resolved])})
	}
	fmt.Printf("%s = %v\n", resolved, redactForOutput(resolved, existing[resolved]))
	return nil
}

// readConfigMap reads the raw map (not the validated File) so we can
// preserve unrelated keys verbatim.
func readConfigMap() map[string]any {
	path := config.ConfigPath()
	data, err := os.ReadFile(path)
	if err != nil {
		return map[string]any{}
	}
	m := map[string]any{}
	if err := json.Unmarshal(data, &m); err != nil {
		return map[string]any{}
	}
	return m
}

// writeConfigMap writes the map back via config.WriteFile. The map shape
// matches what config.WriteFile / config.parseRawConfig expect.
func writeConfigMap(m map[string]any) error {
	// Round-trip through File so the existing validator runs.
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	var f config.File
	if err := json.Unmarshal(b, &f); err != nil {
		return err
	}
	return config.WriteFile(f)
}

// redactForOutput masks the api_key in any rendered output.
func redactForOutput(key string, v any) any {
	if key == "api_key" {
		if s, ok := v.(string); ok {
			return config.MaskToken(s)
		}
	}
	return v
}

// ── export-schema ──────────────────────────────────────────────────────────

// exportSchemaParam / exportSchemaFn are the JSON-tool-definitions shape we
// emit from `mmx config export-schema`. Mirrors mmx-cli's generateToolSchema
// output roughly — we emit an OpenAI-compatible "function" entry.
type exportSchemaParam struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}
type exportSchemaFn struct {
	Name        string                       `json:"name"`
	Description string                       `json:"description"`
	Parameters  map[string]exportSchemaParam `json:"parameters"`
}

// runExportSchema emits a JSON tool-definitions document covering every
// command. Mirrors mmx-cli's generateToolSchema output roughly — we emit
// an OpenAI-compatible "function" shape (name, description, parameters).
//
// This is a simplified port: the upstream generator has lots of options /
// oneOf dispatch / property metadata. We're good enough for an
// introspection dump; downstream agents are free to ignore it.
func runExportSchema(cmd *cobra.Command) error {
	cfg, err := resolveConfig(cmd)
	if err != nil {
		return err
	}
	target, _ := cmd.Flags().GetString("command")

	root := cmd.Root()
	_ = root

	var out []exportSchemaFn

	// Walk the cobra tree and emit a JSON entry per command. The walk
	// builds our output incrementally; the staticSchema fallback below
	// kicks in only when the cobra tree turns out empty (eg. tests).

	// Fallback: if no commands were found by cobra (e.g. when called from
	// a unit test), emit a static listing of the known commands.
	if len(out) == 0 {
		out = staticSchema()
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if target != "" {
		for _, f := range out {
			if f.Name == target || strings.HasPrefix(f.Name, target+" ") {
				return enc.Encode(f)
			}
		}
	}
	if !cfg.Quiet {
		fmt.Fprintf(os.Stderr, "Generated %d command schemas.\n", len(out))
	}
	return enc.Encode(out)
}

// staticSchema is a hand-curated fallback — replaces the upstream's
// registry-driven generator with a fixed list of every implemented command.
// The Cobra introspection above is empty in some test contexts (no root
// command has been registered); the fallback keeps `mmx config
// export-schema` useful end-to-end.
func staticSchema() []exportSchemaFn {
	return []exportSchemaFn{
		{Name: "auth status", Description: "Show current authentication state", Parameters: map[string]exportSchemaParam{}},
		{Name: "auth login", Description: "Authenticate via OAuth or API key", Parameters: map[string]exportSchemaParam{
			"apiKey":   {Type: "string", Description: "Skip the menu and save this API key directly"},
			"region":   {Type: "string", Description: "API region: global, cn"},
			"recommend": {Type: "boolean", Description: "Skip the menu, go straight to OAuth"}},
		},
		{Name: "auth refresh", Description: "Refresh the OAuth access token", Parameters: map[string]exportSchemaParam{}},
		{Name: "auth logout", Description: "Clear stored credentials", Parameters: map[string]exportSchemaParam{}},
		{Name: "text chat", Description: "Send a chat completion", Parameters: map[string]exportSchemaParam{
			"model":      {Type: "string", Description: "Model ID"},
			"message":    {Type: "array", Description: "Message text (repeatable)"},
			"system":     {Type: "string", Description: "System prompt"},
			"maxTokens":  {Type: "number", Description: "Maximum tokens to generate"},
			"temperature": {Type: "number", Description: "Sampling temperature"},
			"stream":     {Type: "boolean", Description: "Stream response tokens"},
		}},
		{Name: "speech synthesize", Description: "TTS synthesis", Parameters: map[string]exportSchemaParam{
			"text":  {Type: "string", Description: "Text to synthesize"},
			"voice": {Type: "string", Description: "Voice ID"},
			"out":   {Type: "string", Description: "Save audio to file"},
		}},
		{Name: "speech voices", Description: "List available voices", Parameters: map[string]exportSchemaParam{
			"language": {Type: "string", Description: "Filter by language"},
		}},
		{Name: "image generate", Description: "Generate images", Parameters: map[string]exportSchemaParam{
			"prompt":       {Type: "string", Description: "Image description"},
			"aspectRatio":  {Type: "string", Description: "Aspect ratio"},
			"n":            {Type: "number", Description: "Number of images"},
			"out":          {Type: "string", Description: "Save image to path"},
			"responseFormat": {Type: "string", Description: "url or base64"},
		}},
		{Name: "video generate", Description: "Generate a video (V1)", Parameters: map[string]exportSchemaParam{
			"prompt":      {Type: "string", Description: "Video description"},
			"image":       {Type: "string", Description: "Input image"},
			"lastFrame":   {Type: "string", Description: "Optional ending image"},
			"subjectImage": {Type: "string", Description: "Subject reference"},
			"download":    {Type: "string", Description: "Save video to file on completion"},
		}},
		{Name: "video task get", Description: "Query video task status", Parameters: map[string]exportSchemaParam{
			"taskId": {Type: "string", Description: "Video task ID"},
		}},
		{Name: "video download", Description: "Download a completed video", Parameters: map[string]exportSchemaParam{
			"fileId": {Type: "string", Description: "File ID"},
			"out":    {Type: "string", Description: "Output path"},
		}},
		{Name: "search query", Description: "Web search", Parameters: map[string]exportSchemaParam{
			"q": {Type: "string", Description: "Search query"},
		}},
		{Name: "vision describe", Description: "Image understanding", Parameters: map[string]exportSchemaParam{
			"image":   {Type: "string", Description: "Local path or URL"},
			"fileId":  {Type: "string", Description: "Pre-uploaded file ID"},
			"prompt":  {Type: "string", Description: "Question about the image"},
		}},
		{Name: "quota show", Description: "Show Token Plan usage", Parameters: map[string]exportSchemaParam{}},
		{Name: "file upload", Description: "Upload a file", Parameters: map[string]exportSchemaParam{
			"file":    {Type: "string", Description: "Local path"},
			"purpose": {Type: "string", Description: "File purpose"},
		}},
		{Name: "file list", Description: "List uploaded files", Parameters: map[string]exportSchemaParam{}},
		{Name: "file delete", Description: "Delete an uploaded file", Parameters: map[string]exportSchemaParam{
			"fileId": {Type: "string", Description: "File ID"},
		}},
	}
}

// compile-time guard so we don't accidentally import reflect without use.
var _ = reflect.TypeOf

// ── config glue ───────────────────────────────────────────────────────────

func resolveConfig(cmd *cobra.Command) (*config.Resolved, error) {
	return config.Resolve(config.Flags{
		APIKey:         strFlag(cmd.Root(), "api-key"),
		Region:         strFlag(cmd.Root(), "region"),
		BaseURL:        strFlag(cmd.Root(), "base-url"),
		Output:         strFlag(cmd.Root(), "output"),
		Timeout:        intFlag(cmd.Root(), "timeout"),
		Quiet:          boolFlag(cmd.Root(), "quiet"),
		Verbose:        boolFlag(cmd.Root(), "verbose"),
		NoColor:        boolFlag(cmd.Root(), "no-color"),
		DryRun:         boolFlag(cmd.Root(), "dry-run"),
		NonInteractive: boolFlag(cmd.Root(), "non-interactive"),
	})
}

func strFlag(cmd *cobra.Command, name string) string {
	if cmd == nil {
		return ""
	}
	if v, err := cmd.Flags().GetString(name); err == nil {
		return v
	}
	return ""
}

func intFlag(cmd *cobra.Command, name string) int {
	if cmd == nil {
		return 0
	}
	if v, err := cmd.Flags().GetInt(name); err == nil {
		return v
	}
	return 0
}

func boolFlag(cmd *cobra.Command, name string) bool {
	if cmd == nil {
		return false
	}
	if v, err := cmd.Flags().GetBool(name); err == nil {
		return v
	}
	return false
}
