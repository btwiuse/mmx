package text

import (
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

	"github.com/btwiuse/mmx/mmx/internal/config"
	"github.com/btwiuse/mmx/mmx/internal/httpclient"
)

func TestExtractText(t *testing.T) {
	blocks := []contentBlock{
		{Type: "text", Text: "hello "},
		{Type: "thinking"},
		{Type: "text", Text: "world"},
	}
	got := extractText(blocks)
	want := "hello world"
	if got != want {
		t.Errorf("extractText = %q, want %q", got, want)
	}
}

func TestSplitRolePrefix(t *testing.T) {
	valid := map[string]bool{"system": true, "user": true, "assistant": true}
	cases := []struct {
		in        string
		wantRole  string
		wantBody  string
		wantFound bool
	}{
		{"user:hello", "user", "hello", true},
		{"assistant:hi", "assistant", "hi", true},
		{"plain", "", "plain", false},
		{"unknown:msg", "", "unknown:msg", false},
		{"user:", "user", "", true},
	}
	for _, c := range cases {
		role, body, found := splitRolePrefix(c.in, valid)
		if role != c.wantRole || body != c.wantBody || found != c.wantFound {
			t.Errorf("splitRolePrefix(%q) = (%q,%q,%v), want (%q,%q,%v)",
				c.in, role, body, found, c.wantRole, c.wantBody, c.wantFound)
		}
	}
}

func TestCollectMessagesMerge(t *testing.T) {
	f := chatFlags{
		System:  "be terse",
		Message: []string{"user:hi", "assistant:hello", "world"},
	}
	_, msgs, err := collectMessages(f, []string{"positional"})
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 4 {
		t.Fatalf("expected 4 messages, got %d: %+v", len(msgs), msgs)
	}
	want := []chatMessage{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "hello"},
		{Role: "user", Content: "world"},
		{Role: "user", Content: "positional"},
	}
	for i, m := range msgs {
		if m != want[i] {
			t.Errorf("msg[%d] = %+v, want %+v", i, m, want[i])
		}
	}
}

func TestCollectMessagesPromptAlias(t *testing.T) {
	f := chatFlags{Prompt: "bare-prompt"}
	_, msgs, err := collectMessages(f, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Role != "user" || msgs[0].Content != "bare-prompt" {
		t.Errorf("prompt alias failed: %+v", msgs)
	}
}

func TestCollectMessagesFromFile(t *testing.T) {
	path := writeTempMessagesFile(t, []byte(`[
		{"role":"system","content":"be terse"},
		{"role":"user","content":"hi"}
	]`))
	f := chatFlags{MessagesFile: path}
	system, msgs, err := collectMessages(f, nil)
	if err != nil {
		t.Fatal(err)
	}
	if system != "be terse" {
		t.Errorf("system = %q", system)
	}
	if len(msgs) != 1 || msgs[0].Content != "hi" {
		t.Errorf("msgs = %+v", msgs)
	}
}

func TestNonStreamingChat(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/anthropic/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		authHeader := r.Header.Get("Authorization")
		apiKeyHeader := r.Header.Get("x-api-key")
		if authHeader == "" && apiKeyHeader == "" {
			t.Errorf("no auth header")
		}
		var body chatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Model != "MiniMax-M3" {
			t.Errorf("model = %q", body.Model)
		}
		if body.Stream {
			t.Errorf("stream should be false")
		}
		w.Write([]byte(`{
			"id": "msg-1",
			"type": "message",
			"role": "assistant",
			"content": [{"type": "text", "text": "hello from fake"}],
			"model": "MiniMax-M3",
			"stop_reason": "end_turn"
		}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Point config at the test server via env, since resolveChatConfig reads
	// the global config file rather than the Resolved struct directly.
	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	t.Setenv("MINIMAX_BASE_URL", srv.URL)
	cfgPath := writeFakeConfig(t, d, "sk-cp-fakekeyfakekeyfake")
	_ = cfgPath

	stdoutOrig := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	defer func() { os.Stdout = stdoutOrig }()

	cmd := newChatCmd()
	_ = cmd.Flags().Set("message", "hi")
	_ = cmd.Flags().Set("model", "MiniMax-M3")

	err := runChat(context.Background(), cmd, nil)
	w.Close()
	if err != nil {
		t.Fatalf("runChat: %v", err)
	}
	out, _ := io.ReadAll(r)
	if !strings.Contains(string(out), "hello from fake") {
		t.Errorf("unexpected stdout: %q", out)
	}
}

func TestStreamingChat(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/anthropic/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		flusher, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("event: message_start\ndata: {\"type\":\"message_start\"}\n\n"))
		_, _ = w.Write([]byte("event: content_block_start\ndata: {\"type\":\"content_block_start\",\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n"))
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"one \"}}\n\n"))
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"two\"}}\n\n"))
		_, _ = w.Write([]byte("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
		if flusher != nil {
			flusher.Flush()
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	cfg := &config.Resolved{
		BaseURL: srv.URL,
		Output:  "text",
		APIKey:  "sk-fake",
	}

	stdoutOrig := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	defer func() { os.Stdout = stdoutOrig }()

	body := chatRequest{Model: "MiniMax-M3", MaxTokens: 64, Stream: true,
		Messages: []chatMessage{{Role: "user", Content: "hi"}}}
	err := runStreamChat(context.Background(), httpclient.New(cfg), cfg, body, false)
	w.Close()
	if err != nil {
		t.Fatalf("runStreamChat: %v", err)
	}
	out, _ := io.ReadAll(r)
	if !strings.Contains(string(out), "one two") {
		t.Errorf("unexpected stream: %q", out)
	}
}

func TestRunChatRequiresMessages(t *testing.T) {
	cmd := newChatCmd()
	err := runChat(context.Background(), cmd, nil)
	if err == nil {
		t.Fatal("expected error for empty messages")
	}
}

func writeTempMessagesFile(t *testing.T, data []byte) string {
	t.Helper()
	f, err := os.CreateTemp("", "messages-*.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(data); err != nil {
		t.Fatal(err)
	}
	f.Close()
	t.Cleanup(func() { os.Remove(f.Name()) })
	return f.Name()
}

func writeFakeConfig(t *testing.T, dir, apiKey string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"api_key":"`+apiKey+`","region":"global"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return cfgPath
}

// silence "imported and not used" if bytes is dropped in the future.
var _ = bytes.NewBuffer

