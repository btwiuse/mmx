// Package text implements the `mmx text` resource: chat (and repl, when
// we get around to it).
package text

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/cmdhelpers"
	"github.com/btwiuse/mmx/mmx/internal/config"
	"github.com/btwiuse/mmx/mmx/internal/errs"
	"github.com/btwiuse/mmx/mmx/internal/httpclient"
	"github.com/btwiuse/mmx/mmx/internal/output"
)

// NewCmd returns the `mmx text` resource command with subcommands attached.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:               "text",
		Short:             "Text generation (chat)",
		PersistentPreRunE: cmdhelpers.AuthPreRun("text"),
	}
	cmd.AddCommand(newChatCmd())
	cmd.AddCommand(newReplCmd())
	return cmd
}

func newChatCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "chat",
		Short: "Send a chat completion (MiniMax Messages API)",
		Long: `Send a chat completion (MiniMax Messages API).

Examples:
  mmx text chat --message "What is MiniMax?"
  mmx text chat --model MiniMax-M3 --system "You are a coding assistant." --message "Write fizzbuzz in Python"
  mmx text chat --message "Hello" --message "assistant:Hi!" --message "How are you?"
  cat conversation.json | mmx text chat --messages-file - --stream
  mmx text chat --message "Hello" --output json`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runChat(cmd.Context(), cmd, args)
		},
	}
	c.Flags().String("model", "", "Model ID (default: MiniMax-M3, or default_text_model from config)")
	c.Flags().StringSlice("message", nil, "Message text (repeatable, prefix role: to set role)")
	c.Flags().String("messages-file", "", "JSON file with messages array (use - for stdin)")
	c.Flags().String("system", "", "System prompt")
	c.Flags().Int("max-tokens", 4096, "Maximum tokens to generate")
	c.Flags().Float64("temperature", 0, "Sampling temperature (0.0, 1.0]")
	c.Flags().Float64("top-p", 0, "Nucleus sampling threshold")
	c.Flags().Bool("stream", false, "Stream response tokens (default: on in TTY)")
	c.Flags().StringSlice("tool", nil, "Tool definition as JSON or file path (repeatable)")
	c.Flags().String("prompt", "", "Alias for --message")
	c.Flags().MarkDeprecated("prompt", "use --message instead")
	return c
}

func newReplCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "repl",
		Short: "Start an interactive multi-turn chat session",
		Long: `Start an interactive multi-turn chat session.

Reads one line at a time from stdin via bufio.Scanner (no raw-mode line
editing — backspace and history navigation aren't bound to keys the way
they would be in a TTY-raw REPL; just delete, retype, and hit Enter).

Slash commands:
  /exit    Exit the conversation
  /clear   Clear conversation history (keeps system prompt)
  /system  Show or set the system prompt
  /model   Show or set the model
  /save    Save conversation to a JSON file
  /help    Show available slash commands
  /history Show conversation messages with content preview

Examples:
  mmx text repl
  mmx text repl --model MiniMax-M3 --system "You are a coding assistant."
  mmx text repl --temperature 0.7 --max-tokens 8192`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRepl(cmd.Context(), cmd)
		},
	}
	c.Flags().String("model", "", "Model ID (default: MiniMax-M3, or default_text_model from config)")
	c.Flags().String("system", "", "System prompt")
	c.Flags().Int("max-tokens", 4096, "Maximum tokens per response")
	c.Flags().Float64("temperature", 0, "Sampling temperature (0.0, 1.0]")
	c.Flags().Float64("top-p", 0, "Nucleus sampling threshold")
	return c
}

// ── chat ──────────────────────────────────────────────────────────────────

// ChatRequest mirrors the upstream ChatRequest shape from
// mmx-cli/src/types/api.ts.
type chatRequest struct {
	Model       string                 `json:"model"`
	Messages    []chatMessage          `json:"messages"`
	MaxTokens   int                    `json:"max_tokens"`
	System      string                 `json:"system,omitempty"`
	Temperature *float64               `json:"temperature,omitempty"`
	TopP        *float64               `json:"top_p,omitempty"`
	Stream      bool                   `json:"stream,omitempty"`
	Tools       []json.RawMessage      `json:"tools,omitempty"`
}

// chatMessage matches the upstream ChatMessage type.
type chatMessage struct {
	Role    string          `json:"role"`
	Content string          `json:"content,omitempty"`
}

// chatResponse matches the upstream ChatResponse type used when streaming
// is disabled.
type chatResponse struct {
	ID         string       `json:"id"`
	Type       string       `json:"type"`
	Role       string       `json:"role"`
	Content    []contentBlock `json:"content"`
	Model      string       `json:"model"`
	StopReason string       `json:"stop_reason"`
	Usage      *chatUsage   `json:"usage,omitempty"`
}

// contentBlock unions text / thinking / tool_use / tool_result. For chat we
// only need to recognize text blocks; everything else is preserved verbatim.
type contentBlock struct {
	Type   string          `json:"type"`
	Text   string          `json:"text,omitempty"`
	// Other fields left as raw so the JSON round-trips for non-text blocks.
	Extra map[string]any `json:"-"`
}

type chatUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// runChat ties the cobra command into the chat pipeline. It mirrors
// upstream's parseMessages + the streaming / non-streaming branches.
func runChat(ctx context.Context, cmd *cobra.Command, args []string) error {
	flags := readChatFlags(cmd)
	system, messages, err := collectMessages(flags, args)
	if err != nil {
		return err
	}
	if len(messages) == 0 {
		return errs.New(errs.Usage,
			"--message is required (or pipe a messages array via --messages-file -)")
	}

	cfg, err := resolveChatConfig(cmd)
	if err != nil {
		return err
	}

	model := flags.Model
	if model == "" {
		model = cfg.DefaultTextModel
	}
	if model == "" {
		model = "MiniMax-M3"
	}

	body := chatRequest{
		Model:     model,
		Messages:  messages,
		MaxTokens: flags.MaxTokens,
		Stream:    flags.Stream,
	}
	if system != "" {
		body.System = system
	}
	if flags.Temperature > 0 {
		t := flags.Temperature
		body.Temperature = &t
	}
	if flags.TopP > 0 {
		p := flags.TopP
		body.TopP = &p
	}
	for _, raw := range flags.Tools {
		body.Tools = append(body.Tools, json.RawMessage(raw))
	}

	if cfg.DryRun {
		out, _ := json.MarshalIndent(map[string]any{"request": body}, "", "  ")
		fmt.Fprintln(os.Stdout, string(out))
		return nil
	}

	url := strings.TrimRight(cfg.BaseURL, "/") + "/anthropic/v1/messages"
	client := httpclient.New(cfg)

	if flags.Stream {
		if err := runStreamChat(ctx, client, cfg, body, cfg.Output == "json"); err != nil {
			return err
		}
		return nil
	}

	res, err := client.Do(ctx, cfg, httpclient.RequestOptions{
		URL:       url,
		Method:    http.MethodPost,
		Body:      body,
		AuthStyle: "x-api-key",
	})
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		return errs.New(httpStatusToExit(res.StatusCode),
			fmt.Sprintf("API returned HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(body)))).
			WithHint("URL: " + url)
	}

	var resp chatResponse
	if err := json.NewDecoder(res.Body).Decode(&resp); err != nil {
		return errs.New(errs.General,
			fmt.Sprintf("decode chat response: %v", err))
	}

	text := extractText(resp.Content)

	switch output.Detect(cfg.Output) {
	case output.ModeJSON:
		out, err := json.MarshalIndent(resp, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(os.Stdout, string(out))
	default:
		if cfg.Quiet {
			fmt.Println(text)
		} else {
			fmt.Println(text)
		}
	}
	return nil
}

// chatFlags is the subset of chat's local flags needed to dispatch.
type chatFlags struct {
	Model       string
	Message     []string
	MessagesFile string
	System      string
	MaxTokens   int
	Temperature float64
	TopP        float64
	Stream      bool
	Tools       []string
	Prompt      string
}

func readChatFlags(cmd *cobra.Command) chatFlags {
	f := chatFlags{
		Model:        strFlag(cmd, "model"),
		Message:      sliceFlag(cmd, "message"),
		MessagesFile: strFlag(cmd, "messages-file"),
		System:       strFlag(cmd, "system"),
		MaxTokens:    intFlag(cmd, "max-tokens"),
		Temperature:  floatFlag(cmd, "temperature"),
		TopP:         floatFlag(cmd, "top-p"),
		Stream:       boolFlag(cmd, "stream"),
		Tools:        sliceFlag(cmd, "tool"),
		Prompt:       strFlag(cmd, "prompt"),
	}
	return f
}

// collectMessages merges --message, --messages-file, and any positional
// arguments (treated as user messages) into a single slice plus optional
// system prompt. Mirrors parseMessages() in js/src/commands/text/chat.ts.
func collectMessages(f chatFlags, args []string) (system string, msgs []chatMessage, err error) {
	if f.System != "" {
		system = f.System
	}
	if f.MessagesFile != "" {
		raw, e := readTextFromPathOrStdin(f.MessagesFile)
		if e != nil {
			return "", nil, e
		}
		var parsed []chatMessage
		if e := json.Unmarshal([]byte(raw), &parsed); e != nil {
			// Upstream also accepts objects with role+content where role may be "system".
			return "", nil, errs.New(errs.Usage,
				fmt.Sprintf("--messages-file did not parse as a JSON array: %v", e))
		}
		for _, m := range parsed {
			if m.Role == "system" {
				system = m.Content
				continue
			}
			msgs = append(msgs, chatMessage{Role: m.Role, Content: m.Content})
		}
	}

	// --prompt is an alias for --message.
	if len(f.Message) == 0 && f.Prompt != "" {
		f.Message = []string{f.Prompt}
	}

	all := append([]string{}, f.Message...)
	all = append(all, args...)

	validRoles := map[string]bool{"system": true, "user": true, "assistant": true}
	for _, m := range all {
		role, content, hasPrefix := splitRolePrefix(m, validRoles)
		if hasPrefix && role == "system" {
			system = content
			continue
		}
		if hasPrefix {
			msgs = append(msgs, chatMessage{Role: role, Content: content})
			continue
		}
		msgs = append(msgs, chatMessage{Role: "user", Content: m})
	}
	return system, msgs, nil
}

// splitRolePrefix extracts a role prefix if any. Returns role, content, and
// whether a recognised prefix was present. Mirrors the colon-prefix logic
// in upstream parseMessages().
func splitRolePrefix(s string, validRoles map[string]bool) (role, content string, hasPrefix bool) {
	idx := strings.Index(s, ":")
	if idx == -1 {
		return "", s, false
	}
	maybeRole := s[:idx]
	if !validRoles[strings.ToLower(maybeRole)] {
		return "", s, false
	}
	return strings.ToLower(maybeRole), s[idx+1:], true
}

// extractText concatenates every text content block in order. Non-text
// blocks (thinking, tool_use, etc.) are skipped.
func extractText(blocks []contentBlock) string {
	var b strings.Builder
	for _, blk := range blocks {
		if blk.Type == "text" {
			b.WriteString(blk.Text)
		}
	}
	return b.String()
}

// ── streaming ─────────────────────────────────────────────────────────────

// runStreamChat performs an SSE stream against /anthropic/v1/messages and
// writes the concatenated assistant text to stdout. JSON mode emits a
// minimal {"content": "..."} envelope so scripts downstream can pipe it.
//
// Stream event shapes mirror the Anthropic streaming protocol:
//   message_start, content_block_start, content_block_delta, …
type streamEvent struct {
	Type         string         `json:"type"`
	Index        int            `json:"index,omitempty"`
	ContentBlock *streamBlock    `json:"content_block,omitempty"`
	Delta        *streamDelta   `json:"delta,omitempty"`
}

type streamBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

type streamDelta struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

func runStreamChat(ctx context.Context, client *httpclient.Client, cfg *config.Resolved, body chatRequest, jsonOutput bool) error {
	url := strings.TrimRight(cfg.BaseURL, "/") + "/anthropic/v1/messages"
	body.Stream = true

	res, err := client.Do(ctx, cfg, httpclient.RequestOptions{
		URL:       url,
		Method:    http.MethodPost,
		Body:      body,
		AuthStyle: "x-api-key",
	})
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		return errs.New(httpStatusToExit(res.StatusCode),
			fmt.Sprintf("API returned HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(body)))).
			WithHint("URL: " + url)
	}
	ct := res.Header.Get("Content-Type")
	if !strings.Contains(ct, "event-stream") && !strings.Contains(ct, "stream") {
		return errs.New(errs.General,
			fmt.Sprintf("Expected SSE stream but got content-type %q. Server may be experiencing issues.", ct))
	}

	var collected strings.Builder
	scanner := bufio.NewScanner(res.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		payload := bytes.TrimSpace(bytes.TrimPrefix(line, []byte("data:")))
		if bytes.Equal(payload, []byte("[DONE]")) {
			break
		}
		var evt streamEvent
		if err := json.Unmarshal(payload, &evt); err != nil {
			fmt.Fprintf(os.Stderr, "\n[warning] failed to parse stream chunk: %v\n", err)
			continue
		}
		if evt.Type == "content_block_delta" && evt.Delta != nil && evt.Delta.Type == "text_delta" {
			collected.WriteString(evt.Delta.Text)
			if !jsonOutput {
				fmt.Print(evt.Delta.Text)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return errs.New(errs.Network, fmt.Sprintf("read stream: %v", err))
	}

	if jsonOutput {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{"content": collected.String()})
	}
	fmt.Println()
	return nil
}

// ── repl ──────────────────────────────────────────────────────────────────

// replState is the per-session mutable state of an REPL. Exposed for tests.
type replState struct {
	messages    []chatMessage
	system      string
	model       string
	maxTokens   int
	temperature float64
	topP        float64
}

func newReplState(cmd *cobra.Command, cfg *config.Resolved) *replState {
	model := strFlag(cmd, "model")
	if model == "" {
		model = cfg.DefaultTextModel
	}
	if model == "" {
		model = "MiniMax-M3"
	}
	temperature := floatFlag(cmd, "temperature")
	topP := floatFlag(cmd, "top-p")
	return &replState{
		system:      strFlag(cmd, "system"),
		model:       model,
		maxTokens:   intFlag(cmd, "max-tokens"),
		temperature: temperature,
		topP:        topP,
	}
}

// runRepl drives an interactive chat loop. It reads one line at a time
// from stdin via bufio.Scanner — no raw-mode line editing, just plain
// terminal line-buffered input. Slash commands (/exit, /clear, /system,
// /model, /save, /help, /history) work; everything else becomes a
// user message that we send to /anthropic/v1/messages with streaming on.
//
// History navigation and inline editing would require a raw-mode line
// editor; that's a follow-up. The simple version lets users delete+retype,
// which is the minimum viable REPL.
func runRepl(ctx context.Context, cmd *cobra.Command) error {
	cfg, err := resolveChatConfig(cmd)
	if err != nil {
		return err
	}
	if !cfg.HasCredential() {
		return errs.New(errs.Auth,
			"no credentials configured; run `mmx auth login` first")
	}
	if cfg.DryRun {
		fmt.Println("Would start a chat REPL.")
		return nil
	}

	state := newReplState(cmd, cfg)
	client := httpclient.New(cfg)
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)

	fmt.Println()
	fmt.Printf("MiniMax Chat REPL\n")
	fmt.Printf("Model:   %s\n", state.model)
	if state.system != "" {
		preview := state.system
		if len(preview) > 80 {
			preview = preview[:80] + "..."
		}
		fmt.Printf("System:  %s\n", preview)
	}
	fmt.Printf("Type / for commands, /exit to quit.\n")
	fmt.Println()

	for {
		fmt.Print("> ")
		if !scanner.Scan() {
			// EOF or error — exit cleanly.
			fmt.Println()
			return scanner.Err()
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		if strings.HasPrefix(line, "/") {
			exit, err := handleReplSlash(state, scanner, line)
			if err != nil {
				return err
			}
			if exit {
				fmt.Println("Goodbye!")
				return nil
			}
			continue
		}

		state.messages = append(state.messages, chatMessage{Role: "user", Content: line})

		body := chatRequest{
			Model:     state.model,
			Messages:  state.messages,
			MaxTokens: state.maxTokens,
			Stream:    true,
		}
		if state.system != "" {
			body.System = state.system
		}
		if state.temperature > 0 {
			t := state.temperature
			body.Temperature = &t
		}
		if state.topP > 0 {
			p := state.topP
			body.TopP = &p
		}

		text, err := streamReplOnce(ctx, client, cfg, body)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[error] %v\n", err)
			continue
		}
		if text == "" {
			fmt.Println("[empty response]")
			continue
		}
		state.messages = append(state.messages, chatMessage{Role: "assistant", Content: text})
		fmt.Println() // newline after the streamed response
	}
}

// streamReplOnce streams one completion from the chat API. Used by the
// REPL loop. The output is mirrored onto stdout and the concatenated
// text is returned so the REPL can persist it as the assistant message.
func streamReplOnce(ctx context.Context, client *httpclient.Client, cfg *config.Resolved, body chatRequest) (string, error) {
	url := strings.TrimRight(cfg.BaseURL, "/") + "/anthropic/v1/messages"
	res, err := client.Do(ctx, cfg, httpclient.RequestOptions{
		URL:       url,
		Method:    http.MethodPost,
		Body:      body,
		AuthStyle: "x-api-key",
	})
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		return "", errs.New(httpStatusToExit(res.StatusCode),
			fmt.Sprintf("API returned HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(body)))).
			WithHint("URL: " + url)
	}
	ct := res.Header.Get("Content-Type")
	if !strings.Contains(ct, "event-stream") && !strings.Contains(ct, "stream") {
		return "", errs.New(errs.General,
			fmt.Sprintf("Expected SSE stream but got content-type %q. Server may be experiencing issues.", ct))
	}

	var collected strings.Builder
	streamScanner := bufio.NewScanner(res.Body)
	streamScanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for streamScanner.Scan() {
		raw := streamScanner.Bytes()
		if len(raw) == 0 {
			continue
		}
		if !bytes.HasPrefix(raw, []byte("data:")) {
			continue
		}
		payload := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte("data:")))
		if bytes.Equal(payload, []byte("[DONE]")) {
			break
		}
		var evt streamEvent
		if err := json.Unmarshal(payload, &evt); err != nil {
			fmt.Fprintf(os.Stderr, "\n[warning] failed to parse stream chunk: %v\n", err)
			continue
		}
		if evt.Type == "content_block_delta" && evt.Delta != nil && evt.Delta.Type == "text_delta" {
			collected.WriteString(evt.Delta.Text)
			fmt.Print(evt.Delta.Text)
		}
	}
	if err := streamScanner.Err(); err != nil {
		return collected.String(), errs.New(errs.Network, fmt.Sprintf("read stream: %v", err))
	}
	return collected.String(), nil
}

// handleReplSlash routes a slash-command. Returns true if the user asked
// to exit. Errors are non-fatal — we print them and continue the loop.
func handleReplSlash(state *replState, scanner *bufio.Scanner, line string) (bool, error) {
	parts := strings.SplitN(strings.TrimSpace(line), " ", 2)
	cmd := parts[0]
	arg := ""
	if len(parts) > 1 {
		arg = strings.TrimSpace(parts[1])
	}
	switch cmd {
	case "/exit", "/quit":
		return true, nil

	case "/help":
		fmt.Println("Slash commands:")
		fmt.Println("  /exit    Exit the conversation")
		fmt.Println("  /clear   Clear conversation history (keeps system prompt)")
		fmt.Println("  /system  Show or set the system prompt (Usage: /system [new prompt])")
		fmt.Println("  /model   Show or set the model (Usage: /model [model-id])")
		fmt.Println("  /save    Save conversation to a JSON file (Usage: /save <path>)")
		fmt.Println("  /history Show conversation messages with content preview")
		return false, nil

	case "/clear":
		state.messages = nil
		fmt.Println("Conversation cleared.")
		return false, nil

	case "/system":
		if arg != "" {
			state.system = arg
			fmt.Println("System prompt set.")
		} else if state.system != "" {
			fmt.Printf("System prompt:\n%s\n", state.system)
		} else {
			fmt.Println("No system prompt set.")
		}
		return false, nil

	case "/model":
		if arg != "" {
			state.model = arg
			fmt.Printf("Model set to: %s\n", state.model)
		} else {
			fmt.Printf("Current model: %s\n", state.model)
		}
		return false, nil

	case "/history":
		if len(state.messages) == 0 {
			fmt.Println("No messages in conversation.")
			return false, nil
		}
		for i, m := range state.messages {
			role := m.Role
			preview := m.Content
			if len(preview) > 120 {
				preview = preview[:120] + "..."
			}
			oneline := strings.ReplaceAll(preview, "\n", "↵")
			fmt.Printf("  %2d %-9s %s\n", i+1, role, oneline)
		}
		fmt.Printf("-- %d messages --\n", len(state.messages))
		return false, nil

	case "/save":
		if arg == "" {
			fmt.Println("Usage: /save <file-path>")
			return false, nil
		}
		if err := saveConversation(arg, state); err != nil {
			fmt.Fprintf(os.Stderr, "[error] failed to save conversation: %v\n", err)
		} else {
			fmt.Printf("Conversation saved to %s (%d messages)\n", arg, len(state.messages))
		}
		return false, nil
	}

	if strings.HasPrefix(cmd, "/") {
		fmt.Printf("Unknown command: %s. Type /help for the list.\n", cmd)
	}
	return false, nil
}

// saveConversation writes the REPL transcript to a JSON file. Mirrors
// /save in the upstream REPL.
func saveConversation(path string, state *replState) error {
	type msg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	out := []msg{}
	if state.system != "" {
		out = append(out, msg{Role: "system", Content: state.system})
	}
	for _, m := range state.messages {
		out = append(out, msg{Role: m.Role, Content: m.Content})
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// ── helpers ───────────────────────────────────────────────────────────────

func readTextFromPathOrStdin(path string) (string, error) {
	if path == "" {
		return "", errs.New(errs.Usage, "empty path")
	}
	if path == "-" {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", errs.New(errs.Network, fmt.Sprintf("read stdin: %v", err))
		}
		return string(b), nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", errs.New(errs.NotFound,
			fmt.Sprintf("read messages file: %v", err))
	}
	return string(b), nil
}

// resolveChatConfig copies cobra globals into a config.Flags and runs
// config.Resolve.
func resolveChatConfig(cmd *cobra.Command) (*config.Resolved, error) {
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

func floatFlag(cmd *cobra.Command, name string) float64 {
	if cmd == nil {
		return 0
	}
	if v, err := cmd.Flags().GetFloat64(name); err == nil {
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

func sliceFlag(cmd *cobra.Command, name string) []string {
	if cmd == nil {
		return nil
	}
	if v, err := cmd.Flags().GetStringSlice(name); err == nil {
		return v
	}
	return nil
}

// httpStatusToExit is a thin alias for errs.FromHTTPStatus kept so
// the call sites read naturally. Mirrors the JS heuristics for
// 401/403/404/408/429/5xx; see mmx/internal/errs/errs.go.
func httpStatusToExit(status int) errs.ExitCode {
	return errs.FromHTTPStatus(status)
}
