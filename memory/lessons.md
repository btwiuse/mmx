# Lessons & gotchas

Concrete pitfalls confirmed by reading or building the code. Every claim
cites a file path or command.

## Cobra + fang wiring

- **Global flag placeholders are dropped by fang.** `fang@v2.0.1/help.go:374-377`
  renders flags as `--<name>` only — the `<key>` / `<value>` placeholders
  from pflag are not preserved. `bindGlobalFlag` in `mmx/mmx.go` injects
  the placeholder into the description (`"<Key> API key (overrides all
  other auth)"`) so the rendered help stays useful. See
  `repo-layout.md` for the exact behaviour.
- **Persistent flag definitions must be attached BEFORE subcommands.** If
  you attach globals at the same time a subcommand adds its own flag with
  the same name, cobra silently drops the inherited definition and CLI
  invocations like `mmx <cmd> --region cn` fail with `unknown flag`. Order
  in `NewRootCommand`: build root → `AddCommand(…)` → `bindGlobalFlag`
  loop.
- **cobra's `cmd.PersistentFlags()` does NOT include inherited parents by
  default.** Reading a global bool requires walking up to
  `cmd.Root().PersistentFlags()` (auth.go `boolOf` does this). Until we
  unify on `cmd.Flags().LookupGlobally` or a custom helper, every
  resource has to replicate the walk.

## Config resolution

- `normalizeOutput` was originally written to map `""` → `"text"`, which
  collapsed the fallback chain in `Resolve`: empty `flags.Output` always
  became `"text"` and the file's `output: "json"` was never consulted.
  Fixed in `mmx/internal/config/resolve.go:222` — empty/invalid input
  now stays `""` and the chain picks `file.Output` correctly.
- `config.WriteFile` writes to a sibling temp file then renames (with an
  EXDEV fallback). Tests see this in `TestWriteAndReadRoundTrip`: the
  final file mode is `0600`, the JSON parses back, and no temp file is
  left behind.
- Region detection sends requests to BOTH the global and CN host and
  reads JSON for `base_resp.status_code == 0`. Without the dual-style
  probe (`Authorization: Bearer` AND `x-api-key`), some key types
  generate false negatives.

## Test isolation

- Tests that touch user config must set `MMX_CONFIG_DIR=$(t.TempDir())`
  (or equivalent via `t.Setenv`). The `auth_test.go` and `config_test.go`
  suites both rely on this. Tests that don't set the env would silently
  read or write `~/.mmx/config.json`.
- During manual testing, wrap commands in `MMX_CONFIG_DIR=$(mktemp -d)`
  and remove the temp dir on success. Bash snippet lives in
  `memory/auth-credentials.md`.

## Misc

- `mmx-go/1.0` User-Agent identifies the Go port; upstream is
  `mmx-cli/${CLI_VERSION}`. Both are visible only when verbose mode is
  enabled.
- JSON output uses `encoding/json.MarshalIndent` (2 spaces, trailing
  newline) to match upstream. Going one-shot via `json.Encoder` would
  drop the indent.
## OAuth device flow

- The `expired_in` field returned by /oauth2/device/code is documented
  upstream as "absolute Unix ms" — i.e. `0` for the epoch, not a relative
  offset. Our test server originally returned `600000` (which is 1970-01-01
  in UTC) and our poll loop correctly treated it as past-deadline. When
  mocking the device flow, return a far-future ms value (e.g.
  `9999999999000`).
- `DeviceCodeLoginAt` exists alongside `DeviceCodeLogin` so tests can pass
  an httptest server URL without monkey-patching `config.RegionHosts`.
  Similarly `RefreshAccessTokenAt` mirrors `RefreshAccessToken`. The
  public-`At` form passes baseURL verbatim; the public-one looks it up.
- `MaxRefreshRetries` + `RefreshRetryBase` mirror upstream's retry/backoff
  shape (5xx → exponential; 4xx → give up immediately). Tests prove both.
## Speech / Hex audio

- The `/v1/get_voice` and other endpoints sometimes add new top-level
  fields between releases (`created_time` was new in the snapshot we
  hit). `httpclient.RequestJSON` does NOT call `DisallowUnknownFields`
  for this reason — strict decoding caused a regression where the
  decoder refused to load perfectly valid responses. A future iteration
  could re-introduce strictness behind a `--strict-schema` debug flag.

- Hex-encoded audio (`data.audio`) must be decoded via `hex.DecodeString`
  before being written to disk. Validate hex-ness and even length first
  so we surface bad upstream payloads as a typed General exit code
  instead of mid-write crashes.
## Test isolation discipline

- The "smoke all commands" loop above accidentally ran several commands
  against the **real** user `~/.mmx/config.json` because the test omitted
  `MMX_CONFIG_DIR`. The result was that `auth logout` cleared the live
  api_key. Lesson: every shell-side smoke test MUST prefix with
  `MMX_CONFIG_DIR="$(mktemp -d -t mmx-test.XXXXXX)"`. The Go test
  suite already enforces this via `t.Setenv`; manual runs need the
  same care. Plan: add a guard in `cmdhelpers` or a Makefile target
  that hard-wires the env for any `run-shell` helper.
## OAuth transparent refresh

The `config` package can't import `internal/auth` (would be a cycle).
Instead `cmd/auth/auth.go` registers a refresh hook via
`config.SetOAuthRefresher` at init time:

```go
func init() {
    config.SetOAuthRefresher(internalauth.EnsureFreshToken, saveOAuthCreds)
}
```

`cfg.CredentialToken()` then transparently rotates expiring OAuth
tokens by calling the registered refresh+save pair when the cached
access_token is within RefreshBufferMs of expiry. Single behavior
change, every command benefits; no per-command wiring.

The save hook must round-trip through `config.WriteFile` so the
newly rotated values hit disk before the function returns; otherwise
a retry on the same call would see the same stale token.
## go-selfupdate version check semantics

`Updater.UpdateSelf` doesn't auto-detect "already on latest" — you
have to compare current vs latest yourself before calling it. The
correct comparison is **current >= latest** (we are up-to-date). My
first version used `lessOrEqual(current, latest)`, which was inverted:
any older running version satisfied the condition and got the
"already on latest" message. Renamed to `greaterOrEqual` and flipped.

`UpdateSelf` also wants the version string in canonical `vX.Y.Z`
form. Pass `cleanSemver(current)` rather than `mmxver.Version`
verbatim so the library sees the same shape we used for the
comparison (otherwise it might re-detect "newer" post-update and
try to download again).
