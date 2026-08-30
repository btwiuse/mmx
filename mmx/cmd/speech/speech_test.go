package speech

import (
	"net/http"
	"testing"
)

func TestValidAudioFormat(t *testing.T) {
	cases := map[string]bool{
		"mp3": true, "pcm": true, "flac": true, "wav": true,
		"ogg": false, "aac": false, "": false,
	}
	for format, want := range cases {
		if got := validAudioFormat(format); got != want {
			t.Errorf("validAudioFormat(%q) = %v, want %v", format, got, want)
		}
	}
}

func TestIsHexString(t *testing.T) {
	cases := map[string]bool{
		"":     true, // empty is technically valid
		"deadbeef": true,
		"DEADBEEF": true,
		"01ab":     true,
		"0xab":     false,
		"xyz":      false,
		"hello":    false,
		"=":        false,
	}
	for s, want := range cases {
		if got := isHexString(s); got != want {
			t.Errorf("isHexString(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestExtractLanguagePrefix(t *testing.T) {
	cases := map[string]string{
		"English_Aussie_Bloke":   "English",
		"Cantonese_CuteGirl":     "Cantonese",
		"Arnold":                 "Arnold", // no underscore
		"Japanese (Kansai)_Guy":  "Japanese (Kansai)",
	}
	for voiceID, want := range cases {
		if got := extractLanguagePrefix(voiceID); got != want {
			t.Errorf("extractLanguagePrefix(%q) = %q, want %q", voiceID, got, want)
		}
	}
}

func TestFilterByLanguage(t *testing.T) {
	voices := []systemVoice{
		{VoiceID: "English_Aussie_Bloke"},
		{VoiceID: "English_Diligent_Man"},
		{VoiceID: "Korean_News_Anchor"},
		{VoiceID: "Japanese_Calm_Woman"},
		{VoiceID: "Cantonese_CuteGirl"},
	}
	filtered := filterByLanguage(voices, "english")
	if len(filtered) != 2 {
		t.Errorf("expected 2 english voices, got %d", len(filtered))
	}
	filtered = filterByLanguage(voices, "korean")
	if len(filtered) != 1 {
		t.Errorf("expected 1 korean voice, got %d", len(filtered))
	}
	filtered = filterByLanguage(voices, "no-such-lang")
	if len(filtered) != 0 {
		t.Errorf("expected 0 voices, got %d", len(filtered))
	}
}

func TestFormatSRTTime(t *testing.T) {
	cases := []struct {
		ms   float64
		want string
	}{
		{0, "00:00:00,000"},
		{1152, "00:00:01,152"},
		{3600000, "01:00:00,000"},
		{3661500, "01:01:01,500"},
	}
	for _, c := range cases {
		if got := formatSRTTime(c.ms); got != c.want {
			t.Errorf("formatSRTTime(%v) = %q, want %q", c.ms, got, c.want)
		}
	}
}

// TestSpeechCmdGenerateAlias asserts that `speech generate` resolves
// to the same command as `speech synthesize` (matching upstream
// mmx-cli, which exposes both names).
func TestSpeechCmdGenerateAlias(t *testing.T) {
	root := NewCmd()
	for _, sub := range root.Commands() {
		if sub.Name() != "synthesize" {
			continue
		}
		hasGenerate := false
		for _, a := range sub.Aliases {
			if a == "generate" {
				hasGenerate = true
			}
		}
		if !hasGenerate {
			t.Error("speech synthesize is missing the 'generate' alias")
		}
		got, _, err := root.Find([]string{"generate"})
		if err != nil || got != sub {
			t.Errorf("speech generate did not resolve to synthesize (got %v, err %v)", got, err)
		}
		return
	}
	t.Fatal("speech resource has no 'synthesize' subcommand")
}

// _ = http.MethodPost — silence unused import if not used elsewhere yet.
var _ = http.MethodPost
