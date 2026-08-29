// Binary entry for the mmx CLI. Wires cobra.NewRootCommand from github.com/btwiuse/mmx/mmx
// into fang.Execute so the rendered help/usage looks identical to upstream mmx-cli.
//
// The Version field is set explicitly to our internal version package
// (rather than letting fang pick it up from build info) so the value is
// always correct regardless of how the binary was built.
package main

import (
	"context"
	"fmt"
	"os"

	"charm.land/fang/v2"

	"github.com/btwiuse/mmx/mmx"
)

func main() {
	root := mmx.NewRootCommand()

	if err := fang.Execute(
		context.Background(),
		root,
		fang.WithVersion(mmx.Version),
	); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}
