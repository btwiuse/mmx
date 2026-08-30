package errs

import "testing"

func TestExitCodeMatchesJS(t *testing.T) {
	// Numeric values must match js/src/errors/codes.ts verbatim.
	cases := map[string]int{
		"Success":       0,
		"General":       1,
		"Usage":         2,
		"Auth":          3,
		"Quota":         4,
		"Timeout":       5,
		"Network":       6,
		"ContentFilter": 10,
	}
	got := map[string]int{
		"Success":       int(Success),
		"General":       int(General),
		"Usage":         int(Usage),
		"Auth":          int(Auth),
		"Quota":         int(Quota),
		"Timeout":       int(Timeout),
		"Network":       int(Network),
		"ContentFilter": int(ContentFilter),
	}
	for name, want := range cases {
		if got[name] != want {
			t.Errorf("%s = %d, want %d (JS parity broken)", name, got[name], want)
		}
	}
}

func TestCodeFromError(t *testing.T) {
	if Code(nil) != Success {
		t.Errorf("Code(nil) = %d, want Success(0)", Code(nil))
	}
	plain := &CLIError{Exit: Auth, Message: "x"}
	if Code(plain) != Auth {
		t.Errorf("Code(*CLIError) = %d, want Auth(3)", Code(plain))
	}
	// Non-CLIError falls back to General.
	if Code(stringErr("boom")) != General {
		t.Errorf("Code(other) = %d, want General(1)", Code(stringErr("boom")))
	}
}

func TestFromHTTPStatus(t *testing.T) {
	cases := map[int]int{
		401: 3, // Auth
		403: 3, // Auth
		404: 5, // NotFound
		408: 5, // Timeout
		429: 6, // RateLimit
		500: 6, // Network
		502: 6, // Network
		400: 2, // Usage
		200: 1, // General fallback
	}
	for status, want := range cases {
		if got := int(FromHTTPStatus(status)); got != want {
			t.Errorf("FromHTTPStatus(%d) = %d, want %d", status, got, want)
		}
	}
}

type stringErr string

func (s stringErr) Error() string { return string(s) }
