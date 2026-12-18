"use strict";

/* TripleAAABatteries — escritorio retro para Steam Family.
   Habla con el backend Go: GET /api/status, GET /api/logs y POST en /api/*.
   Toda la interfaz se repinta desde el último Status; el foco y el texto del
   filtro / AppID se conservan entre repintados. */

const POLL_MS = 5000;
const LOG_REFRESH_MS = 2500;
const CONFIRM_RESTORE_MS = 6000;

const BUSY = {
  install: "Instalando…",
  update: "Actualizando motor…",
  restart: "Reiniciando Steam…",
  downgrade: "Cambiando versión…",
  play: "Abriendo juego…",
  apply: "Aplicando…",
  uninstall: "Restaurando Steam…",
  add: "Añadiendo…",
  freeze: "Aplicando…",
};

const WINS = [
  { id: "main", label: "estado", glyph: "[⚡]", title: "triple<b>AAA</b>batteries.exe" },
  { id: "games", label: "juegos", glyph: "{▶}", title: "juegos — biblioteca familiar" },
  { id: "env", label: "entorno", glyph: ":: ", title: "entorno — sysinfo" },
  { id: "set", label: "ajustes", glyph: "[≡]", title: "ajustes — panel de control" },
  { id: "log", label: "registro", glyph: ">_ ", title: "registro — tail -f motor.log" },
];

const BAT =
  '<svg width="16" height="14" viewBox="0 0 16 14" aria-hidden="true" fill="none" stroke="currentColor">' +
  '<rect x=".5" y="3.5" width="4" height="10"/><rect x="6" y="3.5" width="4" height="10"/><rect x="11.5" y="3.5" width="4" height="10"/>' +
  '<path d="M1.5 1.5h2M7 1.5h2M12.5 1.5h2"/><path d="M1.5 9h2M7 7h2M12.5 5h2" stroke-width="3"/></svg>';

const state = {
  status: null,
  loadError: null,
  busy: null, // { kind, appid } — una acción global en curso
  busyGames: new Set(), // appids con toggle en vuelo
  filter: "",
  addValue: "",
  confirmRestore: false,
  logOpen: false,
  logLines: [],
  logError: null,
};

let open = { main: true, games: true, env: true, set: true };
let menuOpen = false;
let restoreTimer = null;
let pollTimer = null;
let logTimer = null;
let pollInFlight = false;
let statusEpoch = 0;

const $ = (id) => document.getElementById(id);
const h = (v) =>
  String(v).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));

/* ---------- helpers sobre Status ---------- */

const engineName = () => (state.status && state.status.engine && state.status.engine.name) || "el motor";
const enabledGames = () => ((state.status && state.status.games) || []).filter((g) => g.enabled);
const gameName = (g) => g.name || `App ${g.appid}`;
const countText = (n) => (n === 1 ? "1 juego activado" : `${n} juegos activados`);

function isBusy(kind, appid) {
  return Boolean(state.busy) && state.busy.kind === kind && (appid == null || state.busy.appid === appid);
}
const anyBusy = () => Boolean(state.busy);
const btnLabel = (kind, label, appid) => (isBusy(kind, appid) ? BUSY[kind] || label : label);
const bar = (kind, appid) => (isBusy(kind, appid) ? '<span class="bar" aria-hidden="true"></span>' : "");

function showFilter() {
  return Boolean(state.status) && state.status.games.length > 6;
}

function visibleGames() {
  const games = (state.status && state.status.games) || [];
  const q = state.filter.trim().toLocaleLowerCase("es");
  if (!showFilter() || !q) return games.slice();
  return games.filter((g) => gameName(g).toLocaleLowerCase("es").includes(q) || String(g.appid).includes(q));
}

function compatInfo() {
  const e = (state.status && state.status.engine) || {};
  if (!e.installed) return { label: "Sin instalar", tone: "off", pillTone: "off" };
  if (e.compatible === true) return { label: "Compatible", tone: "ok", pillTone: "ok" };
  if (e.compatible === false) return { label: "No compatible", tone: "bad", pillTone: "warn" };
  return { label: "Sin comprobar", tone: "off", pillTone: "off" };
}

function gameWord(g) {
  if (!g.installed) return "Sin instalar";
  return g.enabled ? "Compartido contigo" : "En tu biblioteca";
}
const gameTone = (g) => (!g.installed ? "off" : g.enabled ? "shared" : "own");

/**
 * Deriva el hero del Status del backend. Casos:
 *  a) motor sin instalar -> "Instala el motor para empezar" / instalar.
 *  b) motor instalado, compatible === false -> "Steam es más nuevo que el motor" / bajar Steam
 *     (secundaria: actualizar motor).
 *  c) instalado, compatible !== false, Steam abierto sin motor -> reiniciar Steam con motor.
 *  d) listo con Steam abierto y motor cargado -> jugar al primer juego activado, o elegir juegos.
 *  e) listo con Steam cerrado -> abrir Steam con TripleAAABatteries.
 * Tonos: "ok" (verde), "act" (ámbar), "wait" (neutro).
 */
function deriveHero(s) {
  const steam = (s && s.steam) || {};
  const engine = (s && s.engine) || {};
  const games = Array.isArray(s && s.games) ? s.games : [];
  const name = engine.name || "el motor";
  const enabled = games.filter((g) => g.enabled);
  const n = enabled.length;

  if (!engine.installed) {
    return {
      key: "a", tone: "act", pill: "Falta el motor", headline: "Instala el motor para empezar",
      sub: `Descargamos ${name} y dejamos la configuración lista. Tus juegos y partidas guardadas no se tocan.`,
      action: { kind: "install", label: "Instalar motor" }, secondary: null, step: 0,
    };
  }
  if (engine.compatible === false) {
    return {
      key: "b", tone: "act", pill: "Steam no compatible", headline: "Steam es más nuevo que el motor",
      sub: `Steam se actualizó a la build ${steam.build || "más reciente"} y ${name} aún no la soporta. Vuelve a la versión compatible o prueba a actualizar el motor.`,
      action: { kind: "downgrade", label: "Cambiar a la versión compatible" },
      secondary: { kind: "install", label: "Actualizar motor" }, step: 1,
    };
  }
  if (steam.running && !steam.engineLoaded) {
    return {
      key: "c", tone: "act", pill: "Steam sin motor", headline: "Reinicia Steam con TripleAAABatteries",
      sub: "Steam está abierto en modo normal. Reinícialo desde aquí para que la familia pueda jugar a la vez.",
      action: { kind: "restart", label: "Reiniciar Steam con TripleAAABatteries" }, secondary: null, step: 2,
    };
  }
  if (steam.running && steam.engineLoaded) {
    if (n) {
      return {
        key: "d", tone: "ok", pill: "Todo listo", headline: "Tu familia juega a la vez",
        sub: `${name} está activo en Steam con ${countText(n)}. Nadie tiene que esperar turno.`,
        action: { kind: "play", label: `Jugar a ${gameName(enabled[0])}`, appid: enabled[0].appid },
        secondary: null, step: 4,
      };
    }
    return {
      key: "d0", tone: "wait", pill: "Elige juegos", headline: "Elige qué juegos compartes",
      sub: `${name} ya está activo. Enciende abajo los juegos que la familia comparte contigo.`,
      action: { kind: "focus-games", label: "Elegir juegos" }, secondary: null, step: 3,
    };
  }
  return {
    key: "e", tone: "wait", pill: "Listo cuando tú", headline: "Abre Steam con TripleAAABatteries",
    sub: n ? `Tienes ${countText(n)}. Abre Steam desde aquí y la familia podrá jugar a la vez.`
         : "El motor está preparado. Abre Steam desde aquí y elige qué juegos compartes.",
    action: { kind: "restart", label: "Abrir Steam con TripleAAABatteries" }, secondary: null, step: n ? 4 : 3,
  };
}

function cells(hero) {
  const e = state.status.engine;
  const st = state.status.steam;
  return [
    { k: "Motor instalado", on: Boolean(e.installed) },
    { k: "Steam compatible", on: Boolean(e.installed) && e.compatible !== false },
    { k: "Steam con motor", on: Boolean(st.running && st.engineLoaded) },
    { k: "Juegos elegidos", on: enabledGames().length > 0, pending: hero.action.kind === "focus-games" },
  ];
}

function envRows() {
  const s = state.status;
  const e = s.engine;
  const st = s.steam;
  const c = compatInfo();
  const steamNote = !st.found ? "no encontrado" : st.running ? (st.engineLoaded ? "abierto · con motor" : "abierto · sin motor") : "cerrado";
  const steamTone = !st.found ? "bad" : st.running ? (st.engineLoaded ? "ok" : "warn") : "off";
  const engNote = !e.installed ? "sin instalar" : e.updateAvailable ? `actualizable a ${e.latestVersion || "otra versión"}` : "al día";
  const engTone = !e.installed ? "warn" : e.updateAvailable ? "warn" : "ok";
  return [
    { k: "Steam", v: st.found ? st.build || "detectado" : "—", note: steamNote, tone: steamTone },
    { k: "Motor", v: e.installed ? `${e.name}${e.version ? " " + e.version : ""}` : "Sin instalar", note: engNote, tone: engTone },
    { k: "Compatibilidad", v: e.detail || c.label, note: c.label, tone: c.tone === "bad" ? "warn" : c.tone },
    { k: "Juegos", v: `${enabledGames().length} activados · ${s.games.length} en total`, note: e.installed ? "en el motor" : "pendiente", tone: enabledGames().length ? "ok" : "off" },
  ];
}

/* ---------- pintado ---------- */

function win(id, body, extra = "") {
  const w = WINS.find((x) => x.id === id);
  const isOpen = id === "log" ? state.logOpen : Boolean(open[id]);
  return `<section class="win${extra}" id="w-${id}" aria-label="${w.label}"${isOpen ? "" : " hidden"}>` +
    `<div class="tb"><span class="t">${w.title}</span><span class="wc">` +
    `<button type="button" id="min-${id}" data-min="${id}" aria-label="Minimizar ${w.label}">_</button>` +
    `<button type="button" class="x" id="x-${id}" data-min="${id}" aria-label="Cerrar ${w.label}">×</button>` +
    `</span></div>${body}</section>`;
}

function heroBtn(a, cls) {
  if (!a) return "";
  const dis = anyBusy() ? " disabled" : "";
  return `<button type="button" id="hero-${cls}" class="btn ${cls}" data-act="${a.kind}"${a.appid != null ? ` data-appid="${a.appid}"` : ""}${dis}>` +
    `${bar(a.kind, a.appid)}${h(btnLabel(a.kind, a.label, a.appid))}</button>`;
}

function renderMain(hero, probs) {
  const c = cells(hero);
  const on = c.filter((x) => x.on).length;
  return `<div class="hero" data-tone="${hero.tone}">
      <p class="prompt"><span>familia@steam</span>:<em>~</em>$ taaab status --${h(state.status.platform)}</p>
      <h1>${h(hero.headline).replace("TripleAAABatteries", "Triple<wbr>AAA<wbr>Batteries")}<span class="cur" aria-hidden="true"></span></h1>
      <p class="sub">${h(hero.sub)}</p>
      <div class="acts">${heroBtn(hero.action, "primary")}${heroBtn(hero.secondary, "sec")}</div>
      <div class="meter" aria-label="Puesta a punto: ${on} de 4"><span class="cells" aria-hidden="true">${c.map((x) => `<i class="${x.on ? "on" : ""}"></i>`).join("")}</span><span class="tip" aria-hidden="true"></span>${c.map((x) => `<span class="lab${x.on ? " on" : ""}">${x.on ? "■" : "□"} ${h(x.k.toLowerCase())}</span>`).join("")}</div>
    </div>` +
    (probs.length
      ? `<div class="wb" style="padding-top:0" aria-label="Problemas">${probs.map((p) => `<div class="prob" role="alert"><b>[!]</b><span>${h(p)}</span></div>`).join("")}</div>`
      : "");
}

function gameRow(g, i) {
  const dis = anyBusy() || state.busyGames.has(g.appid) ? " disabled" : "";
  const toggling = state.busyGames.has(g.appid);
  return `<li class="gr${g.enabled ? " on" : ""}">
    <span class="pid" aria-hidden="true">${String(i + 1).padStart(2, "0")}</span>
    <div style="min-width:0"><div class="nm">${h(gameName(g))}</div><div class="meta"><span>appid=${g.appid}</span><span class="w" data-t="${gameTone(g)}">${gameWord(g)}</span></div></div>
    ${g.enabled ? `<button type="button" id="play-${g.appid}" class="btn sm sec pl" data-act="play" data-appid="${g.appid}"${anyBusy() ? " disabled" : ""}>${bar("play", g.appid)}${h(btnLabel("play", "▶ Jugar", g.appid))}</button>` : "<span></span>"}
    <input type="checkbox" role="switch" class="sw" id="g-${g.appid}" data-game="${g.appid}" aria-label="Compartir ${h(gameName(g))}"${g.enabled ? " checked" : ""}${dis}${toggling ? ' aria-busy="true"' : ""}>
  </li>`;
}

function renderGames() {
  const games = state.status.games;
  const list = visibleGames();
  const filterHtml = showFilter()
    ? `<div class="gtools"><input id="filter" class="in" data-filter type="search" placeholder="grep nombre o appid…" aria-label="Filtrar juegos" value="${h(state.filter)}"></div>`
    : "";
  let body;
  if (games.length === 0) {
    body = `<p class="empty"><b>0 juegos.</b> Instala en Steam algo que te preste la familia o añádelo por AppID.</p>`;
  } else if (list.length === 0) {
    body = `<p class="empty"><b>sin coincidencias</b> para «${h(state.filter)}».</p>`;
  } else {
    body = `<ul class="gl">${list.map(gameRow).join("")}</ul>`;
  }
  return `${filterHtml}${body}
    <form class="add" id="add-form" data-add><label for="add-id">Añadir juego por AppID</label>` +
    `<input id="add-id" class="in" inputmode="numeric" placeholder="1086940" autocomplete="off" value="${h(state.addValue)}" aria-label="AppID del juego">` +
    `<button id="add-btn" class="btn sm" type="submit"${anyBusy() ? " disabled" : ""}>${bar("add")}${btnLabel("add", "Añadir")}</button></form>`;
}

function renderEnv() {
  return `<div class="wb"><table class="kv"><tbody>${envRows().map((r) =>
    `<tr><th scope="row">${r.k}</th><td>${h(r.v)} <span class="st" data-tone="${r.tone}">${h(r.note)}</span></td></tr>`).join("")}
    </tbody></table></div>`;
}

function renderSettings() {
  const s = state.status;
  const e = s.engine;
  const freezeBusy = isBusy("freeze");
  const engineLine = e.installed
    ? `<code>${h(e.name)}${e.version ? " " + h(e.version) : ""}</code>${e.updateAvailable && e.latestVersion ? ` · disponible <code>${h(e.latestVersion)}</code>` : " · al día"}`
    : `<code>${h(e.name)}</code> no instalado${e.latestVersion ? ` · disponible <code>${h(e.latestVersion)}</code>` : ""}`;
  const engineBtns = e.installed
    ? btn("apply", "Aplicar de nuevo", "sec") + (e.updateAvailable ? btn("install", "Actualizar motor", "sec", "update") : "")
    : btn("install", "Instalar motor", "");
  const confirming = state.confirmRestore && !isBusy("uninstall");
  return `<div class="wb">
    <div class="opt"><div class="row"><div><h3><label for="freeze">Bloquear actualizaciones de Steam</label></h3><p>Escribe <code>steam.cfg</code> para que Steam no salte a una build no soportada.</p></div>` +
    `<input type="checkbox" role="switch" class="sw" id="freeze" data-freeze${s.freeze.enabled ? " checked" : ""}${anyBusy() ? " disabled" : ""}${freezeBusy ? ' aria-busy="true"' : ""}></div></div>
    <div class="opt"><h3>Motor</h3><p>${engineLine}</p>${e.detail ? `<p>${h(e.detail)}</p>` : ""}<div class="bb">${engineBtns}</div></div>
    <div class="opt"><h3>Usar Steam compatible</h3><p>Vuelve a la última build que soporta ${h(e.name)} y bloquea actualizaciones. Puede tardar unos minutos.</p>${btn("downgrade", "Cambiar a la versión compatible", "sec")}</div>
    <div class="opt"><h3>Restaurar Steam</h3><p>${confirming ? "Se quitará el motor y Steam volverá a su estado original. ¿Confirmas?" : "Quita el motor y deja Steam como estaba. Tus juegos y partidas no se borran."}</p>
      <div class="bb">` +
    (confirming
      ? `<button type="button" id="restore" class="btn sm mag armed" data-restore${anyBusy() ? " disabled" : ""}>${bar("uninstall")}${btnLabel("uninstall", "Sí, restaurar Steam")}</button>` +
        `<button type="button" id="restore-no" class="btn sm sec" data-restore-cancel>Cancelar</button>`
      : `<button type="button" id="restore" class="btn sm mag" data-restore${anyBusy() ? " disabled" : ""}>${bar("uninstall")}${btnLabel("uninstall", "Restaurar Steam")}</button>`) +
    `</div></div></div>`;
}

function btn(kind, label, cls = "", busyKind = kind) {
  return `<button type="button" class="btn sm ${cls}" data-act="${kind}"${anyBusy() ? " disabled" : ""}>${bar(busyKind)}${h(btnLabel(busyKind, label))}</button>`;
}

function logHtml() {
  if (state.logError) return `<span class="ts">[error]</span> ${h(state.logError)}`;
  if (!state.logLines.length) return `<span class="ts">(vacío)</span> sin entradas en el registro todavía`;
  return state.logLines.map((l) => {
    const m = l.match(/^(\S+) (\[[^\]]+\])?(.*)$/);
    return m ? `<span class="ts">${h(m[1])}</span> <span class="tg">${h(m[2] || "")}</span>${h(m[3])}` : h(l);
  }).join("\n");
}

function problemsOf(s) {
  return Array.isArray(s.problems) ? s.problems.filter(Boolean) : [];
}

function render() {
  const app = $("app");
  const s = state.status;
  if (!s) {
    const err = state.loadError;
    app.innerHTML = `<div class="os"><main class="desk"><div class="win splash"><p class="prompt"><span>familia@steam</span>:<em>~</em>$ taaab status</p>` +
      `<p><b>${err ? "Sin conexión." : "Comprobando…"}</b> ${h(err || "Leyendo la instalación de Steam y el motor local.")}</p>` +
      (err ? `<p><button type="button" id="retry" class="btn sm" data-act="retry">Reintentar</button></p>` : "") +
      `</div></main><nav class="task" aria-label="Barra de tareas"><button type="button" class="start" id="start">${BAT}AAA</button><span class="tray"><span class="pill">Comprobando…</span></span></nav></div>`;
    return;
  }

  const hero = deriveHero(s);
  const hhmm = new Date().toTimeString().slice(0, 5);
  const isOpen = (id) => (id === "log" ? state.logOpen : Boolean(open[id]));
  app.innerHTML = `<div class="os">
  <main class="desk">
    <nav class="icons" aria-label="Iconos del escritorio">${WINS.map((w) =>
      `<button type="button" class="ico" id="ico-${w.id}" data-win="${w.id}" aria-pressed="${isOpen(w.id)}"><span class="g" aria-hidden="true">${w.glyph}</span>${w.label}</button>`).join("")}</nav>
    <div class="grid">
      <div class="col">${win("main", renderMain(hero, problemsOf(s)))}${win("games", renderGames())}</div>
      <div class="col">${win("env", renderEnv())}${win("set", renderSettings())}</div>
    </div>
    <footer class="fine"><span>Motor: SLSsteam (Linux) / OpenSteamTool (Windows) · proyecto independiente, no afiliado a Valve</span><span>v${h(s.appVersion)} · ${h(s.platform)}</span></footer>
    ${win("log", `<pre id="log-pre">${logHtml()}</pre>`, " term")}
  </main>
  <nav class="task" aria-label="Barra de tareas">
    <button type="button" class="start" id="start" aria-expanded="${menuOpen}" aria-controls="menu">${BAT}AAA</button>
    ${WINS.map((w) => `<button type="button" class="tapp" id="t-${w.id}" data-win="${w.id}" aria-pressed="${isOpen(w.id)}"><span aria-hidden="true">${w.glyph.trim()}</span><span class="l">${w.label}</span></button>`).join("")}
    <span class="tray"><span class="pill" id="status-pill" data-tone="${hero.tone}">${h(hero.pill)}</span><span class="clk">${hhmm}</span></span>
  </nav>
  <div class="menu" id="menu"${menuOpen ? "" : " hidden"}><div class="mh">${BAT} TripleAAABatteries</div>
    <ul>${WINS.map((w) => `<li><button type="button" id="m-${w.id}" data-win="${w.id}">${w.glyph} ${w.label}</button></li>`).join("")}
      <li><button type="button" id="m-act" data-act="${hero.action.kind}"${hero.action.appid != null ? ` data-appid="${hero.action.appid}"` : ""}${anyBusy() ? " disabled" : ""}>▶ ${h(btnLabel(hero.action.kind, hero.action.label, hero.action.appid))}</button></li></ul>
    <div class="ft">Familia de Steam · juego simultáneo<br>no afiliado a Valve</div></div>
  </div>`;
  const pre = $("log-pre");
  if (pre) pre.scrollTop = pre.scrollHeight;
}

/* Repinta conservando el foco y la posición del cursor. */
function paint() {
  const a = document.activeElement;
  const id = a && a.id;
  const sel = a && typeof a.selectionStart === "number" ? [a.selectionStart, a.selectionEnd] : null;
  render();
  if (!id) return;
  const n = $(id);
  if (!n) return;
  n.focus({ preventScroll: true });
  if (sel && n.setSelectionRange) {
    try { n.setSelectionRange(sel[0], sel[1]); } catch { /* input sin selección */ }
  }
}

/* ---------- toasts ---------- */

function toast(msg, kind) {
  const t = document.createElement("div");
  t.className = `toast ${kind || "ok"}`;
  if (kind === "err") t.setAttribute("role", "alert");
  t.innerHTML = `<div class="tt">${kind === "err" ? "error" : "ok"}</div><div class="tm"><button type="button" aria-label="Cerrar aviso">×</button><span class="msg"></span></div>`;
  t.querySelector(".msg").textContent = msg;
  t.querySelector("button").addEventListener("click", () => t.remove());
  $("toasts").appendChild(t);
  setTimeout(() => t.remove(), 4500);
}

/* ---------- API ---------- */

async function api(path, body) {
  const headers = { Accept: "application/json" };
  const init = { method: "POST", headers };
  if (body !== undefined) {
    headers["Content-Type"] = "application/json";
    init.body = JSON.stringify(body);
  }
  const res = await fetch(path, init);
  let data = null;
  try { data = await res.json(); } catch { data = null; }
  if (!res.ok) throw new Error((data && typeof data.error === "string" && data.error.trim()) || "No se ha podido completar la acción.");
  return data;
}

async function fetchStatus() {
  if (pollInFlight) return;
  pollInFlight = true;
  const epoch = statusEpoch;
  try {
    const res = await fetch("/api/status", { headers: { Accept: "application/json" } });
    const data = await res.json().catch(() => null);
    if (!res.ok || !data) throw new Error((data && data.error) || "No se pudo leer el estado de TripleAAABatteries.");
    if (epoch === statusEpoch) {
      state.status = data;
      state.loadError = null;
      paint();
    }
  } catch (err) {
    if (!state.status) {
      state.loadError = err.message || "No se puede conectar con TripleAAABatteries.";
      paint();
    }
  } finally {
    pollInFlight = false;
  }
}

async function fetchLogs() {
  try {
    const res = await fetch("/api/logs", { headers: { Accept: "application/json" } });
    const data = await res.json().catch(() => null);
    if (!res.ok || !data) throw new Error((data && data.error) || "No se pudo cargar el registro.");
    state.logError = null;
    state.logLines = Array.isArray(data.lines) ? data.lines : [];
  } catch (err) {
    state.logError = err.message || "Error al cargar el registro.";
  }
  const pre = $("log-pre");
  if (pre) {
    pre.innerHTML = logHtml();
    pre.scrollTop = pre.scrollHeight;
  }
}

async function mutate(path, body, { onOk, okToast, errToast } = {}) {
  try {
    const fresh = await api(path, body);
    statusEpoch += 1;
    state.status = fresh;
    state.loadError = null;
    if (onOk) onOk(fresh);
    if (okToast) toast(okToast, "ok");
    if (state.logOpen) fetchLogs();
    return true;
  } catch (err) {
    toast(err.message || errToast || "No se ha podido completar la acción.", "err");
    return false;
  }
}

/* ---------- acciones ---------- */

async function globalAction(kind, path, body, okToast, errToast) {
  if (anyBusy()) return;
  if (kind === "uninstall") clearRestoreTimer();
  state.busy = { kind, appid: null };
  paint();
  await mutate(path, body, { okToast, errToast });
  state.busy = null;
  if (kind === "uninstall") state.confirmRestore = false;
  if (kind === "downgrade") state.confirmRestore = false;
  paint();
}

async function playGame(appid) {
  if (anyBusy()) return;
  state.busy = { kind: "play", appid: Number(appid) };
  paint();
  await mutate(`/api/games/${encodeURIComponent(appid)}/play`, undefined, {
    okToast: "Abriendo el juego en Steam…",
    errToast: "No se pudo abrir el juego.",
  });
  state.busy = null;
  paint();
}

async function toggleGame(appid, on) {
  appid = Number(appid);
  if (anyBusy() || state.busyGames.has(appid)) return;
  state.busyGames.add(appid);
  paint();
  await mutate(`/api/games/${encodeURIComponent(appid)}/enable`, { enabled: on }, {
    errToast: "No se pudo cambiar el estado del juego.",
  });
  state.busyGames.delete(appid);
  paint();
}

async function toggleFreeze(on) {
  if (anyBusy()) return;
  state.busy = { kind: "freeze", appid: null };
  paint();
  await mutate("/api/freeze", { enabled: on }, {
    okToast: on ? "Actualizaciones de Steam bloqueadas." : "Steam podrá actualizarse solo.",
    errToast: "No se pudo cambiar el bloqueo de actualizaciones.",
  });
  state.busy = null;
  paint();
}

async function addGame() {
  if (anyBusy() || !state.status) return;
  const raw = state.addValue.trim();
  const appid = Number.parseInt(raw, 10);
  if (!/^\d+$/.test(raw) || !Number.isSafeInteger(appid) || appid <= 0) {
    toast("Introduce un AppID numérico válido (por ejemplo, 1422450).", "err");
    if ($("add-id")) $("add-id").focus();
    return;
  }
  state.busy = { kind: "add", appid: null };
  paint();
  await mutate("/api/games/add", { appid }, {
    onOk: () => { state.addValue = ""; },
    okToast: `Juego ${appid} añadido a la lista.`,
    errToast: "No se pudo añadir el juego.",
  });
  state.busy = null;
  paint();
}

function clearRestoreTimer() {
  if (restoreTimer) clearTimeout(restoreTimer);
  restoreTimer = null;
}

function askRestore() {
  if (anyBusy()) return;
  if (!state.confirmRestore) {
    state.confirmRestore = true;
    clearRestoreTimer();
    restoreTimer = setTimeout(() => { state.confirmRestore = false; paint(); }, CONFIRM_RESTORE_MS);
    paint();
    const no = $("restore-no");
    if (no) no.focus();
    return;
  }
  clearRestoreTimer();
  globalAction("uninstall", "/api/engine/uninstall", undefined, "Steam restaurado: el motor se ha quitado.", "No se pudo restaurar Steam.");
}

function cancelRestore() {
  clearRestoreTimer();
  state.confirmRestore = false;
  paint();
  const r = $("restore");
  if (r) r.focus();
}

function act(kind, appid) {
  if (kind === "retry") return fetchStatus();
  if (kind === "focus-games") {
    const t = $("w-games");
    if (t) {
      t.scrollIntoView({ behavior: "smooth", block: "start" });
      const f = t.querySelector('input[role="switch"], #add-id');
      if (f) f.focus({ preventScroll: true });
    }
    return;
  }
  if (kind === "install") return globalAction("install", "/api/engine/install", undefined, "Motor instalado correctamente.", "No se pudo instalar el motor.");
  if (kind === "apply") return globalAction("apply", "/api/engine/apply", undefined, "Configuración aplicada de nuevo.", "No se pudo aplicar la configuración.");
  if (kind === "downgrade") return globalAction("downgrade", "/api/downgrade", undefined, "Steam actualizado a la versión compatible.", "No se pudo cambiar la versión de Steam.");
  if (kind === "restart") return globalAction("restart", "/api/steam/restart", undefined, "Steam iniciado con TripleAAABatteries.", "No se pudo iniciar Steam.");
  if (kind === "uninstall") return globalAction("uninstall", "/api/engine/uninstall", undefined, "Steam restaurado: el motor se ha quitado.", "No se pudo restaurar Steam.");
  if (kind === "play" && appid != null) return playGame(appid);
}

/* ---------- eventos ---------- */

function setWindow(id, on) {
  if (id === "log") {
    state.logOpen = on;
    if (on) { startLogRefresh(); fetchLogs(); } else stopLogRefresh();
  } else {
    open[id] = on;
  }
  menuOpen = false;
  paint();
}

function startLogRefresh() {
  stopLogRefresh();
  logTimer = setInterval(() => { if (state.logOpen && !document.hidden) fetchLogs(); }, LOG_REFRESH_MS);
}
function stopLogRefresh() {
  if (logTimer) clearInterval(logTimer);
  logTimer = null;
}

function bindEvents() {
  document.addEventListener("click", (ev) => {
    const winBtn = ev.target.closest("[data-win]");
    const minBtn = ev.target.closest("[data-min]");
    const startBtn = ev.target.closest("#start");
    const actBtn = ev.target.closest("[data-act]");
    const restoreBtn = ev.target.closest("[data-restore]");
    const restoreNo = ev.target.closest("[data-restore-cancel]");

    if (restoreNo) return cancelRestore();
    if (restoreBtn) return askRestore();
    if (winBtn) { const id = winBtn.dataset.win; return setWindow(id, id === "log" ? !state.logOpen : !open[id]); }
    if (minBtn) return setWindow(minBtn.dataset.min, false);
    if (startBtn) { menuOpen = !menuOpen; return paint(); }
    if (actBtn && !actBtn.disabled) {
      menuOpen = false;
      return act(actBtn.dataset.act, actBtn.dataset.appid);
    }
    if (menuOpen && !ev.target.closest("#menu")) { menuOpen = false; paint(); }
  });

  document.addEventListener("change", (ev) => {
    const t = ev.target;
    if (t.dataset && t.dataset.game) toggleGame(t.dataset.game, t.checked);
    else if (t.hasAttribute && t.hasAttribute("data-freeze")) toggleFreeze(t.checked);
  });

  document.addEventListener("input", (ev) => {
    const t = ev.target;
    if (!t || !t.dataset) return;
    if (t.hasAttribute("data-filter")) {
      state.filter = t.value;
      paint();
    }
    if (t.id === "add-id") state.addValue = t.value;
  });

  document.addEventListener("submit", (ev) => {
    if (!ev.target.hasAttribute("data-add")) return;
    ev.preventDefault();
    addGame();
  });

  document.addEventListener("keydown", (ev) => {
    if (ev.key !== "Escape") return;
    if (state.confirmRestore) return cancelRestore();
    if (menuOpen) { menuOpen = false; return paint(); }
    if (state.logOpen) return setWindow("log", false);
  });

  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible") fetchStatus();
    startPolling();
    if (state.logOpen) { if (document.hidden) stopLogRefresh(); else { startLogRefresh(); fetchLogs(); } }
  });
}

function startPolling() {
  if (pollTimer) clearInterval(pollTimer);
  pollTimer = document.visibilityState === "visible" ? setInterval(fetchStatus, POLL_MS) : null;
}

document.addEventListener("DOMContentLoaded", () => {
  bindEvents();
  render();
  fetchStatus();
  startPolling();
});
