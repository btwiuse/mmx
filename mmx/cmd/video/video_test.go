package video

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImageToDataURIRemote(t *testing.T) {
	got, err := imageToDataURI("https://example.com/x.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://example.com/x.jpg" {
		t.Errorf("URL passthrough failed: %q", got)
	}
}

func TestImageToDataURILocal(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "x.jpg")
	if err := os.WriteFile(src, []byte("jpeg-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := imageToDataURI(src)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "data:image/jpeg;base64,") {
		t.Errorf("expected data URI prefix, got %q", got)
	}
}

func TestImageToDataURIEmpty(t *testing.T) {
	if _, err := imageToDataURI(""); err == nil {
		t.Error("expected error for empty path")
	}
}

func TestImageToDataURIMissingLocal(t *testing.T) {
	if _, err := imageToDataURI("/nonexistent.jpg"); err == nil {
		t.Error("expected error for missing local file")
	}
}

func TestRunDownloadRequiresFileID(t *testing.T) {
	if err := runDownload(t.Context(), newDownloadCmd()); err == nil {
		t.Error("expected error for missing --file-id")
	}
}

func TestRunDownloadRequiresOut(t *testing.T) {
	cmd := newDownloadCmd()
	_ = cmd.Flags().Set("file-id", "abc")
	if err := runDownload(t.Context(), cmd); err == nil {
		t.Error("expected error for missing --out")
	}
}

func TestRunTaskGetRequiresTaskID(t *testing.T) {
	if err := runTaskGet(t.Context(), newTaskGetCmd()); err == nil {
		t.Error("expected error for missing --task-id")
	}
}

func TestRunGenerateRequiresPrompt(t *testing.T) {
	if err := runGenerate(t.Context(), newGenerateCmd()); err == nil {
		t.Error("expected error for missing --prompt")
	}
}

func TestHttpStatusToExit(t *testing.T) {
	cases := map[int]int{
		http.StatusUnauthorized:         3, // errs.Auth
		http.StatusNotFound:             5, // errs.NotFound
		http.StatusTooManyRequests:      6, // errs.RateLimit
		http.StatusInternalServerError:  6, // errs.Network
		http.StatusOK:                   1, // errs.General default
	}
	for status, want := range cases {
		if got := int(httpStatusToExit(status)); got != want {
			t.Errorf("httpStatusToExit(%d) = %d, want %d", status, got, want)
		}
	}
}
