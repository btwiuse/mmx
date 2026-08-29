# MiniMax API integration

Reference information about the upstream API surface, lifted from
`js/src/client/endpoints.ts`, `js/src/config/schema.ts`, and the various
command files.

## Region hosts

```
REGIONS     = { global: 'https://api.minimax.io', cn: 'https://api.minimaxi.com' }
OAUTH_HOSTS = { global: 'https://account.minimax.io', cn: 'https://account.minimaxi.com' }
DOCS_HOSTS  = { global: 'https://platform.minimax.io', cn: 'https://platform.minimaxi.com' }
```

`base_url` from config overrides `REGIONS[region]`; OAuth sets
`resource_url` which then overrides everything else for that session.

## Endpoints (relative to baseUrl)

| Feature       | Path                                      | Notes |
| ------------- | ----------------------------------------- | ----- |
| Text (chat)   | `/anthropic/v1/messages`                  | Claude-compatible Messages API |
| Speech synth  | `/v1/t2a_v2`                              | up to 10k chars |
| Voices list   | `/v1/get_voice`                           | |
| Image generate| `/v1/image_generation`                    | |
| Video gen V2  | `/v2/video_generation`                    | MiniMax-H3 |
| Video gen V1  | `/v1/video_generation`                    | Hailuo-2.x |
| Video query V2| `/v2/query/video_generation/<id>`         | |
| Video query V1| `/v1/query/video_generation?task_id=…`    | |
| Search        | `/v1/coding_plan/search`                  | capped at 10 results |
| Vision        | `/v1/coding_plan/vlm`                     | image or file-id |
| File retrieve | `/v1/files/retrieve?file_id=…`            | |
| Quota (cp)    | `/v1/token_plan/remains`                  | returns `model_remains` |
| Balance (api) | `/account/query_balance`                  | for `sk-api-…` keys |

## Auth surface

* **api-key** — sent as `Authorization: Bearer <key>` for non-secret keys,
  `x-api-key: <key>` for `sk-api-…` keys. The choice is `authStyle`
  option in upstream; the Go port will mirror.
* **OAuth device grant** — `POST {OAUTH_HOSTS}/oauth2/device/code` then
  poll `POST …/oauth2/token` until success.
  client_id `659cf4c1-…-4bf15eb476e5`, scopes `openid profile coding_plan`.

## Config schema (`~/.mmx/config.json`)

```jsonc
{
  "api_key": "sk-cp-…",                  // Token Plan keys
  "region": "global" | "cn",
  "base_url": "https://…",
  "output": "text" | "json",
  "timeout": 300,                         // seconds
  "proxy": "http://127.0.0.1:7890",
  "oauth": {                              // optional OAuth credentials
    "access_token": "…",
    "refresh_token": "…",
    "expires_at": "2026-08-30T12:34:56Z",
    "region": "global",                   // which OAuth host issued these
    "resource_url": "https://…",          // optional per-account API host
    "account": "user@example.com"
  },
  "default_text_model": "MiniMax-M3",
  "default_speech_model": "speech-2.8-hd",
  "default_video_model": "MiniMax-Hailuo-2.3"
}
```

Writes are atomic: `writeFileSync(tmp, ...)` then
`rename(tmp, path)` with an EXDEV fallback to copy+unlink.

## Error envelope

Most non-200 responses include a `base_resp` object:
```json
{ "base_resp": { "status_code": 1008, "status_msg": "auth failed" } }
```
status_code `0` means success; non-zero is an error and triggers
`mapApiError`.

## Capability-style flags

* `isSecretApiKey(key)` — `key.startsWith('sk-api-')` ⇒ true means the
  key is for the secret-type API host (separate quota endpoint).
* `authStyle: 'bearer'` is the default for most calls; `'x-api-key'`
  is only used by some billing endpoints.
