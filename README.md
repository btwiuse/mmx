# mmx

Go port of [`mmx-cli`](https://github.com/MiniMax-AI/cli) (CLI for the MiniMax AI Platform), built with [fang](https://charm.land/fang/v2) + [cobra](https://github.com/spf13/cobra).

The upstream TypeScript source is vendored in `js/` as a Git submodule for reference.

## Status

This is the scaffolding step: command-line UI only, mirroring the surface of `mmx` 1.0.22.

- Global flags wired through fang.
- All subcommands (`auth`, `text`, `speech`, `image`, `video`, `search`, `vision`, `quota`, `config`, `file`, `update`) are registered and routable.
- `--help` for every command and group renders an equivalent layout.
- `mmx` with no args prints the help panel and exits (no quota login prompt yet).
- Actual command execution is stubbed — fleshed out in the next iteration.

## Layout

```
.
├── cmd/mmx/main.go        # binary entry
├── mmx/                   # command registry, root command, options
│   ├── mmx.go             # NewRootCommand()
│   ├── options.go         # global OptionDef, parsing helpers
│   ├── registry.go        # path → command resolution, aliases
│   └── help.go            # help printer
├── mmx/cmd/<resource>/    # one subpackage per top-level resource
│   ├── auth/
│   ├── text/
│   ├── speech/
│   ├── image/
│   ├── video/
│   ├── search/
│   ├── vision/
│   ├── quota/
│   ├── config/
│   ├── file/
│   └── update/
└── js/                    # upstream mmx-cli source (git submodule)
```

## Build & run

```
go build -o mmx ./cmd/mmx
./mmx --help
```
