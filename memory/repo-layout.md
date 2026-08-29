# Repo layout & rules

`mmx` is a Go port of the upstream TypeScript CLI `mmx-cli`. The module path
is `github.com/btwiuse/mmx`. The upstream source is vendored as the `js/`
Git submodule for reference but is **not** built with — only read.

## Directory layout

```
.
├── cmd/mmx/main.go                # fang.Execute entry point
├── mmx/
│   ├── mmx.go                      # NewRootCommand, global flag wiring
│   └── internal/options/           # OptionDef + parser helpers
│       ├── options.go              # OptionDef type, FlagKey, IsBoolean, GlobalOptions
│       └── parse.go                # boolean-true/false synonym sets (set up for future parser)
│   └── cmd/
│       ├── cmdhelpers/stub.go     # NotImplemented error returned by all stubs
│       ├── auth/                   # mmx auth {login,status,refresh,logout}
│       ├── text/                   # mmx text {chat,repl}
│       ├── speech/                 # mmx speech {synthesize,voices}
│       ├── image/                  # mmx image generate
│       ├── video/                  # mmx video {generate,task get,download}
│       ├── search/                 # mmx search query
│       ├── vision/                 # mmx vision describe
│       ├── quota/                  # mmx quota show
│       ├── config/                 # mmx config {show,set,export-schema}
│       ├── file/                   # mmx file {upload,list,delete}
│       └── update/                 # mmx update
├── js/                             # upstream mmx-cli git submodule (read-only)
├── memory/                         # this directory (project knowledge)
├── TODO.md                         # working plan, updated continuously
├── go.mod / go.sum                 # github.com/btwiuse/mmx, requires fang v2 + cobra v1
└── README.md                       # quick-start doc
```

## Rules

* Go module path is `github.com/btwiuse/mmx`; import paths follow the layout above.
* Style follows `../w9y`: one file per command, `newXxxCmd()` factory
  functions returning `*cobra.Command`, subcommands attached via `NewCmd()`.
* The `js/` submodule is a read-only reference; never `go build` against it.
* Memory goes in `memory/` (this dir), indexed via `Home.md`.
* `TODO.md` is a live working plan — update it whenever scope shifts.
