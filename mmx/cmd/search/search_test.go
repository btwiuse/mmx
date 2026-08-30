package search

import (
	"testing"

	"github.com/spf13/cobra"
)

func TestRunQueryRequiresQ(t *testing.T) {
	if err := runQuery(t.Context(), newQueryCmd(), nil); err == nil {
		t.Error("expected error for missing --q")
	}
}

func TestSearchCmdHasWebAlias(t *testing.T) {
	root := NewCmd()
	for _, sub := range root.Commands() {
		if sub.Name() != "query" {
			continue
		}
		// `web` must be discoverable both as a cobra alias and as a
		// standalone command (matching upstream mmx-cli).
		found := false
		for _, a := range sub.Aliases {
			if a == "web" {
				found = true
			}
		}
		if !found {
			t.Error("search query is missing the 'web' alias")
		}
		// Sanity: also resolve via cobra.Find to be sure cobra treats
		// the alias as equivalent to the canonical name.
		if got, _, err := root.Find([]string{"web"}); err != nil || got != sub {
			t.Errorf("search web did not resolve to query (got %v, err %v)", got, err)
		}
		return
	}
	t.Fatal("search resource has no 'query' subcommand")
}

// ensure cobra import isn't shaken
var _ = cobra.Command{}
