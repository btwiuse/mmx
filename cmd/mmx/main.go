// Binary entry for the mmx CLI. Wires cobra.NewRootCommand from github.com/btwiuse/mmx/mmx
// into fang.Execute so the rendered help/usage looks identical to upstream mmx-cli.
package main

import (
	"context"
	"fmt"
	"os"

	"charm.land/fang/v2"

	"github.com/btwiuse/mmx/mmx"
)

func main() {
	if err := fang.Execute(context.Background(), mmx.NewRootCommand()); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}
