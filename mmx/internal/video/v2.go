// Package video houses shared types and helpers for the `mmx video`
// resource (V1 + V2 endpoints).
package video

import "fmt"

// V2ImageRole enumerates the role values accepted by MiniMax-H3 image
// content items.
type V2ImageRole string

const (
	V2RoleFirstFrame      V2ImageRole = "first_frame"
	V2RoleLastFrame       V2ImageRole = "last_frame"
	V2RoleReferenceImage  V2ImageRole = "reference_image"
)

// V2Ratio enumerates the video aspect ratios accepted by V2.
type V2Ratio string

const (
	V2RatioAdaptive V2Ratio = "adaptive"
	V2Ratio21x9     V2Ratio = "21:9"
	V2Ratio16x9     V2Ratio = "16:9"
	V2Ratio4x3      V2Ratio = "4:3"
	V2Ratio1x1      V2Ratio = "1:1"
	V2Ratio3x4      V2Ratio = "3:4"
	V2Ratio9x16     V2Ratio = "9:16"
)

// V2ModelName is the canonical model name for V2.
const V2ModelName = "MiniMax-H3"

// V2MaxRequestBodyBytes is the request-size ceiling enforced by V2;
// payloads over this size at the API endpoint are rejected.
const V2MaxRequestBodyBytes int64 = 64 * 1024 * 1024 // 64 MB

// V2MaxTextChars is the per-prompt character ceiling.
const V2MaxTextChars = 7000

// V2MaxReference counts per role.
const (
	V2MaxReferenceImages = 9
	V2MaxReferenceVideos = 3
	V2MaxReferenceAudios = 3
)

// V2DurationBounds reflect the integer-second range V2 will accept.
const (
	V2MinDuration = 4
	V2MaxDuration = 15
	V2DefaultDuration = 5
)

// V2ContentItem is the discriminated union V2 accepts. Mirrors the
// upstream VideoV2ContentItem type.
type V2ContentItem struct {
	Type     string  `json:"type"`
	Text     string  `json:"text,omitempty"`
	ImageURL *struct {
		URL  string     `json:"url"`
		Role V2ImageRole `json:"role,omitempty"`
	} `json:"image_url,omitempty"`
	VideoURL *struct {
		URL  string `json:"url"`
		Role string `json:"role"`
	} `json:"video_url,omitempty"`
	AudioURL *struct {
		URL  string `json:"url"`
		Role string `json:"role"`
	} `json:"audio_url,omitempty"`
}

// V2Request is the upstream request envelope.
type V2Request struct {
	Model       string         `json:"model"`
	Content     []V2ContentItem `json:"content"`
	Resolution  string         `json:"resolution"`
	Duration    int            `json:"duration"`
	Ratio       V2Ratio        `json:"ratio,omitempty"`
	CallbackURL string         `json:"callback_url,omitempty"`
}

// V2Response is the create-response envelope.
type V2Response struct {
	TaskID string `json:"task_id"`
}

// V2Task is the task object nested inside V2TaskResponse.
type V2Task struct {
	ID        string `json:"id"`
	Model     string `json:"model"`
	Status    string `json:"status"`
	Error     *struct {
		Code    string `json:"code,omitempty"`
		Message string `json:"message,omitempty"`
	} `json:"error,omitempty"`
	Content   *struct {
		URL string `json:"url,omitempty"`
	} `json:"content,omitempty"`
	Resolution string  `json:"resolution,omitempty"`
	Duration   int     `json:"duration,omitempty"`
	Ratio      string  `json:"ratio,omitempty"`
}

// V2TaskResponse is the get-task envelope.
type V2TaskResponse struct {
	Task V2Task `json:"task"`
}

// IsV2Model reports whether the model is the V2 (MiniMax-H3) family.
func IsV2Model(model string) bool {
	return model == V2ModelName
}

// V2BuildInputOptions configures BuildV2Request.
type V2BuildInputOptions struct {
	Prompt           string
	Images           []V2ImageInput
	ReferenceVideos  []string
	ReferenceAudios  []string
	Resolution       string
	Duration         int
	Ratio            V2Ratio
	CallbackURL      string
	ExistingRatio    V2Ratio // ratio the caller already chose; BuildV2Request may upgrade to adaptive.
}

// V2ImageInput is a single image contribution with optional role.
type V2ImageInput struct {
	URL  string
	Role V2ImageRole
}

// V2InputError signals a usage error raised by BuildV2Request / Verify.
type V2InputError struct{ Message string }

func (e *V2InputError) Error() string { return e.Message }

// BuildV2Request assembles a V2Request from the supplied options,
// applying the same ratio-derivation rules as upstream (frame inputs
// and reference inputs both force "adaptive"; pure-text must be a
// concrete ratio).
func BuildV2Request(opts V2BuildInputOptions) (*V2Request, error) {
	if opts.Resolution == "" {
		opts.Resolution = "2K"
	}
	if opts.Duration == 0 {
		opts.Duration = V2DefaultDuration
	}

	content := []V2ContentItem{
		{Type: "text", Text: opts.Prompt},
	}
	for _, img := range opts.Images {
		role := img.Role
		if role == "" {
			role = V2RoleFirstFrame
		}
		content = append(content, V2ContentItem{
			Type: "image_url",
			ImageURL: &struct {
				URL  string     `json:"url"`
				Role V2ImageRole `json:"role,omitempty"`
			}{URL: img.URL, Role: role},
		})
	}
	for _, url := range opts.ReferenceVideos {
		content = append(content, V2ContentItem{
			Type:     "video_url",
			VideoURL: &struct {
				URL  string `json:"url"`
				Role string `json:"role"`
			}{URL: url, Role: "reference_video"},
		})
	}
	for _, url := range opts.ReferenceAudios {
		content = append(content, V2ContentItem{
			Type:     "audio_url",
			AudioURL: &struct {
				URL  string `json:"url"`
				Role string `json:"role"`
			}{URL: url, Role: "reference_audio"},
		})
	}

	hasFrameInput := false
	hasReferenceInput := false
	for _, item := range content {
		if item.Type != "image_url" {
			continue
		}
		if item.ImageURL == nil {
			continue
		}
		switch item.ImageURL.Role {
		case V2RoleFirstFrame, V2RoleLastFrame:
			hasFrameInput = true
		case V2RoleReferenceImage:
			hasReferenceInput = true
		}
	}
	for _, item := range content {
		if item.Type == "video_url" || item.Type == "audio_url" {
			hasReferenceInput = true
		}
	}

	req := &V2Request{
		Model:      V2ModelName,
		Content:    content,
		Resolution: opts.Resolution,
		Duration:   opts.Duration,
	}

	switch {
	case hasFrameInput:
		req.Ratio = V2RatioAdaptive
	case hasReferenceInput:
		req.Ratio = V2RatioAdaptive
	case opts.Ratio != "":
		req.Ratio = opts.Ratio
	default:
		req.Ratio = V2Ratio16x9
	}
	if opts.CallbackURL != "" {
		req.CallbackURL = opts.CallbackURL
	}

	if err := ValidateV2Request(req); err != nil {
		return nil, err
	}
	return req, nil
}

// ValidateV2Request enforces the upstream-side constraints. Returning an
// error mirrors VideoV2InputError; callers surface a Usage exit.
func ValidateV2Request(req *V2Request) error {
	if req == nil || !IsV2Model(req.Model) {
		return &V2InputError{Message: "Video Generation V2 only supports MiniMax-H3."}
	}

	textItems := 0
	images := 0
	videos := 0
	audios := 0
	firstFrames := 0
	lastFrames := 0
	referenceImages := 0

	var textBlob string
	for _, item := range req.Content {
		switch item.Type {
		case "text":
			textItems++
			textBlob = item.Text
		case "image_url":
			images++
			if item.ImageURL != nil {
				switch item.ImageURL.Role {
				case V2RoleFirstFrame:
					firstFrames++
				case V2RoleLastFrame:
					lastFrames++
				case V2RoleReferenceImage:
					referenceImages++
				default:
					return &V2InputError{Message: "MiniMax-H3 image role must be one of: first_frame, last_frame, reference_image."}
				}
			}
		case "video_url":
			videos++
			if item.VideoURL == nil || item.VideoURL.Role != "reference_video" {
				return &V2InputError{Message: "MiniMax-H3 video role must be reference_video."}
			}
		case "audio_url":
			audios++
			if item.AudioURL == nil || item.AudioURL.Role != "reference_audio" {
				return &V2InputError{Message: "MiniMax-H3 audio role must be reference_audio."}
			}
		default:
			return &V2InputError{Message: "MiniMax-H3 content items must be text, image_url, video_url, or audio_url."}
		}
	}

	if textItems == 0 {
		return &V2InputError{Message: "MiniMax-H3 requires a non-empty text content item."}
	}
	if len(textBlob) > V2MaxTextChars {
		return &V2InputError{Message: fmt.Sprintf("MiniMax-H3 text content must not exceed %d characters.", V2MaxTextChars)}
	}
	if req.Resolution != "2K" {
		return &V2InputError{Message: "MiniMax-H3 currently only supports 2K resolution."}
	}
	if req.Duration < V2MinDuration || req.Duration > V2MaxDuration {
		return &V2InputError{Message: fmt.Sprintf("MiniMax-H3 duration must be an integer from %d to %d seconds.", V2MinDuration, V2MaxDuration)}
	}
	if req.Ratio != "" && !validV2Ratio(req.Ratio) {
		return &V2InputError{Message: "MiniMax-H3 ratio must be one of: adaptive, 21:9, 16:9, 4:3, 1:1, 3:4, 9:16."}
	}

	hasFrameInput := firstFrames > 0 || lastFrames > 0
	hasReferenceInput := referenceImages > 0 || videos > 0 || audios > 0

	if firstFrames > 1 || lastFrames > 1 {
		return &V2InputError{Message: "MiniMax-H3 accepts at most one first frame and one last frame."}
	}
	if referenceImages > V2MaxReferenceImages || videos > V2MaxReferenceVideos || audios > V2MaxReferenceAudios {
		return &V2InputError{Message: fmt.Sprintf("MiniMax-H3 accepts up to %d reference images, %d reference videos, and %d reference audios.",
			V2MaxReferenceImages, V2MaxReferenceVideos, V2MaxReferenceAudios)}
	}
	if hasFrameInput && hasReferenceInput {
		return &V2InputError{Message: "MiniMax-H3 frame inputs and reference inputs cannot be used together."}
	}
	if audios > 0 && referenceImages == 0 && videos == 0 {
		return &V2InputError{Message: "MiniMax-H3 reference audio requires at least one reference image or reference video."}
	}

	isTextOnly := images == 0 && videos == 0 && audios == 0
	if isTextOnly && (req.Ratio == "" || req.Ratio == V2RatioAdaptive) {
		return &V2InputError{Message: "MiniMax-H3 text-to-video requires a concrete ratio; adaptive is not supported."}
	}
	return nil
}

func validV2Ratio(r V2Ratio) bool {
	switch r {
	case V2RatioAdaptive, V2Ratio21x9, V2Ratio16x9, V2Ratio4x3,
		V2Ratio1x1, V2Ratio3x4, V2Ratio9x16:
		return true
	}
	return false
}
