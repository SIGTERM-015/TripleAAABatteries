# AGENTS.md

Guidance for coding agents working in this repository.

## What this is

TripleAAABatteries is a single Go binary (Linux and Windows, no CGO) that serves a local web panel
on `127.0.0.1`. The panel installs and configures a family-share engine so Steam Family members
can play the same shared game at the same time:

- Linux: SLSsteam (AceSLS, AGPL-3.0), loaded into Steam with `LD_AUDIT`.
- Windows: OpenSteamTool 1.5.8 (huanyuejue fork, GPL-3.0), three DLLs in the Steam folder.

It also toggles which games the engine covers, freezes Steam updates (`steam.cfg`) and can roll
the Steam client back to a build the engine supports. The UI is in Spanish; code, comments and
repo docs are in English.

Key docs: `TripleAAABatteries.md` (spec and JSON API contract), `docs/how-it-works.md` (what is
written and run on each OS), `mockups/` (UI design exploration, not shipped).

## Commands

```bash
go build ./...
go vet ./...
go test ./...
GOOS=windows GOARCH=amd64 go vet ./...     # Windows-only files must compile too
GOOS=windows GOARCH=amd64 go build ./...
gofmt -l .                                 # must print nothing
```

Release binaries:

```bash
CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/TripleAAABatteries-linux-amd64 .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/TripleAAABatteries-windows-amd64.exe .
```

Run it: `./dist/TripleAAABatteries-linux-amd64 --no-open --port 18765`, then open
`http://127.0.0.1:18765`. Flags: `--no-open`, `--port N`, `--version`.

The web UI (`internal/server/web/index.html` with inline CSS, `app.js`) has no build step; it is
embedded with `//go:embed all:web`, so rebuild the binary to see UI changes through Go, or serve
the folder statically with a stub `/api/status` to iterate on it without Steam.

Screenshots: run the binary (or a stub that serves `internal/server/web/` and returns a
realistic `Status` JSON from `/api/status`), then capture with headless Chromium:

```bash
chrome-headless-shell --headless --no-sandbox --disable-gpu --hide-scrollbars \
  --virtual-time-budget=4000 --window-size=1440,900 \
  --screenshot=$PWD/docs/screenshots/ready.png http://127.0.0.1:18765/
```

`docs/social.png` (1280x640) is rendered the same way from `docs/social.html`.

## Architecture

```
main.go            flags, listener on 127.0.0.1, opens the browser
internal/app       pure state: config.json, games, engine selection; builds Status (types.go = contract)
internal/engine    Engine interface; slssteam.go (Linux), ost_common.go + ost_windows.go / ost_other.go
                   (Windows), freeze.go (steam.cfg + manifest backups), downgrade flows
internal/steam     OS helpers: Steam root discovery, VDF/ACF parsing, build version, start/stop/run,
                   process and engine-loaded checks (steam_linux.go / steam_windows.go / steam_other.go)
internal/server    HTTP JSON API, loopback Host/Origin guard, embedded web/ UI
```

Data flows one way: `server` calls `app`, `app` calls `engine` and `steam`. `engine` never
imports `app`; it gets what it needs through the `Store` interface.

## The contract rule

The JSON API is defined in three places that must stay in sync in the same change:

1. `TripleAAABatteries.md` (the documented contract),
2. `internal/app/types.go` (the Go types and JSON tags),
3. `internal/server/web/app.js` (the consumer).

If you add, rename or change the meaning of a field or endpoint, update all three and the README
API table. `EngineStatus.Compatible` is a tri-state `*bool`: `nil` means unknown (engine not
installed, Steam not found, network failure), `false` means confirmed unsupported, `true` means
confirmed supported. Never collapse `nil` into `false`; the UI shows different states for each.

## Conventions

- No CGO. Platform code goes in `*_linux.go` / `*_windows.go` / `*_other.go`; both GOOS must
  build and vet.
- User-facing strings (UI text, `problems`, error messages returned to the UI) are in Spanish.
  Code, comments, logs for developers and repo docs are in English.
- `gofmt` everything. Keep functions small; no dead code.
- Tests call public functions the way callers do and assert literal expected values (rendered
  config text, parsed versions, HTTP status and JSON bodies). Use `httptest` servers for network
  code; tests never touch the real Steam install or the network.
- Network: plain `net/http` with timeouts and the `userAgent` from `internal/engine/engine.go`.
- Files we place are recorded with their SHA-256 and only removed if the hash still matches.
  Anything we overwrite is backed up first and restored on uninstall.
- Web UI: plain HTML/CSS/JS, no frameworks or external JS/CSS libraries. The only external
  resource is the Monaspace fonts from jsDelivr, always with a system monospace fallback.
- The API must stay local: bind `127.0.0.1` and keep the loopback `Host` / same-`Origin` guard.

## Versioning and releases

The version lives in two places: `AppVersion` in `internal/app/types.go` and `userAgent` in
`internal/engine/engine.go`. Bump both, plus the example in `TripleAAABatteries.md` and the
download links in `README.md`.

1. Bump the version, run the full command list above, commit and push to `master`.
2. Tag `vX.Y.Z` and push the tag. `.github/workflows/release.yml` builds both binaries, checks
   that `--version` matches the tag, and attaches them to the GitHub release.
3. To release by hand instead: build both binaries into `dist/` and run
   `gh release create vX.Y.Z dist/TripleAAABatteries-linux-amd64 dist/TripleAAABatteries-windows-amd64.exe`.
4. Verify with `gh release view vX.Y.Z`: a release must never exist without both binaries.

`dist/` and `*.exe` are gitignored. Do not commit binaries.
