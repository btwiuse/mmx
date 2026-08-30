// Package mmx implements the mmx CLI: a Go port of the mmx-cli TypeScript
// reference at https://github.com/MiniMax-AI/cli.
//
// Use NewRootCommand to obtain the cobra command tree, then run it via
// charm.land/fang/v2 (see cmd/mmx).
package mmx

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/auth"
	"github.com/btwiuse/mmx/mmx/cmd/config"
	"github.com/btwiuse/mmx/mmx/cmd/file"
	"github.com/btwiuse/mmx/mmx/cmd/image"
	"github.com/btwiuse/mmx/mmx/cmd/quota"
	"github.com/btwiuse/mmx/mmx/cmd/search"
	"github.com/btwiuse/mmx/mmx/cmd/speech"
	"github.com/btwiuse/mmx/mmx/cmd/text"
	"github.com/btwiuse/mmx/mmx/cmd/update"
	"github.com/btwiuse/mmx/mmx/cmd/video"
	"github.com/btwiuse/mmx/mmx/cmd/vision"
	"github.com/btwiuse/mmx/mmx/internal/options"
)

// Version matches CLI_VERSION in mmx-cli/src/version.ts. It's a `var`
// (not const) so the linker can override it via -ldflags "-X"; the
// release pipeline stamps both this symbol and the one in
// mmx/internal/version/package.go.
var Version = "1.0.22"

// NewRootCommand returns the cobra command tree for the mmx CLI.
//
// Mirrors the resource layout in mmx-cli/src/registry.ts:
// auth, text, speech, image, video, search, vision, quota, config, file, update.
func NewRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "mmx <resource> <command> [flags]",
		Short: "CLI for the MiniMax AI Platform",
		Long: `mmx is a Go port of the mmx-cli reference for the MiniMax AI Platform.
Generate text, speech, images, and video; search the web; describe images;
manage files; query quota; configure auth and regions.`,
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	root.AddCommand(auth.NewCmd())
	root.AddCommand(text.NewCmd())
	root.AddCommand(speech.NewCmd())
	root.AddCommand(image.NewCmd())
	root.AddCommand(video.NewCmd())
	root.AddCommand(search.NewCmd())
	root.AddCommand(vision.NewCmd())
	root.AddCommand(quota.NewCmd())
	root.AddCommand(config.NewCmd())
	root.AddCommand(file.NewCmd())
	root.AddCommand(update.NewCmd())

	// Attach the upstream GLOBAL_OPTIONS as persistent flags on the root.
	// Cobra propagates persistent flags downward automatically, so every
	// subcommand accepts --api-key, --region, etc. without any extra wiring.
	for _, def := range options.GlobalOptions {
		bindGlobalFlag(root, def)
	}

	return root
}

// bindGlobalFlag adds a single OptionDef as a persistent flag on cmd.
func bindGlobalFlag(cmd *cobra.Command, def options.OptionDef) {
	fs := cmd.PersistentFlags()
	name, usage := splitFlag(def.Flag, def.Description)
	if placeholder := placeholderOf(def.Flag); placeholder != "" {
		// Fang renders "--name" then the description without the value
		// placeholder; upstream mmx-cli's help puts it on the same row.
		// Fold the placeholder into the first line of the description so
		// the rendered help stays useful.
		usage = fmt.Sprintf("<%s> %s", placeholder, usage)
	}

	switch {
	case def.Type == options.Array:
		fs.StringSlice(name, nil, usage)
	case def.Type == options.Number:
		fs.Int(name, 0, usage)
	case def.IsBoolean():
		fs.Bool(name, false, usage)
	default:
		fs.String(name, "", usage)
	}
	if def.Hidden && cmd.Flag(name) != nil {
		cmd.Flag(name).Hidden = true
	}
}

// placeholderOf returns the bare "<value>" or "[value]" placeholder text
// from an OptionDef.Flag (e.g. "--api-key <key>" → "key"). Returns "" when
// no placeholder is present (boolean flag).
func placeholderOf(flag string) string {
	for _, open := range []string{"<", "["} {
		start := strings.Index(flag, open)
		end := -1
		switch open {
		case "<":
			end = strings.Index(flag, ">")
		case "[":
			end = strings.Index(flag, "]")
		}
		if start >= 0 && end > start {
			return flag[start+1 : end]
		}
	}
	return ""
}

// splitFlag strips leading dashes and any "<value>" / "[value]" placeholders
// from an OptionDef.Flag, returning the bare flag name (e.g. "--api-key <key>"
// → "api-key").
func splitFlag(flag, desc string) (name, usage string) {
	name = flag
	for len(name) > 0 && name[0] == '-' {
		name = name[1:]
	}
	// Drop "<value>" / "[value]" placeholders that come after the name.
	for _, sep := range []string{" <", " ["} {
		if i := strings.Index(name, sep); i >= 0 {
			name = name[:i]
		}
	}
	return name, desc
}
