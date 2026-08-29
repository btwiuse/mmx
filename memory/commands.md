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
  implemented; interactive OAuth not yet (Phase 2).
* `auth logout` — clears both `api_key` and `oauth` fields, preserves
  everything else. **Status:** implemented.
* `auth refresh` — stub (`cmdhelpers.Err("auth refresh")`). Will land
  with the OAuth device-flow implementation. **Status:** stub.

## text (`mmx/cmd/text/text.go`)

* `text chat`, `text repl` — stubs. **Status:** stub.

## speech (`mmx/cmd/speech/speech.go`)

* `speech synthesize`, `speech voices` — stubs. **Status:** stub.

## image (`mmx/cmd/image/image.go`)

* `image generate` — stub. **Status:** stub.

## video (`mmx/cmd/video/video.go`)

* `video generate`, `video task get`, `video download` — stubs. **Status:** stub.

## search (`mmx/cmd/search/search.go`)

* `search query` — stub. **Status:** stub.

## vision (`mmx/cmd/vision/vision.go`)

* `vision describe` — stub. **Status:** stub.

## quota (`mmx/cmd/quota/quota.go`)

* `quota show` — stub. **Status:** stub (next phase; needs the same
  httpclient wiring the auth probe uses).

## config (`mmx/cmd/config/config.go`)

* `config show`, `config set`, `config export-schema` — stubs. **Status:** stub.

## file (`mmx/cmd/file/file.go`)

* `file upload`, `file list`, `file delete` — stubs. **Status:** stub.

## update (`mmx/cmd/update/update.go`)

* `update` — stub. **Status:** stub.

## Internal helpers shipped so far

* `mmx/internal/errs` — `CLIError`, `ExitCode`, `WithHint`.
* `mmx/internal/config` — `File`, `OAuthCredentials`, `LoadFile`,
  `WriteFile` (atomic with EXDEV fallback), `MaskToken`, `RandomHex`,
  `ValidateRegion`, `Resolve(Flags)`, `Resolved`, `CredentialToken`,
  `DetectRegion`, `ProbeRegion`.
* `mmx/internal/httpclient` — `Client`, `RequestOptions`,
  `RequestJSON`, error-envelope translation.
* `mmx/internal/output` — text/JSON helpers (minimal so far).
