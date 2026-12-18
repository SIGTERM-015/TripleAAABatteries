<p align="center">
  <img src="docs/social.png" alt="TripleAAABatteries: play your Steam Family library at the same time" width="100%">
</p>

# TripleAAABatteries

**Play your Steam Family library at the same time.** One small binary for Linux and Windows that
sets up a community engine so that everyone in your Steam Family can play the same shared game
at once, from a local web panel.

[![CI](https://github.com/SIGTERM-015/TripleAAABatteries/actions/workflows/ci.yml/badge.svg)](https://github.com/SIGTERM-015/TripleAAABatteries/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/SIGTERM-015/TripleAAABatteries)](https://github.com/SIGTERM-015/TripleAAABatteries/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-amber)](LICENSE)

## Why

Steam Families shares a library, but each game licence can only be played by one member at a
time. Since Valve made its backend authoritative for family-share leases in November 2026,
client-side lock bypasses stopped working: a borrower who reports "playing X" is kicked after a
few minutes. What still works is a client that never reports the borrowed AppID and ignores the
lock notices. TripleAAABatteries installs and configures the engine that does this for your OS and
manages everything around it, so you don't have to edit configs or chase Steam updates.

## Features

- **One click setup.** Downloads the engine from its official GitHub release and writes a complete,
  valid configuration.
- **Per-game toggles.** Lists the games installed in every Steam library folder; turn on the ones
  the family shares with you, or add any game by AppID. Changes are hot-reloaded by the engine.
- **Launch and play.** Restarts Steam with the engine loaded and opens `steam://rungameid/<appid>`.
- **Compatibility check.** Hashes your Steam client and compares it with the builds the engine
  supports, so you know before you launch.
- **Update freeze.** Writes `steam.cfg` to stop Steam from updating past a supported build.
- **Roll back Steam.** Downgrades the client to the newest build the engine supports, then freezes it.
- **Clean restore.** Removes only the files it placed (verified by SHA-256) and restores previous configs.
- **Local and self-contained.** Pure Go, no CGO, no runtime dependencies. The panel listens on
  `127.0.0.1` only and rejects cross-origin requests.

## Install

Download the binary for your OS from the
[v0.2.0 release](https://github.com/SIGTERM-015/TripleAAABatteries/releases/tag/v0.2.0).

**Linux (x86_64)**

```bash
curl -LO https://github.com/SIGTERM-015/TripleAAABatteries/releases/download/v0.2.0/TripleAAABatteries-linux-amd64
chmod +x TripleAAABatteries-linux-amd64
./TripleAAABatteries-linux-amd64
```

**Windows (x86_64)**

Download
[`TripleAAABatteries-windows-amd64.exe`](https://github.com/SIGTERM-015/TripleAAABatteries/releases/download/v0.2.0/TripleAAABatteries-windows-amd64.exe)
and double-click it. Windows SmartScreen may warn about an unsigned binary.

**From source** (Go 1.24+)

```bash
go install github.com/SIGTERM-015/TripleAAABatteries@latest
# or
git clone https://github.com/SIGTERM-015/TripleAAABatteries && cd TripleAAABatteries
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o TripleAAABatteries .
```

## Usage

Run the binary. It starts the panel on a free local port and opens it in your browser.

1. **Instalar motor** downloads the engine and writes its configuration.
2. Turn on the games the family shares with you.
3. **Abrir Steam con TripleAAABatteries** restarts Steam with the engine loaded (on Windows a
   normal Steam start is enough once the engine is installed).
4. **Jugar** launches the game. Everyone in the family can now play it at the same time.

Only borrowers need it: run it on each PC that plays a game shared by another family member. The
owner plays as usual.

| Flag | Effect |
|---|---|
| `--no-open` | Do not open the browser |
| `--port N` | Listen on `127.0.0.1:N` (default: a free port) |
| `--version` | Print the version and exit |

## Screenshots

| Ready to launch | Family playing |
|---|---|
| ![Ready: "Abre Steam con TripleAAABatteries"](docs/screenshots/ready.png) | ![Running: "Tu familia juega a la vez"](docs/screenshots/running.png) |
| **First run** | **Steam newer than the engine** |
| ![Fresh install: "Instala el motor para empezar"](docs/screenshots/fresh.png) | ![Unsupported Steam build with rollback offered](docs/screenshots/stale.png) |

The interface is in Spanish by design; this README and the code are in English.

## How it works

TripleAAABatteries does not patch Steam itself. It installs a third-party engine, writes the
engine's config, and launches Steam.

| OS | Engine | Licence | Config it writes |
|---|---|---|---|
| Linux | [SLSsteam](https://github.com/AceSLS/SLSsteam) (latest release) | AGPL-3.0 | `~/.config/SLSsteam/config.yaml`: `DisableFamilyShareLock: yes`, `FakeAppIds: {<appid>: 480}` per enabled game |
| Windows | [OpenSteamTool](https://github.com/huanyuejue/OpenSteamTool) 1.5.8 | GPL-3.0 | `<Steam>\opensteamtool.toml`: `[family_share] enabled = true`, `appids = [...]` |

| File | Purpose |
|---|---|
| `~/.local/share/TripleAAABatteries/engine/SLSsteam.so` | Linux engine, loaded with `LD_AUDIT` |
| `<Steam>\OpenSteamTool.dll`, `dwmapi.dll`, `xinput1_4.dll` | Windows engine, loaded by `steam.exe` |
| `<Steam>/steam.cfg` | Update freeze (`BootStrapperInhibitAll=enable`, `BootStrapperForceSelfUpdate=disable`) |
| `<UserConfigDir>/TripleAAABatteries/config.json` | Enabled AppIDs, engine version, SHA-256 of installed files |

Details on config contents, compatibility checks and the downgrade flow:
[docs/how-it-works.md](docs/how-it-works.md).

### Local API

The panel is a static page over a small JSON API. All mutations return the fresh status; errors
are `{"error": "..."}` with a 4xx/5xx code. Full contract: [TripleAAABatteries.md](TripleAAABatteries.md).

| Method | Path | Body | Action |
|---|---|---|---|
| `GET` | `/api/status` | | Steam, engine, freeze, games and problems |
| `GET` | `/api/logs` | | Last 80 lines of the engine log |
| `POST` | `/api/games/{appid}/enable` | `{"enabled": bool}` | Toggle a game |
| `POST` | `/api/games/add` | `{"appid": n}` | Add a game by AppID |
| `POST` | `/api/games/{appid}/play` | | Start Steam with the engine and launch the game |
| `POST` | `/api/engine/install` | | Download the engine and write its config |
| `POST` | `/api/engine/uninstall` | | Restore Steam |
| `POST` | `/api/engine/apply` | | Rewrite the engine config |
| `POST` | `/api/steam/restart` | | Restart Steam with the engine |
| `POST` | `/api/freeze` | `{"enabled": bool}` | Toggle the update freeze |
| `POST` | `/api/downgrade` | | Roll Steam back to the newest supported build |

## Development

```bash
go build ./...
go vet ./...
go test ./...
GOOS=windows GOARCH=amd64 go build ./...   # the Windows engine must always compile
```

The web UI (`internal/server/web/`) is plain HTML and JavaScript embedded with `go:embed`; there is
no build step. Release binaries:

```bash
CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/TripleAAABatteries-linux-amd64 .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/TripleAAABatteries-windows-amd64.exe .
```

### Project layout

```
main.go                 flags, HTTP listener, browser launch
internal/app/           state and the Status contract (types.go)
internal/engine/        SLSsteam (Linux), OpenSteamTool (Windows), steam.cfg freeze, downgrade
internal/steam/         Steam discovery, libraries, manifests, process control per OS
internal/server/        JSON API and the embedded web UI (web/index.html, web/app.js)
docs/                   how-it-works notes, screenshots, social image
mockups/                design exploration for the UI
TripleAAABatteries.md   technical spec and API contract
```

## Credits and licences

TripleAAABatteries is released under the [MIT License](LICENSE).

It downloads, at runtime and from their official releases, engines it does not redistribute:

- [SLSsteam](https://github.com/AceSLS/SLSsteam) by AceSLS, AGPL-3.0.
- [OpenSteamTool](https://github.com/huanyuejue/OpenSteamTool) (huanyuejue fork), GPL-3.0.
  Compatibility patterns from [huanyuejue/steam-monitor](https://github.com/huanyuejue/steam-monitor).
- Steam client manifests from [SteamTracking](https://github.com/SteamTracking/SteamTracking) and
  [Deadboy666/SteamTracking](https://github.com/Deadboy666/SteamTracking).
- UI fonts: [Monaspace](https://github.com/githubnext/monaspace) by GitHub Next, SIL Open Font
  License 1.1, loaded from jsDelivr with a system monospace fallback.

## Disclaimer

This is an independent project. It is not affiliated with, endorsed by or supported by Valve
Corporation. Steam and Steam Families are trademarks of Valve. Both engines modify the Steam
client in memory and change what it reports to Valve. So far Valve has responded with
disconnects, not reported bans, but modifying the Steam client carries some risk to your account.
Use it at your own risk, and only with games your family actually owns.
