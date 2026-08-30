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

func TestDetectExplicitJSONWins(t *testing.T) {
	if got := Detect("json"); got != ModeJSON {
		t.Errorf("Detect(json) = %s, want %s", got, ModeJSON)
	}
}

func TestDetectExplicitTextStaysText(t *testing.T) {
	if got := Detect("text"); got != ModeText {
		t.Errorf("Detect(text) = %s, want %s", got, ModeText)
	}
}

func TestDetectEmptyFallsBackToTTY(t *testing.T) {
	// When --output is unset, the choice hinges on whether stdout
	// is piped. We can't change the test process's stdout in
	// isolation; just assert the function returns one of the two
	// legal modes and that explicit wins over the fallback.
	got := Detect("")
	if got != ModeJSON && got != ModeText {
		t.Fatalf("Detect(\"\") = %s, want ModeJSON or ModeText", got)
	}
	if Detect("json") != ModeJSON {
		t.Errorf("explicit json must always win over TTY fallback")
	}
}

func TestDetectCaseInsensitive(t *testing.T) {
	if got := Detect("JSON"); got != ModeJSON {
		t.Errorf("Detect(JSON) = %s, want %s", got, ModeJSON)
	}
	if got := Detect(" Text "); got != ModeText {
		t.Errorf("Detect(' Text ') = %s, want %s", got, ModeText)
	}
}
