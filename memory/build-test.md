# Build & test commands

## Build

```sh
go build -o bin/mmx ./cmd/mmx
```

Output: `bin/mmx` (gitignored).

## Test

There are no tests yet. When added:

```sh
go test ./...
```

Run a single package while developing:

```sh
go test ./mmx/cmd/auth/...
```

## Sanity checks

```sh
go vet ./...                # static analysis
gofmt -l .                  # unformatted files (none expected)
./bin/mmx --help            # root help renders with fang
./bin/mmx <resource> --help # per-resource help renders
```

## Running end-to-end against MiniMax

* `mmx auth status` — show current auth state
* `mmx quota show` — display Token Plan usage
* `mmx text chat --message "hi"` — quick smoke test for chat

When running our port (`./bin/mmx`), make sure credentials are loaded by
pointing `MMX_CONFIG` (or equivalent) at the user's real config dir, or by
calling `./bin/mmx auth login` once with `--api-key`.
