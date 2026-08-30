// Package update implements the `mmx update` resource.
//
// Self-update uses github.com/creativeprojects/go-selfupdate to fetch
// the latest GitHub release of github.com/btwiuse/mmx, optionally asks
// the user to confirm, then replaces the running binary in-place.
//
// Authentication: anonymous access to public repositories works, but
// rate limits kick in fast. We honor these tokens (highest priority
// first):
//   - MMX_GITHUB_TOKEN
//   - GITHUB_TOKEN
//   - GH_TOKEN
package update

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/creativeprojects/go-selfupdate"
	goversion "github.com/hashicorp/go-version"
	"github.com/spf13/cobra"

	mmxver "github.com/btwiuse/mmx/mmx/internal/version"
)

const (
	repoOwner = "btwiuse"
	repoName  = "mmx"
)

// NewCmd returns the `mmx update` resource command with subcommands.
func NewCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "update",
		Short: "Update mmx to a newer version",
		Long: `Update mmx to a newer version.

By default this fetches the latest GitHub release of
github.com/btwiuse/mmx and replaces the running binary in-place.
Pass --check to only print the latest version without downloading.

For unauthenticated requests, GitHub rate limits will eventually kick
in. Set one of MMX_GITHUB_TOKEN, GITHUB_TOKEN, or GH_TOKEN to raise
that ceiling.

Examples:
  mmx update
  mmx update --check
  mmx update --version v1.0.23
  mmx update --force  # skip the "already on latest" short-circuit`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUpdate(cmd)
		},
	}
	c.Flags().Bool("check", false, "Print the latest version without installing it")
	c.Flags().String("version", "", "Upgrade to a specific version (e.g. v1.0.23)")
	c.Flags().Bool("force", false, "Install even if the running binary is the latest published")
	return c
}

// runUpdate drives the self-update flow. It mirrors mmx-cli's update
// command: detect, then replace.
func runUpdate(cmd *cobra.Command) error {
	check, _ := cmd.Flags().GetBool("check")
	pinVer, _ := cmd.Flags().GetString("version")
	force, _ := cmd.Flags().GetBool("force")

	token := pickToken()
	source, err := selfupdate.NewGitHubSource(selfupdate.GitHubConfig{
		APIToken: token,
	})
	if err != nil {
		return fmt.Errorf("build source: %w", err)
	}
	updater, err := selfupdate.NewUpdater(selfupdate.Config{Source: source})
	if err != nil {
		return fmt.Errorf("build updater: %w", err)
	}
	repo := selfupdate.NewRepositorySlug(repoOwner, repoName)

	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}

	out := cmd.OutOrStdout()
	current := cleanSemver(mmxver.Version)
	fmt.Fprintf(out, "Current: %s\n", current)

	var latest string
	if pinVer != "" {
		rel, found, e := updater.DetectVersion(ctx, repo, pinVer)
		if e != nil {
			return fmt.Errorf("lookup version %s: %w", pinVer, e)
		}
		if !found || rel == nil {
			return fmt.Errorf("version %s not found", pinVer)
		}
		latest = rel.Version()
	} else {
		rel, found, e := updater.DetectLatest(ctx, repo)
		if e != nil {
			return fmt.Errorf("lookup latest: %w", e)
		}
		if !found || rel == nil {
			return fmt.Errorf("no release published yet; pin --version vX.Y.Z to upgrade to a specific build")
		}
		latest = rel.Version()
	}
	fmt.Fprintf(out, "Latest:  %s\n", latest)

	// "Up to date" means current >= latest. Anything strictly below
	// latest is a real upgrade.
	if greaterOrEqual(current, latest) {
		if check {
			fmt.Fprintln(out, "Already on the latest version.")
			return nil
		}
		if !force {
			fmt.Fprintln(out, "Already on the latest version. Use --force to reinstall.")
			return nil
		}
		fmt.Fprintln(out, "Reinstalling at user's request.")
	} else if check {
		fmt.Fprintln(out, "Update available.")
		return nil
	}

// UpdateSelf needs `current` to compare against the upstream version;
// pass our semver-normalised form.
	rel, err := updater.UpdateSelf(ctx, cleanSemver(current), repo)
	if err != nil {
		return fmt.Errorf("update failed: %w", err)
	}
	fmt.Fprintf(out, "Updated to %s\n", rel.Version())
	return nil
}

// cleanSemver strips a leading 'v' so go-version parses our internal
// constant. The upstream pipeline tags releases as v1.0.22; the in-tree
// version variable carries the same string but might not include the
// 'v' prefix.
func cleanSemver(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	if !strings.HasPrefix(s, "v") {
		return "v" + s
	}
	return s
}

// greaterOrEqual reports whether a ≥ b under semver. Returns false when
// either side is unparseable so the caller treats "unparseable" as
// "older than the running binary".
func greaterOrEqual(a, b string) bool {
	pa, errA := goversion.NewVersion(cleanSemver(a))
	pb, errB := goversion.NewVersion(cleanSemver(b))
	if errA != nil || errB != nil {
		return false
	}
	return pa.GreaterThanOrEqual(pb)
}

// pickToken returns the best available GitHub token from the standard env
// vars; returns "" when none are set (public repositories can be
// fetched anonymously).
func pickToken() string {
	for _, k := range []string{"MMX_GITHUB_TOKEN", "GITHUB_TOKEN", "GH_TOKEN"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

// silence unused-import hints if io / cobra change shape.
var _ io.Writer = (*os.File)(nil)
