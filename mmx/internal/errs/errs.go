// Package errs defines the CLI error type and exit codes used across the
// mmx commands. Mirrors mmx-cli/src/errors/{base,codes}.ts.
package errs

// ExitCode is the process exit status returned to the shell. Numeric values
// match upstream so scripts written against mmx-cli keep working.
type ExitCode int

const (
	Usage     ExitCode = 1
	Auth      ExitCode = 2
	Network   ExitCode = 3
	Timeout   ExitCode = 4
	NotFound  ExitCode = 5
	RateLimit ExitCode = 6
	General   ExitCode = 7
)

// CLIError is the rich error type. Message is what we print. Hint (optional)
// is appended on the next line as "Hint: …". Exit decides the process code.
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

// New constructs a *CLIError.
func New(exit ExitCode, msg string) *CLIError {
	return &CLIError{Exit: exit, Message: msg}
}

// WithHint attaches a hint to a CLIError and returns it for chaining.
func (e *CLIError) WithHint(hint string) *CLIError {
	e.Hint = hint
	return e
}
