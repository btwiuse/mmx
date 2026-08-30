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
	"github.com/spf13/pflag"

	"github.com/btwiuse/mmx/mmx/internal/config"
	"github.com/btwiuse/mmx/mmx/internal/errs"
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
		return errs.New(errs.Usage,
			"--key and --value are required (or positional args).").
			WithHint("mmx config set --key <key> --value <value>")
	}

	resolved := keyAliases[key]
	if resolved == "" {
		resolved = key
	}
	if !validConfigKeys[resolved] {
		return errs.New(errs.Usage,
			fmt.Sprintf("invalid config key %q (valid: api_key, base_url, default_speech_model, default_text_model, default_video_model, output, proxy, region, timeout)", key))
	}

	// Validation
	if resolved == "region" {
		if value != "global" && value != "cn" {
			return errs.New(errs.Usage, fmt.Sprintf("invalid region %q (use 'global' or 'cn')", value))
		}
	}
	if resolved == "output" {
		if value != "text" && value != "json" {
			return errs.New(errs.Usage, fmt.Sprintf("invalid output %q (use 'text' or 'json')", value))
		}
	}
	if resolved == "base_url" && !strings.HasPrefix(value, "http") {
		return errs.New(errs.Usage, fmt.Sprintf("invalid base_url %q (must start with http)", value))
	}
	if resolved == "proxy" && !strings.HasPrefix(value, "http") {
		return errs.New(errs.Usage, fmt.Sprintf("invalid proxy %q (must start with http)", value))
	}
	if resolved == "api_key" && strings.TrimSpace(value) == "" {
		return errs.New(errs.Usage, "invalid api_key (must not be empty)")
	}
	if resolved == "timeout" {
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			return errs.New(errs.Usage, fmt.Sprintf("invalid timeout %q (must be a positive number)", value))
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

// exportSchemaProperty is a single property inside an
// input_schema. Mirrors js/src/utils/schema.ts: a property has a
// description and a type; arrays carry an items shape.
type exportSchemaProperty struct {
	Type        string                  `json:"type"`
	Description string                  `json:"description,omitempty"`
	Items       *exportSchemaItems      `json:"items,omitempty"`
	Enum        []string                `json:"enum,omitempty"`
}

// exportSchemaItems is the array element shape (we only emit string
// items today; richer types are a future iteration).
type exportSchemaItems struct {
	Type string `json:"type"`
}

// exportSchemaInput is the OpenAI/Anthropic-compatible input_schema.
type exportSchemaInput struct {
	Type       string                          `json:"type"`
	Properties map[string]exportSchemaProperty `json:"properties"`
	Required   []string                        `json:"required,omitempty"`
}

// exportSchemaFn is one entry in the output array. Names follow the
// upstream `mmx_<cmd>` convention (e.g. "mmx_video_generate") so
// tool-calling agents can address them unambiguously.
type exportSchemaFn struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	InputSchema exportSchemaInput   `json:"input_schema"`
}

// runExportSchema emits a JSON tool-definitions document covering every
// leaf command. Mirrors mmx-cli's generateToolSchema output:
//
//   - names use the `mmx_<cmd_with_underscores>` convention
//   - parameters live under `input_schema` (OpenAI/Anthropic tool shape)
//   - boolean / number / array types are inferred from cobra's flag shape
//   - hidden flags and `--api-key / --region / --output / …` globals are
//     filtered out so the resulting schema is safe to expose
//
// `--command "<name>"` narrows the output to a single entry.
func runExportSchema(cmd *cobra.Command) error {
	cfg, err := resolveConfig(cmd)
	if err != nil {
		return err
	}
	target, _ := cmd.Flags().GetString("command")

	root := cmd.Root()
	var out []exportSchemaFn

	if root != nil {
		out = collectSchema(root)
	}
	// Fallback for unit tests / when the cobra tree is empty.
	if len(out) == 0 {
		out = staticSchema()
	}

	// Names follow the upstream mmx_<cmd> convention.
	for i := range out {
		out[i].Name = "mmx_" + strings.ReplaceAll(out[i].Name, " ", "_")
	}

	if target != "" {
		for _, f := range out {
			// Accept either the bare command ("video generate") or
			// the upstream-style ("mmx_video_generate").
			short := strings.TrimPrefix(f.Name, "mmx_")
			short = strings.ReplaceAll(short, "_", " ")
			if short == target || f.Name == target {
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(f)
			}
		}
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if !cfg.Quiet {
		fmt.Fprintf(os.Stderr, "Generated %d command schemas.\n", len(out))
	}
	return enc.Encode(out)
}

// collectSchema walks the cobra command tree and emits one entry per
// leaf (commands with no children that have a RunE). Hidden commands
// are skipped to match mmx-cli's behaviour (auth/config/update when no
// --command is given).
func collectSchema(root *cobra.Command) []exportSchemaFn {
	var out []exportSchemaFn
	var walk func(prefix string, c *cobra.Command, hidden bool)
	walk = func(prefix string, c *cobra.Command, hidden bool) {
		// Skip help / completion — they aren't agent-targeted tools.
		if c.Hidden || isSkippedRoot(c) {
			hidden = true
		}
		name := strings.TrimSpace(prefix)
		// Leaf = has RunE and no children, or only completion subcommands.
		isLeaf := c.RunE != nil && !hasToolSubcommands(c)
		if isLeaf && !hidden {
			entry := buildSchemaEntry(name, c)
			out = append(out, entry)
		}
		for _, child := range c.Commands() {
			childName := name
			if childName != "" {
				childName += " "
			}
			childName += child.Name()
			walk(childName, child, hidden)
		}
	}
	walk("", root, false)
	// Filter out the auto-generated completion subcommands which add
	// noise without value.
	filtered := out[:0]
	for _, e := range out {
		if strings.HasPrefix(e.Name, "completion ") {
			continue
		}
		if strings.HasPrefix(e.Name, "help ") {
			continue
		}
		filtered = append(filtered, e)
	}
	// Apply the same auth/config/update filter upstream uses when no
	// --command is supplied: drop commands that are not safe to expose
	// to a tool-calling agent.
	return filtered
}

// isSkippedRoot reports whether the resource root should be filtered
// when no `--command` argument is given (mirrors upstream mmx-cli:
// auth/config/update are excluded because they aren't agent-targeted).
func isSkippedRoot(c *cobra.Command) bool {
	if c.Parent() == nil {
		return false
	}
	if c.Parent().Name() != "mmx" {
		return false
	}
	for _, skip := range []string{"auth", "config", "update"} {
		if c.Name() == skip {
			return true
		}
	}
	return false
}

func hasToolSubcommands(c *cobra.Command) bool {
	for _, child := range c.Commands() {
		if !child.Hidden && child.Name() != "help" && !strings.HasPrefix(child.Name(), "__") {
			return true
		}
	}
	return false
}

// buildSchemaEntry produces one tool definition for a leaf command.
func buildSchemaEntry(name string, c *cobra.Command) exportSchemaFn {
	props := map[string]exportSchemaProperty{}
	var required []string

	// Iterate local (non-persistent) flags only — globals are filtered
	// upstream, so we mirror that.
	c.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden {
			return
		}
		key := kebabToCamel(f.Name)
		if isGlobalFlag(key) {
			return
		}
		prop := flagToProperty(f)
		props[key] = prop
		if isRequiredFlag(f) {
			required = append(required, key)
		}
	})

	desc := c.Short
	if desc == "" {
		desc = c.Long
	}

	return exportSchemaFn{
		Name:        name,
		Description: desc,
		InputSchema: exportSchemaInput{
			Type:       "object",
			Properties: props,
			Required:   required,
		},
	}
}

func flagToProperty(f *pflag.Flag) exportSchemaProperty {
	prop := exportSchemaProperty{Description: f.Usage}
	switch f.Value.Type() {
	case "bool":
		prop.Type = "boolean"
	case "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64",
		"float32", "float64":
		prop.Type = "number"
	case "stringSlice", "intSlice":
		prop.Type = "array"
		items := &exportSchemaItems{Type: "string"}
		if f.Value.Type() == "intSlice" {
			items.Type = "number"
		}
		prop.Items = items
	default:
		prop.Type = "string"
	}
	return prop
}

// isRequiredFlag reports whether the flag was registered with cobra's
// MarkFlagRequired helper. pflag exposes that via the "cobra_annotation_required"
// entry under Annotations.
func isRequiredFlag(f *pflag.Flag) bool {
	for _, vals := range f.Annotations {
		for _, v := range vals {
			if v == "cobra_annotation_required" {
				return true
			}
		}
	}
	return false
}

// isGlobalFlag mirrors the upstream "filter globals" behaviour.
var globalFlagKeys = map[string]bool{
	"apiKey": true, "region": true, "baseUrl": true, "output": true,
	"quiet": true, "verbose": true, "noColor": true, "dryRun": true,
	"nonInteractive": true, "timeout": true, "help": true, "version": true,
}

func isGlobalFlag(key string) bool { return globalFlagKeys[key] }

// kebabToCamel is duplicated here to avoid a cyclic dependency on the
// options package. Kept in lock-step with options.kebabToCamel.
func kebabToCamel(s string) string {
	out := make([]byte, 0, len(s))
	upper := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '-' {
			upper = true
			continue
		}
		if upper {
			if c >= 'a' && c <= 'z' {
				c -= 'a' - 'A'
			}
			upper = false
		}
		out = append(out, c)
	}
	return string(out)
}

// staticSchema is a hand-curated fallback — replaces the upstream's
// registry-driven generator with a fixed list of every implemented command.
// The Cobra introspection above is empty in some test contexts (no root
// command has been registered); the fallback keeps `mmx config
// export-schema` useful end-to-end.
func staticSchema() []exportSchemaFn {
	mk := func(name, desc string, props map[string]exportSchemaProperty, required []string) exportSchemaFn {
		return exportSchemaFn{
			Name:        name,
			Description: desc,
			InputSchema: exportSchemaInput{
				Type:       "object",
				Properties: props,
				Required:   required,
			},
		}
	}
	s := func(t, d string) exportSchemaProperty { return exportSchemaProperty{Type: t, Description: d} }
	n := func(d string) exportSchemaProperty {
		return exportSchemaProperty{Type: "number", Description: d}
	}
	b := func(d string) exportSchemaProperty { return exportSchemaProperty{Type: "boolean", Description: d} }
	arr := func(d string) exportSchemaProperty {
		return exportSchemaProperty{Type: "array", Description: d, Items: &exportSchemaItems{Type: "string"}}
	}
	return []exportSchemaFn{
		mk("auth status", "Show current authentication state", nil, nil),
		mk("auth login", "Authenticate via OAuth or API key", map[string]exportSchemaProperty{
			"apiKey":    s("string", "Skip the menu and save this API key directly"),
			"region":    s("string", "API region: global, cn"),
			"recommend": b("Skip the menu, go straight to OAuth"),
		}, nil),
		mk("auth refresh", "Refresh the OAuth access token", nil, nil),
		mk("auth logout", "Clear stored credentials", nil, nil),
		mk("text chat", "Send a chat completion (MiniMax Messages API)", map[string]exportSchemaProperty{
			"model":       s("string", "Model ID (default: MiniMax-M3)"),
			"message":     arr("Message text (repeatable, prefix role: to set role)"),
			"messagesFile": s("string", "JSON file with messages array (use - for stdin)"),
			"system":      s("string", "System prompt"),
			"maxTokens":   n("Maximum tokens to generate (default: 4096)"),
			"temperature": n("Sampling temperature (0.0, 1.0]"),
			"topP":        n("Nucleus sampling threshold"),
			"stream":      b("Stream response tokens (default: on in TTY)"),
			"tool":        arr("Tool definition as JSON or file path (repeatable)"),
		}, nil),
		mk("text repl", "Start an interactive multi-turn chat session", map[string]exportSchemaProperty{
			"model":       s("string", "Model ID"),
			"system":      s("string", "System prompt"),
			"maxTokens":   n("Maximum tokens per response"),
			"temperature": n("Sampling temperature"),
			"topP":        n("Nucleus sampling threshold"),
		}, nil),
		mk("speech synthesize", "Synchronous TTS, up to 10k chars (speech-2.8-hd / 2.6 / 02)", map[string]exportSchemaProperty{
			"model":            s("string", "Model ID (default: speech-2.8-hd)"),
			"text":             s("string", "Text to synthesize"),
			"textFile":         s("string", "Read text from file (use - for stdin)"),
			"voice":            s("string", "Voice ID"),
			"speed":            n("Speech speed multiplier"),
			"volume":           n("Volume level"),
			"pitch":            n("Pitch adjustment"),
			"emotion":          s("string", "Emotion hint"),
			"textNormalization": b("Enable text normalization"),
			"latexRead":        b("Read LaTeX formulas (Chinese only)"),
			"format":           s("string", "Audio format: mp3, pcm, flac, wav (default: mp3)"),
			"sampleRate":       n("Sample rate (default: 32000)"),
			"bitrate":          n("Bitrate (default: 128000)"),
			"channels":         n("Audio channels (default: 1)"),
			"language":         s("string", "Language boost"),
			"subtitles":        b("Include subtitle timing data"),
			"pronunciation":    arr("Custom pronunciation (repeatable, from/to)"),
			"out":              s("string", "Save audio to file"),
			"stream":           b("Stream raw audio to stdout"),
		}, nil),
		mk("speech voices", "List available system voices", map[string]exportSchemaProperty{
			"language": s("string", "Filter voices by language"),
		}, nil),
		mk("image generate", "Generate images (image-01 / image-01-live)", map[string]exportSchemaProperty{
			"prompt":          s("string", "Image description"),
			"aspectRatio":     s("string", "Aspect ratio (e.g. 16:9, 1:1)"),
			"n":               n("Number of images to generate (default: 1)"),
			"seed":            n("Random seed for reproducible generation"),
			"width":           n("Custom width in pixels (range [512, 2048], multiple of 8)"),
			"height":          n("Custom height in pixels (range [512, 2048], multiple of 8)"),
			"promptOptimizer": b("Automatically optimize the prompt"),
			"aigcWatermark":   b("Embed AI-generated content watermark"),
			"subjectRef":      s("string", "Subject reference: type=character,image=path-or-url"),
			"out":             s("string", "Save image to exact file path (single image only)"),
			"responseFormat":  s("string", "Response format: url (download), base64 (embed)"),
			"outDir":          s("string", "Download images to directory"),
			"outPrefix":       s("string", "Filename prefix (default: image)"),
		}, []string{"prompt"}),
		mk("video generate", "Generate a video (V1 Hailuo-2.x / V2 MiniMax-H3)", map[string]exportSchemaProperty{
			"model":           s("string", "Model ID (V2: MiniMax-H3; V1: Hailuo-2.3 / 02 / S2V-01)"),
			"prompt":          s("string", "Video description"),
			"image":           s("string", "Input image for image-to-video (V1) / first frame (V2)"),
			"lastFrame":       s("string", "Optional ending image"),
			"subjectImage":    s("string", "Subject reference image (V1 S2V-01)"),
			"referenceImage":  arr("V2 reference image (repeatable)"),
			"referenceVideo":  arr("V2 reference video (repeatable)"),
			"referenceAudio":  arr("V2 reference audio (repeatable)"),
			"callbackUrl":     s("string", "Webhook URL for completion notification"),
			"download":        s("string", "Save video to file on completion"),
			"noWait":          b("Return task ID immediately without waiting"),
			"async":           b("Return task ID immediately (agent/CI mode)"),
			"pollInterval":    n("Polling interval when waiting (default: 5)"),
		}, nil),
		mk("video task get", "Query video task status", map[string]exportSchemaProperty{
			"taskId": s("string", "Video generation task ID"),
			"model":  s("string", "Use MiniMax-H3 for V2 tasks"),
		}, []string{"taskId"}),
		mk("video download", "Download a completed video by file ID", map[string]exportSchemaProperty{
			"fileId": s("string", "File ID to download"),
			"out":    s("string", "Output file path"),
		}, []string{"fileId", "out"}),
		mk("search query", "Search the web via MiniMax (/v1/coding_plan/search)", map[string]exportSchemaProperty{
			"q": s("string", "Search query string"),
		}, []string{"q"}),
		mk("vision describe", "Describe an image using MiniMax VLM", map[string]exportSchemaProperty{
			"image":  s("string", "Local image path or URL (base64 encoded automatically)"),
			"fileId": s("string", "Pre-uploaded file ID (skips base64 conversion)"),
			"prompt": s("string", "Question about the image"),
		}, nil),
		mk("quota show", "Display Token Plan usage and remaining quotas", nil, nil),
		mk("config show", "Display current configuration", nil, nil),
		mk("config set", "Set a config value", map[string]exportSchemaProperty{
			"key":   s("string", "Config key"),
			"value": s("string", "Value to set"),
		}, []string{"key", "value"}),
		mk("config export-schema", "Export CLI command(s) as Anthropic/OpenAI-compatible JSON tool schemas", map[string]exportSchemaProperty{
			"command": s("string", "Export schema for a specific command only"),
		}, nil),
		mk("file upload", "Upload a file to MiniMax storage", map[string]exportSchemaProperty{
			"file":    s("string", "Local path to the file"),
			"purpose": s("string", "File purpose (default: retrieval)"),
		}, []string{"file"}),
		mk("file list", "List uploaded files in MiniMax storage", nil, nil),
		mk("file delete", "Delete an uploaded file from MiniMax storage", map[string]exportSchemaProperty{
			"fileId": s("string", "ID of the file to delete"),
		}, []string{"fileId"}),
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
