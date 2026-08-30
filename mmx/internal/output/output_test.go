package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/btwiuse/mmx/mmx/internal/errs"
)

func TestWriteErrorJSONEnvelope(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteError(&buf, ModeJSON, 3, "no credentials configured", "run mmx auth login"); err != nil {
		t.Fatal(err)
	}
	var env ErrorEnvelope
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatalf("not valid JSON: %v\n%s", err, buf.String())
	}
	if env.Error.Code != 3 {
		t.Errorf("code = %d, want 3", env.Error.Code)
	}
	if env.Error.Message != "no credentials configured" {
		t.Errorf("message = %q", env.Error.Message)
	}
	if env.Error.Hint != "run mmx auth login" {
		t.Errorf("hint = %q", env.Error.Hint)
	}
}

func TestWriteErrorTextShape(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteError(&buf, ModeText, 2, "missing flag", "see --help"); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	if !strings.Contains(got, "Error: missing flag") {
		t.Errorf("missing 'Error:' line: %s", got)
	}
	if !strings.Contains(got, "Hint: see --help") {
		t.Errorf("missing hint line: %s", got)
	}
}

func TestWriteCLIErrorHonoursExit(t *testing.T) {
	var buf bytes.Buffer
	err := errs.New(errs.Auth, "no creds").WithHint("login first")
	if err := WriteCLIError(&buf, ModeJSON, err); err != nil {
		t.Fatal(err)
	}
	var env ErrorEnvelope
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	if env.Error.Code != int(errs.Auth) {
		t.Errorf("code = %d, want %d", env.Error.Code, int(errs.Auth))
	}
}
