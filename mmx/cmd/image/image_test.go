package image

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateSize(t *testing.T) {
	cases := []struct {
		value int
		want  bool
	}{
		{512, true},
		{2048, true},
		{1024, true},
		{511, false}, // too small
		{2049, false}, // too big
		{999, false},  // not multiple of 8
		{1024, true},
	}
	for _, c := range cases {
		if err := validateSize("width", c.value); (err == nil) != c.want {
			t.Errorf("validateSize(width, %d) ok=%v want ok=%v (err=%v)",
				c.value, err == nil, c.want, err)
		}
	}
}

func TestParseSubjectRefURL(t *testing.T) {
	ref := parseSubjectRef("type=character,image=https://example.com/x.jpg")
	if ref.Type != "character" {
		t.Errorf("Type = %q", ref.Type)
	}
	if ref.ImageURL != "https://example.com/x.jpg" {
		t.Errorf("ImageURL = %q", ref.ImageURL)
	}
	if ref.ImageFile != "" {
		t.Errorf("ImageFile should be empty for URL, got %q", ref.ImageFile)
	}
}

func TestParseSubjectRefLocalFile(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "x.jpg")
	if err := os.WriteFile(src, []byte("jpeg-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	ref := parseSubjectRef("type=character,image=" + src)
	if ref.ImageFile == "" {
		t.Errorf("expected ImageFile to be set for local path")
	}
	if ref.ImageURL != "" {
		t.Errorf("ImageURL should be empty for local path, got %q", ref.ImageURL)
	}
}

func TestParseSubjectRefTypeOnly(t *testing.T) {
	ref := parseSubjectRef("type=face")
	if ref.Type != "face" {
		t.Errorf("Type = %q", ref.Type)
	}
}

func TestDecodeBase64StripsDataURL(t *testing.T) {
	b, err := decodeBase64("data:image/png;base64,aGVsbG8=")
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "hello" {
		t.Errorf("decode = %q", b)
	}
}

func TestDecodeBase64RejectsGarbage(t *testing.T) {
	if _, err := decodeBase64("!@#$%"); err == nil {
		t.Error("expected error for invalid base64")
	}
}
