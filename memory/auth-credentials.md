# Auth & credentials

How mmx sources, stores, and refreshes credentials. Mirrors upstream
`mmx-cli/src/auth/*` and `mmx-cli/src/config/*`.

## Stored credentials

Single on-disk file: `${MMX_CONFIG_DIR}/config.json` (default
`~/.mmx/config.json`), mode `0600`.

It holds **both** a Token-Plan API key and optional OAuth state:

```jsonc
{
  "api_key": "sk-cp-…",
  "region": "cn",
  "oauth": {
    "access_token": "…", "refresh_token": "…",
    "expires_at": "RFC3339",
    "region": "cn",
    "resource_url": "https://api.minimaxi.com",
    "account": "user@example.com"
  }
}
```

API key and OAuth are **mutually exclusive** — login explicitly clears the
other.

## Environment overrides

* `MMX_CONFIG_DIR` — overrides the config location (use a temp dir to
  isolate during testing; **never** point this at `~/.mmx` while we
  experiment).
* `MINIMAX_API_KEY` — token-plan API key seen by `Resolve` when no
  `--api-key` is given.
* `MINIMAX_REGION` — force a specific region (`global` or `cn`).
* `MINIMAX_BASE_URL` — override the API host.
* `MINIMAX_OUTPUT` — `text` | `json`.
* `MINIMAX_TIMEOUT` — request timeout (seconds, > 0).
* `NO_COLOR` — disable ANSI (also implied by non-TTY stdout).

## Resolution order (`config.Resolve`)

For each field, source precedence is `flag > env > file > default`.

Special cases:
* **`region`** falls back to `file.oauth.region` after file.region.
* **`base_url`** falls back to `file.oauth.resource_url` after file/base
  URLs (this lets OAuth accounts pin a non-default API host).
* **`api_key`** falls back to `MINIMAX_API_KEY` env after the flag.
* **`needs_region_detection`** is set when region isn't explicit and
  either no region is cached or the active key differs from the cached
  one — login uses this to trigger `DetectRegion`.

## Probing / region detection

`config.DetectRegion(ctx, apiKey)` runs `ProbeRegion` against every
entry in `AllRegions` in parallel. For each region it tries **both**
`Authorization: Bearer` and `x-api-key` styles because some keys only
work with one. Network failures → `unreachable`; 401/403 → `unauthorized`;
other 4xx/5xx → `inconclusive`. The first `authorized` wins.

If everything returns unauthorized: error code `Auth`.
If anything unreachable but nothing authorized: error code `Network`.
If everything inconclusive: error code `General`.

## Login flow (`mmx auth login --api-key <key>`)

1. Trim & empty-check the supplied key.
2. If `IsSecretKey(key)` (prefix `sk-api-`), use the secret-key path
   (`/account/query_balance` with `x-api-key`).
3. Otherwise:
   a. If `--region` is set, use it; else call `DetectRegion`.
   b. Probe the chosen region; `Authorized` → continue; `Unauthorized`
      → return Auth error; `Unreachable` or `Inconclusive` → write a
      warning to stderr but still proceed (matches upstream).
4. `WriteFile` with `api_key=key, region=<chosen>, oauth=nil`.
5. Print confirmation + path of saved config.

## Logout flow (`mmx auth logout`)

Sets `api_key=""` and `oauth=nil` in the file; everything else is
preserved. Equivalent to upstream, which also clears the field rather
than deleting the file (so non-credential config keys survive).

## Testing strategy

**Always** set `MMX_CONFIG_DIR=$(mktemp -d)` before invoking `mmx auth …`
on this dev port. The tests in `mmx/cmd/auth/auth_test.go` do this via
`t.Setenv`, while manual smoke testing uses a bash subshell:

```sh
TMPDIR=$(mktemp -d -t mmx-test.XXXXXX)
MMX_CONFIG_DIR=$TMPDIR ./bin/mmx auth login --api-key "$KEY"
MMX_CONFIG_DIR=$TMPDIR ./bin/mmx auth status
rm -rf "$TMPDIR"
```

Never run our `./bin/mmx auth …` against the real `~/.mmx/` while the Go
port is being developed; small behaviour differences could clobber the
user's existing credentials.
