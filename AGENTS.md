# AGENTS.md

`nmt` is a Go/bubbletea terminal UI for Wi-Fi via NetworkManager. The Go module is `nmtui`, but the command and binary are `nmt`.

## Commands

- `make build` — builds `bin/nmt` and injects the version from `VERSION` via `-X main.version`.
- `make check` — local gate in this order: `gofmt -l` check, `go vet ./...`, `go test ./...`.
- `make test-race` — race suite; CI runs `go test -race ./...`.
- `go test ./internal/ui -run TestName` — run one test or package.
- `make lint` — `vet` + `staticcheck` (falls back to `go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...` when not in `PATH`).
- `make vuln` — `govulncheck` (falls back to `go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...`).
- `make ci` — full Go CI gate (`fmt-check`, `lint`, `test-race`, `vuln`), shared with `.github/workflows/go-checks.yml` (called by both `ci.yml` and `release.yml`).
- `nix build`, `nix flake check -L`, `nix run .` — reproducible build/check using Go 1.27 from the flake. `direnv allow` enables the pinned dev shell (includes `staticcheck` and `govulncheck`).
- `go test -tags live -run TestLive ./internal/nm/` — read-only smoke test against real NetworkManager/nmcli; requires Linux + nmcli and is not part of CI. The default test suite needs no NetworkManager.

## VCS / workspace

- If `.jj/` is present this is a Jujutsu repo with a git backend; `git status` shows a detached HEAD. Use `jj status`/`jj diff`, and commit with `jj describe -m "..."` then `jj new` — do not `git commit` here.
- Ignored artifacts: `bin/`, `nmtui`, `nmt/`, `*.pkg.tar.zst`, `.direnv/`. `nmt/` is a bare mirror of an older upstream revision, not source.

## Architecture

- `main.go`, `connect.go` — CLI parsing, headless `status`/`list`/`connect`/`speedtest`, config/env precedence, TUI startup.
- `internal/nm` — all nmcli access. Go through the `Client`/`Runner` seam; tests inject a fake with `nm.NewClientWithRunner` instead of shelling out.
- Query output is parsed in nmcli terse mode: when adding a query, pass `-t` and explicit `-f` fields, and parse with `splitTerse` (it handles escaped `:`). SSIDs/profile names are untrusted: render them through `nm.SanitizeSSID` (`setBusy`/`setInfo`/`setWarn`/`setErr` already do). Match profiles to access points with `nm.FindSaved`/`MatchesAP`, never by name.
- `internal/ui` — bubbletea model. Async commands live in `commands.go`; read requests carry a sequence number so stale responses are dropped. Use `beginAction()` for cancellable mutating actions and call `Shutdown()` when a test starts async work. Dialogs go through `Model.modal`, which keeps them within the terminal height. `nmcli monitor` events and the poll timer both trigger `backgroundRefresh`. Network/saved lists use the custom ANSI-safe `scrollTable` in `scrolllist.go`, not `bubbles/list`.
- `internal/config` loads the optional key=value file; `internal/speedtest` uses only the standard library.

## Repo quirks

- When `go.mod`/`go.sum` change, update `vendorHash` in `flake.nix` or the Nix build fails.
- UI tests enforce that every rendered line fits the terminal width across modes and sizes (`TestAllModesFitTerminalWidth`); run `go test ./internal/ui` after layout/view changes.
- CLI flags, keybindings and config keys are documented twice: `README.md` and `docs/nmt.1`. Update both when behavior changes.
- Version lives in `VERSION`; a release also bumps `PKGBUILD`, `.SRCINFO`, and the `nmt X.Y.Z` header in `docs/nmt.1`, then pushes a `vX.Y.Z` tag (the release workflow builds both arches).
