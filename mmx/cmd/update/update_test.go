package update

import (
	"io"
	"os"
	"strings"
	"testing"
)

func TestRunUpdatePrintsHint(t *testing.T) {
	stdoutOrig := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	defer func() { os.Stdout = stdoutOrig }()

	if err := runUpdate(); err != nil {
		w.Close()
		t.Fatalf("runUpdate: %v", err)
	}
	w.Close()
	out, _ := io.ReadAll(r)
	if !strings.Contains(string(out), "go install") {
		t.Errorf("expected hint in output, got: %s", out)
	}
}
