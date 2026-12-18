# Brief de diseño — mockups ronda 2 de TripleAAABatteries

## El producto (en una frase)
TripleAAABatteries es una app de escritorio local (un binario Go que sirve un panel web en
127.0.0.1 y abre el navegador) que hace fácil a los miembros de una Familia de Steam jugar a la
vez al mismo juego de la biblioteca compartida. Instala un motor (SLSsteam en Linux, OpenSteamTool
en Windows), enciende los juegos que la familia comparte contigo, bloquea actualizaciones de Steam
y sabe volver a la versión de Steam que el motor soporta. Todo en español de España. El dueño dice
que la UI actual "da pena": esto es un rediseño completo desde cero.

## La UI actual (solo para conocer los datos y estados; NO copiar su aspecto)
- `TripleAAABatteries/internal/server/web/index.html`, `style.css`, `app.js`.
- La API JSON está en `TripleAAABatteries/TripleAAABatteries.md` (sección "JSON API").
- La UI real consume: `GET /api/status`, `GET /api/logs`, y POST a
  `/api/games/{appid}/enable {enabled}`, `/api/games/add {appid}`, `/api/games/{appid}/play`,
  `/api/engine/install`, `/api/engine/apply`, `/api/engine/uninstall`, `/api/steam/restart`,
  `/api/freeze {enabled}`, `/api/downgrade`. Los mockups no necesitan llamar a la API: usan un
  objeto de estado falso y un selector para ciclar entre estados.

## Datos reales que hay que enseñar
- Marca: **TripleAAABatteries** + píldora de estado.
- Estado del entorno: **Steam** (build p. ej. `1797451042` · cerrado/abierto), **Motor**
  (SLSsteam `20261217170016` / sin instalar / actualizable), **Compatibilidad**
  (Compatible / No compatible / Sin comprobar / Sin instalar).
- **Hero** = titular grande + UNA acción principal, según estado:
  - (a) motor sin instalar → «Instala el motor para empezar» / «Instalar motor»
  - (b) Steam más nuevo que el motor → «Steam es más nuevo que el motor» / «Cambiar a la versión
    compatible» (+ secundaria «Actualizar motor»)
  - (c) Steam abierto sin el motor → «Reinicia Steam con TripleAAABatteries» / «Reiniciar Steam
    con TripleAAABatteries»
  - (d) listo, Steam abierto con motor y juegos activados → «Tu familia juega a la vez» /
    «Jugar a <juego>»; si no hay juegos activados → «Elige qué juegos compartes»
  - (e) listo, Steam cerrado → «Abre Steam con TripleAAABatteries» / «Abrir Steam con
    TripleAAABatteries»
- **Juegos**: Deadlock (AppID 1422450), ELDEN RING (1245620), Hades (1145360), Stardew Valley
  (413150)… con su AppID, una palabra de estado («Compartido contigo», «En tu biblioteca», «Sin
  instalar») y un interruptor por juego; los activados llevan botón «Jugar». Formulario «Añadir
  juego por AppID»; filtro si hay más de 6 juegos; estado vacío.
- **Ajustes**: interruptor «Bloquear actualizaciones de Steam»; tarjeta Motor (versión instalada,
  «Aplicar de nuevo», «Actualizar motor»); tarjeta «Usar Steam compatible» → «Cambiar a la
  versión compatible» (ocupado: «Cambiando versión…», puede tardar minutos); «Restaurar Steam»
  con confirmación en dos pasos.
- **Problemas**: avisos ámbar si los hay (p. ej. «Steam está abierto sin TripleAAABatteries
  cargado…»).
- **Registro**: «Ver registro» abre un cajón con líneas monoespaciadas del log del motor.
- **Pie**: «Motor: SLSsteam (Linux) / OpenSteamTool (Windows) · proyecto independiente, no
  afiliado a Valve» y versión «v0.1.1 · linux».
- Botones ocupados: «Instalando…», «Reiniciando Steam…», «Cambiando versión…»; toasts de error.

## La web personal del dueño (inspiración obligatoria para 1 de los 5 mockups)
https://sigterm.vodka/ («Templ3 | Sigterm»), copia en `/tmp/sigterm-site/index.html`,
`/tmp/sigterm-site/layout.css`, `/tmp/sigterm-site/logo.svg`.
Su lenguaje: estética de sistema operativo retro / terminal de escritorio; tipografías Monaspace
(Neon mono, Argon cuerpo, Krypton títulos, Xenon display; se pueden cargar de jsDelivr
fontsource, p. ej.
`https://cdn.jsdelivr.net/fontsource/fonts/monaspace-neon@latest/latin-400-normal.woff2` y
`monaspace-argon@latest`, `monaspace-krypton@latest`, `monaspace-xenon@latest`); paleta OKLCH
cálida casi negra:
`--bg oklch(6% .01 60)`, `--bg-elevated oklch(10% .012 60)`, `--panel oklch(13% .015 55)`,
`--panel-border oklch(22% .02 55)`, `--text oklch(94% .015 70)`, `--muted oklch(65% .02 60)`,
`--amber oklch(72% .14 80)` (con brillo `--amber-glow oklch(82% .16 85)`),
`--magenta oklch(45% .22 350)` / `--magenta-bright oklch(72% .18 345)`,
verdes terminal `oklch(72% .18 145)`, `--oxide oklch(38% .12 30)`;
bordes duros de 1px, sin burbujas redondeadas, etiquetas display en mayúsculas con
letter-spacing, barra de tareas inferior de 32px con botón de inicio e iconos de apps, sensación
de «escritorio». El mockup NO debe copiar el logo ni textos de sigterm.vodka: comparte el
lenguaje visual (marca propia para TripleAAABatteries, p. ej. una pila/«AAA» hecha en CSS/SVG).

## Formato de cada mockup
- Un único `index.html` autocontenido (CSS y JS en línea; fuentes externas solo con fallback
  monoespaciado del sistema).
- Interactivo: objeto de estado falso y un selector visible (p. ej. en una esquina o barra) para
  ciclar por los 5 estados de hero y Steam abierto/cerrado, además de juegos activados; toggles y
  botones mutan el estado local. Por defecto: motor instalado, compatible, 2 juegos activados,
  Steam cerrado (estado e).
- Pensado para 1280–1440px de ancho y usable a 390px.
- Textos en español correcto y natural; accesible (foco visible, switches con `<input>` real o
  `role="switch"`).
- Comentario breve al principio del archivo explicando la dirección (2–3 líneas).
- Validar con `node --check` el JS extraído (node v26 en
  `/home/sigterm/.local/share/vite-plus/bin/node`) y sacar captura con Chromium headless:
  `~/.cache/ms-playwright/chromium_headless_shell-1259/chrome-headless-shell-linux64/chrome-headless-shell --headless --no-sandbox --disable-gpu --hide-scrollbars --screenshot=<ruta>/preview.png --window-size=1440,1000 file://<ruta>/index.html`
  (si falla, probar `~/.cache/ms-playwright/chromium-1259/chrome-linux64/chrome`). Guardar
  `preview.png` junto al mockup.

## Los 5 conceptos (uno por carpeta, solo cambia el nombre de carpeta y el concepto)
1. `mockups/round2/<serie>/01-...` — libre, el concepto más fuerte de la serie.
2. `mockups/round2/<serie>/02-...` — libre.
3. `mockups/round2/<serie>/03-...` — libre.
4. `mockups/round2/<serie>/04-...` — libre.
5. `mockups/round2/<serie>/05-sigterm-vodka/` — **inspirado en https://sigterm.vodka/** (el
   lenguaje retro-OS/terminal descrito arriba).
Los 5 deben ser direcciones visuales distintas entre sí (no cinco variantes de lo mismo):
explorar registros, composiciones y metáforas diferentes para el mismo producto.
