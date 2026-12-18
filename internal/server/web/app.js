"use strict";

const POLL_MS = 5000;
const SVG_NS = "http://www.w3.org/2000/svg";

const BUSY_LABELS = {
  install: "Instalando…",
  apply: "Aplicando…",
  restart: "Reiniciando Steam…",
  downgrade: "Cambiando versión…",
  uninstall: "Restaurando…",
  play: "Abriendo…",
  add: "Añadiendo…",
};

const state = {
  status: null,
  loadError: null,
  busyGlobal: null,
  busyFreeze: false,
  busyGames: new Set(),
  busyPlay: new Set(),
  filterQuery: "",
  confirmUninstall: false,
  logsOpen: false,
  statusEpoch: 0,
  pollTimer: null,
  pollInFlight: false,
};

const $ = (id) => document.getElementById(id);

function el(tag, attrs, ...children) {
  const node = document.createElement(tag);
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (k === "class") node.className = v;
      else if (k === "text") node.textContent = v;
      else node.setAttribute(k, v);
    }
  }
  node.append(...children);
  return node;
}

function svgEl(tag, attrs, ...children) {
  const node = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs || {})) node.setAttribute(k, v);
  node.append(...children);
  return node;
}

function setBtn(id, visible, disabled, label) {
  const btn = $(id);
  btn.hidden = !visible;
  btn.disabled = disabled;
  btn.textContent = label;
}

/**
 * Derives hero header/action presentation from the backend Status snapshot.
 * Cases:
 *  a) engine not installed -> "Falta un paso" / install engine.
 *  b) engine installed & compatible === false -> downgrade Steam (secondary: update engine).
 *  c) engine installed, compatible !== false, Steam running without engine -> restart Steam.
 *  d) engine installed, compatible !== false, Steam running with engine ->
 *     "Todo listo" + play first enabled game, or prompt to pick games if none enabled.
 *  e) engine installed, compatible !== false, Steam not running -> "Listo cuando tú" / open Steam.
 * Tones: "ready" (green), "acting" (amber), "waiting" (neutral).
 */
function deriveHero(status) {
  const steam = (status && status.steam) || {};
  const engine = (status && status.engine) || {};
  const games = Array.isArray(status && status.games) ? status.games : [];
  const engineName = engine.name || "el motor";
  const enabled = games.filter((g) => g.enabled);
  const countText = enabled.length === 1 ? "1 juego activado" : `${enabled.length} juegos activados`;

  if (!engine.installed) {
    return {
      pill: "Falta un paso",
      tone: "acting",
      headline: "Instala el motor para empezar",
      sub: `Descargaremos ${engineName} y dejaremos la configuración preparada sin tocar tus juegos.`,
      action: { label: "Instalar motor", kind: "install" },
      secondaryAction: null,
    };
  }

  if (engine.compatible === false) {
    return {
      pill: "Falta un paso",
      tone: "acting",
      headline: "Steam es más nuevo que el motor",
      sub: `Esta versión de Steam aún no es compatible con ${engineName}. Cambia a la versión compatible o prueba a actualizar el motor.`,
      action: { label: "Cambiar a la versión compatible", kind: "downgrade" },
      secondaryAction: { label: "Actualizar motor", kind: "install" },
    };
  }

  if (steam.running && !steam.engineLoaded) {
    return {
      pill: "Steam abierto sin TripleAAABatteries",
      tone: "acting",
      headline: "Reinicia Steam con TripleAAABatteries",
      sub: "Steam está abierto en modo normal. Reinícialo desde aquí para activar el juego simultáneo.",
      action: { label: "Reiniciar Steam con TripleAAABatteries", kind: "restart" },
      secondaryAction: null,
    };
  }

  if (steam.running && steam.engineLoaded) {
    const first = enabled[0];
    if (first) {
      return {
        pill: "Todo listo",
        tone: "ready",
        headline: "Tu familia juega a la vez",
        sub: `${engineName} está activo en Steam con ${countText}.`,
        action: { label: `Jugar a ${first.name || `App ${first.appid}`}`, kind: "play", appid: first.appid },
        secondaryAction: { label: "Reiniciar Steam con TripleAAABatteries", kind: "restart" },
      };
    }
    return {
      pill: "Falta un paso",
      tone: "waiting",
      headline: "Elige qué juegos compartes",
      sub: `${engineName} ya está activo en Steam. Activa abajo los juegos prestados que quieras jugar a la vez.`,
      action: { label: "Elegir juegos", kind: "focus-games" },
      secondaryAction: { label: "Reiniciar Steam con TripleAAABatteries", kind: "restart" },
    };
  }

  return {
    pill: "Listo cuando tú",
    tone: "waiting",
    headline: "Abre Steam con TripleAAABatteries",
    sub: enabled.length > 0
      ? `Tienes ${countText}. Abre Steam desde aquí para entrar.`
      : "El motor está preparado. Abre Steam desde aquí y activa los juegos compartidos que quieras usar.",
    action: { label: "Abrir Steam con TripleAAABatteries", kind: "restart" },
    secondaryAction: null,
  };
}

async function parseJson(res, fallbackMsg) {
  let data = null;
  try { data = await res.json(); } catch { data = null; }
  if (!res.ok) {
    throw new Error((data && typeof data.error === "string" && data.error.trim()) || fallbackMsg);
  }
  return data;
}

async function api(path, body) {
  const headers = { Accept: "application/json" };
  const init = { method: "POST", headers };
  if (body !== undefined) {
    headers["Content-Type"] = "application/json";
    init.body = JSON.stringify(body);
  }
  return parseJson(await fetch(path, init), "No se ha podido completar la acción.");
}

async function fetchStatus() {
  if (state.pollInFlight) return;
  state.pollInFlight = true;
  const epoch = state.statusEpoch;
  try {
    const res = await fetch("/api/status", { headers: { Accept: "application/json" } });
    const data = await parseJson(res, "No se pudo leer el estado de TripleAAABatteries.");
    if (epoch === state.statusEpoch) {
      state.status = data;
      state.loadError = null;
      render();
    }
  } catch (err) {
    if (!state.status) {
      state.loadError = err.message || "No se puede conectar con TripleAAABatteries.";
      render();
    }
  } finally {
    state.pollInFlight = false;
  }
}

async function fetchLogs() {
  const output = $("logs-output");
  const refresh = $("logs-refresh");
  refresh.disabled = true;
  try {
    const res = await fetch("/api/logs", { headers: { Accept: "application/json" } });
    const data = await parseJson(res, "No se pudo cargar el registro.");
    const lines = Array.isArray(data && data.lines) ? data.lines : [];
    output.textContent = lines.length > 0 ? lines.join("\n") : "Sin entradas en el registro todavía.";
    output.scrollTop = output.scrollHeight;
  } catch (err) {
    output.textContent = err.message || "Error al cargar el registro.";
    showToast(err.message || "No se pudo cargar el registro.", "error");
  } finally {
    refresh.disabled = false;
  }
}

async function mutate(path, body, { onOk, okToast, errToast } = {}) {
  try {
    const fresh = await api(path, body);
    state.statusEpoch += 1;
    state.status = fresh;
    state.loadError = null;
    if (onOk) onOk(fresh);
    if (okToast) showToast(okToast, "ok");
    if (state.logsOpen) fetchLogs();
  } catch (err) {
    showToast(err.message || errToast || "No se ha podido completar la acción.", "error");
  }
}

async function runGlobalAction(kind, path, body, okToast) {
  if (state.busyGlobal) return;
  state.busyGlobal = kind;
  render();
  await mutate(path, body, { okToast });
  if (kind === "uninstall") state.confirmUninstall = false;
  state.busyGlobal = null;
  render();
}

async function runPlayGame(appid) {
  if (state.busyGlobal || state.busyPlay.has(appid)) return;
  state.busyPlay.add(appid);
  render();
  await mutate(`/api/games/${encodeURIComponent(appid)}/play`, undefined, {
    okToast: "Abriendo el juego en Steam…",
    errToast: "No se pudo abrir el juego.",
  });
  state.busyPlay.delete(appid);
  render();
}

async function toggleGameEnabled(appid, enabled) {
  if (state.busyGames.has(appid)) return;
  state.busyGames.add(appid);
  render();
  await mutate(`/api/games/${encodeURIComponent(appid)}/enable`, { enabled }, {
    errToast: "No se pudo cambiar el estado del juego.",
  });
  state.busyGames.delete(appid);
  render();
}

async function toggleFreeze(enabled) {
  if (state.busyFreeze || state.busyGlobal) return;
  state.busyFreeze = true;
  render();
  await mutate("/api/freeze", { enabled }, {
    okToast: enabled ? "Actualizaciones de Steam bloqueadas." : "Bloqueo de actualizaciones desactivado.",
    errToast: "No se pudo cambiar el bloqueo de actualizaciones.",
  });
  state.busyFreeze = false;
  render();
}

async function handleAddGameSubmit(event) {
  event.preventDefault();
  if (state.busyGlobal) return;
  const input = $("add-appid-input");
  const raw = input.value.trim();
  const appid = Number.parseInt(raw, 10);
  if (!/^\d+$/.test(raw) || !Number.isSafeInteger(appid) || appid <= 0) {
    showToast("Introduce un AppID numérico válido (por ejemplo, 1422450).", "error");
    input.focus();
    return;
  }
  state.busyGlobal = "add";
  render();
  await mutate("/api/games/add", { appid }, {
    onOk: () => { input.value = ""; },
    okToast: `Juego ${appid} añadido a la lista.`,
    errToast: "No se pudo añadir el juego.",
  });
  state.busyGlobal = null;
  render();
}

function executeHeroAction(action) {
  if (!action) return;
  if (action.kind === "install") runGlobalAction("install", "/api/engine/install", undefined, "Motor instalado correctamente.");
  else if (action.kind === "downgrade") runGlobalAction("downgrade", "/api/downgrade", undefined, "Steam actualizado a la versión compatible.");
  else if (action.kind === "restart") runGlobalAction("restart", "/api/steam/restart", undefined, "Steam iniciado con TripleAAABatteries.");
  else if (action.kind === "play" && action.appid != null) runPlayGame(action.appid);
  else if (action.kind === "focus-games") {
    $("section-games").scrollIntoView({ behavior: "smooth", block: "start" });
    ($("games-list").querySelector('input[role="switch"]') || $("add-appid-input")).focus({ preventScroll: true });
  } else if (action.kind === "retry") fetchStatus();
}

function showToast(message, kind) {
  const close = el("button", { type: "button", class: "toast-close", "aria-label": "Cerrar aviso", text: "×" });
  const attrs = { class: "toast", "data-kind": kind || "info" };
  if (kind === "error") attrs.role = "alert";
  const toast = el("div", attrs, el("span", { text: message }), close);
  const remove = () => toast.remove();
  close.addEventListener("click", remove);
  $("toast-region").appendChild(toast);
  window.setTimeout(remove, 6000);
}

function makePlayIcon() {
  return svgEl("svg", { width: "12", height: "12", viewBox: "0 0 12 12", fill: "currentColor", "aria-hidden": "true" },
    svgEl("path", { d: "M2.5 1.8L10.2 6L2.5 10.2V1.8Z" })
  );
}

function makeWarningIcon() {
  return svgEl("svg", { class: "problem-icon", width: "18", height: "18", viewBox: "0 0 20 20", fill: "none", "aria-hidden": "true" },
    svgEl("path", { d: "M10 3.2L17.6 16.5H2.4L10 3.2Z", stroke: "currentColor", "stroke-width": "1.6", "stroke-linejoin": "round" }),
    svgEl("path", { d: "M10 8V11.8", stroke: "currentColor", "stroke-width": "1.6", "stroke-linecap": "round" }),
    svgEl("circle", { cx: "10", cy: "14.2", r: "0.9", fill: "currentColor" })
  );
}

function renderHero() {
  const primary = $("hero-primary");
  const secondary = $("hero-secondary");

  if (!state.status) {
    const isErr = Boolean(state.loadError);
    $("status-pill").dataset.tone = $("hero").dataset.tone = isErr ? "acting" : "waiting";
    $("status-pill-text").textContent = isErr ? "Sin conexión" : "Comprobando…";
    $("hero-headline").textContent = isErr ? "No se puede conectar con TripleAAABatteries" : "Comprobando estado…";
    $("hero-sub").textContent = isErr ? state.loadError : "Leyendo la instalación de Steam y el motor local.";
    setBtn("hero-primary", true, !isErr, isErr ? "Reintentar" : "Comprobando…");
    primary._action = isErr ? { kind: "retry", label: "Reintentar" } : null;
    secondary.hidden = true;
    return;
  }

  const s = state.status;
  const hero = deriveHero(s);
  const busy = state.busyGlobal;

  $("status-pill").dataset.tone = $("hero").dataset.tone = hero.tone;
  $("status-pill-text").textContent = hero.pill;
  $("hero-headline").textContent = hero.headline;
  $("hero-sub").textContent = hero.sub;

  const act = hero.action;
  const actBusy = (busy && busy === act.kind) || (act.kind === "play" && state.busyPlay.has(act.appid));
  setBtn("hero-primary", true, Boolean(busy) || actBusy, actBusy ? (BUSY_LABELS[act.kind] || "Trabajando…") : act.label);
  primary._action = act;

  const sec = hero.secondaryAction;
  secondary._action = sec || null;
  setBtn("hero-secondary", Boolean(sec), Boolean(busy), sec ? (busy === sec.kind ? (BUSY_LABELS[sec.kind] || "Trabajando…") : sec.label) : "");

  const steam = s.steam || {};
  const engine = s.engine || {};
  $("meta-steam").textContent = !steam.found
    ? "No encontrado"
    : `${steam.build ? `Build ${steam.build}` : "Detectado"} · ${steam.running ? (steam.engineLoaded ? "abierto con motor" : "abierto") : "cerrado"}`;

  const engName = engine.name || "Motor";
  $("meta-engine").textContent = engine.installed
    ? (engine.version ? `${engName} ${engine.version}` : `${engName} instalado`)
    : `${engName} · sin instalar`;

  const [compatKey, compatLabel] = !engine.installed
    ? ["unknown", "Sin instalar"]
    : engine.compatible === true
      ? ["yes", "Compatible"]
      : engine.compatible === false
        ? ["no", "Incompatible"]
        : ["unknown", "Sin comprobar"];
  $("meta-compat").dataset.compat = compatKey;
  $("meta-compat-text").textContent = compatLabel;
}

function getGameStateBadge(game) {
  if (!game.installed) return { label: "Sin instalar", key: "uninstalled" };
  if (game.enabled) return { label: "Compartido contigo", key: "shared" };
  return { label: "En tu biblioteca", key: "library" };
}

function buildGameRow(game) {
  const name = el("span", { class: "game-name" });
  const stateSpan = el("span", { class: "game-state" });
  const playLabel = el("span");
  const playBtn = el("button", { type: "button", class: "btn btn-play btn-sm" }, makePlayIcon(), playLabel);
  playBtn.addEventListener("click", () => runPlayGame(game.appid));

  const input = el("input", { type: "checkbox", role: "switch" });
  input.addEventListener("change", () => toggleGameEnabled(game.appid, input.checked));

  const li = el(
    "li",
    { class: "game-row", "data-appid": String(game.appid) },
    el("div", { class: "game-info" }, name, el("div", { class: "game-meta" }, el("span", { class: "tabular", text: `AppID ${game.appid}` }), stateSpan)),
    el("div", { class: "game-controls" }, playBtn, el("label", { class: "switch" }, input, el("span", { class: "switch-track", "aria-hidden": "true" })))
  );
  li._refs = { name, stateSpan, playBtn, playLabel, input };
  return li;
}

function updateGameRow(li, game) {
  const r = li._refs;
  const displayName = game.name || `App ${game.appid}`;
  const badge = getGameStateBadge(game);
  const toggling = state.busyGames.has(game.appid);
  const playing = state.busyPlay.has(game.appid);

  li.dataset.enabled = String(Boolean(game.enabled));
  if (r.name.textContent !== displayName) {
    r.name.textContent = displayName;
    r.name.title = displayName;
  }
  if (r.stateSpan.textContent !== badge.label) r.stateSpan.textContent = badge.label;
  r.stateSpan.dataset.state = badge.key;
  r.playBtn.hidden = !game.enabled;
  r.playBtn.disabled = Boolean(state.busyGlobal) || playing || toggling;
  r.playLabel.textContent = playing ? BUSY_LABELS.play : "Jugar";
  r.playBtn.setAttribute("aria-label", `Jugar a ${displayName}`);
  r.input.checked = Boolean(game.enabled);
  r.input.disabled = toggling;
  r.input.setAttribute("aria-label", `Compartir ${displayName} a la vez`);
}

function renderGames() {
  const busy = state.busyGlobal;
  const list = $("games-list");
  const empty = $("games-empty");
  setBtn("add-appid-btn", true, !state.status || Boolean(busy), busy === "add" ? BUSY_LABELS.add : "Añadir");
  $("add-appid-input").disabled = !state.status || Boolean(busy);

  if (!state.status) {
    $("games-count").hidden = $("games-filter-wrap").hidden = list.hidden = empty.hidden = true;
    return;
  }

  const games = (Array.isArray(state.status.games) ? state.status.games.slice() : []).sort((a, b) => {
    const an = (a.name || `App ${a.appid}`).toLocaleLowerCase("es");
    const bn = (b.name || `App ${b.appid}`).toLocaleLowerCase("es");
    return an.localeCompare(bn, "es") || (a.appid - b.appid);
  });

  const enabledCount = games.filter((g) => g.enabled).length;
  $("games-count").hidden = games.length === 0;
  $("games-count").textContent = `${enabledCount} ${enabledCount === 1 ? "activo" : "activos"} · ${games.length} en total`;
  $("games-filter-wrap").hidden = games.length <= 6;

  const query = state.filterQuery.trim().toLocaleLowerCase("es");
  const visible = query
    ? games.filter((g) => (g.name || "").toLocaleLowerCase("es").includes(query) || String(g.appid).includes(query))
    : games;

  if (visible.length === 0) {
    list.hidden = true;
    list.textContent = "";
    empty.hidden = false;
    $("games-empty-title").textContent = query ? "Ningún juego coincide con el filtro" : "No hay juegos detectados todavía";
    $("games-empty-hint").textContent = query
      ? "Prueba con otro nombre o borra el filtro para ver tu biblioteca completa."
      : "Instala un juego en Steam o añade su AppID arriba para marcarlo como compartido.";
    return;
  }

  empty.hidden = true;
  list.hidden = false;

  // Reconcile rows by appid so 5 s background polls preserve focus
  const existing = new Map(Array.from(list.children, (node) => [node.dataset.appid, node]));
  const keepIds = new Set(visible.map((g) => String(g.appid)));
  for (const [id, node] of existing) {
    if (!keepIds.has(id)) node.remove();
  }
  visible.forEach((game, idx) => {
    const li = existing.get(String(game.appid)) || buildGameRow(game);
    updateGameRow(li, game);
    if (list.children[idx] !== li) list.insertBefore(li, list.children[idx] || null);
  });
}

function renderSettings() {
  const s = state.status;
  const freeze = (s && s.freeze) || {};
  const engine = (s && s.engine) || {};
  const busy = state.busyGlobal;

  $("freeze-toggle").checked = Boolean(freeze.enabled);
  $("freeze-toggle").disabled = !s || state.busyFreeze || Boolean(busy);
  $("engine-card-title").textContent = engine.name ? `Motor · ${engine.name}` : "Motor";
  $("engine-license").hidden = !engine.license;
  $("engine-license").textContent = engine.license || "";
  $("engine-card-version").textContent = !s
    ? "Comprobando versión…"
    : engine.installed
      ? `${engine.version ? `Versión instalada: ${engine.version}` : "Instalado"}${engine.updateAvailable && engine.latestVersion ? ` · Nueva versión disponible: ${engine.latestVersion}` : ""}`
      : `Sin instalar${engine.latestVersion ? ` (disponible: ${engine.latestVersion})` : ""}`;
  $("engine-card-detail").hidden = !engine.detail;
  $("engine-card-detail").textContent = engine.detail || "";

  setBtn("engine-install-btn", Boolean(s && !engine.installed), Boolean(busy), busy === "install" ? BUSY_LABELS.install : "Instalar motor");
  setBtn("engine-update-btn", Boolean(s && engine.installed && engine.updateAvailable), Boolean(busy), busy === "install" ? BUSY_LABELS.install : "Actualizar motor");
  setBtn("engine-apply-btn", Boolean(s && engine.installed), Boolean(busy), busy === "apply" ? BUSY_LABELS.apply : "Aplicar de nuevo");
  setBtn("downgrade-btn", true, !s || Boolean(busy), busy === "downgrade" ? BUSY_LABELS.downgrade : "Cambiar a la versión compatible");

  const confirming = state.confirmUninstall && busy !== "uninstall";
  setBtn("uninstall-btn", !confirming, !s || Boolean(busy), busy === "uninstall" ? BUSY_LABELS.uninstall : "Restaurar Steam");
  $("uninstall-confirm").hidden = !confirming;
  $("uninstall-confirm-yes").disabled = $("uninstall-confirm-no").disabled = Boolean(busy);
}

function renderProblems() {
  const problems = Array.isArray(state.status && state.status.problems) ? state.status.problems.filter(Boolean) : [];
  $("section-problems").hidden = problems.length === 0;
  const list = $("problems-list");
  list.textContent = "";
  for (const msg of problems) {
    list.appendChild(el("li", { class: "problem-item" }, makeWarningIcon(), el("span", { text: msg })));
  }
}

function renderFooter() {
  const s = state.status;
  $("app-version").textContent = [s && s.appVersion && `v${s.appVersion}`, s && s.platform].filter(Boolean).join(" · ");
}

function render() {
  renderHero();
  renderGames();
  renderSettings();
  renderProblems();
  renderFooter();
}

function startPolling() {
  if (state.pollTimer !== null) window.clearInterval(state.pollTimer);
  state.pollTimer = document.visibilityState === "visible" ? window.setInterval(fetchStatus, POLL_MS) : null;
}

function bindEvents() {
  $("hero-primary").addEventListener("click", () => executeHeroAction($("hero-primary")._action));
  $("hero-secondary").addEventListener("click", () => executeHeroAction($("hero-secondary")._action));
  $("add-game-form").addEventListener("submit", handleAddGameSubmit);
  $("games-filter").addEventListener("input", () => { state.filterQuery = $("games-filter").value; renderGames(); });
  $("freeze-toggle").addEventListener("change", () => toggleFreeze($("freeze-toggle").checked));
  $("engine-install-btn").addEventListener("click", () => runGlobalAction("install", "/api/engine/install", undefined, "Motor instalado correctamente."));
  $("engine-update-btn").addEventListener("click", () => runGlobalAction("install", "/api/engine/install", undefined, "Motor actualizado correctamente."));
  $("engine-apply-btn").addEventListener("click", () => runGlobalAction("apply", "/api/engine/apply", undefined, "Configuración aplicada de nuevo."));
  $("downgrade-btn").addEventListener("click", () => runGlobalAction("downgrade", "/api/downgrade", undefined, "Steam actualizado a la versión compatible."));

  $("uninstall-btn").addEventListener("click", () => { state.confirmUninstall = true; renderSettings(); $("uninstall-confirm-no").focus(); });
  $("uninstall-confirm-no").addEventListener("click", () => { state.confirmUninstall = false; renderSettings(); $("uninstall-btn").focus(); });
  $("uninstall-confirm-yes").addEventListener("click", () => runGlobalAction("uninstall", "/api/engine/uninstall", undefined, "Steam restaurado correctamente."));

  $("logs-toggle").addEventListener("click", () => {
    state.logsOpen = !state.logsOpen;
    $("logs-toggle").setAttribute("aria-expanded", String(state.logsOpen));
    $("logs-toggle-label").textContent = state.logsOpen ? "Ocultar registro" : "Ver registro";
    $("logs-panel").hidden = $("logs-refresh").hidden = !state.logsOpen;
    if (state.logsOpen) fetchLogs();
  });
  $("logs-refresh").addEventListener("click", fetchLogs);

  document.addEventListener("visibilitychange", () => { if (document.visibilityState === "visible") fetchStatus(); startPolling(); });
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && state.confirmUninstall) {
      state.confirmUninstall = false;
      renderSettings();
      $("uninstall-btn").focus();
    }
  });
}

document.addEventListener("DOMContentLoaded", () => {
  bindEvents();
  render();
  fetchStatus();
  startPolling();
});
