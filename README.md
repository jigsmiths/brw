# brw

[![ci](https://github.com/jigsmiths/brw/actions/workflows/ci.yml/badge.svg)](https://github.com/jigsmiths/brw/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/jigsmiths/brw.svg)](https://pkg.go.dev/github.com/jigsmiths/brw)
[![codecov](https://codecov.io/gh/jigsmiths/brw/graph/badge.svg)](https://codecov.io/gh/jigsmiths/brw)

brw is a Homebrew-compatible package client written in Go. It shares a prefix with `brew`, so you can switch between them for everyday installs and upgrades.

- Install, upgrade and uninstall formulae and casks.
- Tap formulae install from a bottle, or build from source on macOS like brew.
- Reads tap files with its own Ruby evaluator, so it needs no Ruby.
- Uses brew's tap trust store.
- Checks taps for updates before `install`, `upgrade` and `outdated`. Unlike brew, it checks every 5 minutes instead of once a day. Set `HOMEBREW_AUTO_UPDATE_SECS` to change that or `HOMEBREW_NO_AUTO_UPDATE` to turn it off.

brw is early. Casks work when their artifacts are apps, binaries, pkgs and installer scripts, and most uninstall directives. Like brew, brw refuses to run as root, except for `brw services`.

## Install

```sh
brew install --cask jigsmiths/tap/brw
```

Then use it like brew:

```sh
brw install jq
brw upgrade
```

Run `brw help` to see every command. Commands that change the prefix take `--dry-run`.

## Build from source

You need Go and [just](https://github.com/casey/just).

```sh
just setup     # once: use the repo's git hooks
just check     # what CI runs: format, lint, tests
just run ARGS  # run brw from the checkout
```

## License

MIT. The test fixture `internal/poststep/testdata/ca-certificates-post-install` comes from Homebrew and is under the BSD 2-Clause License in [LICENSE-HOMEBREW](LICENSE-HOMEBREW).
