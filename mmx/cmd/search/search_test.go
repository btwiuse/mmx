package search

import "testing"

func TestRunQueryRequiresQ(t *testing.T) {
	if err := runQuery(t.Context(), newQueryCmd(), nil); err == nil {
		t.Error("expected error for missing --q")
	}
}
