# TripleAAABatteries

Juega a la vez a los juegos que tu familia comparte en Steam. Un ejecutable, una página local
en español, sin dependencias. Windows y Linux.

## Uso rápido

Linux (x86_64):
```bash
chmod +x dist/TripleAAABatteries-linux-amd64
./dist/TripleAAABatteries-linux-amd64          # abre http://127.0.0.1:<puerto> en el navegador
```
Windows (x86_64): doble clic en `dist\TripleAAABatteries-windows-amd64.exe`.

Opciones: `--no-open` (no abre el navegador), `--port N`, `--version`.

En la página:
1. **Instalar motor** – Linux descarga y descomprime SLSsteam (release oficial de GitHub,
   `SLSsteam-x86_64-Any-release.7z`) en `~/.local/share/TripleAAABatteries/engine/SLSsteam.so`
   y escribe `~/.config/SLSsteam/config.yaml`; Windows descarga OpenSteamTool 1.5.8, copia sus
   3 DLLs a la carpeta de Steam y escribe `opensteamtool.toml`.
2. Activa los juegos que la familia comparte contigo (se guarda en
   `~/.config/TripleAAABatteries/config.json`). Cada cambio se aplica en caliente a la
   configuración del motor.
3. **Reiniciar / abrir Steam con TripleAAABatteries** – en Linux cierra Steam y lo arranca con
   `LD_AUDIT=<ruta>/SLSsteam.so`; en Windows basta con arrancar Steam normalmente (las DLLs ya
   están en su carpeta).
4. **Jugar** – abre `steam://rungameid/<appid>`.

### Motores

| SO | Motor | Licencia | Qué hace con los juegos activados |
|---|---|---|---|
| Linux | SLSsteam (`AceSLS/SLSsteam`) | AGPL-3.0 | `DisableFamilyShareLock: yes` + `FakeAppIds: {<appid>: 480}`; no añade nada a `AdditionalApps` |
| Windows | OpenSteamTool 1.5.8 (`huanyuejue/OpenSteamTool`) | GPL-3.0 | `[family_share] enabled = true` + `appids = [...]` |

Los motores son proyectos open source de terceros; el binario los descarga de sus releases
oficiales de GitHub. `TripleAAABatteries` no redistribuye sus binarios ni modifica archivos
de Steam: solo escribe la configuración del motor y lanza Steam.

### Compatibilidad con la versión de Steam

El estado muestra la compilación de Steam y si el motor la soporta:

- Linux: sha256 de `<Steam>/steamrt64/steamclient.so` frente a `res/updates.yaml` de SLSsteam.
- Windows: sha256 de `steamclient64.dll` y `steamui.dll` frente a los patrones publicados en
  `huanyuejue/steam-monitor/main/pattern/{steamclient,steamui}/<sha256>.toml`.

Si Steam se actualiza y el motor aún no lo soporta, la página ofrece **Cambiar a la versión
compatible** (`POST /api/downgrade`): descarga el manifiesto fijado (`Deadboy666/SteamTracking`
rama `headcrab` en Linux; historial de `SteamTracking/SteamTracking` en Windows), ejecuta
`steam -forcesteamupdate -forcepackagedownload ... -exitsteam` y activa el bloqueo de updates
(`steam.cfg`).

### Bloquear actualizaciones

Escribe `<Steam>/steam.cfg`:
```
BootStrapperInhibitAll=enable
BootStrapperForceSelfUpdate=disable
```
El estado previo se guarda en `<config>/steam.cfg.state.json` y se restaura al desactivar.

### Restaurar

**Restaurar Steam** quita las DLLs o el `.so` que instaló la app (verificando su sha256),
limpia las claves que gestiona y deja Steam como estaba.

## Detalles

- La investigación de base (GreenLuma, SLSsteam, OpenSteamTool, cs.rin.ru) está en `../RESEARCH.md`
  y `../research/`.
- `TripleAAABatteries.md` es la especificación técnica (API JSON, layout, estados).
- Código: Go puro sin CGO; `go test ./...`, `go vet ./...` y build cruzado Windows verificados.
- Logs del motor: `~/.SLSsteam.log` (Linux) o `<Steam>\opensteamtool\netpacket.log` (Windows),
  visibles en el panel **Ver registro**.

## Riesgo

Ambos motores modifican en memoria el cliente de Steam (y lo que este reporta a Valve). Valve
hasta ahora responde con desconexiones/kicks, no con bans reportados, pero es un proyecto
independiente, no afiliado a Valve. Úsalo bajo tu responsabilidad.
