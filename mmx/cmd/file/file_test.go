package file

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildMultipart(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "x.txt")
	if err := os.WriteFile(src, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	body, contentType, err := buildMultipart("file", src, "purpose", "retrieval")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(contentType, "multipart/form-data; boundary=") {
		t.Errorf("unexpected content-type: %s", contentType)
	}
	data, _ := io.ReadAll(body.(io.Reader))
	r := multipart.NewReader(io.NopCloser(bytes.NewReader(data)), strings.Split(contentType, "boundary=")[1])
	form, err := r.ReadForm(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	if form.Value["purpose"][0] != "retrieval" {
		t.Errorf("purpose = %q", form.Value["purpose"][0])
	}
	if f := form.File["file"]; len(f) == 0 {
		t.Errorf("missing file")
	} else if f[0].Filename != "x.txt" {
		t.Errorf("filename = %q", f[0].Filename)
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("hello", 10); got != "hello" {
		t.Errorf("short: %q", got)
	}
	if got := truncate("super-long-name-here", 8); !strings.HasSuffix(got, "…") {
		t.Errorf("long should end with ellipsis: %q", got)
	}
}

func TestRunUploadRequiresFile(t *testing.T) {
	if err := runUpload(t.Context(), newUploadCmd()); err == nil {
		t.Error("expected error for missing --file")
	}
}

func TestRunUploadRejectsMissingFile(t *testing.T) {
	cmd := newUploadCmd()
	_ = cmd.Flags().Set("file", "/no/such/path.jpg")
	if err := runUpload(t.Context(), cmd); err == nil {
		t.Error("expected error for missing file")
	}
}

func TestRunDeleteRequiresFileID(t *testing.T) {
	if err := runDelete(t.Context(), newDeleteCmd()); err == nil {
		t.Error("expected error for missing --file-id")
	}
}

func TestRunUploadEndToEnd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ct := r.Header.Get("Content-Type")
		if !strings.HasPrefix(ct, "multipart/form-data") {
			t.Errorf("Content-Type = %q", ct)
		}
		_, err := r.MultipartReader()
		if err != nil {
			t.Errorf("MultipartReader: %v", err)
		}
		w.Write([]byte(`{"file":{"file_id":"f-123","bytes":5,"created_at":1700000000,"filename":"x.txt","purpose":"retrieval"}}`))
	}))
	defer srv.Close()

	tmp := t.TempDir()
	src := filepath.Join(tmp, "x.txt")
	if err := os.WriteFile(src, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	d := t.TempDir()
	t.Setenv("MMX_CONFIG_DIR", d)
	if err := os.WriteFile(filepath.Join(d, "config.json"), []byte(`{"api_key":"sk-cp-EXAMPLEEXAMPLEEXAMPLE","region":"global"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := newUploadCmd()
	_ = cmd.Flags().Set("file", src)

	// Capture stdout for the JSON envelope
	stdoutOrig := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	defer func() { os.Stdout = stdoutOrig }()

	t.Setenv("MINIMAX_BASE_URL", srv.URL)
	if err := runUpload(t.Context(), cmd); err != nil {
		w.Close()
		t.Fatalf("runUpload: %v", err)
	}
	w.Close()
	out, _ := io.ReadAll(r)
	if !strings.Contains(string(out), "f-123") {
		t.Errorf("expected file_id in stdout, got: %s", out)
	}
	_ = json.RawMessage{}
}
