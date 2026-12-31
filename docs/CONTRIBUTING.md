# Contributing

Thanks for wanting to help with Paradox Modding Tools (PMT).

**You do not need to write code to help:**

- Report a bug, or say where a hover card, a check or a drawing is wrong for your game. Use the
  [issue forms](https://github.com/idodavis/paradox-modding-tools/issues/new/choose).
- Vote for what is on the [roadmap](ROADMAP.md), or suggest something new.
- Ask and answer in [Discussions](https://github.com/idodavis/paradox-modding-tools/discussions).

The rest of this page is for changing the code. PMT is written in [Go](https://go.dev/) (what reads the games' files)
and [Vue](https://vuejs.org/) (what you see), joined by [Wails](https://v3.wails.io/). It runs on Windows and Linux, and
macOS is not supported.

## What you need

| Tool | Version |
|---|---|
| [Go](https://go.dev/dl/) | The one `go.mod` names |
| [Node.js](https://nodejs.org/) with npm | 24 or later |
| [Task](https://taskfile.dev/installation/) | Any recent one, on your `PATH` |
| [Wails CLI](https://v3.wails.io/) | The same version as the Go module (below) |
| [staticcheck](https://staticcheck.dev/) and [golangci-lint](https://golangci-lint.run/) v2 | For `task check` (below) |

From the repository's root, install the Wails CLI at the version `go.mod` names, the two linters, and the frontend's
packages:

```bash
go install "github.com/wailsapp/wails/v3/cmd/wails3@$(go list -m -f '{{.Version}}' github.com/wailsapp/wails/v3)"
go install honnef.co/go/tools/cmd/staticcheck@latest
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
npm ci --prefix frontend
```

Go installs the tools into `$(go env GOPATH)/bin`. Make sure it is on your `PATH`.

### Windows

You need nothing more. Windows builds without a C compiler (`CGO_ENABLED=0`). Running the app needs WebView2, which
Windows 11 has.

### Linux

You need a C compiler, GTK 4 and WebKitGTK 6, with their development packages:

| Distro family | Packages |
|---|---|
| Debian, Ubuntu | `build-essential` `pkg-config` `libgtk-4-dev` `libwebkitgtk-6.0-dev` |
| Fedora, RHEL | `gcc` `pkg-config` `gtk4-devel` `webkitgtk6.0-devel` |
| Arch | `base-devel` `gtk4` `webkitgtk-6.0` |
| openSUSE | `gcc` `pkg-config` `gtk4-devel` and the distro's WebKitGTK 6 `-devel` package |
| Gentoo | `gtk4` `webkit-gtk` and a C toolchain |

Linux builds with cgo (`CGO_ENABLED=1`). Without a C compiler, the Linux Taskfile falls back to Docker (`wails-cross`).

## Run the app

```bash
task dev
```

This builds PMT, opens its window, and reloads it as you change the code. If port 9245 is taken, pick another with
`WAILS_VITE_PORT=9246 task dev`. To let a tool drive the running app, start it with `WAILS_MCP=1 wails3 dev`, which
turns on Wails' MCP server.

Publishing to the Workshop works in a dev run too, with nothing to install: PMT loads the copy of Steam's library the
game ships.

## Build it

```bash
task build                 # bin/paradox-modding-tools(.exe)
task build VERSION=x.y.z   # the version the app shows and its updater compares
```

To build for Windows from Linux: `wails3 task windows:build VERSION=x.y.z ARCH=amd64`.

## Your first change

1. Fork the repository and make a branch.
2. Run `task dev` and find your way around. [ARCHITECTURE.md](ARCHITECTURE.md) is the map: it says which folder holds
   which feature, and links each folder's README.
3. Pick an issue. Those marked [good first issue](https://github.com/idodavis/paradox-modding-tools/labels/good%20first%20issue)
   are a good start.
4. Make the change, following the conventions in [AGENTS.md](../AGENTS.md).
5. Run `task check`.
6. Open a pull request. Its template asks what you changed and why, which games and system you tried it on, and for a
   screenshot when something on screen changed.

## Bindings

The bindings are the TypeScript the frontend calls Go through. After you change a Go method or type the frontend sees,
write them again:

```bash
task common:generate:bindings
```

Never edit `frontend/bindings/` by hand.

## Tests

Each Go package keeps its tests in one file, `<package>_test.go`.

| Task | What it runs |
|---|---|
| `task check` | Everything a commit must pass: Go's format, vets, linters and fast tests, then the frontend's type check, lint and tests |
| `task test` | The fast Go tests alone (`go test -short -timeout 60s ./...`) |
| `task test:race` | The same tests under the race detector, as CI runs them before a release |
| `task test:gate` | The tests that read your real installs of CK3, Victoria 3 and EU5 |
| `task test:full` | `test:gate`, then the frontend's type check: run it before a change to the engine (`internal/engine/`) |

`task test:gate` finds each game by a variable that holds its install's folder, the one with `game/` in it:
`PMT_TEST_INSTALL_CK3`, `PMT_TEST_INSTALL_VIC3` and `PMT_TEST_INSTALL_EU5`. A game whose variable is unset is skipped.
Set `PMT_TEST_DOCUMENTS` to your Documents folder, and the engine's tests read that game's
[script docs](FEATURES.md#the-games-script-docs) from its folder there. Without it they read the backup PMT ships.

`task test:gate PKGS="./internal/engine/schema/..."` runs only the packages you name: those your change reaches, which
`go list -deps` shows. Writing every picture of the installs as DDS takes most of half an hour, so it runs only with
`PMT_TEST_ENCODE` set. Set it when you change `internal/texture`.

## License

PMT is licensed under [Apache-2.0](../LICENSE). By sending a change, you agree that it is licensed the same way, as
section 5 of the license says.
