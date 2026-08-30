// Package version exposes the mmx binary's semantic version.
//
// Set the value via the linker:
//
//	go build -ldflags "-X github.com/btwiuse/mmx/mmx/internal/version.Version=1.0.22"
//
// The release pipeline at .github/workflows/release.yml wires this so
// that the version stamped into the binary matches the release tag.
package version

// Version is a var (not const) because go's -ldflags -X only overrides
// string variables, not constants.
var Version = "1.0.22"
