# TODO — mmx Go port

Live working plan. Update this file whenever scope shifts, decisions get
made, or tasks complete. Cross-reference memory entries (in `memory/`)
for context.

## Overall roadmap

Mirror upstream mmx-cli 1.0.22 — implement every command so the Go binary
becomes a drop-in replacement for `/opt/homebrew/bin/mmx`. The user is
already authenticated (api-key in `~/.mmx/config.json`); the priority is
reaching feature parity **without disturbing the existing real config**.

Implementation order (matches mmx-cli's resource listing):

1. **auth** — login, status, refresh, logout (in progress)
2. **text**   — chat, repl
3. **speech** — synthesize, voices
4. **image**  — generate
5. **video**  — generate, task get, download
6. **search** — query
7. **vision** — describe
8. **quota**  — show
9. **config** — show, set, export-schema
10. **file**    — upload, list, delete
11. **update**  — update (very thin)

Each block goes through: parse flags → load config → call API → render
output (JSON or formatted table). Auth must be stable first; subsequent
resources mostly consume the same `Config` object.

## Phase 1 — auth ✅ done

- [x] Read upstream auth flow (`js/src/auth/*` and `js/src/config/*`)
- [x] Create `mmx/internal/config/` with paths, schema, atomic loader
- [x] Create `mmx/internal/httpclient/` (timeouts, JSON helpers,
      error-envelope translation)
- [x] Create `mmx/internal/output/` (text + JSON helpers)
- [x] Create `mmx/internal/errs/` (ExitCode, CLIError)
- [x] Implement `auth status` (read config, print method/source/region)
- [x] Implement `auth login --api-key <key>` with auto-detect + explicit
      `--region` override + secret-key path
- [x] Implement `auth logout` (clear api_key + oauth fields)
- [x] Test isolation via `MMX_CONFIG_DIR`, real `~/.mmx/` left untouched
- [x] Unit tests for `config` package and `auth` status/logout branches
- [ ] Implement `auth refresh` (depends on OAuth device flow)

## Phase 2 — quota show ✅ done

Smoke-test for `httpclient` + first end-to-end quota path.

- [x] Port `AccountBalanceResponse` / `QuotaModelRemain` types
- [x] Port quota endpoint URL builders (`/v1/token_plan/remains`,
      `/account/query_balance`)
- [x] Port `renderUsage` (balance summary + JSON mode). Text renderer is a
      clean plain table (skipping upstream's ANSI colors for now).
- [x] Live-tested: text, --output json, --quiet. Numbers match upstream.
- [x] Unit tests in `mmx/internal/quota` (sort order, boost math, edge
      cases) and `mmx/cmd/quota` (no-credentials path, base URL
      precedence).
- [ ] Tests: hit live API with the real key (configurable test endpoint)

## Phase 3 — auth login OAuth + refresh

Adds the device-code flow: open browser, poll token endpoint, persist
credentials, support rotation on expiry.

## Phase 4 — text (chat, repl)

- [ ] `text chat` — stream-friendly request, talk to `/anthropic/v1/messages`
- [ ] `text repl` — multi-turn interactive loop (out of scope for the
      initial port; document as deferred)

## Phase 5 — speech

`/v1/t2a_v2` for synthesize, `/v1/get_voice` for voices list.

## Phase 6 — image, video, search, vision

Each one ships as a single command (or three for video).

## Phase 7 — config + file + update

`config` round-trips the existing config; `file` uses multipart upload;
`update` is informational.

## Decisions log

* **Submodule strategy** — `js/` submodule stays read-only for reference;
  we never `go build` against it. (2026-08)
* **Env isolation** — every dev/test invocation uses
  `MMX_CONFIG_DIR="$(mktemp -d -t mmx-test.XXXXXX)"`; never touch the
  real `~/.mmx/` while iterating.
* **HTTP client** — Go stdlib `net/http` is enough. Wrapper lives in
  `mmx/internal/httpclient`. (2026-08)
* **Output rendering** — plain text first, with JSON mode alongside.
  Lipgloss deferred; revisit once the surface stabilizes.
* **Global flag wiring** — `bindGlobalFlag` in `mmx/mmx.go` attaches
  persistent flags on the root command after `AddCommand` so children
  inherit properly. Placeholders (`<key>` etc.) are folded into the flag
  description since fang drops pflag's value-name annotation.
* **`normalizeOutput`** — empty input returns `""` so the fallback chain
  in `Resolve` reaches `file.Output`. Earlier version collapsed to
  `"text"` and broke the chain (caught by `TestResolveReadsFileRegion`).

## Open questions

* Does the user want terminal styling (lipgloss) or plain text?
  Defaulted to plain text; will add lipgloss only when explicitly asked.
* Should we mirror upstream's region "detected" hint message
  ("Detecting region..." / "... detected")? Currently we print it
  silently; consider surfacing it behind a verbose flag.
