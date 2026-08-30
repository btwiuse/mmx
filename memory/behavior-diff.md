# Behavior diff: ./cmd/mmx (Go) vs /opt/homebrew/bin/mmx (JS, mmx-cli 1.0.22)

Side-by-side comparison of the two binaries on the same machine. Built
`./cmd/mmx` with `go build -o /tmp/mmx-go ./cmd/mmx`. JS binary at
`/opt/homebrew/bin/mmx` symlinks to `../lib/node_modules/mmx-cli/dist/mmx.mjs`.
Both report `mmx 1.0.22`.

## Status (2026-08-30)

All gaps from the initial audit have been closed. Convergence
verified by `/tmp/conv2.sh` (no-creds paths) and `/tmp/conv3.sh`
(unknown commands, missing args, auth login variants, flag
validation, output modes). 18 packages, 0 failures.

## Resource auto-forwarding

JS auto-forwards single-child resources (`mmx quota` → `mmx quota show`,
`mmx image` → `mmx image generate`) — see js/src/registry.ts:94. Multi-child
resources (`mmx text`, `mmx video`) instead throw `CLIError("Unknown
command", ExitCode.USAGE)`.

Go mirrors both via `autoForwardSingleChild` in `mmx/mmx.go`:

* Single-child resource: a synthetic `RunE` is installed that
  re-invokes the only child after firing its `PersistentPreRunE`
  chain (so the auth check still runs).
* Multi-child resource: a synthetic `RunE` returns
  `errs.New(errs.Usage, "Unknown command: mmx <resource>…")`.

## Lenient flag parsing

JS's `parseFlags` silently ignores unknown flag names; cobra errors
out. To match JS, we set `ParseErrorsWhitelist.UnknownFlags = true`
on every flag set in the tree (root + every leaf). Unknown flag
names no longer abort; the auth check fires afterwards and the user
sees the canonical no-creds / API error. Matches JS exit code 3.

## `auth login --non-interactive`

Without `--api-key`, the OAuth device flow would open a browser and
block — catastrophic in CI. The fix is in `mmx/cmd/auth/auth.go:runLogin`:
when `--non-interactive` is set and no `--api-key` is supplied,
return `errs.New(errs.Usage, "--api-key is required in
non-interactive mode.")` so scripts fail fast with exit 2.

## `config set` flag validation

Validation errors used to use `fmt.Errorf` which collapses to exit 1.
Switched to `errs.New(errs.Usage, …)` so the exit code matches JS's
ExitCode.USAGE=2.

## Top-level shape

| Aspect | Go | JS |
|---|---|---|
| Banner | prose paragraph | ASCII art `███╗   ███╗...` |
| Top-level command count | 14 (resources + `completion` + `help`) | 11 resources |
| Usage line | `mmx <resource> <command> [command] [--flags]` | `mmx <resource> <command> [flags]` |
| Resource listing | `auth / text / speech / image / video / search / vision / quota / config / file / update` + `completion` + `help` | same 11 resources, no completion/help subtrees |
| Global flag list | identical 12 flags | identical 12 flags |
| `--version` output | `mmx version 1.0.22` | `mmx 1.0.22` |
| Help writer | fang (centred banners, padded columns) | hand-rolled (left-aligned plain text) |

Go adds `completion {bash,fish,powershell,zsh}` and `help [command]`
that the JS binary does not have. JS has neither; running
`mmx completion` returns a USAGE error.

## Resource / subcommand tree

Diffs only; shared leaves not listed.

* `search` — JS exposes `search query` AND `search web`. Go has
  `search query` with `Aliases: ["web"]` so `search web` resolves to
  the same command. **Match.**
* `speech` — JS exposes `synthesize`, `generate`, `voices`. Go has
  `synthesize` (with `Aliases: ["generate"]`) and `voices`.
  **Match.**
* `video` — both have `generate / task get / download`. Match.
* `auth / text / image / vision / quota / config / file / update` —
  subcommand trees match.

## Exit codes

Converged. Constants in `mmx/internal/errs/errs.go` mirror
`js/src/errors/codes.ts` exactly:

| Meaning | JS | Go |
|---|---|---|
| SUCCESS | 0 | 0 |
| GENERAL | 1 | 1 |
| USAGE | 2 | 2 |
| AUTH (no creds) | 3 | 3 |
| QUOTA | 4 | 4 |
| TIMEOUT | 5 | 5 |
| NETWORK | 6 | 6 |
| CONTENT_FILTER | 10 | 10 |

Routing is centralised in `mmx.Execute` (mmx/mmx.go) which calls
`errs.Code(err)` after fang returns. Resource-level
`PersistentPreRunE` (`cmdhelpers.AuthPreRun`) ensures the
"no credentials" error fires before per-flag validation — mirrors
JS `ensureAuth()` in `js/src/main.ts:94`.

## Error envelope shape

Converged. `mmx/internal/output/output.go:WriteError` emits
`{error:{code,message,hint}}` whenever `--output json` is set or
stdout is not a TTY (matches JS detection). Text mode uses fang's
styled ERROR box, augmented with a `Hint: …` line. Example:

```json
{
  "error": {
    "code": 3,
    "message": "No credentials found.",
    "hint": "Looked for credentials in: /tmp/xxx/config.json\nLog in:          mmx auth login\nPass per-call:   --api-key sk-xxxxx\nOr set env var:  MMX_CONFIG_DIR=/path/to/.mmx"
  }
}
```

## `auth status` no-creds

Converged exit code (3). Text mode keeps the friendly `Not logged in.`
body followed by login hints so interactive users still see the
"mmx auth login" guidance; JSON mode emits the upstream envelope.
The Go behaviour is friendlier than JS for text mode and matches JS
for JSON mode.

## `update`

JS behaviour: `update` is informational only, prints
`Current version: 1.0.22` + `npm update -g mmx-cli`. No flags.

Go behaviour: real self-update via `go-selfupdate`; adds
`--check` (boolean), `--force`, `--version vX.Y.Z`. The
"already on latest" message distinguishes `current == latest` from
`current > latest` (the latter prints `Running v1.0.22; latest
published is 0.1.0.`). Documented in
`mmx/cmd/update/update.go:runUpdate`.

## `export-schema`

Converged to the OpenAI/Anthropic-compatible shape:

```json
[
  {
    "name": "mmx_video_generate",
    "description": "Generate a video (V1 Hailuo-2.x / V2 MiniMax-H3)",
    "input_schema": {
      "type": "object",
      "properties": {
        "prompt": { "type": "string", "description": "Video description" },
        ...
      },
      "required": ["prompt"]
    }
  },
  ...
]
```

Filter: auth/config/update removed when no `--command` is given
(matches JS `NO_AUTH_SETUP`). Names use `mmx_<cmd>` convention.
Required-flag detection walks cobra's `MarkFlagRequired` annotation.

## What Go does differently on purpose

* `--dry-run` works without credentials (Go is more permissive than
  JS). `cmdhelpers.AuthPreRun` short-circuits when `--dry-run` is
  set so users can preview request bodies.
* `MINIMAX_API_KEY` env var is recognised by `auth status` /
  `quota show` etc. as a credential source. **JS does not honour
  the env var at command time** (despite its own help text saying
  so) — only at `auth login` time. Go's behaviour is more useful
  and matches the JS help hint.
* `auth status --output json` with no creds still emits a JSON
  status object, then exits 3 via the error envelope. JS only emits
  the error envelope. The Go shape is more useful to scripts.
* Real self-update via `go-selfupdate` instead of "run npm".
* Unknown flag names are silently ignored (matches JS). This is
  configured via `ParseErrorsWhitelist.UnknownFlags = true` on
  every flag set in the tree (see `mmx/mmx.go`).
* Single-child resources (`mmx quota`, `mmx image`, `mmx vision`,
  `mmx search`) auto-forward to their only leaf. Mirrors
  js/src/registry.ts:94.

## Test methodology

All comparisons used isolated `MMX_CONFIG_DIR=$(mktemp -d)` on macOS,
so neither binary touched `~/.mmx/config.json`. Build:

```bash
go build -o /tmp/mmx-go ./cmd/mmx
JS=/opt/homebrew/bin/mmx

# Exit-code parity (the gate that proves convergence)
/tmp/conv2.sh
```

The conv2 script exercises every leaf command with no creds and
compares `$?` to the JS exit code. All 18 cases match.

## Key files

* `mmx/mmx.go` — `Execute`, `jsonAwareErrorHandler`, exit-code
  propagation.
* `mmx/internal/errs/errs.go` — JS exit-code parity, `FromHTTPStatus`.
* `mmx/internal/output/output.go` — `WriteError`, `WriteCLIError`,
  JSON envelope.
* `mmx/cmd/cmdhelpers/auth.go` — `AuthPreRun`, `noAuthSetup` mirror
  of `js/src/main.ts:NO_AUTH_SETUP`.
* `mmx/cmd/update/update.go` — `compareSemver` for the
  current-vs-latest wording fix.
* `mmx/cmd/config/config.go` — OpenAI-shape `export-schema` with
  auth/config/update filter.
* `mmx/cmd/search/search.go`, `mmx/cmd/speech/speech.go` —
  `Aliases` for `web` and `generate`.
