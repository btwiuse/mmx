# WASM compatibility audit

Audit of `./cmd/mmx` against `GOOS=js GOARCH=wasm`. The binary
compiles cleanly and the most common code paths (help, JSON
output, config show, export-schema, dry-run, no-creds error
envelope) run correctly when embedded in Node.js with the Go
`wasm_exec.js` runtime.

## Build

```bash
GOOS=js GOARCH=wasm go build -o /tmp/mmx.wasm ./cmd/mmx
# 19,751,746 bytes
```

`go vet` clean. No build-tag tweaks required.

## Direct deps (non-stdlib)

| Module | WASM-safe? | Notes |
|---|---|---|
| `charm.land/fang/v2` | yes | only uses `os/signal.NotifyContext` which is a no-op on wasm |
| `github.com/creativeprojects/go-selfupdate` | partial | compiles, but the binary-replace path is meaningless on wasm |
| `github.com/hashicorp/go-version` | yes | pure-Go semver |
| `github.com/spf13/cobra` | yes | pure-Go |

## Transitive deps that warrant attention

| Module | Status | Notes |
|---|---|---|
| `github.com/charmbracelet/{colorprofile,ultraviolet,x/ansi,x/exp/charmtone,x/term}` | yes | TUI primitives; render ANSI escapes on wasm |
| `github.com/charmbracelet/x/{termios,windows}` | wasm-noop | tag-gated, dropped by GOOS=js |
| `golang.org/x/sys/unix` | dropped on wasm | GOOS=js uses the js syscall shim instead |
| `golang.org/x/crypto/{openpgp,ssh,...}` | yes | pulled in by go-selfupdate; pure-Go, but unused on wasm |
| `golang.org/x/oauth2` | yes | pure-Go |
| `github.com/google/go-github/v86` | yes | used by go-selfupdate for the GitHub source; not invoked on wasm |
| `github.com/Masterminds/semver/v3` | yes | pure-Go |
| `github.com/clipperhouse/{displaywidth,uax29/v2}` | yes | unicode helpers used by lipgloss for width calc |
| `github.com/muesli/{mango,mango-cobra,mango-pflag,roff}` | yes | used by fang for man-page generation only |
| `code.gitea.io/sdk/gitea` | yes | pulled in by go-selfupdate; unused unless Gitea source selected |

## Verified-working commands under wasm

Tested in Node.js 26.7 with the standard `wasm_exec.js` shim:

* `mmx --help` — exit 0, full help text
* `mmx --output json auth status` (no creds) — exit 3, JSON envelope
* `mmx config show --output json` — exit 0, structured JSON
* `mmx config export-schema --quiet` — exit 0, OpenAI-shape schema list
* `mmx --output json --api-key sk-... text chat --message hi --dry-run` — exit 0, request body

## Known runtime caveats

* **`auth login` works on wasm without crashing.** The `OpenBrowser` helper detects `runtime.GOOS == "js"` and returns nil without spawning anything; `DeviceCodeLoginAt` then unconditionally prints the verification URL + user code to stderr so the user can copy/paste into a browser tab. The OAuth polling loop itself is pure HTTP, so it works on wasm unchanged.
* **`update` will not work.** Self-update downloads a tarball/zip and replaces the binary in place. On wasm there's no binary path to replace. Compiles, but the actual update logic will fail. Defer to a host-side "swap wasm module" mechanism if you want updates in-browser.
* **`net/http` requires the host to provide a `fetch` polyfill.** Go's `js` syscall layer delegates to `globalThis.fetch`. Modern browsers and Node 22+ provide this. Older runtimes (Node 16, embedded jsdom) need a polyfill.
* **Filesystem:** `os.UserHomeDir()` on wasm returns `/home/web_user` or similar. `~/.mmx/config.json` paths may not be writable. Use `MMX_CONFIG_DIR` env var to redirect.
* **TTY detection:** `os.Stdout.Stat()` reports `ModeCharDevice == false` in browsers and Node pipes. That means `--output json` activates automatically when stdout is piped — same as native. Confirmed working.
* **`fang`'s `Signal.NotifyContext` is a no-op** on wasm. Ctrl+C in a browser tab is handled by the host (the tab stops); Go can't intercept it.
* **`os.Signal` blocks aren't reachable**, so any code path that traps SIGINT/SIGTERM becomes inert. Doesn't affect normal CLI use; matters if you embed mmx in a long-running process.

## Bundle size

`/tmp/mmx.wasm`: ~19.7 MB uncompressed. After wasm-opt + gzip typically
4-6 MB. Comparable to other Go CLI wasm builds (hush is ~7 MB
uncompressed). For browser embedding, run a `wasm-opt -Oz` pass and
serve with gzip content-encoding.

## Embedding recipe

```js
import fs from 'fs';
import { Go } from './wasm_exec.js'; // from golang.org/toolchain

const wasmBytes = fs.readFileSync('mmx.wasm');
const go = new Go();
go.argv = ['js', '--output', 'json', 'auth', 'status'];
go.env = { MMX_CONFIG_DIR: '/userdata/.mmx' };

const result = await WebAssembly.instantiate(wasmBytes, go.importObject);
await go.run(result.instance);
```

The Go runtime is single-shot (re-runs require a fresh instantiation)
because `os.Exit` tears down the wasm instance. For an embedder that
needs repeated invocations, re-instantiate per call.
