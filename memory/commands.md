# Implementation log per command

A scratch log of what's working, what's stubbed, and where it lives.
Updated whenever a command's status changes.

## auth (`mmx/cmd/auth/auth.go`)

* `auth status` — reads config, prints method/source/region/masked key.
  Honours `--output json` for machine-readable output. Emits the "Not
  logged in" hint + auth login tip in text mode (matches upstream).
  **Status:** implemented.
* `auth login --api-key <key>` — validates against the chosen region (or
  autodetects via `DetectRegion`), saves with `oauth=nil`. Honours
  `--region` flag and `MMX_CONFIG_DIR` for isolation. **Status:**
  implemented.
* `auth login` (no `--api-key`) — runs the OAuth device-code flow via
  `internal/auth/oauth.go`. Default region `global`; `--region` flags
  override. **Status:** implemented (interactive browser open via `open`
  on macOS).
* `auth refresh` — forces a token rotation via `RefreshAccessToken`,
  persists refreshed credentials in place. **Status:** implemented.
* `auth logout` — clears both `api_key` and `oauth` fields, preserves
  everything else. **Status:** implemented.

## text (`mmx/cmd/text/text.go`)

* `text chat` — sends a request to `/anthropic/v1/messages`. Supports
  `--message` (repeatable, with optional `role:` prefix), `--messages-file`
  (or `-` for stdin), `--system`, `--model`, `--max-tokens`,
  `--temperature`, `--top-p`, `--stream`, `--tool`, `--output`, `--quiet`.
  `x-api-key` auth style. **Status:** implemented.
* `text repl` — plain REPL. Uses `bufio.Scanner` on stdin
  (line-buffered canonical mode) for one line at a time; no raw-mode
  line editing. Slash commands: `/exit`, `/clear`, `/system`,
  `/model`, `/save <path>`, `/history`, `/help`. Each turn streams
  `/anthropic/v1/messages` via `streamReplOnce`; the assistant text
  is appended to history for the next turn. **Status:** implemented.

## speech (`mmx/cmd/speech/speech.go`)

* `speech synthesize` — posts to `/v1/t2a_v2`. Honors `--model`,
  `--text` (or `--text-file`, or first positional), `--voice`,
  `--speed`/`--volume`/`--pitch`, `--emotion`, `--text-normalization`,
  `--latex-read`, `--format {mp3,pcm,flac,wav}`, `--sample-rate`,
  `--bitrate`, `--channels`, `--language`, `--subtitles`,
  `--pronunciation`, `--out`, `--stream`. Default audio format mp3;
  `--stream` requires mp3. Hex `audio` decoded to file when `--out`
  is set; otherwise prints `audio_url` for piping. Subs downloaded
  as SRT (best-effort; non-fatal on errors). **Status:** implemented.
* `speech voices` — lists system voices from `/v1/get_voice`.
  Honors `--language` prefix filter. **Status:** implemented.

## image (`mmx/cmd/image/image.go`)

* `image generate` — posts to `/v1/image_generation`. Honors `--prompt`,
  `--aspect-ratio`, `--n`, `--seed`, `--width`/`--height` (with the 512..2048
  + multiple-of-8 rules), `--prompt-optimizer`, `--aigc-watermark`,
  `--subject-ref`, `--response-format {url,base64}`, `--out`,
  `--out-dir`, `--out-prefix`. Downloads URL payloads; decodes base64
  payloads. `--out` is mutually exclusive with `--n > 1`. **Status:**
  implemented.

## video (`mmx/cmd/video/video.go`)

* `video generate` — supports both V1 (Hailuo-2.x, S2V-01) and
  V2 (MiniMax-H3) families. `--model MiniMax-H3` dispatches to the
  V2 path which builds the multimodal content-item envelope (text +
  first_frame / last_frame / reference_image / reference_video /
  reference_audio). Auto-switches S2V-01 / Hailuo-02 on V1 when
  `--subject-image` or `--last-frame` is set. Validates and downloads
  via `/v2/video_generation` + `/v2/query/video_generation/<id>`.
  Polls until `succeeded` / `failed` / `cancelled` / `expired`.
  **Status:** implemented (V1 + V2).
* `video task get` — dispatches to V2 when `--model MiniMax-H3`
  is set (path-style URL); otherwise uses V1's query-string form.
  JSON output includes the full task envelope. **Status:** implemented.
* `video download` — resolves the file via `/v1/files/retrieve`
  and streams the result to `--out`. **Status:** implemented.

## search (`mmx/cmd/search/search.go`)

* `search query` — stub. **Status:** stub.

## vision (`mmx/cmd/vision/vision.go`)

* `vision describe` — stub. **Status:** stub.

## quota (`mmx/cmd/quota/quota.go`, `mmx/internal/quota`)

* `quota show` — fetches `/v1/token_plan/remains` (Token Plan keys) or
  `/account/query_balance` (sk-api-… keys). Three modes:
    * text   — plain table per model, sorted alphabetically
    * json   — full upstream payload (model_remains + base_resp)
    * quiet  — tab-separated `name<TAB>used<TAB>total<TAB>pct`
  Honors `--quiet`, `--output`, `--dry-run`. Errors when no credentials
  are configured. **Status:** implemented.

## config (`mmx/cmd/config/config.go`)

* `config show` — pretty-prints region, base URL, output, timeout,
  config path, masked api_key, default model choices, and proxy.
  Honors `--output json`. **Status:** implemented.
* `config set` — validates per-key (region ∈ {global, cn},
  output ∈ {text, json}, base_url / proxy start with http, timeout is a
  positive int, api_key non-empty). Persists via the validated config
  loader; setting api_key drops oauth + cached region (matches
  upstream's mutual exclusion). **Status:** implemented.
* `config export-schema` — walks the cobra tree and emits an
  OpenAI-compatible JSON `[{name, description, parameters}]` document.
  Filters out `auth `, `config `, `update` commands when no target is
  given. 17 commands auto-enumerated in our tree. **Status:** implemented.

## file (`mmx/cmd/file/file.go`)

* `file upload` — multipart-encodes a local file and POSTs to
  `/v1/files/upload` with the supplied `--purpose` (default `retrieval`).
  Honours `--dry-run`. **Status:** implemented.
* `file list` — GETs `/v1/files/list`, renders columns (id,
  filename, purpose, bytes, created-at). JSON mode dumps the raw
  payload. **Status:** implemented.
* `file delete` — POSTs `{file_id}` to `/v1/files/delete`.
  Accepts numeric or string IDs. **Status:** implemented.

## update (`mmx/cmd/update/update.go`)

* `update` — self-update via github.com/creativeprojects/go-selfupdate.
  Hits `https://api.github.com/repos/btwiuse/mmx/releases/latest`, prompts a
  new `Updater`, then calls `updater.UpdateSelf(ctx, current, repo)` which
  downloads the right asset for the running OS/arch and replaces the
  binary in-place. Token priority: `MMX_GITHUB_TOKEN` > `GITHUB_TOKEN` >
  `GH_TOKEN` > anonymous. Honors `--check` (dry-run), `--version v1.0.23`
  (pin to a specific build), and `--force` (reinstall even when already
  on the latest). The matching artifact filenames
  (`mmx_<v>_<os>_<arch>.tar.gz` and `.zip`) are produced by the release
  workflow at `.github/workflows/release.yml`. **Status:** implemented.

## Internal helpers shipped so far

* `mmx/internal/version` — `Version` constant; set at build-time via
  `-ldflags "-X github.com/btwiuse/mmx/mmx/internal/version.Version=..."`
  (CI release pipeline wires this).
* `mmx/internal/errs` — `CLIError`, `ExitCode`, `WithHint`.
* `mmx/internal/config` — `File`, `OAuthCredentials`, `LoadFile`,
  `WriteFile` (atomic with EXDEV fallback), `MaskToken`, `RandomHex`,
  `ValidateRegion`, `Resolve(Flags)`, `Resolved`, `CredentialToken`,
  `DetectRegion`, `ProbeRegion`.
* `mmx/internal/httpclient` — `Client`, `RequestOptions`,
  `RequestJSON`, error-envelope translation.
* `mmx/internal/output` — text/JSON helpers (minimal so far).
