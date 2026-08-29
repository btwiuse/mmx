// Package text implements the `mmx text` resource: chat and repl.
package text

import (
	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/cmdhelpers"
)

// NewCmd returns the `mmx text` resource command with subcommands attached.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "text",
		Short: "Text generation (chat)",
	}
	cmd.AddCommand(newChatCmd())
	cmd.AddCommand(newReplCmd())
	return cmd
}

func newChatCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "chat",
		Short: "Send a chat completion (MiniMax Messages API)",
		Long: `Send a chat completion (MiniMax Messages API).

Examples:
  mmx text chat --message "What is MiniMax?"
  mmx text chat --model MiniMax-M3 --system "You are a coding assistant." --message "Write fizzbuzz in Python"
  mmx text chat --message "Hello" --message "assistant:Hi!" --message "How are you?"
  cat conversation.json | mmx text chat --messages-file - --stream
  mmx text chat --message "Hello" --output json`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdhelpers.Err("text chat")
		},
	}
	c.Flags().String("model", "MiniMax-M3", "Model ID")
	c.Flags().StringSlice("message", nil, "Message text (repeatable, prefix role: to set role)")
	c.Flags().String("messages-file", "", "JSON file with messages array (use - for stdin)")
	c.Flags().String("system", "", "System prompt")
	c.Flags().Int("max-tokens", 4096, "Maximum tokens to generate")
	c.Flags().Float64("temperature", 0, "Sampling temperature (0.0, 1.0]")
	c.Flags().Float64("top-p", 0, "Nucleus sampling threshold")
	c.Flags().Bool("stream", false, "Stream response tokens (default: on in TTY)")
	c.Flags().StringSlice("tool", nil, "Tool definition as JSON or file path (repeatable)")
	c.Flags().String("prompt", "", "Alias for --message")
	c.Flags().MarkDeprecated("prompt", "use --message instead")
	return c
}

func newReplCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "repl",
		Short: "Start an interactive multi-turn chat session",
		Long: `Start an interactive multi-turn chat session.

Slash commands:
  /exit    Exit the conversation
  /clear   Clear conversation history (keeps system prompt)
  /system  Show or set the system prompt
  /model   Show or set the model
  /save    Save conversation to a JSON file
  /help    Show available slash commands
  /history Show conversation messages with content preview

Examples:
  mmx text repl
  mmx text repl --model MiniMax-M3 --system "You are a coding assistant."
  mmx text repl --temperature 0.7 --max-tokens 8192`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdhelpers.Err("text repl")
		},
	}
	c.Flags().String("model", "MiniMax-M3", "Model ID")
	c.Flags().String("system", "", "System prompt")
	c.Flags().Int("max-tokens", 4096, "Maximum tokens per response")
	c.Flags().Float64("temperature", 0, "Sampling temperature (0.0, 1.0]")
	c.Flags().Float64("top-p", 0, "Nucleus sampling threshold")
	return c
}
