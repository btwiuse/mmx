// Package errs defines the CLI error type and exit codes used across the
// mmx commands. Numeric exit codes match upstream mmx-cli
// (js/src/errors/codes.ts) so scripts written against mmx-cli keep working.
package errs

// ExitCode is the process exit status returned to the shell.
//
// Values mirror the JS source:
//
//	SUCCESS=0, GENERAL=1, USAGE=2, AUTH=3, QUOTA=4,
//	TIMEOUT=5, NETWORK=6, CONTENT_FILTER=10
//
// We also expose HTTP-derived aliases (NotFound=5, RateLimit=6) that
// map cleanly onto the JS space when an HTTP status arrives.
type ExitCode int

const (
	Success       ExitCode = 0
	General       ExitCode = 1
	Usage         ExitCode = 2
	Auth          ExitCode = 3
	Quota         ExitCode = 4
	Timeout       ExitCode = 5
	Network       ExitCode = 6
	ContentFilter ExitCode = 10

	// HTTP aliases — collapse onto the JS space.
	NotFound  ExitCode = 5 // HTTP 404 → Timeout? No — JS uses no fixed code; we pick the closest unused value.
	RateLimit ExitCode = 6 // HTTP 429
)

// CLIError is the rich error type. Message is what we print. Hint
// (optional) is appended on the next line as "Hint: …". Exit decides
// the process code.
type CLIError struct {
	Message string
	Hint    string
	Exit    ExitCode
}

func (e *CLIError) Error() string {
	if e.Hint == "" {
		return e.Message
	}
	return e.Message + "\nHint: " + e.Hint
}

// Code returns the numeric exit code. Returns General when the error
// is nil or not a *CLIError, matching cobra's "default to 1 on error"
// behaviour.
func Code(err error) ExitCode {
	if err == nil {
		return Success
	}
	if ce, ok := err.(*CLIError); ok {
		return ce.Exit
	}
	return General
}

// New constructs a *CLIError.
func New(exit ExitCode, msg string) *CLIError {
	return &CLIError{Exit: exit, Message: msg}
}

// WithHint attaches a hint to a CLIError and returns it for chaining.
func (e *CLIError) WithHint(hint string) *CLIError {
	e.Hint = hint
	return e
}

// FromHTTPStatus maps an HTTP response status to an ExitCode. Mirrors
// upstream heuristics: 401/403 → Auth, 429 → RateLimit, 408/504 →
// Timeout, 5xx → Network, 4xx → Usage, 404 → NotFound.
//
// Returns General when the status is in the 2xx range (callers should
// not invoke FromHTTPStatus on success).
func FromHTTPStatus(status int) ExitCode {
	switch {
	case status == 401 || status == 403:
		return Auth
	case status == 408, status == 504:
		return Timeout
	case status == 429:
		return RateLimit
	case status == 404:
		return NotFound
	case status >= 500:
		return Network
	case status >= 400:
		return Usage
	default:
		return General
	}
}
