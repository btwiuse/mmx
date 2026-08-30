// Package speech implements the `mmx speech` resource: synthesize and voices.
package speech

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/cmdhelpers"
	"github.com/btwiuse/mmx/mmx/internal/config"
	"github.com/btwiuse/mmx/mmx/internal/errs"
	"github.com/btwiuse/mmx/mmx/internal/httpclient"
)

// NewCmd returns the `mmx speech` resource command with subcommands.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:               "speech",
		Short:             "Speech synthesis (synthesize, generate, voices)",
		PersistentPreRunE: cmdhelpers.AuthPreRun("speech"),
	}
	cmd.AddCommand(newSynthesizeCmd())
	cmd.AddCommand(newVoicesCmd())
	return cmd
}

func newSynthesizeCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "synthesize",
		Aliases: []string{"generate"},
		Short:   "Synchronous TTS, up to 10k chars (speech-2.8-hd / 2.6 / 02)",
		Long: `Synchronous TTS, up to 10k chars (speech-2.8-hd / 2.6 / 02).

Examples:
  mmx speech synthesize --text "Hello, world!"
  mmx speech synthesize --text "Hello, world!" --out hello.mp3
  mmx speech synthesize --text "Hello" --subtitles --out hello.mp3
  echo "Breaking news." | mmx speech synthesize --text-file - --out news.mp3
  mmx speech synthesize --text "Stream" --stream | mpv --no-terminal -`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSynthesize(cmd.Context(), cmd, args)
		},
	}
	c.Flags().String("model", "", "Model ID (default: speech-2.8-hd or default_speech_model)")
	c.Flags().String("text", "", "Text to synthesize")
	c.Flags().String("text-file", "", "Read text from file (use - for stdin)")
	c.Flags().String("voice", "English_expressive_narrator", "Voice ID")
	c.Flags().Float64("speed", 1, "Speech speed multiplier")
	c.Flags().Float64("volume", 1, "Volume level")
	c.Flags().Float64("pitch", 0, "Pitch adjustment")
	c.Flags().String("emotion", "", "Emotion: happy, sad, angry, fearful, disgusted, surprised, calm, fluent, whisper")
	c.Flags().Bool("text-normalization", false, "Enable Chinese/English text normalization")
	c.Flags().Bool("latex-read", false, "Read LaTeX formulas (Chinese only)")
	c.Flags().String("format", "mp3", "Audio format: mp3, pcm, flac, wav")
	c.Flags().Int("sample-rate", 32000, "Sample rate in Hz")
	c.Flags().Int("bitrate", 128000, "Bitrate in bps")
	c.Flags().Int("channels", 1, "Audio channels")
	c.Flags().String("language", "", "Language boost")
	c.Flags().Bool("subtitles", false, "Include subtitle timing data")
	c.Flags().StringSlice("pronunciation", nil, "Custom pronunciation (repeatable, from/to)")
	c.Flags().String("out", "", "Save audio to file")
	c.Flags().Bool("stream", false, "Stream raw audio to stdout")
	return c
}

func newVoicesCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "voices",
		Short: "List available system voices",
		Long: `List available system voices.

Examples:
  mmx speech voices
  mmx speech voices --language english
  mmx speech voices --language korean
  mmx speech voices --output json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runVoices(cmd.Context(), cmd)
		},
	}
	c.Flags().String("language", "", "Filter voices by language (e.g. english, korean, japanese)")
	return c
}

// ── synthesize ────────────────────────────────────────────────────────────

// speechRequest mirrors the upstream SpeechRequest shape.
type speechRequest struct {
	Model              string             `json:"model"`
	Text               string             `json:"text"`
	VoiceSetting       *voiceSetting      `json:"voice_setting,omitempty"`
	AudioSetting       *audioSetting      `json:"audio_setting,omitempty"`
	LanguageBoost      string             `json:"language_boost,omitempty"`
	PronunciationDict  *pronunciationDict `json:"pronunciation_dict,omitempty"`
	OutputFormat       string             `json:"output_format,omitempty"`
	Stream             bool               `json:"stream,omitempty"`
	SubtitleEnable     bool               `json:"subtitle_enable,omitempty"`
}

type voiceSetting struct {
	VoiceID           string  `json:"voice_id,omitempty"`
	Speed             float64 `json:"speed,omitempty"`
	Vol               float64 `json:"vol,omitempty"`
	Pitch             float64 `json:"pitch,omitempty"`
	Emotion           string  `json:"emotion,omitempty"`
	TextNormalization bool    `json:"text_normalization,omitempty"`
	LatexRead         bool    `json:"latex_read,omitempty"`
}

type audioSetting struct {
	Format     string `json:"format,omitempty"`
	SampleRate int    `json:"sample_rate,omitempty"`
	Bitrate    int    `json:"bitrate,omitempty"`
	Channel    int    `json:"channel,omitempty"`
}

type pronunciationDict struct {
	Tone []string `json:"tone,omitempty"`
}

type speechResponse struct {
	BaseResp *speechBaseResp `json:"base_resp,omitempty"`
	Data     struct {
		Audio        string `json:"audio,omitempty"`
		AudioURL     string `json:"audio_url,omitempty"`
		SubtitleFile string `json:"subtitle_file,omitempty"`
		Status       int    `json:"status"`
	} `json:"data"`
	ExtraInfo *struct {
		AudioLength                int     `json:"audio_length,omitempty"`
		AudioSampleRate            int     `json:"audio_sample_rate,omitempty"`
		AudioSize                  int     `json:"audio_size,omitempty"`
		Bitrate                    int     `json:"bitrate,omitempty"`
		WordCount                  int     `json:"word_count,omitempty"`
		InvisibleCharacterRatio    float64 `json:"invisible_character_ratio,omitempty"`
	} `json:"extra_info,omitempty"`
}

type speechBaseResp struct {
	StatusCode int    `json:"status_code"`
	StatusMsg  string `json:"status_msg,omitempty"`
}

func runSynthesize(ctx context.Context, cmd *cobra.Command, args []string) error {
	getStr := func(name string) string { return strFlag(cmd, name) }
	getInt := func(name string) int { return intFlag(cmd, name) }
	getBool := func(name string) bool { return boolFlag(cmd, name) }
	getFloat := func(name string) float64 { return floatFlag(cmd, name) }
	getSlice := func(name string) []string { return sliceFlag(cmd, name) }

	text := getStr("text")
	if text == "" && getStr("text-file") != "" {
		raw, err := readTextFromPathOrStdin(getStr("text-file"))
		if err != nil {
			return err
		}
		text = raw
	}
	if text == "" && len(args) > 0 {
		text = strings.Join(args, " ")
	}
	if text == "" {
		return errs.New(errs.Usage,
			"--text or --text-file is required").
			WithHint("mmx speech synthesize --text \"Hello\" --out hello.mp3")
	}

	cfg, err := resolveConfig(cmd)
	if err != nil {
		return err
	}

	format := strings.ToLower(getStr("format"))
	if !validAudioFormat(format) {
		return errs.New(errs.Usage,
			fmt.Sprintf("invalid --format %q (allowed: mp3, pcm, flac, wav)", format))
	}
	stream := getBool("stream")
	if stream && format != "mp3" {
		return errs.New(errs.Usage,
			"--stream requires --format mp3 (only MP3 is currently streaming-capable)")
	}

	model := getStr("model")
	if model == "" {
		model = cfg.DefaultSpeechModel
	}
	if model == "" {
		model = "speech-2.8-hd"
	}

	outPath := getStr("out")
	if outPath == "" {
		ts := time.Now().UTC().Format("2006-01-02T15-04-05")
		outPath = fmt.Sprintf("speech_%s.%s", ts, format)
	}

	body := speechRequest{
		Model: model,
		Text:  text,
		VoiceSetting: &voiceSetting{
			VoiceID:           getStr("voice"),
			Speed:             getFloat("speed"),
			Vol:               getFloat("volume"),
			Pitch:             getFloat("pitch"),
			Emotion:           getStr("emotion"),
			TextNormalization: getBool("text-normalization"),
			LatexRead:         getBool("latex-read"),
		},
		AudioSetting: &audioSetting{
			Format:     format,
			SampleRate: getInt("sample-rate"),
			Bitrate:    getInt("bitrate"),
			Channel:    getInt("channels"),
		},
		OutputFormat: "hex",
		Stream:       stream,
	}
	if v := getStr("language"); v != "" {
		body.LanguageBoost = v
	}
	if getBool("subtitles") {
		body.SubtitleEnable = true
	}
	if pron := getSlice("pronunciation"); len(pron) > 0 {
		body.PronunciationDict = &pronunciationDict{Tone: pron}
	}

	if cfg.DryRun {
		out, _ := json.MarshalIndent(map[string]any{"request": body, "out": outPath}, "", "  ")
		fmt.Fprintln(os.Stdout, string(out))
		return nil
	}

	url := strings.TrimRight(cfg.BaseURL, "/") + "/v1/t2a_v2"
	client := httpclient.New(cfg)

	if stream {
		res, err := client.Do(ctx, cfg, httpclient.RequestOptions{
			URL: url, Method: http.MethodPost, Body: body,
		})
		if err != nil {
			return err
		}
		defer res.Body.Close()
		_, err = io.Copy(os.Stdout, res.Body)
		return err
	}

	var resp speechResponse
	if err := client.RequestJSON(ctx, cfg, httpclient.RequestOptions{
		URL: url, Method: http.MethodPost, Body: body,
	}, &resp); err != nil {
		return err
	}

	if !cfg.Quiet {
		fmt.Fprintf(os.Stderr, "[Model: %s]\n", model)
	}
	if err := writeAudioOutput(&resp, outPath, cfg.Output, cfg.Quiet); err != nil {
		return err
	}

	if getBool("subtitles") && resp.Data.SubtitleFile != "" {
		return downloadSubtitles(ctx, cfg, resp.Data.SubtitleFile, outPath, cfg.Output, cfg.Quiet)
	}
	if getBool("subtitles") {
		if !cfg.Quiet {
			fmt.Fprintln(os.Stderr, "Warning: subtitles requested but not returned by API")
		}
	}
	return nil
}

// writeAudioOutput mirrors saveAudioOutput from js/src/output/audio.ts.
// When --out is provided the hex-encoded `audio` field is decoded to a file;
// otherwise the URL is printed so callers can pipe it.
func writeAudioOutput(resp *speechResponse, outPath string, outputMode string, quiet bool) error {
	if outPath == "" {
		// Shouldn't happen because we always set outPath, but be defensive.
		outPath = resp.Data.AudioURL
	}
	if outPath != "" {
		hexAudio := resp.Data.Audio
		if hexAudio == "" {
			return errs.New(errs.General,
				"API response missing audio data (audio field is empty)")
		}
		if !isHexString(hexAudio) {
			return errs.New(errs.General,
				"API returned invalid audio data (not valid hex)")
		}
		if len(hexAudio)%2 != 0 {
			return errs.New(errs.General,
				"API returned truncated audio data (odd-length hex string)")
		}
		data, err := hex.DecodeString(hexAudio)
		if err != nil {
			return errs.New(errs.General,
				fmt.Sprintf("decode audio hex: %v", err))
		}
		if err := os.WriteFile(outPath, data, 0o644); err != nil {
			return errs.New(errs.General,
				fmt.Sprintf("write audio file: %v", err))
		}
		if quiet {
			fmt.Println(outPath)
			return nil
		}
		switch outputMode {
		case "json":
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(map[string]any{
				"saved":       outPath,
				"duration_ms": resp.ExtraInfoSafe().AudioLength,
				"size_bytes":  resp.ExtraInfoSafe().AudioSize,
				"sample_rate": resp.ExtraInfoSafe().AudioSampleRate,
			})
		default:
			fmt.Printf("Saved: %s\n", outPath)
			if resp.ExtraInfoSafe().AudioLength > 0 {
				fmt.Printf("Duration: %d ms\n", resp.ExtraInfoSafe().AudioLength)
			}
			if resp.ExtraInfoSafe().AudioSize > 0 {
				fmt.Printf("Size: %d bytes\n", resp.ExtraInfoSafe().AudioSize)
			}
		}
		return nil
	}

	audioURL := resp.Data.AudioURL
	if audioURL == "" {
		audioURL = resp.Data.Audio
	}
	if quiet {
		fmt.Println(audioURL)
		return nil
	}
	switch outputMode {
	case "json":
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{
			"url":         audioURL,
			"duration_ms": resp.ExtraInfoSafe().AudioLength,
			"size_bytes":  resp.ExtraInfoSafe().AudioSize,
		})
	default:
		fmt.Println(audioURL)
	}
	return nil
}

// ExtraInfoSafe avoids nil-deref when reading ExtraInfo fields.
func (r *speechResponse) ExtraInfoSafe() *struct {
	AudioLength             int     `json:"audio_length,omitempty"`
	AudioSampleRate         int     `json:"audio_sample_rate,omitempty"`
	AudioSize               int     `json:"audio_size,omitempty"`
	Bitrate                 int     `json:"bitrate,omitempty"`
	WordCount               int     `json:"word_count,omitempty"`
	InvisibleCharacterRatio float64 `json:"invisible_character_ratio,omitempty"`
} {
	if r.ExtraInfo == nil {
		return &struct {
			AudioLength             int     `json:"audio_length,omitempty"`
			AudioSampleRate         int     `json:"audio_sample_rate,omitempty"`
			AudioSize               int     `json:"audio_size,omitempty"`
			Bitrate                 int     `json:"bitrate,omitempty"`
			WordCount               int     `json:"word_count,omitempty"`
			InvisibleCharacterRatio float64 `json:"invisible_character_ratio,omitempty"`
		}{}
	}
	return r.ExtraInfo
}

func downloadSubtitles(ctx context.Context, cfg *config.Resolved, url, baseOutPath, outputMode string, quiet bool) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return errs.New(errs.General, fmt.Sprintf("build subtitle request: %v", err))
	}
	client := &http.Client{Timeout: time.Duration(cfg.Timeout) * time.Second}
	res, err := client.Do(req)
	if err != nil {
		if !quiet {
			fmt.Fprintf(os.Stderr, "Warning: failed to download subtitles: %v\n", err)
		}
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		if !quiet {
			fmt.Fprintf(os.Stderr, "Warning: subtitle download returned HTTP %d\n", res.StatusCode)
		}
		return nil
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil
	}
	var subtitleArray []struct {
		Text      string  `json:"text"`
		TimeBegin float64 `json:"time_begin"`
		TimeEnd   float64 `json:"time_end"`
	}
	if err := json.Unmarshal(body, &subtitleArray); err != nil || len(subtitleArray) == 0 {
		return nil
	}
	srtPath := baseOutPath
	if ext := filepath.Ext(srtPath); ext != "" {
		srtPath = srtPath[:len(srtPath)-len(ext)] + ".srt"
	} else {
		srtPath += ".srt"
	}
	var sb strings.Builder
	for i, s := range subtitleArray {
		if i > 0 {
			sb.WriteString("\n\n")
		}
		sb.WriteString(strconv.Itoa(i + 1))
		sb.WriteString("\n")
		sb.WriteString(formatSRTTime(s.TimeBegin))
		sb.WriteString(" --> ")
		sb.WriteString(formatSRTTime(s.TimeEnd))
		sb.WriteString("\n")
		sb.WriteString(s.Text)
	}
	if err := os.WriteFile(srtPath, []byte(sb.String()), 0o644); err != nil {
		return nil
	}
	if !quiet {
		fmt.Printf("Subtitles: %s\n", srtPath)
	}
	return nil
}

func formatSRTTime(ms float64) string {
	totalMs := int64(ms)
	h := totalMs / 3600000
	m := (totalMs % 3600000) / 60000
	s := (totalMs % 60000) / 1000
	msRem := totalMs % 1000
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, msRem)
}

func isHexString(s string) bool {
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'f':
		case c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}

func validAudioFormat(f string) bool {
	for _, ok := range []string{"mp3", "pcm", "flac", "wav"} {
		if f == ok {
			return true
		}
	}
	return false
}

// ── voices ─────────────────────────────────────────────────────────────────

type voiceListResponse struct {
	SystemVoice []systemVoice `json:"system_voice"`
	BaseResp    *speechBaseResp `json:"base_resp,omitempty"`
}

type systemVoice struct {
	VoiceID     string   `json:"voice_id"`
	VoiceName   string   `json:"voice_name,omitempty"`
	Description []string `json:"description,omitempty"`
}

func runVoices(ctx context.Context, cmd *cobra.Command) error {
	cfg, err := resolveConfig(cmd)
	if err != nil {
		return err
	}

	if cfg.DryRun {
		out, _ := json.MarshalIndent(map[string]any{"request": map[string]string{"voice_type": "system"}}, "", "  ")
		fmt.Fprintln(os.Stdout, string(out))
		return nil
	}

	url := strings.TrimRight(cfg.BaseURL, "/") + "/v1/get_voice"
	client := httpclient.New(cfg)
	var resp voiceListResponse
	if err := client.RequestJSON(ctx, cfg, httpclient.RequestOptions{
		URL: url, Method: http.MethodPost, Body: map[string]string{"voice_type": "system"},
	}, &resp); err != nil {
		return err
	}

	voices := resp.SystemVoice
	language := strFlag(cmd, "language")
	if language != "" {
		voices = filterByLanguage(voices, language)
	}

	switch cfg.Output {
	case "json":
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(voices)
	default:
		sort.Slice(voices, func(i, j int) bool { return voices[i].VoiceID < voices[j].VoiceID })
		for _, v := range voices {
			name := ""
			if v.VoiceName != "" {
				name = " (" + v.VoiceName + ")"
			}
			fmt.Printf("  %s%s\n", v.VoiceID, name)
			if len(v.Description) > 0 {
				fmt.Printf("    %s\n", strings.Join(v.Description, "; "))
			}
		}
	}
	return nil
}

// filterByLanguage matches upstream's prefix-based filter. The voice_id is
// `<Language>_<Name>` so we compare the leading language token.
func filterByLanguage(voices []systemVoice, language string) []systemVoice {
	lang := strings.ToLower(language)
	out := make([]systemVoice, 0, len(voices))
	for _, v := range voices {
		voiceLang := strings.ToLower(extractLanguagePrefix(v.VoiceID))
		if voiceLang == lang {
			out = append(out, v)
			continue
		}
		if strings.HasPrefix(voiceLang, lang+"_") || strings.HasPrefix(voiceLang, lang+" (") {
			out = append(out, v)
		}
	}
	return out
}

func extractLanguagePrefix(voiceID string) string {
	idx := strings.Index(voiceID, "_")
	if idx == -1 {
		return voiceID
	}
	return voiceID[:idx]
}

// ── shared helpers ────────────────────────────────────────────────────────

func readTextFromPathOrStdin(path string) (string, error) {
	if path == "" {
		return "", errs.New(errs.Usage, "empty text-file path")
	}
	if path == "-" {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", errs.New(errs.Network, fmt.Sprintf("read stdin: %v", err))
		}
		return string(b), nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", errs.New(errs.NotFound, fmt.Sprintf("read text-file: %v", err))
	}
	return string(b), nil
}

func resolveConfig(cmd *cobra.Command) (*config.Resolved, error) {
	return config.Resolve(config.Flags{
		APIKey:         strFlag(cmd.Root(), "api-key"),
		Region:         strFlag(cmd.Root(), "region"),
		BaseURL:        strFlag(cmd.Root(), "base-url"),
		Output:         strFlag(cmd.Root(), "output"),
		Timeout:        intFlag(cmd.Root(), "timeout"),
		Quiet:          boolFlag(cmd.Root(), "quiet"),
		Verbose:        boolFlag(cmd.Root(), "verbose"),
		NoColor:        boolFlag(cmd.Root(), "no-color"),
		DryRun:         boolFlag(cmd.Root(), "dry-run"),
		NonInteractive: boolFlag(cmd.Root(), "non-interactive"),
	})
}

// ── string / int / float / bool flag getters used across this package ──

func strFlag(cmd *cobra.Command, name string) string {
	if cmd == nil {
		return ""
	}
	if v, err := cmd.Flags().GetString(name); err == nil {
		return v
	}
	return ""
}

func intFlag(cmd *cobra.Command, name string) int {
	if cmd == nil {
		return 0
	}
	if v, err := cmd.Flags().GetInt(name); err == nil {
		return v
	}
	return 0
}

func floatFlag(cmd *cobra.Command, name string) float64 {
	if cmd == nil {
		return 0
	}
	if v, err := cmd.Flags().GetFloat64(name); err == nil {
		return v
	}
	return 0
}

func boolFlag(cmd *cobra.Command, name string) bool {
	if cmd == nil {
		return false
	}
	if v, err := cmd.Flags().GetBool(name); err == nil {
		return v
	}
	return false
}

func sliceFlag(cmd *cobra.Command, name string) []string {
	if cmd == nil {
		return nil
	}
	if v, err := cmd.Flags().GetStringSlice(name); err == nil {
		return v
	}
	return nil
}
