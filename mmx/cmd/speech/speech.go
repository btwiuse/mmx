// Package speech implements the `mmx speech` resource: synthesize and voices.
package speech

import (
	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/cmdhelpers"
)

func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "speech",
		Short: "Speech synthesis (synthesize, voices)",
	}
	cmd.AddCommand(newSynthesizeCmd())
	cmd.AddCommand(newVoicesCmd())
	return cmd
}

func newSynthesizeCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "synthesize",
		Short: "Synchronous TTS, up to 10k chars (speech-2.8-hd / 2.6 / 02)",
		Long: `Synchronous TTS, up to 10k chars (speech-2.8-hd / 2.6 / 02).

Examples:
  mmx speech synthesize --text "Hello, world!"
  mmx speech synthesize --text "Hello, world!" --out hello.mp3
  mmx speech synthesize --text "Hello" --subtitles --out hello.mp3
  echo "Breaking news." | mmx speech synthesize --text-file - --out news.mp3
  mmx speech synthesize --text "Stream" --stream | mpv --no-terminal -`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdhelpers.Err("speech synthesize")
		},
	}
	c.Flags().String("model", "speech-2.8-hd", "Model ID")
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
			return cmdhelpers.Err("speech voices")
		},
	}
	c.Flags().String("language", "", "Filter voices by language (e.g. english, korean, japanese)")
	return c
}
