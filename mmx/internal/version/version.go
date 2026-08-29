// Package version exposes the mmx binary's semantic version.
//
// Set the value via the linker:
//
//	go build -ldflags "-X github.com/btwiuse/mmx/mmx/internal/version.Version=1.0.22"
//
// Until that's wired up in CI (see release pipeline), the variable
// defaults to "dev" so `mmx --version` prints "mmx dev".
package version

const Version = "1.0.22"
