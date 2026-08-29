// Package cmdhelpers holds tiny utilities shared by every `mmx/cmd/*`
// resource package. The scaffolding step doesn't implement commands yet,
// so each RunE returns cmdhelpers.NotImplemented — wiring the tree up
// without committing to behavior. Real implementations override RunE.
package cmdhelpers

import "fmt"

// Err returns an *NotImplemented for the given command path. Each resource
// package invokes this from its RunE during the skeleton phase.
func Err(path string) error {
	return fmt.Errorf("not implemented: %s", path)
}
