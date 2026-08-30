package update

import (
	"testing"
)

func TestPickTokenPrefersMMXFirst(t *testing.T) {
	t.Setenv("MMX_GITHUB_TOKEN", "mmx")
	t.Setenv("GITHUB_TOKEN", "gh")
	t.Setenv("GH_TOKEN", "gh-server")
	if got := pickToken(); got != "mmx" {
		t.Errorf("pickToken = %q, want mmx", got)
	}
}

func TestPickTokenFallsThroughGITHUBToGH(t *testing.T) {
	t.Setenv("MMX_GITHUB_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "gh")
	t.Setenv("GH_TOKEN", "gh-server")
	if got := pickToken(); got != "gh" {
		t.Errorf("pickToken = %q, want gh", got)
	}
	t.Setenv("GITHUB_TOKEN", "")
	if got := pickToken(); got != "gh-server" {
		t.Errorf("pickToken = %q, want gh-server", got)
	}
}

func TestPickTokenEmptyWhenNoneSet(t *testing.T) {
	t.Setenv("MMX_GITHUB_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	if got := pickToken(); got != "" {
		t.Errorf("pickToken = %q, want empty", got)
	}
}

func TestCleanSemver(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", ""},
		{"1.0.0", "v1.0.0"},
		{"v1.0.0", "v1.0.0"},
		{" 2.1 ", "v2.1"},
	}
	for _, c := range cases {
		if got := cleanSemver(c.in); got != c.want {
			t.Errorf("cleanSemver(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestLessOrEqual(t *testing.T) {
	cases := []struct {
		name       string
		a, b       string
		want       bool
	}{
		{"eq", "v1.0.0", "v1.0.0", true},
		{"less-patch", "v1.0.0", "v1.0.1", true},
		{"greater-patch", "v1.0.1", "v1.0.0", false},
		{"less-minor", "v0.9.0", "v1.0.0", true},
		{"greater-major", "v2.0.0", "v1.99.99", false},
		{"garbage-a", "garbage", "v1.0.0", false},
		{"garbage-b", "v1.0.0", "garbage", false},
		// Mixed prefix: cleanSemver prepends "v" so both normalize.
		{"current-with-v-latest-without", "v0.1.0", "0.1.0", true},
		{"current-without-v-latest-with", "0.1.0", "v0.1.0", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := lessOrEqual(c.a, c.b); got != c.want {
				t.Errorf("%s vs %s: got %v want %v", c.a, c.b, got, c.want)
			}
		})
	}
}
