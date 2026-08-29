package vision

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunDescribeRequiresImageOrFileID(t *testing.T) {
	if err := runDescribe(t.Context(), newDescribeCmd(), nil); err == nil {
		t.Error("expected error when both --image and --file-id are missing")
	}
}

func TestRunDescribeRequiresOnlyOne(t *testing.T) {
	cmd := newDescribeCmd()
	_ = cmd.Flags().Set("image", "/tmp/x.jpg")
	_ = cmd.Flags().Set("file-id", "abc")
	if err := runDescribe(t.Context(), cmd, nil); err == nil {
		t.Error("expected error when both --image and --file-id are set")
	}
}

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
