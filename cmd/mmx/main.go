// Binary entry for the mmx CLI. Delegates to github.com/btwiuse/mmx/mmx.Execute
// which wires the cobra tree into fang and renders errors as the
// upstream-shaped {error:{code,message,hint}} envelope when
// --output json is set or stdout is piped. Exit codes mirror the JS
// mmx-cli source (see mmx/internal/errs).
package main

import (
	"context"
	"os"

	"github.com/btwiuse/mmx/mmx"
)

func main() {
	os.Exit(mmx.Execute(context.Background()))
}
