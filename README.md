# mmx

Go port of [`mmx-cli`](https://github.com/MiniMax-AI/cli) — the CLI for the
MiniMax AI Platform — built with [fang](https://charm.land/fang/v2) +
[cobra](https://github.com/spf13/cobra). Upstream TypeScript source is
vendored in `js/` as a Git submodule for reference.

`mmx` is intended as a drop-in replacement for the official `mmx` binary
that ships via npm. Every resource, every subcommand, every global
flag is supported. The only intentional gap is the multi-turn `text
repl`, which uses plain `bufio.Scanner` rather than a raw-mode line
editor (no history navigation, no inline editing).

## Status

| Resource | Subcommands                                                                             | Status   |
| -------- | ---------------------------------------------------------------------------------------- | -------- |
| auth     | login, status, refresh, logout                                                          | done     |
| text     | chat (stream + non-stream), repl                                                         | done     |
| speech   | synthesize, voices                                                                      | done     |
| image    | generate                                                                                 | done     |
| video    | generate (V1 + V2/MiniMax-H3), task get, download                                         | done     |
| search   | query                                                                                    | done     |
| vision   | describe                                                                                 | done     |
| quota    | show                                                                                     | done     |
| config   | show, set, export-schema                                                                | done     |
| file     | upload, list, delete                                                                    | done     |
| update   | self-update via `creativeprojects/go-selfupdate` + GitHub Releases of `btwiuse/mmx`     | done     |

Self-update requires a published GitHub release; the
`.github/workflows/release.yml` pipeline produces
`mmx_<v>_<os>_<arch>.{tar.gz,zip}` artifacts on every `v*` tag push,
plus `checksums.txt`. Auth credentials default to your real
`~/.mmx/config.json`; set `MMX_CONFIG_DIR` to a temp dir to isolate
the binary from your live config.

## Install

```sh
go install github.com/btwiuse/mmx/cmd/mmx@latest
```

…or build from this checkout:

```sh
go build -o bin/mmx ./cmd/mmx
```

…or pull the latest release:

```sh
mmx update
```

## Usage

```sh
mmx auth login --api-key sk-cp-xxxxx
mmx text chat --message "What is MiniMax?"
mmx text repl
mmx speech synthesize --text "Hello" --out hello.mp3
mmx image generate --prompt "a tiny red apple" --out apple.jpg
mmx video generate --model MiniMax-H3 --prompt "Ocean waves"
mmx quota show
mmx config export-schema
mmx update
```

Every global flag the upstream CLI exposes (`--api-key`, `--region`,
`--base-url`, `--output`, `--timeout`, `--quiet`, `--verbose`,
`--no-color`, `--dry-run`, `--non-interactive`) is plumbed through.

## Layout

```
.
├── cmd/mmx/main.go        # fang.Execute entry point
├── mmx/
│   ├── mmx.go              # NewRootCommand + global flag wiring
│   ├── internal/options/   # OptionDef schema (mirrors mmx-cli's flag DSL)
│   ├── internal/config/    # paths + atomic loader + Resolved runtime + ProbeRegion
│   ├── internal/httpclient/# net/http wrapper with auth-style + base_resp decode
│   ├── internal/output/    # text + JSON helpers
│   ├── internal/errs/      # CLIError + ExitCode
│   ├── internal/auth/      # OAuth device flow + refresh token rotation
│   ├── internal/version/   # Build-time `-ldflags` injected Version constant
│   ├── internal/video/     # V1 + V2 (MiniMax-H3) request building/validation
│   ├── internal/quota/     # Quota + Balance fetch + render
│   └── cmd/<resource>/     # one package per resource; NewCmd() factory per resource
├── js/                     # upstream mmx-cli git submodule (read-only reference)
├── memory/                 # project knowledge (one markdown per topic)
├── .github/workflows/      # test.yml (PR CI) + release.yml (tag-pushed releases)
└── TODO.md                 # live working plan
```

## Build & test

```sh
go build -o bin/mmx ./cmd/mmx
go test ./... -count=1
go vet ./...
```

## License

ISC. See the upstream [`mmx-cli`](https://github.com/MiniMax-AI/cli) for
the corresponding terms.
