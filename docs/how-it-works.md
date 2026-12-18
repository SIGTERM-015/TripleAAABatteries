# How it works

Technical notes on what TripleAAABatteries writes and runs. Paths use `<Steam>` for the Steam
root and `<app>` for `<UserConfigDir>/TripleAAABatteries` (`~/.config/TripleAAABatteries` on
Linux, `%AppData%\TripleAAABatteries` on Windows). The source of truth is the code in
`internal/engine` and `internal/steam`.

## The idea

Since November 2026 Valve's backend decides who holds a family-share lease. A borrower whose
client reports "playing X" for a borrowed game is kicked after about three minutes. Both engines
make the borrower's client stop reporting the borrowed AppID (or report Spacewar, AppID 480
instead) and ignore the server's lock and stop-playing notices.

## Steam discovery

- Linux: `$STEAM_ROOT`, then `~/.steam/steam`, `~/.local/share/Steam`, `~/.steam/root`.
  Steam is started through `/usr/bin/steam` (or `<Steam>/steam.sh`).
- Windows: `$STEAM_ROOT`, then `HKCU\Software\Valve\Steam` value `SteamPath`, then `C:\Program Files (x86)\Steam` and
  `C:\Program Files\Steam`.
- Games: every library in `steamapps/libraryfolders.vdf`, names from `appmanifest_<appid>.acf`.
- Build: the `"version"` of the client manifest in `<Steam>/package/`.

## Linux: SLSsteam

- Download: latest release of `AceSLS/SLSsteam` (asset `*x86_64-Any-release.7z`), extracted
  in-process with a pure-Go 7z reader.
- Install: `bin/SLSsteam.so` to `~/.local/share/TripleAAABatteries/engine/SLSsteam.so`
  (honours `XDG_DATA_HOME`); its SHA-256 goes to `<app>/config.json`.
- Config: `~/.config/SLSsteam/config.yaml` (honours `XDG_CONFIG_HOME`). A complete file built
  from the release's `res/config.yaml` template, because SLSsteam's code defaults differ from the
  template. Any previous file is backed up to `<app>/SLSsteam-config.yaml.bak`.

  ```yaml
  DisableFamilyShareLock: yes
  SafeMode: yes
  WarnHashMissmatch: no
  NotifyInit: yes
  API: no
  LogLevels: 0xff
  FakeAppIds:
    1422450: 480    # one line per enabled game
  ```

  Shared games are not added to `AdditionalApps`. SLSsteam hot-reloads the file, so toggles apply
  without a restart.
- Launch: Steam is shut down, then started with
  `LD_AUDIT=~/.local/share/TripleAAABatteries/engine/SLSsteam.so`.
- Status: `~/.SLSsteam.log` (rewritten on each Steam start), and `/proc/<pid>/maps` of the
  `steam` process to tell whether the engine is loaded.
- Compatibility: SHA-256 of `<Steam>/steamrt64/steamclient.so` against the hashes listed for the
  installed SLSsteam version in `res/updates.yaml` on SLSsteam's `main` branch.

## Windows: OpenSteamTool 1.5.8

- Download: `OpenSteamTool-1.5.8-Release.zip` from `huanyuejue/OpenSteamTool`.
- Install: `OpenSteamTool.dll`, `dwmapi.dll` and `xinput1_4.dll` into `<Steam>` next to
  `steam.exe`, with their SHA-256 recorded. `version.dll.disabled` is not used. Steam loads the
  DLLs on a normal start.
- Config: `<Steam>\opensteamtool.toml`, merged with any existing keys and hot-reloaded by the engine:

  ```toml
  [log]
  level = "info"

  [presence]
  display = "spacewar"

  [family_share]
  enabled = true
  appids = [1145360, 1422450]
  ```

- Logs: `<Steam>\opensteamtool\netpacket.log`.
- Compatibility: SHA-256 of `steamclient64.dll` and `steamui.dll` must both have a pattern file
  in `huanyuejue/steam-monitor` (`pattern/steamclient/<sha>.toml`, `pattern/steamui/<sha>.toml`).

## Update freeze (both)

`<Steam>/steam.cfg` gets:

```
BootStrapperInhibitAll=enable
BootStrapperForceSelfUpdate=disable
```

Other lines are kept. The previous state (file contents or absence) is saved in
`<app>/steam.cfg.state.json` and restored exactly when the freeze is turned off.

## Rolling Steam back (both)

`POST /api/downgrade` closes Steam, forces a controlled client update to an engine-supported
build, verifies the result, and turns the freeze on. It can take several minutes.

- **Linux:** backs up `<Steam>/package/steam_client_steamrt64.manifest` to
  `<app>/steam_client_steamrt64.manifest.bak`, replaces it with the pinned manifest from
  `Deadboy666/SteamTracking` (branch `headcrab`), then runs
  `steam -forcesteamupdate -forcepackagedownload -exitsteam` with the engine loaded. Success is
  judged by the resulting `steamclient.so` hash, not by the manifest.
- **Windows:** picks the newest `stable` build in steam-monitor's `pattern/versions.json` with
  both pattern files present, finds that build's `steam_client_win64` manifest by walking the
  `SteamTracking/SteamTracking` commit history, and serves it from a temporary
  `127.0.0.1` server: `/steam_client_win64` returns the manifest and every other path redirects
  to `client-update.steamstatic.com`. Steam runs with
  `-forcesteamupdate -forcepackagedownload -overridepackageurl http://127.0.0.1:<port> -exitsteam`,
  and the resulting build must match the target.

## Restore

`POST /api/engine/uninstall` stops Steam, deletes only the engine files whose SHA-256 still
matches what was recorded at install, restores the backed-up engine config (or strips only the
managed keys from `opensteamtool.toml`), and restores the original Steam client manifest if a
downgrade replaced it. Games and save data are never touched.

## Local API safety

The server binds to `127.0.0.1` only. Every `/api/` request must carry a loopback `Host`
(`127.0.0.1`, `localhost`, `::1`), which blocks DNS rebinding, and if the browser sends an
`Origin` it must match the host, which blocks cross-site requests from other pages.
