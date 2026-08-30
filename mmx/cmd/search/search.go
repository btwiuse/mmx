// Package search implements the `mmx search` resource.
package search

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/cmdhelpers"
	"github.com/btwiuse/mmx/mmx/internal/config"
	"github.com/btwiuse/mmx/mmx/internal/errs"
	"github.com/btwiuse/mmx/mmx/internal/httpclient"
)

// NewCmd returns the `mmx search` resource command with subcommands.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:               "search",
		Short:             "Web search (query, web)",
		PersistentPreRunE: cmdhelpers.AuthPreRun("search"),
	}
	cmd.AddCommand(newQueryCmd())
	return cmd
}

func newQueryCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "query",
		Aliases: []string{"web"},
		Short:   "Search the web via MiniMax",
		Long: `Search the web via MiniMax.

Note: the underlying /v1/coding_plan/search API returns at most 10
results per call and does not currently support pagination, so
refining your --q is the only way to see different results.

Examples:
  mmx search query --q "MiniMax AI"
  mmx search query --q "latest news" --output json`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runQuery(cmd.Context(), cmd, args)
		},
	}
	c.Flags().String("q", "", "Search query string")
	c.Flags().String("query", "", "Alias for --q")
	c.Flags().MarkHidden("query")
	return c
}

// ── types ──────────────────────────────────────────────────────────────────

type searchResult struct {
	Title   string `json:"title"`
	Link    string `json:"link"`
	Snippet string `json:"snippet"`
	Date    string `json:"date"`
}

type searchResponse struct {
	Organic []searchResult `json:"organic"`
}

func runQuery(ctx context.Context, cmd *cobra.Command, args []string) error {
	q := strFlag(cmd, "q")
	if q == "" {
		q = strFlag(cmd, "query") // hidden alias
	}
	if q == "" && len(args) > 0 {
		q = strings.Join(args, " ")
	}
	if q == "" {
		return errs.New(errs.Usage, "--q is required").
			WithHint("mmx search query --q \"your search query\"")
	}

	cfg, err := resolveConfig(cmd)
	if err != nil {
		return err
	}
	if cfg.DryRun {
		out, _ := json.MarshalIndent(map[string]any{"request": map[string]string{"q": q}}, "", "  ")
		fmt.Fprintln(os.Stdout, string(out))
		return nil
	}

	url := strings.TrimRight(cfg.BaseURL, "/") + "/v1/coding_plan/search"
	client := httpclient.New(cfg)
	var resp searchResponse
	if err := client.RequestJSON(ctx, cfg, httpclient.RequestOptions{
		URL: url, Method: http.MethodPost, Body: map[string]string{"q": q},
	}, &resp); err != nil {
		return err
	}

	results := resp.Organic
	if results == nil {
		results = []searchResult{}
	}

	switch cfg.Output {
	case "json":
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(resp)
	default:
		if cfg.Quiet {
			for _, r := range results {
				fmt.Printf("%s\t%s\n", r.Title, r.Link)
			}
			return nil
		}
		if len(results) == 0 {
			fmt.Println("No results found.")
			return nil
		}
		for _, r := range results {
			fmt.Println(r.Title)
			fmt.Printf("  %s\n", r.Link)
			if r.Snippet != "" {
				fmt.Printf("  %s\n", r.Snippet)
			}
			if r.Date != "" {
				fmt.Printf("  %s\n", r.Date)
			}
			fmt.Println()
		}
	}
	return nil
}

// ── config glue ───────────────────────────────────────────────────────────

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

func boolFlag(cmd *cobra.Command, name string) bool {
	if cmd == nil {
		return false
	}
	if v, err := cmd.Flags().GetBool(name); err == nil {
		return v
	}
	return false
}

// _ = http.MethodPost — silence unused-import warning if not used elsewhere.
var _ = http.MethodPost
