# TripleAAABatteries — spec

A small cross-platform app that makes it very easy for Steam Family members to play the
same shared game **at the same time** (Steam normally locks a shared licence to one player).

One Go binary for Linux and Windows, with an embedded local web UI (127.0.0.1, opens the user's
browser). UI text in Spanish (the user is Spanish). No CGO, no runtime dependencies.

## Why it works the way it does (2026-12 state)

Valve's backend became authoritative for family-share leases in Nov 2026. Reporting "I'm playing X"
for a borrowed game gets the session kicked after ~3 min. The working approach: the borrower's
client stops reporting the borrowed AppID to Steam (or reports a different one), and ignores the
server's lock/stop notices.

- **Windows engine: OpenSteamTool 1.5.8 (huanyuejue fork, GPL-3.0, Windows-only).**
  - Repo `huanyuejue/OpenSteamTool`, release asset `OpenSteamTool-1.5.8-Release.zip`
    (`https://github.com/huanyuejue/OpenSteamTool/releases/download/1.5.8/OpenSteamTool-1.5.8-Release.zip`).
    Zip contains `OpenSteamTool.dll`, `dwmapi.dll`, `xinput1_4.dll`, `version.dll.disabled`.
  - Install: copy `OpenSteamTool.dll`, `dwmapi.dll`, `xinput1_4.dll` into the Steam root
    (next to `steam.exe`). `version.dll.disabled` is NOT used.
  - Config: `<SteamRoot>\opensteamtool.toml`, hot-reloaded (500 ms).
    We manage `[family_share]` → `enabled = true`, `appids = [ ... ]` where `appids` = the
    AppIDs the user marked as shared-with-me. Also write `[log] level = "info"` and
    `[presence] display = "spacewar"`. Merge with an existing file if present (keep other keys).
    Valid TOML only: no duplicate keys (the repo's example file is broken; do not copy it).
  - Launch: Steam loads the DLLs automatically when `steam.exe` runs normally. Nothing special.
  - OST creates `<SteamRoot>\opensteamtool\` (logs: `netpacket.log` has family-share lines,
    `main.log`; pattern cache) and `<SteamRoot>\config\lua\`.
  - Compatibility: OST hashes `<SteamRoot>\steamclient64.dll` and `<SteamRoot>\steamui.dll` and
    fetches patterns from `huanyuejue/steam-monitor` (`pattern/steamclient/<sha>.toml`,
    `pattern/steamui/<sha>.toml`). `pattern/versions.json` maps build → channel + both hashes.
    If a hash is missing from `pattern/<component>/` → unsupported build.
  - Uninstall: delete the 3 DLLs we placed (hash-check against the manifest we recorded) and
    our managed keys; leave user data unless empty.
- **Linux engine: SLSsteam (AceSLS/SLSsteam, AGPL-3.0, active, release 20261217170016 on 2026-12-17).**
  - Release asset `SLSsteam-x86_64-Any-release.7z`
    (`https://github.com/AceSLS/SLSsteam/releases/download/<tag>/SLSsteam-x86_64-Any-release.7z`),
    extract 7z with pure-Go `github.com/bodgit/sevenzip`; pack contains `bin/SLSsteam.so` and
    `res/config.yaml`.
  - Install: copy `bin/SLSsteam.so` → `~/.local/share/TripleAAABatteries/engine/SLSsteam.so`.
  - Config: `~/.config/SLSsteam/config.yaml` (honours `XDG_CONFIG_HOME`). SLSsteam embeds a default
    template and hot-reloads this file. We write a COMPLETE file (every key explicit, because code
    defaults differ from the template: `DisableFamilyShareLock` and `API` default to true in code):
    start from the release's `res/config.yaml` template, then set:
    `DisableFamilyShareLock: yes`, `FakeAppIds: {<appid>: 480, ...}` for the user's marked games,
    `API: no`, `NotifyInit: yes`, `SafeMode: yes`, `WarnHashMissmatch: no`, `LogLevels: 0xff`.
    Do NOT put family-shared games in `AdditionalApps`.
  - Launch: Steam must be fully closed. Run
    `LD_AUDIT="$HOME/.local/share/TripleAAABatteries/engine/SLSsteam.so" /usr/bin/steam [args]`.
  - Status: `~/.SLSsteam.log` (truncated each start). First line `SLSsteam ... loading in steam (<pid>)`.
    Success marker strings: `initialized` / `Loaded successfully`. Failure: `Failed to find all
    patterns! Aborting...`, `Unknown steamclient.so hash! Aborting...` (SafeMode).
    While running: `pgrep -x steam` and `/proc/<pid>/maps` contains `SLSsteam`.
  - Compatibility: `res/updates.yaml` in the SLSsteam repo maps SLSsteam version → allowed SHA-256
    of the loaded `steamclient.so` (`~/.local/share/Steam/steamrt64/steamclient.so`, the steamrt64
    client). We check local hash against the entry for the installed SLSsteam version; if the local
    Steam build is not supported → engine.compatible=false.
- **Steam client update freeze (both OSes):**
  - Write `<SteamRoot>/steam.cfg` containing:
    ```
    BootStrapperInhibitAll=enable
    BootStrapperForceSelfUpdate=disable
    ```
    (append keys, preserve any other lines; if the file exists, backup saved in app dir).
  - Disable: restore previous file state.
- **Steam client downgrade (both OSes) to the latest build supported by the engine:**
  - Linux: overwrite `<SteamRoot>/package/steam_client_steamrt64.manifest` with the pinned manifest
    `https://raw.githubusercontent.com/Deadboy666/SteamTracking/headcrab/ClientManifest/steam_client_steamrt64`
    (built for SLSsteam; backup original to app dir), write `steam.cfg`, then run
    `LD_AUDIT=<so> /usr/bin/steam -forcesteamupdate -forcepackagedownload -exitsteam` and wait for
    exit; verify `<SteamRoot>/package/steam_client_steamrt64.manifest` `"version"` changed.
  - Windows: `steam.exe -forcesteamupdate -forcepackagedownload -overridepackageurl http://127.0.0.1:<port> -exitsteam`
    with a temporary localhost HTTP server: `/steam_client_win64` → old manifest of the target build;
    any other path → 302 to `https://client-update.steamstatic.com/<path>`. Target build = the highest
    build present in `huanyuejue/steam-monitor` `pattern/versions.json` with channel `stable` whose
    pattern TOMLs exist and for which a SteamTracking manifest exists. Find the manifest by walking
    GitHub API commits of `SteamTracking/SteamTracking` path `ClientManifest/steam_client_win64`
    (`https://api.github.com/repos/SteamTracking/SteamTracking/commits?path=ClientManifest/steam_client_win64&per_page=100`)
    and fetching `https://raw.githubusercontent.com/SteamTracking/SteamTracking/<sha>/ClientManifest/steam_client_win64`
    until `"version"` matches. Then verify `<SteamRoot>/package/steam_client_win64.manifest`, write steam.cfg.
  - Network: plain `net/http`, 20 s timeouts, no third-party HTTP libs.

## Layout

```
go.mod                      module github.com/SIGTERM-015/TripleAAABatteries
main.go                     flags: default = serve UI + open browser; --no-open; --port N; version
internal/app/types.go       JSON API types (the contract, see below)
internal/app/app.go         App: holds config + engines; methods used by HTTP handlers
internal/steam/             Steam detection & parsing (shared): root discovery, version, libraries,
                            appmanifest names, localconfig family group (best-effort), running check
internal/engine/engine.go   Engine interface + shared helpers
internal/engine/slssteam.go Linux engine
internal/engine/ost_*.go    Windows engine (ost_common.go shared, ost_windows.go / ost_other.go)
internal/engine/freeze.go   steam.cfg read/write + downgrade helpers (shared + per-OS)
internal/server/server.go   HTTP server + JSON API handlers
internal/server/web/index.html  embedded UI (go:embed in internal/server; CSS inline)
internal/server/web/app.js
```

All platform-specific code must compile on both GOOS (use `runtime.GOOS` checks or `*_linux.go` /
`*_windows.go` files; avoid CGO). `go build ./...` and `GOOS=windows GOARCH=amd64 go build ./...` must pass.
Keep functions small and testable; no dead code.

## JSON API (contract between backend and UI)

`GET /api/status` → `Status`:
```json
{
  "platform": "linux",
  "appVersion": "0.2.0",
  "steam": {
    "found": true, "root": "/home/u/.local/share/Steam", "build": "1797451042",
    "running": false, "engineLoaded": false
  },
  "engine": {
    "id": "slssteam", "name": "SLSsteam", "license": "AGPL-3.0",
    "installed": false, "version": "", "latestVersion": "20261217170016",
    "updateAvailable": false, "compatible": null, "detail": "..."
  },
  "freeze": { "enabled": false },
  "games": [
    { "appid": 1422450, "name": "Deadlock", "installed": true, "enabled": true }
  ],
  "problems": ["..."]
}
```
- `games`: union of installed games (all library folders) and enabled games (from our config).
  `enabled` = user marked this game as shared-with-me (to be filtered by the engine).
- `problems`: human-readable Spanish messages for the dashboard (engine not installed, Steam
  unsupported build, engine aborted in last log, etc.).

Mutations (all POST, empty or JSON body, respond with fresh `Status`):
- `POST /api/games/{appid}/enable` `{ "enabled": true|false }`
- `POST /api/games/add` `{ "appid": 123 }` (manual add not in installed list; resolves name best-effort)
- `POST /api/engine/install` (download/extract engine, write config)
- `POST /api/engine/uninstall`
- `POST /api/engine/apply` (write engine config for current games; Linux: no restart needed)
- `POST /api/steam/restart` (stop Steam if running, then start Steam with engine)
- `POST /api/games/{appid}/play` (ensure Steam started with engine, then open `steam://rungameid/<appid>`)
- `POST /api/freeze` `{ "enabled": true|false }`
- `POST /api/downgrade` (to latest engine-supported Steam build; may take minutes)
- `GET /api/logs` → `{ "lines": ["...last 80 lines of engine log..."] }`

Errors: HTTP 4xx/5xx with `{ "error": "mensaje en español" }`.

## App config (persisted)

`<userConfigDir>/TripleAAABatteries/config.json` (os.UserConfigDir):
```json
{ "enabledAppIds": [1234, 5678], "engineVersion": "1.5.8", "installedFiles": {"path": "sha256"} }
```
`installedFiles` records hashes of files we placed (for clean uninstall). Paths relative to Steam root
or engine dir.

## UI (web/)

Single page, Spanish, no build step, no external JS/CSS libraries (Monaspace fonts from jsDelivr with a
monospace fallback). Visual direction: warm dark, confident, big toggle per
game, clear "Todo listo / Falta un paso" hero state, one primary action button ("Reiniciar Steam con
TripleAAABatteries"). Show Steam build + engine version + compatibility pill; games list with toggles; freeze
toggle; "Restaurar Steam" (uninstall); logs drawer.
