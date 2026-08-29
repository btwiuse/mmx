package video

import (
	"strings"
	"testing"
)

// TestBuildV2RequestPlainText is the simplest path: pure text-to-video
// with a concrete ratio.
func TestBuildV2RequestPlainText(t *testing.T) {
	req, err := BuildV2Request(V2BuildInputOptions{
		Prompt:  "Sunset over the ocean",
		Ratio:   V2Ratio16x9,
		Duration: 6,
	})
	if err != nil {
		t.Fatalf("BuildV2Request: %v", err)
	}
	if req.Model != V2ModelName {
		t.Errorf("Model = %q", req.Model)
	}
	if req.Duration != 6 {
		t.Errorf("Duration = %d", req.Duration)
	}
	if req.Ratio != V2Ratio16x9 {
		t.Errorf("Ratio = %q", req.Ratio)
	}
	if req.Resolution != "2K" {
		t.Errorf("Resolution = %q", req.Resolution)
	}
	if len(req.Content) != 1 || req.Content[0].Type != "text" {
		t.Errorf("content shape: %+v", req.Content)
	}
}

// TestBuildV2RequestFramesForceAdaptive: any frame input (first_frame /
// last_frame) forces the ratio to adaptive.
func TestBuildV2RequestFramesForceAdaptive(t *testing.T) {
	req, err := BuildV2Request(V2BuildInputOptions{
		Prompt: "walk forward",
		Images: []V2ImageInput{
			{URL: "data:image/jpeg;base64,xxx", Role: V2RoleFirstFrame},
		},
		Ratio:    V2Ratio16x9, // explicit but should be ignored
		Duration: 5,
	})
	if err != nil {
		t.Fatalf("BuildV2Request: %v", err)
	}
	if req.Ratio != V2RatioAdaptive {
		t.Errorf("Ratio = %q, want adaptive", req.Ratio)
	}
	imageItems := 0
	for _, it := range req.Content {
		if it.Type == "image_url" {
			imageItems++
		}
	}
	if imageItems != 1 {
		t.Errorf("image_items = %d", imageItems)
	}
}

// TestBuildV2RequestReferenceForceAdaptive: reference-* items force
// adaptive.
func TestBuildV2RequestReferenceForceAdaptive(t *testing.T) {
	req, err := BuildV2Request(V2BuildInputOptions{
		Prompt:          "same character",
		ReferenceVideos: []string{"https://example.com/motion.mp4"},
		Duration:        5,
	})
	if err != nil {
		t.Fatalf("BuildV2Request: %v", err)
	}
	if req.Ratio != V2RatioAdaptive {
		t.Errorf("Ratio = %q, want adaptive", req.Ratio)
	}
}

// TestValidateV2RequestRejectsEmptyPrompt: text content is required.
func TestValidateV2RequestRejectsEmptyPrompt(t *testing.T) {
	req := &V2Request{
		Model:      V2ModelName,
		Content:    []V2ContentItem{{Type: "audio_url", AudioURL: &struct {
			URL  string `json:"url"`
			Role string `json:"role"`
		}{URL: "https://example.com/a.mp3", Role: "reference_audio"}}},
		Resolution: "2K",
		Duration:   5,
	}
	err := ValidateV2Request(req)
	if err == nil {
		t.Fatal("expected error for empty prompt")
	}
	if !strings.Contains(err.Error(), "non-empty text") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestValidateV2RequestRejectsBadDuration: durations must be 4..15.
func TestValidateV2RequestRejectsBadDuration(t *testing.T) {
	for _, d := range []int{0, 3, 16, 100} {
		req := &V2Request{
			Model:      V2ModelName,
			Content:    []V2ContentItem{{Type: "text", Text: "x"}},
			Resolution: "2K",
			Duration:   d,
			Ratio:      V2Ratio16x9,
		}
		if err := ValidateV2Request(req); err == nil {
			t.Errorf("duration %d should be rejected", d)
		}
	}
}

// TestValidateV2RequestRejectsDurationNon2K: only 2K is allowed today.
func TestValidateV2RequestRejectsDurationNon2K(t *testing.T) {
	req, err := BuildV2Request(V2BuildInputOptions{Prompt: "x", Duration: 5, Ratio: V2Ratio16x9})
	if err != nil {
		t.Fatal(err)
	}
	req.Resolution = "1080p"
	if err := ValidateV2Request(req); err == nil {
		t.Error("non-2K resolution should be rejected")
	}
}

// TestValidateV2RequestRejectsTextOnlyAdaptive: text-only mode must
// use a concrete ratio.
func TestValidateV2RequestRejectsTextOnlyAdaptive(t *testing.T) {
	req, _ := BuildV2Request(V2BuildInputOptions{Prompt: "x", Duration: 5})
	// BuildV2Request defaults ratio to 16:9 when no frame/ref input is given.
	// ValidateV2Request should now pass.
	if err := ValidateV2Request(req); err != nil {
		t.Errorf("text-only with concrete ratio should validate: %v", err)
	}
	// Force adaptive:
	req.Ratio = V2RatioAdaptive
	if err := ValidateV2Request(req); err == nil {
		t.Error("text-only with adaptive ratio should fail")
	}
}

// TestValidateV2RequestRejectsFramesAndReferencesTogether.
func TestValidateV2RequestRejectsFramesAndReferencesTogether(t *testing.T) {
	_, err := BuildV2Request(V2BuildInputOptions{
		Prompt: "x",
		Images: []V2ImageInput{
			{URL: "data:image/jpeg;base64,x", Role: V2RoleFirstFrame},
			{URL: "data:image/jpeg;base64,y", Role: V2RoleReferenceImage},
		},
		Duration: 5,
		Ratio:    V2Ratio16x9,
	})
	if err == nil {
		t.Fatal("frame + reference should fail")
	}
	if !strings.Contains(err.Error(), "cannot be used together") {
		t.Errorf("unexpected: %v", err)
	}
}

// TestValidateV2RequestRejectsTwoFirstFrames.
func TestValidateV2RequestRejectsTwoFirstFrames(t *testing.T) {
	_, err := BuildV2Request(V2BuildInputOptions{
		Prompt: "x",
		Images: []V2ImageInput{
			{URL: "data:image/jpeg;base64,x", Role: V2RoleFirstFrame},
			{URL: "data:image/jpeg;base64,y", Role: V2RoleFirstFrame},
		},
		Duration: 5,
		Ratio:    V2Ratio16x9,
	})
	if err == nil {
		t.Fatal("two first_frames should fail")
	}
	if !strings.Contains(err.Error(), "at most one first frame") {
		t.Errorf("unexpected: %v", err)
	}
}

// TestValidateV2RequestRequiresAnchorForAudio: reference_audio requires
// at least one reference image or video.
func TestValidateV2RequestRequiresAnchorForAudio(t *testing.T) {
	_, err := BuildV2Request(V2BuildInputOptions{
		Prompt:          "x",
		ReferenceAudios: []string{"https://example.com/a.mp3"},
		Duration:        5,
		Ratio:           V2Ratio16x9,
	})
	if err == nil {
		t.Fatal("audio without image/video anchor should fail")
	}
	if !strings.Contains(err.Error(), "requires at least one reference") {
		t.Errorf("unexpected: %v", err)
	}
}

// TestValidateV2RequestRejectsNonV2Model: explicit non-V2 model name.
func TestValidateV2RequestRejectsNonV2Model(t *testing.T) {
	req := &V2Request{Model: "MiniMax-Hailuo-2.3"}
	if err := ValidateV2Request(req); err == nil {
		t.Error("non-V2 model should fail")
	}
}
