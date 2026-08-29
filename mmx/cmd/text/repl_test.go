package text

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/internal/config"
	"github.com/btwiuse/mmx/mmx/internal/httpclient"
)

// captureStdout replaces os.Stdout with a pipe for the duration of fn and
// returns whatever was written. Used by tests that invoke helpers that
// print to stdout (slash-command echoes, /history listings, etc.).
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = w
	done := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, r)
		done <- buf.String()
	}()
	fn()
	_ = w.Close()
	os.Stdout = orig
	return <-done
}

// ── REPL helpers ─────────────────────────────────────────────────────────

// ── REPL helpers ─────────────────────────────────────────────────────────

func fakeREPLState() *replState {
	return &replState{
		model:       "MiniMax-M3",
		maxTokens:   4096,
		temperature: 0,
		topP:        0,
	}
}

func newCmdWithFlags(t *testing.T, flags map[string]string) *cobra.Command {
	t.Helper()
	cmd := newReplCmd()
	for k, v := range flags {
		if err := cmd.Flags().Set(k, v); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}
	return cmd
}

func TestRunReplRequiresCredentials(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	if err := runRepl(t.Context(), newReplCmd()); err == nil {
		t.Error("expected auth error without credentials")
	}
}

func TestNewReplStateDefaultsFromConfig(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	_ = os.WriteFile(filepath.Join(d, "config.json"),
		[]byte(`{"default_text_model":"MiniMax-Foo","api_key":"sk-cp-EXAMPLE"}`), 0o600)

	cmd := newCmdWithFlags(t, nil)
	cfg, err := resolveChatConfig(cmd)
	if err != nil {
		t.Fatal(err)
	}
	state := newReplState(cmd, cfg)
	if state.model != "MiniMax-Foo" {
		t.Errorf("expected default from file, got %q", state.model)
	}
	if state.maxTokens != 4096 {
		t.Errorf("maxTokens = %d", state.maxTokens)
	}
}

func TestHandleReplSlashExit(t *testing.T) {
	state := fakeREPLState()
	scanner := bufio.NewScanner(strings.NewReader("")) // unused for /exit
	exit, err := handleReplSlash(state, scanner, "/exit")
	if err != nil {
		t.Fatal(err)
	}
	if !exit {
		t.Error("expected exit=true for /exit")
	}
}

func TestHandleReplSlashClearAndHistory(t *testing.T) {
	state := fakeREPLState()
	state.messages = []chatMessage{{Role: "user", Content: "hi"}}

	scanner := bufio.NewScanner(strings.NewReader(""))
	out := captureStdout(t, func() {
		_, err := handleReplSlash(state, scanner, "/clear")
		if err != nil {
			t.Errorf("/clear: %v", err)
		}
	})
	if !strings.Contains(out, "Conversation cleared") {
		t.Errorf("missing 'Conversation cleared' in: %s", out)
	}
	if len(state.messages) != 0 {
		t.Errorf("messages should be cleared, got %d", len(state.messages))
	}

	state.messages = []chatMessage{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "hello"},
	}
	out = captureStdout(t, func() {
		_, err := handleReplSlash(state, scanner, "/history")
		if err != nil {
			t.Errorf("/history: %v", err)
		}
	})
	if !strings.Contains(out, "2 messages") {
		t.Errorf("missing count in: %s", out)
	}
	if !strings.Contains(out, "user") || !strings.Contains(out, "assistant") {
		t.Errorf("missing role labels in: %s", out)
	}
}

func TestHandleReplSlashSystemAndModel(t *testing.T) {
	state := fakeREPLState()
	state.system = "initial"
	scanner := bufio.NewScanner(strings.NewReader(""))

	// /system with no arg → echoes the current value.
	out := captureStdout(t, func() {
		_, err := handleReplSlash(state, scanner, "/system")
		if err != nil {
			t.Errorf("/system: %v", err)
		}
	})
	if !strings.Contains(out, "initial") {
		t.Errorf("/system with no arg should echo current, got: %s", out)
	}

	// /system with new value → updates state.
	out = captureStdout(t, func() {
		_, err := handleReplSlash(state, scanner, "/system be helpful")
		if err != nil {
			t.Errorf("/system: %v", err)
		}
	})
	if !strings.Contains(out, "set") {
		t.Errorf("/system with arg should acknowledge, got: %s", out)
	}
	if state.system != "be helpful" {
		t.Errorf("system not updated: %q", state.system)
	}

	// /model with no arg → echoes; with arg → updates.
	out = captureStdout(t, func() {
		_, err := handleReplSlash(state, scanner, "/model")
		if err != nil {
			t.Errorf("/model: %v", err)
		}
	})
	if !strings.Contains(out, "MiniMax-M3") {
		t.Errorf("/model with no arg should echo: %s", out)
	}
	out = captureStdout(t, func() {
		_, err := handleReplSlash(state, scanner, "/model MiniMax-H3")
		if err != nil {
			t.Errorf("/model: %v", err)
		}
	})
	if state.model != "MiniMax-H3" {
		t.Errorf("model not updated: %q", state.model)
	}
}

func TestHandleReplSlashHelp(t *testing.T) {
	state := fakeREPLState()
	scanner := bufio.NewScanner(strings.NewReader(""))
	out := captureStdout(t, func() {
		_, err := handleReplSlash(state, scanner, "/help")
		if err != nil {
			t.Errorf("/help: %v", err)
		}
	})
	for _, want := range []string{"/exit", "/clear", "/system", "/model", "/save", "/history"} {
		if !strings.Contains(out, want) {
			t.Errorf("/help missing %q in: %s", want, out)
		}
	}
}

func TestHandleReplSlashUnknown(t *testing.T) {
	state := fakeREPLState()
	scanner := bufio.NewScanner(strings.NewReader(""))
	out := captureStdout(t, func() {
		_, err := handleReplSlash(state, scanner, "/bogus")
		if err != nil {
			t.Errorf("/bogus: %v", err)
		}
	})
	if !strings.Contains(out, "Unknown command") {
		t.Errorf("missing 'Unknown command' in: %s", out)
	}
}

func TestSaveConversation(t *testing.T) {
	state := fakeREPLState()
	state.system = "be terse"
	state.messages = []chatMessage{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "hello"},
	}
	d := t.TempDir()
	dest := filepath.Join(d, "conv.json")
	if err := saveConversation(dest, state); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	var loaded []struct {
		Role, Content string
	}
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 3 {
		t.Fatalf("expected 3 messages (system + 2), got %d", len(loaded))
	}
	if loaded[0].Role != "system" || loaded[0].Content != "be terse" {
		t.Errorf("system not first: %+v", loaded[0])
	}
}

// ── streamReplOnce end-to-end via httptest ────────────────────────────────

func TestStreamReplOnceEndToEnd(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/anthropic/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("event: content_block_start\ndata: {\"type\":\"content_block_start\"}\n\n"))
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hello \"}}\n\n"))
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"repl\"}}\n\n"))
		_, _ = w.Write([]byte("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	cfg := &config.Resolved{
		BaseURL: srv.URL,
		Output:  "text",
		APIKey:  "sk-cp-EXAMPLEEXAMPLEEXAMPLE",
	}
	body := chatRequest{
		Model:     "MiniMax-M3",
		MaxTokens: 64,
		Stream:    true,
		Messages:  []chatMessage{{Role: "user", Content: "hi"}},
	}

	stdoutOrig := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	defer func() { os.Stdout = stdoutOrig }()

	got, err := streamReplOnce(context.Background(), httpclient.New(cfg), cfg, body)
	w.Close()
	if err != nil {
		t.Fatalf("streamReplOnce: %v", err)
	}
	out, _ := io.ReadAll(r)
	if got != "hello repl" {
		t.Errorf("text = %q", got)
	}
	if !bytes.Contains(out, []byte("hello repl")) {
		t.Errorf("expected streamed output, got: %s", out)
	}
}
