# Ongoing work & environment

## Current state (2026-08)

* Repo at `/Users/gear/GitHub/mmx`; module `github.com/btwiuse/mmx`.
* Initial commit `d24d257` ships the command skeleton (fang + cobra) with
  every resource stubbed.
* The user has already logged into upstream `mmx-cli` — credentials are
  available in the real `mmx` config; we will reuse OAuth files when
  implementing `auth login`.
* **DO NOT** overwrite or delete the user's existing `mmx-cli` config when
  testing our port. Use isolated config paths during development.

## Environment

* macOS; Go toolchain reports `1.26.4` via `go version`.
* Upstream mmx binary: `/opt/homebrew/bin/mmx` (`mmx 1.0.22`, npm
  `mmx-cli`). It writes config to `$MMX_CONFIG` or
  `~/Library/Application Support/mmx-cli/` (verify path via
  `mmx config show`).
* Set `MMX_CONFIG_DIR` (or whichever env var our code respects) to a temp
  directory during testing so we don't pollute the user's real config.
