# Memory Index

Project knowledge for the `mmx` Go port of upstream `mmx-cli`
(https://github.com/MiniMax-AI/cli). Read topic files on demand; this index
is loaded into every working session.

## Core topics

* [Repo layout & rules](repo-layout.md)
* [Ongoing work & environment](ongoing-work.md)
* [Build & test commands](build-test.md)
* [Auth & credentials](auth-credentials.md)
* [MiniMax API integration](api-integration.md)

## Notes

* [Lessons & gotchas](lessons.md)
* [Implementation log per command](commands.md)
* [Behavior diff vs JS mmx-cli](behavior-diff.md)
* [WASM compatibility audit](wasm-compat.md)

## Rules

* One Markdown file per topic; keep this index current when adding files.
* Facts before opinions: cite file paths and commands for every claim.
* Update memory whenever you discover a non-obvious gotcha or platform-specific behaviour.
* Don't commit secrets, full API keys, or anything that leaks the user's
  production config — redact beyond the `sk-…` prefix.
