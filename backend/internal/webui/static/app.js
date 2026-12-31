// SPDX-License-Identifier: MIT
// SFDockL-Oberfläche: Anmeldung, Warteschlange (live über SSE), Verlauf, Einstellungen, Passwörter, API-Keys.

import {
  html, th, str, icon, $, $$, mount, bytes, speed, duration, dateTime, time, hhmm, isZero,
  api, session, ApiError, toast, fail, ask, debounce, refText, setUnits, raw, pickMenu, trapModal, setBar, copyText, combo, comboField,
} from "./lib.js";
import { SECTIONS, MASK, NAV } from "./schema.js";
import { markdown } from "./md.js";
import { FLAGS } from "./flags.js";
import { viewCreate } from "./create.js";
import { viewWatchlist } from "./watchlist.js";
import { resceneSlot, bindRescene, updateRescene, resceneEnded } from "./rescene.js";
import { playSlot } from "./player.js";
import { t, tIn, has, lang, locale, usePref } from "./i18n.js";

const app = document.getElementById("app");

// Fehlertext eines Jobs in der Sprache der Oberfläche (alte Einträge haben nur den deutschen Text).
const jobError = (j) => refText(j.error_ref, j.error);

const state = {
  user: "",
  version: "",
  jobs: new Map(), // id → Job (View)
  order: [], // Reihenfolge der Warteschlange
  stats: { speed: 0, running: 0, paused: false },
  es: null,
  settings: null,
  sheet: null, // offene Detailansicht {id, el}
  open: loadOpen(), // aufgeklappte Dateilisten in der Warteschlange (Job-IDs)
  files: new Map(), // id → zuletzt geladene Dateiliste
  tmdbPick: new Map(), // id → in „Zu prüfen“ angetippter TMDB-Kandidat („movie:603“, "" = keiner)
};

const FINISHED = new Set(["done", "failed", "canceled"]);

// Aufgeklappte Dateilisten merkt sich nur dieser Browser.
function loadOpen() {
  try { return new Set(JSON.parse(localStorage.getItem("sfdockl-open") || "[]")); } catch { return new Set(); }
}
function saveOpen() {
  try { localStorage.setItem("sfdockl-open", JSON.stringify([...state.open])); } catch { /* egal */ }
}

// --- Texte ---

const STEPS = ["index", "download", "verify", "extract", "cleanup", "move"];

// wbr: Release-Namen dürfen nach „.“, „_“ und „-“ umbrechen statt mitten im Wort.
const wbr = (s) => html`${(s || "").split(/(?<=[._-])/).map((p) => html`${p}<wbr>`)}`;

// isPick: angehalten nach dem Einlesen der Dateiliste („Erst Dateien auswählen“).
const isPick = (j) => j.status === "paused" && !!j.meta?.pick;

function statusText(j) {
  if (j.moving) return t("step.move");
  switch (j.status) {
    case "running": return STEPS.includes(j.step) ? t(`step.${j.step}`) : t("status.running");
    case "waiting": return isZero(j.next_try) ? t("status.retry_soon") : t("status.retry_at", { time: hhmm(j.next_try) });
    case "paused": return t(isPick(j) ? "status.pick" : "status.paused");
    case "queued": case "review": case "done": case "failed": case "canceled": return t(`status.${j.status}`);
    default: return j.status;
  }
}

const SOURCES = ["upload", "watch", "api", "paste", "create"];
const sourceText = (s) => (SOURCES.includes(s) ? t(`source.${s}`) : s);
const STATUS_ICON = { queued: "list", running: "play", waiting: "retry", paused: "pause", review: "folder", done: "check", failed: "alert", canceled: "x" };

// Namen der Kategorien für Auswahl und Vorschläge. Die Einstellungen werden dafür einmal geladen.
const catNames = () => (state.settings?.sort?.categories || []).map((c) => c.name);
let catsReq = null;
function loadCats() {
  catsReq ??= api("GET", "/settings").then((s) => { state.settings ??= s; }).catch(() => {});
  return catsReq;
}
const chip = (j) => j.moving
  ? html`<span class="chip running">${icon("folder")}${statusText(j)}</span>`
  : html`<span class="chip ${j.status}">${icon(isPick(j) ? "list" : STATUS_ICON[j.status] || "list")}${statusText(j)}</span>`;

// extracting: läuft gerade das Entpacken mit bekannter Menge?
const extracting = (j) => j.status === "running" && j.step === "extract" && j.ext_total > 0;

// moving: werden gerade Dateien kopiert (Schritt „Verschiebt“ oder Neu einsortieren im Hintergrund)?
const moving = (j) => (j.moving || (j.status === "running" && j.step === "move")) && j.mv_total > 0;
const mvPercent = (j) => Math.min(99.9, Math.floor((j.mv_done / j.mv_total) * 1000) / 10);

function percent(j) {
  if (j.status === "running" && moving(j)) return mvPercent(j);
  if (j.status === "done") return 100;
  if (extracting(j)) return Math.min(99.9, Math.floor((j.ext_done / j.ext_total) * 1000) / 10);
  if (!j.bytes_total) return 0;
  return Math.floor((j.bytes_done / j.bytes_total) * 1000) / 10;
}

// --- Start ---

session.onAuthLost = () => {
  if (state.user) {
    state.user = "";
    stopEvents();
    boot();
  }
};

async function boot() {
  let st;
  try {
    st = await api("GET", "/auth/state", undefined, { noAuthRedirect: true });
  } catch (e) {
    mount(app, html`<div class="center"><div class="card glass"><h1>${icon("alert")} ${t("boot.offline")}</h1><p>${e.message}</p><button class="primary" id="again">${t("boot.again")}</button></div></div>`);
    $("#again").onclick = boot;
    return;
  }
  state.version = st.version || "";
  if (st.setup) return renderSetup();
  if (!st.user) return renderLogin();
  session.csrf = st.csrf;
  state.user = st.user;
  startApp();
}

function brand() {
  return html`<h1 class="wordmark"><img src="logo/sfdockl-logo.svg" alt="SFDockL"></h1>`;
}

function renderLogin(msg = "") {
  mount(app, html`<div class="center"><form class="card glass" id="f" autocomplete="on">
    ${brand()}
    <p>${t("login.hint")}</p>
    <label><span>${t("common.user")}</span><input name="user" autocomplete="username" required></label>
    <label><span>${t("common.password")}</span><input name="password" type="password" autocomplete="current-password" required></label>
    <div class="err" id="err" role="alert">${msg}</div>
    <button class="primary" type="submit">${icon("lock")} ${t("login.submit")}</button>
  </form></div>`);
  const f = $("#f");
  f.user.focus();
  f.onsubmit = async (e) => {
    e.preventDefault();
    const btn = f.querySelector("button");
    btn.disabled = true;
    try {
      const r = await api("POST", "/auth/login", { user: f.user.value.trim(), password: f.password.value }, { noAuthRedirect: true });
      session.csrf = r.csrf;
      state.user = r.user;
      startApp();
    } catch (err) {
      $("#err").textContent = err.message;
      f.password.select();
      btn.disabled = false;
    }
  };
}

function renderSetup() {
  mount(app, html`<div class="center"><form class="card glass" id="f">
    ${brand()}
    <p>${t("setup.welcome")}</p>
    <label><span>${t("common.user")}</span><input name="user" autocomplete="username" required value="admin"></label>
    <label><span>${t("setup.password")}</span><input name="password" type="password" minlength="8" autocomplete="new-password" required></label>
    <label><span>${t("setup.password2")}</span><input name="password2" type="password" autocomplete="new-password" required></label>
    <label><span>${t("setup.sfdl")}</span><textarea name="pw" placeholder="${t("setup.sfdl_ph")}"></textarea></label>
    <div class="err" id="err" role="alert"></div>
    <button class="primary" type="submit">${icon("check")} ${t("setup.submit")}</button>
  </form></div>`);
  const f = $("#f");
  f.password.focus();
  f.onsubmit = async (e) => {
    e.preventDefault();
    if (f.password.value !== f.password2.value) {
      $("#err").textContent = t("setup.mismatch");
      return;
    }
    try {
      const r = await api("POST", "/auth/setup", { user: f.user.value.trim(), password: f.password.value, sfdl_passwords: f.pw.value, lang }, { noAuthRedirect: true });
      session.csrf = r.csrf;
      state.user = r.user;
      if (r.imported) toast(t("setup.imported", { n: r.imported }));
      startApp();
    } catch (err) {
      $("#err").textContent = err.message;
    }
  };
}

// --- Gerüst ---

const VIEWS = [
  ["queue", "list"],
  ["history", "history"],
  ["watchlist", "tv"],
  ["create", "plus"],
  ["settings", "gear"],
];

let picks = false;

function startApp() {
  if (!picks) { picks = true; pickMenu("select.catsel, .job-sort select, .sheet select[name=category]"); }
  mount(app, html`<div class="shell">
    <header class="top glass">
      <h1 class="brand"><a href="#/queue" title="${t("nav.queue")}"><img src="logo/sfdockl-icon.svg" alt=""><span>SF<b>Dock</b><i>L</i></span></a></h1>
      <div class="top-stats">
        <div class="stat speed"><b id="s-speed">0 B/s</b><span>${t("top.speed")}</span></div>
        <div class="stat"><b id="s-run">0</b><span>${t("top.running")}</span></div>
        <div class="stat"><b id="s-queue">0</b><span>${t("top.queued")}</span></div>
        <button type="button" class="stat review" id="s-review" title="${t("top.review_hint")}" hidden><b>0</b><span>${t("top.review")}</span></button>
        <button type="button" class="stat failed" id="s-failed" title="${t("top.failed_hint")}" hidden><b>0</b><span>${t("top.failed")}</span></button>
      </div>
      <div class="top-act">
      <button id="b-pause" title="${t("top.pause_all")}">${icon("pause")}<span>${t("top.pause_all")}</span></button>
      <button class="primary" id="b-upload" title="${t("top.add")}">${icon("upload")}<span>${t("top.add")}</span></button>
      <button class="icon" id="b-logout" title="${t("top.logout")}" aria-label="${t("top.logout")}">${icon("logout")}</button>
      </div>
      <input type="file" id="file" accept=".sfdl,application/xml,text/xml" multiple hidden>
    </header>
    <nav class="nav">${VIEWS.map(([k, i]) => html`<a href="#/${k}" data-v="${k}">${icon(i)}<span>${t(`nav.${k}`)}</span></a>`)}</nav>
    <main id="main"></main>
    <footer class="foot">SFDockL ${state.version}</footer>
  </div>`);

  $("#b-upload").onclick = () => $("#file").click();
  $("#file").onchange = (e) => { upload([...e.target.files]); e.target.value = ""; };
  $("#b-pause").onclick = togglePauseAll;
  $("#b-logout").onclick = logout;
  $("#s-review").onclick = showReview;
  $("#s-failed").onclick = showFailed;
  window.onhashchange = route;
  loadTheme();
  startEvents();
  loadFailed();
  route();
}

// --- „Zu prüfen“ und neue Fehler im Kopf ---
// Fehler zählen seit dem letzten Blick darauf (je Browser gemerkt); Antippen öffnet den Verlauf mit Fehlern.

const FAIL_SEEN = "sfdockl-failseen";

function failSeen() {
  try { return Date.parse(localStorage.getItem(FAIL_SEEN) || "") || 0; } catch { return 0; }
}

function markFailSeen() {
  try { localStorage.setItem(FAIL_SEEN, new Date().toISOString()); } catch { /* egal */ }
  state.failNew = 0;
  updateStats();
}

async function loadFailed() {
  let list;
  try { list = await api("GET", "/history?status=failed&limit=100"); } catch { return; }
  const seen = failSeen();
  state.failNew = list.filter((j) => Date.parse(j.finished) > seen).length;
  updateStats();
}

function showFailed() {
  markFailSeen();
  hist.status = "failed";
  if (location.hash.startsWith("#/history")) route(); else location.hash = "#/history";
}

function showReview() {
  const go = () => $(".job.review .job-name")?.focus();
  if (location.hash.startsWith("#/queue") || location.hash === "" || location.hash === "#/") go();
  else { location.hash = "#/queue"; setTimeout(go, 50); }
}

// shown: Anzeigereihenfolge der Warteschlange – „Zu prüfen“ steht oben, sonst wie auf dem Server.
const isReview = (id) => state.jobs.get(id)?.status === "review";
const shown = () => [...state.order].sort((a, b) => isReview(b) - isReview(a));

async function logout() {
  try { await api("POST", "/auth/logout", undefined, { noAuthRedirect: true }); } catch { /* egal */ }
  state.user = "";
  session.csrf = "";
  stopEvents();
  renderLogin();
}

function route() {
  closeSheet();
  const [view = "queue", sub = ""] = location.hash.replace(/^#\/?/, "").split("/");
  if (view === "keys") return location.replace("#/settings/keys"); // API-Keys liegen jetzt unter Einstellungen
  if (view === "passwords") return location.replace("#/settings/passwords"); // SFDL-Passwörter ebenso
  const v = VIEWS.some(([k]) => k === view) ? view : "queue";
  for (const a of $$(".nav a")) {
    a.classList.toggle("on", a.dataset.v === v);
    if (a.dataset.v === v) a.setAttribute("aria-current", "page"); else a.removeAttribute("aria-current");
  }
  const main = $("#main");
  if (!main) return; // Anmeldung oder Einrichtung: noch keine Reiter
  main.onclick = null;
  const create = (m) => loadCats().then(() => { if (location.hash.startsWith("#/create")) viewCreate(m, state.settings); });
  ({ queue: viewQueue, history: viewHistory, watchlist: viewWatchlist, create, settings: viewSettings })[v](main, sub);
}

function updateStats() {
  const s = state.stats;
  const sp = $("#s-speed");
  if (!sp) return;
  sp.textContent = speed(s.speed);
  $("#s-run").textContent = s.running;
  $("#s-queue").textContent = state.order.length;
  const rv = state.order.filter(isReview).length, fl = state.failNew || 0;
  $("#s-review b").textContent = rv;
  $("#s-review").hidden = !rv;
  $("#s-failed b").textContent = fl;
  $("#s-failed").hidden = !fl;
  const b = $("#b-pause");
  const label = t(s.paused ? "top.resume_all" : "top.pause_all");
  b.innerHTML = str(html`${icon(s.paused ? "play" : "pause")}<span>${label}</span>`);
  b.title = label;
  b.classList.toggle("on", s.paused);
  document.title = s.speed > 0 ? `${speed(s.speed)} · SFDockL` : "SFDockL";
}

async function togglePauseAll() {
  try {
    const r = await api("POST", `/queue/${state.stats.paused ? "resume" : "pause"}`);
    state.stats.paused = r.paused;
    updateStats();
  } catch (e) { fail(e); }
}

// --- Live-Ereignisse ---

function startEvents() {
  stopEvents();
  const es = new EventSource("/api/v1/events");
  state.es = es;
  es.addEventListener("hello", (e) => {
    const d = JSON.parse(e.data);
    state.jobs.clear();
    state.order = [];
    for (const j of d.jobs || []) { state.jobs.set(j.id, j); state.order.push(j.id); }
    state.stats = d.stats || state.stats;
    if (d.version) state.version = d.version;
    updateStats();
    renderQueue(true);
  });
  es.addEventListener("job", (e) => onJob(JSON.parse(e.data)));
  es.addEventListener("job_removed", (e) => removeJob(JSON.parse(e.data)));
  es.addEventListener("stats", (e) => { state.stats = JSON.parse(e.data); updateStats(); });
  es.addEventListener("queue", (e) => {
    const ids = JSON.parse(e.data);
    const rest = state.order.filter((id) => !ids.includes(id));
    state.order = [...ids.filter((id) => state.jobs.has(id)), ...rest];
    renderQueue(true);
  });
  es.addEventListener("moved", (e) => {
    const r = JSON.parse(e.data);
    if (r.ok) toast(th("sheet.moved_ok", { name: html`<b>${r.name}</b>`, target: r.target }), "ok", 6000);
    else toast(th("sheet.moved_failed", { name: html`<b>${r.name}</b>`, error: r.error }), "bad", 10000);
  });
  es.addEventListener("rescene", (e) => resceneEnded(JSON.parse(e.data)));
  es.addEventListener("log", (e) => {
    const l = JSON.parse(e.data);
    if (state.sheet?.id === l.job_id) appendLog(l);
  });
  es.onerror = () => {
    // EventSource verbindet sich selbst neu. Ist die Sitzung weg, merkt das der nächste Aufruf.
    if (es.readyState === EventSource.CLOSED) setTimeout(() => state.user && startEvents(), 3000);
    api("GET", "/stats").catch(() => {});
  };
}

function stopEvents() {
  state.es?.close();
  state.es = null;
}

function onJob(j) {
  const old = state.jobs.get(j.id);
  if (FINISHED.has(j.status)) {
    if (old && !FINISHED.has(old.status)) {
      if (j.status === "done") toast(th("job.done_toast", { name: html`<b>${j.name}</b>` }));
      else if (j.status === "failed") toast(th("job.failed_toast", { name: html`<b>${j.name}</b>`, error: jobError(j) }), "bad", 8000);
      if (j.status === "done" || j.status === "failed") notify(j);
      if (j.status === "failed") state.failNew = (state.failNew || 0) + 1;
    }
    removeJob(j.id);
    histRowUpdate(j);
    // Während des Kopierens nur Balken und Zahlen erneuern, sonst springt die Ansicht jede Sekunde.
    if (state.sheet?.id === j.id) { if (j.moving) updateSheetMove(j); else if (!updateRescene(state.sheet.el, j)) fillSheet(j.id); }
    hist.cache = null;
    return;
  }
  state.jobs.set(j.id, j);
  if (old && old.status !== "review" && j.status === "review") notify(j);
  if (old && state.open.has(j.id) && (old.status !== j.status || old.step !== j.step || old.files_total !== j.files_total)) loadFiles(j.id);
  if (old && (old.status === "review") !== (j.status === "review")) renderQueue(true); // „Zu prüfen“ wandert nach oben bzw. zurück
  else if (old) renderJob(j);
  else { state.order.push(j.id); refreshJobs(); if (state.failNew) loadFailed(); } // neu gestartet: Fehlerzahl nachziehen
  if (state.sheet?.id === j.id) updateSheetHead(j);
}

// --- Benachrichtigungen ---

// notify meldet fertig, Fehler und „Zu prüfen“ – als Browser-Benachrichtigung, wenn der Tab
// nicht im Blick ist, und auf Wunsch mit kurzem Ton.
function notify(j) {
  const g = state.settings?.general;
  if (!g?.notify) return;
  if (g.notify_sound) beep(j.status === "failed");
  if (typeof Notification === "undefined" || Notification.permission !== "granted") return;
  if (!document.hidden && document.hasFocus()) return; // der Toast reicht
  try {
    const n = new Notification(t(`notify.${j.status}`), {
      body: j.status === "failed" ? `${j.name}\n${jobError(j)}` : j.name,
      icon: "logo/sfdockl-icon-512.png", tag: `sfdockl-${j.id}`, silent: true,
    });
    n.onclick = () => { window.focus(); n.close(); openSheet(j.id); };
  } catch { /* manche Browser erlauben das nur über einen Service Worker – dann eben nicht */ }
}

// Kurzer Ton, eigener Code über WebAudio (keine Datei): hoch = fertig/zu prüfen, tief = Fehler.
function beep(low) {
  try {
    const ctx = (state.audio ||= new AudioContext());
    const o = ctx.createOscillator(), v = ctx.createGain();
    o.frequency.value = low ? 330 : 880;
    v.gain.setValueAtTime(0.0001, ctx.currentTime);
    v.gain.exponentialRampToValueAtTime(0.15, ctx.currentTime + 0.02);
    v.gain.exponentialRampToValueAtTime(0.0001, ctx.currentTime + 0.35);
    o.connect(v).connect(ctx.destination);
    o.start();
    o.stop(ctx.currentTime + 0.4);
  } catch { /* ohne Ton */ }
}

// Erlaubnis einmal beim nächsten Klick erfragen (Browser verlangen dafür eine Nutzeraktion).
function askNotify() {
  if (!state.settings?.general?.notify || typeof Notification === "undefined" || Notification.permission !== "default") return;
  document.addEventListener("click", () => { Notification.requestPermission().catch(() => {}); }, { once: true });
}

function removeJob(id) {
  state.jobs.delete(id);
  state.files.delete(id);
  if (state.open.delete(id)) saveOpen();
  state.order = state.order.filter((x) => x !== id);
  keepFocus($("#jobs"), () => $(`.job[data-id="${id}"]`)?.remove());
  updateStats();
  if (!state.order.length) renderQueue(true);
  else refreshJobs();
}

// refreshJobs zeichnet alle Karten nach (Pfeile hängen von der Position ab).
function refreshJobs() {
  updateStats();
  for (const id of shown()) renderJob(state.jobs.get(id));
}

// --- Warteschlange ---

function viewQueue(main) {
  mount(main, html`<div class="toolbar"><h2>${t("nav.queue")}</h2></div>
    <div class="jobs" id="jobs"></div>`);
  main.onclick = onQueueClick;
  main.onchange = (e) => {
    const sel = e.target.closest("select.catsel");
    if (sel) setCategory(sel, state.jobs.get(+sel.dataset.id));
  };
  renderQueue(true);
  if (!state.settings) loadCats().then(() => { if (state.settings && $("#jobs")) refreshJobs(); });
}

function renderQueue(full) {
  const box = $("#jobs");
  updateStats();
  if (!box) return;
  if (!state.order.length) {
    mount(box, html`<div class="empty glass">${icon("logo")}<b>${t("queue.empty")}</b>
      ${t("queue.empty_text")}</div>`);
    return;
  }
  if (full) keepFocus(box, () => {
    box.innerHTML = "";
    for (const id of shown()) renderJob(state.jobs.get(id));
  });
}

function jobActions(j, i, n) {
  const b = (act, ic, title, cls = "icon") => html`<button class="${cls}" data-act="${act}" title="${title}" aria-label="${title}">${icon(ic)}</button>`;
  return html`
    ${i > 0 ? b("up", "up", t("job.up_title")) : ""}
    ${i < n - 1 ? b("down", "down", t("job.down_title")) : ""}
    ${j.status === "paused" ? b("resume", "play", t("job.resume")) : ""}
    ${j.status === "waiting" ? b("resume", "retry", t("job.try_now")) : ""}
    ${j.status === "running" || j.status === "queued" || j.status === "waiting" ? b("pause", "pause", t("job.pause")) : ""}
    ${b("cancel", "x", t("common.cancel"), "icon danger")}`;
}

// mvMeta: „x von y verschoben“, Geschwindigkeit, Restzeit.
function mvMeta(j) {
  const parts = [html`<span>${th("job.mv", { done: html`<b>${bytes(j.mv_done)}</b>`, total: bytes(j.mv_total) })}</span>`];
  if (j.mv_speed) parts.push(html`<span><b>${speed(j.mv_speed)}</b></span>`);
  if (j.eta) parts.push(html`<span>${th("job.eta", { time: html`<b>${duration(j.eta)}</b>` })}</span>`);
  return parts;
}

// --- Sprache, Film/Serie, Plex (Hinweise in Warteschlange und Verlauf) ---

// Flaggen als SVG aus Twemoji (Windows zeigt keine Emoji-Flaggen), siehe flags.js. Unbekannte Sprachen als Kürzel.

const LANG_WORDS = { german: "de", deutsch: "de", english: "en", french: "fr", spanish: "es", italian: "it", dutch: "nl", polish: "pl", russian: "ru", japanese: "ja", korean: "ko", turkish: "tr", swedish: "sv", danish: "da", norwegian: "no", finnish: "fi", portuguese: "pt", czech: "cs", hungarian: "hu" };
const reLangWord = new RegExp(`(?:^|[._ -])(${Object.keys(LANG_WORDS).join("|")})(?=$|[._ -])`, "gi");

// releaseLangs: Sprachen des Releases – von xREL, sonst aus dem Namen; „DL“ = zusätzlich Englisch,
// ohne Sprachwort im Namen Englisch.
function releaseLangs(j) {
  const out = [];
  const add = (c) => { if (c && !out.includes(c)) out.push(c); };
  const x = j.xrel;
  if (x && !x.not_found && x.lang) add(LANG_WORDS[x.lang.toLowerCase()] || x.lang.slice(0, 2).toLowerCase());
  for (const m of (j.name || "").matchAll(reLangWord)) add(LANG_WORDS[m[1].toLowerCase()]);
  if (/(?:^|[._ -])(?:DL|Dual)(?=$|[._ -])/i.test(j.name || "")) add("en");
  if (!out.length) add("en");
  return out;
}

function flags(j) {
  return raw(releaseLangs(j).map((c) => {
    const name = has(`lang.${c}`) ? t(`lang.${c}`) : c.toUpperCase();
    const svg = FLAGS[c];
    return svg ? `<i class="flag" title="${name}" aria-label="${name}">${svg}</i>` : `<i class="flag txt" title="${name}">${c.toUpperCase()}</i>`;
  }).join(""));
}

// jobKind: movie, tv, "?" (unbekannt) oder "" (anderes, z. B. Spiel: kein Kennzeichen).
function jobKind(j) {
  if (j.meta?.kind) return j.meta.kind;
  const x = j.xrel;
  if (x && !x.not_found && x.type) return x.type === "movie" || x.type === "tv" ? x.type : "";
  const tm = j.tmdb;
  if (tm) {
    const c = tm.chosen && (tm.candidates || []).find((k) => `${k.kind}:${k.id}` === tm.chosen);
    if (c) return c.kind;
    if (tm.kind) return tm.kind;
  }
  if (/(?:^|[._ -])S\d{1,2}(?:E\d{1,3})?(?=$|[._ -])/i.test(j.name || "")) return "tv";
  return x || tm ? "?" : ""; // ohne xREL/TMDB (Einsortieren aus) kein „?“
}

// kindChip: in Warteschlange und Verlauf ein Knopf (Klick stellt Film ↔ Serie um, „?“ wird erst Film), sonst nur Anzeige.
function kindChip(j, clickable) {
  const k = jobKind(j);
  if (!k) return "";
  const label = t(`kind.${k === "?" ? "unknown" : k}`);
  const cls = `kind${k === "?" ? " unknown" : ""}${j.meta?.kind ? " manual" : ""}`;
  return clickable
    ? html`<button class="${cls}" data-act="kind" data-kind="${k}" title="${t("kind.click")}">${label}</button>`
    : html`<span class="${cls}">${label}</span>`;
}

// Kategorie-Chip (Einsortieren an): Auswahl aller Kategorien in Warteschlange und Verlauf. Offene Jobs merken sie
// sich für später, fertige werden neu einsortiert (Dateien wandern mit). Ohne Einsortieren: Film/Serie-Chip.
const sortOn = () => !!state.settings?.sort?.enabled;
const CAT_OPEN = new Set(["queued", "running", "waiting", "paused"]);

function catChip(j) {
  if (!sortOn()) return kindChip(j, true);
  const names = catNames();
  const open = CAT_OPEN.has(j.status);
  const mode = moving(j) || !names.length ? "" : open ? "patch" : j.status === "done" ? "resort" : "";
  if (!mode) return j.category ? html`<span class="kind">${j.category}</span>` : "";
  const none = t(open ? "cat.auto" : "job.sort_none");
  const list = j.category && !names.includes(j.category) ? [j.category, ...names] : names;
  return html`<select class="catsel${j.category ? "" : " none"}" data-id="${j.id}" data-mode="${mode}" data-cur="${j.category}"
    aria-label="${t("job.sort_pick")}" title="${t(mode === "resort" ? "cat.pick_done" : "cat.pick")}">
    <option value="">${none}</option>${list.map((n) => html`<option value="${n}" ${n === j.category ? "selected" : ""}>${n}</option>`)}</select>`;
}

// catKind: Film/Serie zur Kategorie, wenn ihr Feld „Typ“ movie oder tv nennt (für TMDB und Plex).
function catKind(name) {
  const c = (state.settings?.sort?.categories || []).find((x) => x.name === name);
  return (c?.xrel || "").split("\n").map((l) => l.trim().toLowerCase()).find((l) => l === "movie" || l === "tv") || "";
}

// setCategory: Auswahl im Kategorie-Chip. Muss für fertige Downloads kopiert werden (anderes Laufwerk), erst fragen.
async function setCategory(sel, j) {
  const id = +sel.dataset.id;
  const category = sel.value;
  sel.blur();
  try {
    if (sel.dataset.mode === "resort") {
      const p = await api("GET", `/jobs/${id}/resort?category=${encodeURIComponent(category)}`);
      if (p.copy && !(await ask({ title: t("sheet.resort"), text: t("sheet.resort_copy", { size: bytes(p.size) }), ok: t("sheet.resort_ok") })).ok) {
        sel.value = sel.dataset.cur;
        return;
      }
      const v = await api("POST", `/jobs/${id}/resort`, { category });
      toast(t(v.moving ? "sheet.resort_started" : "sheet.resorted"));
    } else {
      await api("PATCH", `/jobs/${id}`, { category });
      toast(t("cat.set", { category: category || t("cat.auto") }));
    }
    const k = catKind(category);
    if (k && k !== j?.meta?.kind) await api("POST", `/jobs/${id}/kind`, { kind: k });
    if (j && sel.dataset.mode === "resort") offerLearn(j, category);
  } catch (e) {
    sel.value = sel.dataset.cur;
    fail(e);
  } finally {
    // Zurück auf das (vielleicht neu gebaute) Feld, wenn der Fokus inzwischen nirgends liegt.
    if (!touch() && document.activeElement === document.body) $(`select.catsel[data-id="${id}"]`)?.focus({ preventScroll: true });
  }
}

const resName = (r) => (!r ? "?" : r >= 2160 ? "4K" : r < 576 ? "SD" : `${r}p`);

function plexChip(j) {
  const p = j.meta?.plex;
  if (!p) return "";
  if (p.better) return html`<span class="plex better" title="${p.title}">${t("plex.better", { res: resName(p.res), rel: resName(p.rel) })}</span>`;
  if (p.found) return html`<span class="plex have" title="${p.title}">${t("plex.have", { res: resName(p.res) })}</span>`;
  if (p.show) return html`<span class="plex show" title="${p.title}">${t("plex.show")}</span>`;
  return "";
}

// sceneChip: Ergebnis der Prüfung gegen srrDB (nur wenn es etwas zu sagen gibt).
function sceneChip(j) {
  const s = j.meta?.scene;
  if (!s) return "";
  if (s.state === "ok") return html`<span class="plex scene ok" title="${t("scene.ok_hint")}">${t("scene.ok")}</span>`;
  if (s.state === "incomplete") return html`<span class="plex scene warn" title="${t("scene.incomplete_hint", { count: s.missing_n || 0 })}">${t("scene.incomplete")}</span>`;
  if (s.state === "bad") return html`<span class="plex scene bad">${t("scene.bad")}</span>`;
  return "";
}

function jobMeta(j) {
  const parts = [html`<span class="tags">${flags(j)}${catChip(j)}${plexChip(j)}${sceneChip(j)}</span>`];
  if (moving(j)) parts.push(...mvMeta(j));
  else if (extracting(j)) {
    parts.push(html`<span>${th("job.ext", { done: html`<b>${bytes(j.ext_done)}</b>`, total: bytes(j.ext_total) })}</span>`);
    if (j.ext_speed) parts.push(html`<span><b>${speed(j.ext_speed)}</b></span>`);
    if (j.eta) parts.push(html`<span>${th("job.eta", { time: html`<b>${duration(j.eta)}</b>` })}</span>`);
  } else if (j.bytes_total) parts.push(html`<span>${th("job.size", { done: html`<b>${bytes(j.bytes_done)}</b>`, total: bytes(j.bytes_total) })}</span>`);
  if (j.status === "running" && j.step === "download") {
    parts.push(html`<span><b>${speed(j.speed)}</b></span>`);
    if (j.eta) parts.push(html`<span>${th("job.eta", { time: html`<b>${duration(j.eta)}</b>` })}</span>`);
    if (j.conns) parts.push(html`<span>${t(j.conns === 1 ? "job.conns_one" : "job.conns", { n: j.conns })}</span>`);
  }
  if (j.conn_wait) parts.push(html`<span>${t("job.conn_wait")}</span>`);
  if (j.files_total) parts.push(html`<span>${t("job.files", { done: j.files_done, total: j.files_total })}</span>`);
  if (j.category && !sortOn()) parts.push(html`<span>${icon("folder")} ${j.category}</span>`);
  if (j.priority) parts.push(html`<span>${t("job.priority", { p: `${j.priority > 0 ? "+" : ""}${j.priority}` })}</span>`);
  return parts;
}

// keepFocus: Live-Updates bauen Karten und Verlaufszeilen neu. Lag der Fokus darin, bekommt ihn danach dasselbe
// Bedienelement, sonst sein Gegenstück (Pause → Fortsetzen) oder der Name. Ist die Karte weg, der Name der nächsten.
const TWIN = { pause: "resume", resume: "pause", up: "down", down: "up" };

function keepFocus(box, draw) {
  const f = box?.contains(document.activeElement) ? document.activeElement : null;
  const card = f && [...box.children].find((c) => c.dataset.id && c.contains(f));
  if (!card) return draw();
  const id = card.dataset.id, pos = [...box.children].indexOf(card), act = f.dataset.act;
  const pre = f.closest(".job-sort") ? ".job-sort " : "";
  const want = f.dataset.tmdb ? `[data-tmdb="${f.dataset.tmdb}"]` : act ? `${pre}[data-act="${act}"]`
    : f.matches("select") ? (pre ? `${pre}> select` : "select.catsel") : f.matches("a[download]") ? "a[download]" : "";
  draw();
  if (document.activeElement && document.activeElement !== document.body) return; // Fokus noch da oder bewusst woanders
  const same = box.querySelector(`:scope > [data-id="${id}"]`);
  const to = same || box.children[Math.min(pos, box.children.length - 1)];
  if (!to) return;
  const el = (same && ((want && $(want, to)) || (TWIN[act] && $(`[data-act="${TWIN[act]}"]`, to)))) || $(".job-name, .title", to);
  el?.focus({ preventScroll: true });
}

const touch = () => !matchMedia("(pointer: fine)").matches;

// drawMeta: Chips und Auswahl nur bei Änderungen neu bauen, die Zahlen dahinter immer. Ein offenes
// Auswahlfeld bleibt stehen (auf Touch-Geräten ist nicht zu sehen, ob die Liste offen ist: dort jedes mit Fokus).
function drawMeta(meta, j) {
  const [tags, ...rest] = jobMeta(j).map((p) => str(p));
  const old = $(".tags", meta), sel = old && $("select", old);
  const busy = sel && sel === document.activeElement && (touch() || sel.getAttribute("aria-expanded") === "true");
  if (old && (busy || (meta.tagsHtml === tags && (!sel || sel.value === sel.dataset.cur)))) {
    while (old.nextSibling) old.nextSibling.remove();
    old.insertAdjacentHTML("afterend", rest.join(""));
    return;
  }
  meta.tagsHtml = tags;
  meta.innerHTML = tags + rest.join("");
}

function renderJob(j) {
  if (j) keepFocus($("#jobs"), () => drawJob(j));
}

function drawJob(j) {
  const box = $("#jobs");
  if (!box) return;
  if (box.querySelector(".empty")) box.innerHTML = "";
  const i = state.order.indexOf(j.id);
  let el = box.querySelector(`.job[data-id="${j.id}"]`);
  if (!el) {
    el = document.createElement("article");
    el.className = "job glass";
    el.dataset.id = j.id;
    // Der Name ist ein Knopf: so öffnet auch die Tastatur das Detailfenster (Enter/Leertaste).
    el.innerHTML = `<div class="job-head"><button class="icon tog" data-act="files" aria-expanded="false">${str(icon("chevron"))}</button>
      <span class="c"></span><button type="button" class="job-name" data-act="open"></button><div class="job-actions"></div></div>
      <div class="bar"><i></i></div><div class="job-meta"></div><div class="err" hidden></div><div class="job-sort" hidden></div><div class="job-files" hidden></div>`;
    const next = box.children[shown().indexOf(j.id)];
    box.insertBefore(el, next || null);
    if (state.open.has(j.id)) toggleFiles(el, j.id, true);
    else setTog(el, false);
  }
  el.className = `job glass ${j.status}${extracting(j) || moving(j) ? " extracting" : ""}`;
  $(".c", el).innerHTML = str(chip(j));
  $(".job-name", el).innerHTML = str(wbr(j.name));
  $(".job-name", el).title = j.name;
  // Knöpfe nur neu bauen, wenn sich etwas Sichtbares ändert (sonst gehen Klicks verloren).
  const key = `${j.status}|${i}|${state.order.length}`;
  if (el.dataset.k !== key) {
    el.dataset.k = key;
    $(".job-actions", el).innerHTML = str(jobActions(j, i, state.order.length));
  }
  setBar($(".bar i", el), percent(j));
  drawMeta($(".job-meta", el), j);
  const err = $(".err", el);
  const msg = j.status === "waiting" || j.status === "paused" ? jobError(j) : "";
  err.hidden = !msg;
  err.textContent = msg || "";
  sortRow($(".job-sort", el), j);
}

// catOptions: <option>-Liste der Kategorien; eine inzwischen gelöschte, aber noch gesetzte Kategorie bleibt wählbar.
function catOptions(current) {
  const names = catNames();
  if (current && !names.includes(current)) names.push(current);
  return names.map((n) => html`<option value="${n}" ${n === current ? "selected" : ""}>${n}</option>`);
}

// „Zu prüfen“: Kategorie wählen und einsortieren, direkt in der Karte.
// „Dateien wählen“: Hinweis mit Knopf zum Detailfenster.
function sortRow(box, j) {
  if (isPick(j)) {
    if (box.dataset.k !== "pick") {
      box.dataset.k = "pick";
      box.innerHTML = str(html`<span class="grow">${t("job.pick_hint")}</span>
        <button class="primary" data-act="open">${icon("list")} ${t("job.pick")}</button>`);
    }
    box.hidden = false;
    return;
  }
  if (j.status !== "review") {
    if (!box.hidden) { box.hidden = true; box.innerHTML = ""; box.dataset.k = ""; }
    return;
  }
  if (!state.settings && !catsReq) loadCats().then(() => { const x = state.jobs.get(j.id); if (x && state.settings) renderJob(x); });
  const names = catNames();
  const key = `${j.category}|${names.join("\n")}|${JSON.stringify(j.tmdb || "")}`;
  if (box.dataset.k !== key) {
    box.dataset.k = key;
    box.innerHTML = str(html`${tmdbPicker(j)}<span class="grow">${t("job.sort_hint")}</span>
      <select aria-label="${t("job.sort_pick")}"><option value="">${t("job.sort_none")}</option>
        ${names.map((n) => html`<option value="${n}" ${n === j.category ? "selected" : ""}>${n}</option>`)}</select>
      <button class="primary" data-act="sort">${icon("folder")} ${t("job.sort")}</button>`);
  }
  box.hidden = false;
}

// TMDB-Kandidaten in „Zu prüfen“: Poster antippen = dieser Titel (für NFO und Kategorie).
// Bilder kommen direkt von image.tmdb.org (erlaubt in der CSP), der Pfad ist vom Server geprüft.
function tmdbPicker(j) {
  const r = j.tmdb;
  if (!r?.candidates?.length) return "";
  const pick = state.tmdbPick.has(j.id) ? state.tmdbPick.get(j.id) : r.chosen || "";
  const item = (ref, on, inner, title = "") => html`<button type="button" class="cand${on ? " on" : ""}" data-tmdb="${ref}" role="radio" aria-checked="${on ? "true" : "false"}" title="${title}">${inner}</button>`;
  return html`<div class="tmdb" role="radiogroup" aria-label="${t("job.tmdb_pick")}">
    ${r.candidates.map((c) => item(`${c.kind}:${c.id}`, `${c.kind}:${c.id}` === pick, html`
      ${c.poster ? html`<img src="https://image.tmdb.org/t/p/w154${c.poster}" alt="" loading="lazy" referrerpolicy="no-referrer">` : html`<span class="noposter">${icon("folder")}</span>`}
      <b>${c.title}</b><small>${[c.year, t(`tmdb.${c.kind}`)].filter(Boolean).join(" · ")}</small>`, c.original || c.title))}
    ${item("none", pick === "", html`<span class="noposter">${icon("x")}</span><b>${t("job.tmdb_none")}</b>`)}
  </div>`;
}

// Kategorie zum TMDB-Typ: erste Kategorie, deren Feld „Typ“ ihn nennt.
function catForType(kind) {
  const c = (state.settings?.sort?.categories || []).find((x) => (x.xrel || "").split("\n").some((l) => l.trim().toLowerCase() === kind));
  return c?.name || "";
}

function pickTmdb(card, id, ref) {
  const val = ref === "none" ? "" : ref;
  state.tmdbPick.set(id, val);
  for (const b of $$(".tmdb .cand", card)) {
    const on = b.dataset.tmdb === ref;
    b.classList.toggle("on", on);
    b.setAttribute("aria-checked", on ? "true" : "false");
  }
  const sel = $(".job-sort select", card);
  const cat = val && catForType(val.split(":")[0]);
  if (sel && cat && !sel.value) sel.value = cat;
}

// tmdbChoice: was beim Einsortieren mitgeht („movie:603“, „none“ oder nichts = Auswahl bleibt).
function tmdbChoice(id) {
  if (!state.tmdbPick.has(id)) return undefined;
  return state.tmdbPick.get(id) || "none";
}

// toggleKind stellt Film ↔ Serie um; die Anzeige erneuert sich über SSE (Warteschlange und Verlauf).
async function toggleKind(id, cur) {
  const kind = cur === "movie" ? "tv" : "movie";
  await api("POST", `/jobs/${id}/kind`, { kind });
  toast(t("kind.set", { kind: t(`kind.${kind}`) }));
}

async function onQueueClick(e) {
  const card = e.target.closest(".job");
  if (!card) return;
  const id = +card.dataset.id;
  const cand = e.target.closest("button[data-tmdb]");
  if (cand) { e.stopPropagation(); return pickTmdb(card, id, cand.dataset.tmdb); }
  const btn = e.target.closest("button[data-act]");
  if (!btn) return e.target.closest(".job-files, .job-sort, select") ? undefined : openSheet(id);
  e.stopPropagation();
  const act = btn.dataset.act;
  if (act === "open") return openSheet(id);
  if (act === "files") return toggleFiles(card, id, !state.open.has(id));
  try {
    if (act === "up" || act === "down") return await move(id, act === "up" ? -1 : 1, e.shiftKey);
    if (act === "kind") return await toggleKind(id, btn.dataset.kind);
    if (act === "sort") {
      const category = $(".job-sort select", card).value;
      await api("POST", `/jobs/${id}/sort`, { category, tmdb: tmdbChoice(id) });
      state.tmdbPick.delete(id);
      toast(t("job.sorted"));
      return offerLearn(state.jobs.get(id), category);
    }
    if (act === "cancel") {
      const j = state.jobs.get(id);
      const r = await ask({ title: t("job.cancel_q"), text: j?.name, ok: t("job.cancel_ok"), cancel: t("job.cancel_no"), danger: true });
      if (!r.ok) return;
    }
    await api("POST", `/jobs/${id}/${act}`);
  } catch (err) { fail(err); }
}

// --- Dateiliste je Job (aufklappbar) ---

const FILE_ICON = { active: "download", done: "check", failed: "alert", skipped: "check", pending: "list" };

function setTog(card, open) {
  const b = $(".tog", card);
  const label = t(open ? "job.files_hide" : "job.files_show");
  b.setAttribute("aria-expanded", open);
  b.title = label;
  b.setAttribute("aria-label", label);
  $(".job-files", card).hidden = !open;
}

function toggleFiles(card, id, open) {
  if (open) state.open.add(id); else { state.open.delete(id); state.files.delete(id); }
  saveOpen();
  setTog(card, open);
  if (!open) return;
  const box = $(".job-files", card);
  if (!box.firstChild) box.innerHTML = str(html`<div class="jf-empty">${t("common.loading")}</div>`);
  loadFiles(id);
}

const fileState = (f) => (!f.selected ? "unselected" : f.status in FILE_ICON ? f.status : "pending");

// Gemeinsamer Ordner aller Dateien (meist der Paketname) – steht schon im Jobnamen und wird weggelassen.
function commonDir(files) {
  const segs = files.map((f) => f.rel.split("/"));
  const first = segs[0] || [];
  let n = 0;
  while (n < first.length - 1 && segs.every((s) => s.length - 1 > n && s[n] === first[n])) n++;
  return n ? first.slice(0, n).join("/") + "/" : "";
}

function fileRow(f, pre) {
  const st = fileState(f);
  const active = st === "active";
  const p = f.size ? Math.min(100, Math.floor((f.bytes_done / f.size) * 100)) : 0;
  return html`<div class="jf ${st}" data-f="${f.id}" title="${f.error ? `${t(`file.${st}`)}: ${f.error}` : t(`file.${st}`)}">
    ${icon(st === "unselected" ? "x" : FILE_ICON[st])}
    <span class="jf-name">${f.rel.slice(pre.length)}</span>
    <span class="jf-size">${active ? html`<b>${p} %</b> · ${bytes(f.bytes_done)} / ${bytes(f.size)}` : bytes(f.size)}</span>
    ${active ? html`<div class="bar"><i data-p="${p}"></i></div>` : ""}
  </div>`;
}

async function loadFiles(id) {
  let files;
  try { files = await api("GET", `/jobs/${id}/files`); } catch { return; }
  if (!state.open.has(id)) return;
  const card = $(`.job[data-id="${id}"]`);
  if (!card) return;
  const box = $(".job-files", card);
  if (!files.length) {
    mount(box, html`<div class="jf-empty">${t("job.files_none")}</div>`);
    return;
  }
  const scroll = box.querySelector(".jf-list")?.scrollTop || 0;
  const prev = state.files.get(id);
  const act = files.find((f) => f.status === "active");
  const pre = commonDir(files);
  // Gleiche Dateien im gleichen Zustand: nur die Zeilen mit neuem Stand austauschen, nichts neu aufbauen
  // (Scrollposition, Markierung und Fokus bleiben; die Liste flackert nicht alle 2 s).
  const shape = (l) => l.map((f) => `${f.id}|${f.status}|${f.rel}`).join("\n");
  const oldList = $(".jf-list", box);
  if (prev && oldList && shape(prev) === shape(files)) {
    const tmp = document.createElement("div");
    files.forEach((f, i) => {
      const o = prev[i];
      if (o.bytes_done === f.bytes_done && o.size === f.size && o.error === f.error) return;
      const row = $(`.jf[data-f="${f.id}"]`, oldList);
      if (!row) return;
      mount(tmp, fileRow(f, pre));
      row.replaceWith(tmp.firstElementChild);
    });
    state.files.set(id, files);
    return;
  }
  mount(box, html`${act ? html`<div class="jf-now">${icon("download")}<span>${th("job.now_loading", { name: html`<b>${act.rel.slice(pre.length)}</b>` })}</span></div>` : ""}
    <div class="jf-list">${files.map((f) => fileRow(f, pre))}</div>`);
  const list = $(".jf-list", box);
  list.scrollTop = scroll;
  // Springt zur aktiven Datei, wenn eine neue angefangen hat.
  const was = prev?.find((f) => f.status === "active")?.id;
  if (act && act.id !== was) {
    const row = $(`.jf[data-f="${act.id}"]`, list);
    if (row) list.scrollTop = row.offsetTop - list.offsetTop - list.clientHeight / 3;
  }
  state.files.set(id, files);
}

// Laufende Jobs mit offener Liste alle 2 s nachladen (die Fortschritte stehen alle 2 s in der DB).
setInterval(() => {
  if (document.hidden || !$("#jobs")) return;
  for (const id of state.open) {
    const j = state.jobs.get(id);
    if (j?.status === "running") loadFiles(id);
  }
}, 2000);

async function move(id, dir, edge = false) {
  const o = [...state.order];
  const i = o.indexOf(id);
  const k = edge ? (dir < 0 ? 0 : o.length - 1) : i + dir;
  if (i < 0 || k < 0 || k >= o.length || k === i) return;
  if (edge) { o.splice(i, 1); o.splice(k, 0, id); } else [o[i], o[k]] = [o[k], o[i]];
  await api("PUT", "/queue/order", { ids: o });
}

// --- SFDL hinzufügen ---

const CODES = ["duplicate", "already_loaded", "no_password", "invalid", "too_large", "internal"];

async function upload(files) {
  files = files.filter((f) => f && f.size >= 0);
  if (!files.length) return;
  const fd = new FormData();
  for (const f of files) fd.append("file", f, f.name);
  try {
    const r = await api("POST", "/jobs", fd, { allowError: true });
    report(r.body?.results, r.body?.error);
  } catch (e) { fail(e); }
}

function report(results, error) {
  if (!results) return fail(error || t("up.failed"));
  for (const x of results) {
    const warning = refText(x.warning_ref, x.warning);
    if (x.job) toast(th(warning ? "up.added_warn" : "up.added", { name: html`<b>${x.job.name}</b>`, warning }), warning ? "warn" : "ok");
    else toast(th(CODES.includes(x.code) ? `code.${x.code}` : "code.other", { file: html`<b>${x.file}</b>`, error: x.error }), "bad", 7000);
  }
}

// Ziehen und Ablegen überall auf der Seite.
let dragDepth = 0;
const dropEl = document.getElementById("drop");
dropEl.querySelector(".drop-inner div").textContent = t("drop");
const hasFiles = (e) => [...(e.dataTransfer?.types || [])].includes("Files");
window.addEventListener("dragenter", (e) => {
  if (!state.user || !hasFiles(e)) return;
  e.preventDefault();
  dragDepth++;
  dropEl.hidden = false;
});
window.addEventListener("dragover", (e) => { if (state.user && hasFiles(e)) e.preventDefault(); });
window.addEventListener("dragleave", () => {
  if (--dragDepth <= 0) { dragDepth = 0; dropEl.hidden = true; }
});
window.addEventListener("drop", (e) => {
  if (!state.user || !hasFiles(e)) return;
  e.preventDefault();
  dragDepth = 0;
  dropEl.hidden = true;
  upload([...e.dataTransfer.files]);
});
// Einfügen (Strg+V) von SFDL-Text oder -Dateien, wenn kein Eingabefeld aktiv ist.
window.addEventListener("paste", (e) => {
  if (!state.user || e.target.closest?.("input, textarea")) return;
  const files = [...(e.clipboardData?.files || [])];
  if (files.length) { e.preventDefault(); return upload(files); }
  const text = e.clipboardData?.getData("text") || "";
  if (/<SFDLFile[\s>]/i.test(text)) {
    e.preventDefault();
    api("POST", "/jobs", { name: t("up.paste_name"), xml: text }, { allowError: true }).then((r) => report(r.body?.results, r.body?.error), fail);
  }
});

// --- Detailansicht ---

// Fertiger Download: andere Kategorie wählen, die Dateien werden sofort verschoben.
function resortSection(j) {
  if (j.status !== "done" || !j.target || j.rescene || !state.settings?.sort?.enabled) return "";
  if (j.moving) {
    return html`<section class="rs-move"><h3>${t("sheet.resort")}</h3>
      <div class="bar mv"><i data-p="${mvPercent(j)}"></i></div>
      <div class="job-meta rs-meta">${mvMeta(j)}</div>
      <div class="actions resort"><button type="button" disabled class="rs-busy">${icon("folder")} ${t("sheet.resort_busy", { p: Math.floor(mvPercent(j)) })}</button></div></section>`;
  }
  return html`<section><h3>${t("sheet.resort")}</h3><p class="hint">${t("sheet.resort_hint")}</p>
    <div class="actions resort"><select id="rs" aria-label="${t("sheet.resort")}"><option value="">${t("job.sort_none")}</option>
      ${catNames().map((n) => html`<option value="${n}" ${n === j.category ? "selected" : ""}>${n}</option>`)}</select>
    <button type="button" data-act="resort">${icon("folder")} ${t("sheet.resort_ok")}</button></div>
    <p class="hint rs-plan" hidden></p></section>`;
}

// resortPlan fragt vorab, ob für die gewählte Kategorie kopiert werden muss, und sagt es.
async function resortPlan(id, sel, current) {
  const box = sel.closest("section").querySelector(".rs-plan");
  const category = sel.value;
  box.hidden = true;
  box.classList.remove("warn");
  if (category === current) return;
  let p;
  try { p = await api("GET", `/jobs/${id}/resort?category=${encodeURIComponent(category)}`); } catch { return; }
  if (sel.value !== category || !box.isConnected) return;
  if (p.copy) { box.textContent = t("sheet.resort_copy", { size: bytes(p.size) }); box.classList.add("warn"); }
  else if (p.same) box.textContent = t("sheet.resort_same");
  else return;
  box.hidden = false;
}

// updateSheetMove erneuert beim Kopieren im Hintergrund Balken, Zahlen und Knopf.
function updateSheetMove(j) {
  const el = state.sheet?.el;
  if (!el) return;
  const c = $(".c", el);
  if (c) c.innerHTML = str(chip(j));
  const sec = $(".rs-move", el);
  if (!sec) return fillSheet(j.id);
  setBar($(".bar i", sec), mvPercent(j));
  $(".rs-meta", sec).innerHTML = str(html`${mvMeta(j)}`);
  $(".rs-busy", sec).innerHTML = str(html`${icon("folder")} ${t("sheet.resort_busy", { p: Math.floor(mvPercent(j)) })}`);
}

// Nach einer Korrektur von Hand: anbieten, den Uploader bei der Kategorie zu lernen.
function offerLearn(j, category) {
  const up = (j?.uploader || "").trim();
  const cats = state.settings?.sort?.categories || [];
  const cat = cats.find((c) => c.name.toLowerCase() === (category || "").toLowerCase());
  if (!up || !cat || (j.status !== "review" && j.category === cat.name)) return;
  if ((cat.learned || "").split("\n").some((l) => l.trim().toLowerCase() === up.toLowerCase())) return;
  const box = document.getElementById("toasts");
  const el = document.createElement("div");
  el.className = "toast glass learn";
  el.innerHTML = str(html`${icon("folder")}<div class="grow">${t("learn.text", { uploader: up, category: cat.name })}</div>
    <button type="button" class="primary">${t("learn.ok")}</button>
    <button type="button" class="icon" aria-label="${t("common.close")}" title="${t("common.close")}">${icon("x")}</button>`);
  box.append(el);
  const [ok, close] = el.querySelectorAll("button");
  close.onclick = () => el.remove();
  ok.onclick = async () => {
    el.remove();
    try {
      state.settings = await api("POST", `/jobs/${j.id}/learn`);
      toast(t("learn.done", { uploader: up, category: cat.name }));
    } catch (err) { fail(err); }
  };
}

function openSheet(id) {
  closeSheet();
  const bg = document.createElement("div");
  bg.className = "sheet-bg";
  const el = document.createElement("aside");
  el.className = "sheet glass";
  el.setAttribute("role", "dialog");
  el.setAttribute("aria-modal", "true");
  el.setAttribute("aria-labelledby", "sheet-nm");
  document.body.append(bg, el);
  bg.onclick = closeSheet;
  // Seite dahinter für Tastatur und Screenreader sperren; beim Schließen geht der Fokus zurück.
  $(".shell")?.setAttribute("inert", "");
  state.sheet = { id, el, bg, opener: document.activeElement, key: (e) => { if (e.key === "Escape") closeSheet(); } };
  document.addEventListener("keydown", state.sheet.key);
  el.innerHTML = str(html`<div class="empty">${t("common.loading")}</div>`);
  fillSheet(id);
}

function closeSheet() {
  if (!state.sheet) return;
  const s = state.sheet;
  s.el.remove();
  s.bg.remove();
  document.removeEventListener("keydown", s.key);
  state.sheet = null;
  $(".shell")?.removeAttribute("inert");
  const back = s.opener?.isConnected ? s.opener : document.querySelector(`.job[data-id="${s.id}"] .job-name, #hl .row[data-id="${s.id}"] .title`);
  back?.focus({ preventScroll: true });
}

// Getippte, noch nicht gespeicherte Werte der Formulare im Detailfenster, je Feldname. Der Uploader wechselt mit
// dem Ende des Downloads von #ed nach #upl, sein Text soll das überstehen.
function sheetDraft(root) {
  const d = new Map();
  for (const el of $$("#upl [name], #ed [name]", root)) {
    const was = el.tagName === "SELECT" ? ([...el.options].find((o) => o.defaultSelected) || el.options[0])?.value : el.defaultValue;
    if (el.value !== was) d.set(el.name, el.value);
  }
  return d;
}

function applyDraft(root, d) {
  for (const el of $$("#upl [name], #ed [name]", root)) {
    const v = d.get(el.name);
    if (v === undefined || (el.tagName === "SELECT" && ![...el.options].some((o) => o.value === v))) continue;
    el.value = v;
  }
}

// Nach dem Speichern gilt der Inhalt als Ausgangswert, sonst hielte sheetDraft ihn weiter für ungespeichert.
function settleForm(form, sent) {
  for (const el of $$("[name]", form)) {
    if (!(el.name in sent)) continue;
    if (el.tagName !== "SELECT" && el.value !== sent[el.name] && el.value.trim() === sent[el.name]) el.value = sent[el.name];
    if (el.tagName === "SELECT") for (const o of el.options) o.defaultSelected = o.value === String(sent[el.name]);
    else el.defaultValue = sent[el.name];
  }
}

// uploaderField steht je Detailfenster genau einmal: offen im Formular „Bearbeiten“, beendet beim Speedreport.
const uploaderField = (j) => comboField({ id: "upl-name", name: "uploader", label: t("sheet.uploader"), value: j.uploader, placeholder: t("sheet.uploader_ph") });

async function fillSheet(id) {
  let d;
  try { d = await api("GET", `/jobs/${id}`); } catch (e) { fail(e); return closeSheet(); }
  const s = state.sheet;
  if (!s || s.id !== id) return;
  const j = d.job;
  const done = FINISHED.has(j.status);
  const running = j.status === "running";
  const pickable = !done && !running && j.status !== "review"; // Dateien noch abwählbar
  const files = d.files || [];
  if (!state.settings) await loadCats();
  if (state.sheet !== s) return;
  // Fokus über das Neuzeichnen retten (Live-Updates), beim ersten Mal auf den Titel.
  const f = s.el.contains(document.activeElement) ? document.activeElement : null;
  const again = f && (f.id ? `#${f.id}` : f.dataset.act ? `[data-act="${f.dataset.act}"]` : f.form?.id && f.name ? `#${f.form.id} [name="${f.name}"]` : "");
  const caret = f && f.tagName === "INPUT" && f.type === "text" ? [f.selectionStart, f.selectionEnd, f.selectionDirection] : null;
  const draft = sheetDraft(s.el);
  const names = s.combo?.state();
  s.combo?.close();
  mount(s.el, html`
    <div class="toolbar"><span class="c">${chip(j)}</span><div class="grow"></div>
      ${isPick(j) ? html`<button class="primary" data-act="start">${icon("play")} ${t("sheet.pick_start")}</button>` : ""}
      ${j.status === "review" ? html`<button class="primary" data-act="sort">${icon("folder")} ${t("job.sort")}</button>` : ""}
      ${j.error_kind === "verify" && j.step === "verify" && (j.status === "failed" || j.status === "waiting") ? html`<button class="primary" data-act="accept" title="${t("sheet.accept_hint")}">${icon("folder")} ${t("sheet.accept")}</button>` : ""}
      ${done && j.status !== "done" ? html`<button data-act="retry">${icon("retry")} ${t("sheet.retry")}</button>` : ""}
      ${done && !j.moving && !j.rescene ? html`<button class="danger" data-act="delete">${icon("trash")} ${t("common.remove")}</button>` : ""}
      <button class="icon" data-act="close" title="${t("common.close")}" aria-label="${t("common.close")}">${icon("x")}</button></div>
    <h2 class="nm" id="sheet-nm" tabindex="-1">${wbr(j.name)}</h2>
    <div class="bar ${j.status}"><i data-p="${percent(j)}"></i></div>
    ${j.error ? html`<p class="err">${jobError(j)}</p>` : ""}
    <div class="actions" id="play" hidden></div>
    <section><h3>${t("sheet.overview")}</h3><div class="kv">
      ${j.bytes_total ? html`<span>${t("sheet.size")}</span><div class="sz">${t("job.size", { done: bytes(j.bytes_done), total: bytes(j.bytes_total) })}</div>` : ""}
      ${j.files_total ? html`<span>${t("sheet.files")}</span><div>${j.files_done}/${j.files_total}</div>` : ""}
      <span>${t("sheet.server")}</span><div>${j.host || "–"}</div>
      <span>${t("sheet.source")}</span><div>${sourceText(j.source)}${j.sfdl_name ? html` · <span class="mono">${j.sfdl_name}</span>` : ""}</div>
      ${j.description ? html`<span>${t("sheet.description")}</span><div>${j.description}</div>` : ""}
      <span>${t("sheet.created")}</span><div>${dateTime(j.created)}</div>
      ${!isZero(j.finished) ? html`<span>${t("sheet.finished")}</span><div>${dateTime(j.finished)}</div>` : ""}
      ${j.active_secs ? html`<span>${t("sheet.duration")}</span><div>${duration(j.active_secs)}</div>` : ""}
      ${j.dl_ms ? html`<span>${t("sheet.dltime")}</span><div>${duration(j.dl_ms / 1000)}${avgSpeed(j) ? ` · ${t("sheet.avg", { speed: speed(avgSpeed(j)) })}` : ""}${j.dl_conns ? ` · ${t(j.dl_conns === 1 ? "job.conns_one" : "job.conns", { n: j.dl_conns })}` : ""}</div>` : ""}
      ${done && j.category ? html`<span>${t("sheet.category")}</span><div>${j.category}</div>` : ""}
      ${j.main_ext ? html`<span>${t("sheet.main_ext")}</span><div class="mono">${j.main_ext}</div>` : ""}
      ${j.target ? html`<span>${t("sheet.target")}</span><div class="mono">${j.target}</div>` : ""}
      ${j.attempts ? html`<span>${t("sheet.attempts")}</span><div>${j.attempts}</div>` : ""}
    </div></section>
    ${xrelSection(j.xrel)}
    ${resortSection(j)}
    ${!done ? html`<section><h3>${t("sheet.edit")}</h3><form id="ed" class="grid2">
      <label><span>${t("sheet.name")}</span><input name="name" value="${j.name}" maxlength="300"></label>
      ${uploaderField(j)}
      ${j.status === "review"
        ? html`<label><span>${t("sheet.category")}</span><select name="category"><option value="">${t("job.sort_none")}</option>${catOptions(j.category)}</select></label>`
        : html`<label><span>${t("sheet.category")}</span><input name="category" value="${j.category}" placeholder="${t("sheet.category_ph")}" list="cats"></label>`}
      <label><span>${t("sheet.priority")}</span><select name="priority">${[5, 1, 0, -1, -5].map((p) => html`<option value="${p}" ${p === j.priority ? "selected" : ""}>${t(`prio.${p}`)}</option>`)}</select></label>
      <label class="span2"><span>${t("sheet.own_target")}</span><input name="target" value="${j.target}" placeholder="${t("sheet.target_ph")}"></label>
      <div class="actions span2"><button id="ed-ok" class="${j.status === "review" ? "" : "primary"}" type="submit">${icon("check")} ${t("common.save")}</button></div>
    </form><datalist id="cats">${catNames().map((n) => html`<option value="${n}"></option>`)}</datalist></section>` : ""}
    ${done ? html`<section>${d.speedreport ? html`<h3>${t("sheet.speedreport")}</h3>` : ""}
      <form id="upl" class="inline-form">${uploaderField(j)}<button id="upl-ok" type="submit">${icon("check")} ${t("common.save")}</button></form>
      ${d.speedreport ? html`<textarea id="sr" class="mono" readonly rows="${Math.min(12, d.speedreport.split("\n").length + 1)}">${d.speedreport}</textarea>
      <div class="actions"><button type="button" data-act="sr-copy">${icon("copy")} ${t("common.copy")}</button>
      <a class="btn" href="/api/v1/jobs/${j.id}/speedreport?download=1" download>${icon("download")} ${t("common.download")}</a></div>` : ""}</section>` : ""}
    ${files.length ? html`<section><h3>${t("sheet.files_n", { n: files.length })}</h3>
      ${pickable ? html`<p class="hint">${t("sheet.files_hint")}</p>` : ""}
      <div class="files">${files.map((f) => html`<label class="file">
        <input type="checkbox" data-f="${f.id}" ${f.selected ? "checked" : ""} ${pickable ? "" : "disabled"}>
        <span class="grow mono" title="${f.rel}">${f.rel}</span>
        <span class="chip ${f.status === "done" ? "done" : f.status === "failed" ? "failed" : f.status === "active" ? "running" : ""}">${bytes(f.size)}</span>
      </label>`)}</div>
      ${isPick(j) ? html`<div class="actions"><button class="primary" data-act="start">${icon("play")} ${t("sheet.pick_start")}</button></div>` : ""}</section>` : ""}
    ${sceneSection(j)}
    <section><h3>${t("sheet.log")}</h3><div class="log" id="log">${(d.logs || []).map(logLine)}</div></section>`);
  bindRescene(s.el, j);
  playSlot($("#play", s.el), j);
  const log = $("#log", s.el);
  log.scrollTop = log.scrollHeight;
  applyDraft(s.el, draft);
  s.combo = combo($(".combo", s.el), () => api("GET", "/uploaders"), (n) => api("DELETE", `/uploaders?name=${encodeURIComponent(n)}`));
  if (f || !s.focused) {
    const el = (again && $(again, s.el)) || $("#sheet-nm", s.el);
    el.focus({ preventScroll: !!f });
    if (caret && el.tagName === "INPUT") el.setSelectionRange(...caret);
    s.focused = true;
  }
  s.combo.restore(names);

  s.el.onclick = async (e) => {
    const b = e.target.closest("button[data-act]");
    if (!b) return;
    const act = b.dataset.act;
    if (act === "close") return closeSheet();
    if (act === "sr-copy") {
      const ta = $("#sr", s.el);
      if (await copyText(ta.value)) return toast(t("sheet.sr_copied"));
      ta.select();
      return toast(t("sheet.sr_copy_failed"), "warn");
    }
    try {
      if (act === "sort") {
        const category = ($("#ed", s.el)?.category.value || "").trim();
        await api("POST", `/jobs/${id}/sort`, { category });
        toast(t("job.sorted"));
        offerLearn(j, category);
        return closeSheet();
      }
      if (act === "resort") {
        const category = $("#rs", s.el).value;
        b.disabled = true;
        const v = await api("POST", `/jobs/${id}/resort`, { category }).finally(() => { b.disabled = false; });
        toast(t(v.moving ? "sheet.resort_started" : "sheet.resorted"));
        offerLearn(j, category);
        hist.cache = null;
        // Die Verlaufszeile zieht über das Job-Ereignis nach; route() würde die Details schließen.
        return fillSheet(id);
      }
      if (act === "start") { await api("POST", `/jobs/${id}/resume`); toast(t("sheet.pick_started")); return closeSheet(); }
      if (act === "accept") { await api("POST", `/jobs/${id}/accept`); toast(t("sheet.accepted")); closeSheet(); hist.cache = null; route(); }
      if (act === "retry") { await api("POST", `/jobs/${id}/retry`); toast(t("sheet.retried")); closeSheet(); hist.cache = null; route(); }
      if (act === "delete") {
        const r = await ask({ title: t("sheet.delete_q"), text: j.name, ok: t("common.remove"), danger: true, check: j.status !== "done" ? t("sheet.delete_files") : "" });
        if (!r.ok) return;
        await api("DELETE", `/jobs/${id}${r.checked ? "?files=1" : ""}`);
        closeSheet();
        hist.cache = null;
        if (location.hash.startsWith("#/history")) route();
      }
    } catch (err) { fail(err); }
  };
  const rs = $("#rs", s.el);
  if (rs) rs.onchange = () => resortPlan(id, rs, j.category);
  // Gespeichert wird nur, was hier geändert wurde: Was der Server inzwischen selbst geändert hat, bleibt.
  const form = $("#ed, #upl", s.el);
  form.onsubmit = async (e) => {
    e.preventDefault();
    s.combo.close();
    const sent = {};
    for (const k of sheetDraft(s.el).keys()) {
      const el = form.elements[k];
      const v = el.value.trim();
      if (el.tagName === "SELECT" || v !== el.defaultValue) sent[k] = k === "priority" ? +v : v;
    }
    try {
      if (Object.keys(sent).length) await api("PATCH", `/jobs/${id}`, sent);
      toast(t(d.speedreport && "uploader" in sent ? "sheet.uploader_saved" : "common.saved"));
      const cur = $("#ed, #upl", s.el); // inzwischen vielleicht neu gezeichnet
      if (cur) settleForm(cur, sent);
      if (state.sheet === s) return fillSheet(id);
    } catch (err) { fail(err); }
  };
  for (const c of $$("input[data-f]", s.el)) {
    c.onchange = async () => {
      try { await api("PATCH", `/jobs/${id}`, { files: { [c.dataset.f]: c.checked } }); } catch (err) { c.checked = !c.checked; fail(err); }
    };
  }
}

// Angaben von xREL. Links kommen nur auf xrel.to (prüft der Server), Bilder gibt es bewusst nicht.
function xrelSection(x) {
  if (!x) return "";
  if (x.not_found) return html`<section><h3>${t("sheet.xrel")}</h3><p class="hint">${t("sheet.xrel_none")}</p></section>`;
  const a = (href, text) => (href ? html`<a href="${href}" target="_blank" rel="noopener noreferrer">${text}</a>` : text);
  const two = (n) => String(n).padStart(2, "0");
  const ep = `${x.season ? `S${two(x.season)}` : ""}${x.episode ? `E${two(x.episode)}` : ""}`;
  const rating = x.rating ? x.rating.toLocaleString(locale, { maximumFractionDigits: 1 }) : "";
  return html`<section><h3>${t("sheet.xrel")}</h3><div class="kv">
    ${x.title ? html`<span>${t("sheet.xrel_title")}</span><div>${a(x.title_link, x.title)}${x.type ? ` · ${x.type}` : ""}</div>` : ""}
    ${rating ? html`<span>${t("sheet.xrel_rating")}</span><div>${t("sheet.xrel_votes", { rating, votes: x.votes || 0 })}</div>` : ""}
    ${x.genre ? html`<span>${t("sheet.xrel_genre")}</span><div>${x.genre}</div>` : ""}
    ${x.alt_title && x.alt_title !== x.title ? html`<span>${t("sheet.xrel_alt")}</span><div>${x.alt_title}</div>` : ""}
    ${ep ? html`<span>${t("sheet.xrel_episode")}</span><div class="mono">${ep}</div>` : ""}
    ${x.imdb ? html`<span>IMDb</span><div>${a(`https://www.imdb.com/title/${encodeURIComponent(x.imdb)}/`, x.imdb)}</div>` : ""}
    ${x.lang ? html`<span>${t("sheet.xrel_lang")}</span><div>${flags({ xrel: x, name: "" })} ${x.lang}</div>` : ""}
    ${x.video || x.audio ? html`<span>${t("sheet.xrel_format")}</span><div>${[x.video, x.audio].filter(Boolean).join(" · ")}</div>` : ""}
    ${x.group ? html`<span>${t("sheet.xrel_group")}</span><div>${x.group}${x.p2p ? ` · ${t("sheet.xrel_p2p")}` : ""}</div>` : ""}
    ${x.size_mb ? html`<span>${t("sheet.xrel_size")}</span><div>${bytes(x.size_mb * 1024 * 1024)}</div>` : ""}
    ${x.link ? html`<span></span><div>${a(x.link, t("sheet.xrel_link"))}</div>` : ""}
  </div></section>`;
}

// Prüfung gegen srrDB: Ergebnis, fehlende Teile, nachgeholte Dateien.
function sceneSection(j) {
  const s = j.meta?.scene;
  if (!s) return j.status === "done" ? html`<section hidden data-only="1"><h3>${t("sheet.scene")}</h3>${resceneSlot()}</section>` : "";
  const found = j.meta?.rescene?.release || ""; // per CRC32 gefunden, wenn srrDB den Namen des Jobs nicht kennt
  const known = s.state !== "unknown" || !!found;
  const link = html`<a href="https://www.srrdb.com/release/details/${encodeURIComponent(s.state === "unknown" ? found : j.name)}" target="_blank" rel="noopener noreferrer">${t("sheet.scene_link")}</a>`;
  const more = (s.missing_n || 0) - (s.missing || []).length;
  return html`<section><h3>${t("sheet.scene")}</h3><div class="kv">
    <span>${t("sheet.scene_state")}</span><div>${found && s.state === "unknown" ? t("sheet.scene_found", { release: found }) : t(`sheet.scene_${["ok", "bad", "incomplete", "other"].includes(s.state) ? s.state : "unknown"}`)}</div>
    ${s.ok ? html`<span>${t("sheet.scene_files")}</span><div>${t("sheet.scene_files_n", { ok: s.ok, what: t(s.packed ? "sheet.scene_packed" : "sheet.scene_unpacked") })}</div>` : ""}
    ${s.missing?.length ? html`<span>${t("sheet.scene_missing")}</span><div class="mono">${s.missing.join(", ")}${more > 0 ? ` ${t("sheet.scene_more", { n: more })}` : ""}</div>` : ""}
    ${s.restored?.length ? html`<span>${t("sheet.scene_restored")}</span><div class="mono">${s.restored.join(", ")}</div>` : ""}
    ${known ? html`<span></span><div>${link}</div>` : ""}
  </div>${resceneSlot()}</section>`;
}

function updateSheetHead(j) {
  const el = state.sheet?.el;
  if (!el) return;
  const c = $(".c", el);
  if (c) c.innerHTML = str(chip(j));
  const i = $(".bar i", el);
  if (i) setBar(i, percent(j));
  const sz = $(".sz", el);
  if (sz) sz.textContent = t("job.size", { done: bytes(j.bytes_done), total: bytes(j.bytes_total) });
  playSlot($("#play", el), j);
}

const logLine = (l) => html`<div class="${l.level}"><time>${time(l.time)}</time><span>${refText(l.ref, l.msg)}</span></div>`;

function appendLog(l) {
  const log = $("#log", state.sheet.el);
  if (!log) return;
  const stick = log.scrollTop + log.clientHeight >= log.scrollHeight - 8;
  log.insertAdjacentHTML("beforeend", str(logLine(l)));
  if (stick) log.scrollTop = log.scrollHeight;
}

// --- Verlauf ---

const hist = { q: "", status: "", days: "", shown: 0, jobs: new Map() };
const PAGE = 100;

async function viewHistory(main) {
  const opt = (list, cur) => list.map(([k, label]) => html`<option value="${k}" ${k === cur ? "selected" : ""}>${label}</option>`);
  mount(main, html`<div class="toolbar"><h2>${t("nav.history")}</h2><div class="grow"></div>
    <select id="hs" title="${t("hist.status")}">${opt([["", t("hist.all")], ["done", t("status.done")], ["failed", t("hist.failed")], ["canceled", t("status.canceled")]], hist.status)}</select>
    <select id="hd" title="${t("hist.period")}">${opt([["", t("hist.ever")], ["7", t("hist.7")], ["30", t("hist.30")], ["365", t("hist.365")]], hist.days)}</select>
    <input id="hq" type="search" placeholder="${t("hist.search")}" value="${hist.q}" class="search">
    <button type="button" id="h-retry" ${hist.status === "failed" || hist.status === "canceled" ? "" : "hidden"}>${icon("retry")} ${t("hist.retry_all")}</button>
    <button type="button" id="h-clear">${icon("trash")} ${t("hist.clear")}</button></div>
    <div id="hstat"></div>
    <div class="list" id="hl"><div class="empty">${t("common.loading")}</div></div>
    <div class="more" id="hmore" hidden><button id="hmb">${t("hist.more")}</button></div>`);
  const q = $("#hq");
  q.oninput = debounce(() => { hist.q = q.value.trim(); loadHistory(); }, 250);
  $("#hs").onchange = (e) => {
    hist.status = e.target.value;
    $("#h-retry").hidden = hist.status !== "failed" && hist.status !== "canceled";
    loadHistory();
  };
  $("#h-retry").onclick = () => bulkHistory("retry").catch(fail);
  $("#h-clear").onclick = () => bulkHistory("clear").catch(fail);
  $("#hd").onchange = (e) => { hist.days = e.target.value; loadHistory(); };
  $("#hmb").onclick = () => loadHistory(true);
  main.onclick = (e) => {
    if (e.target.closest("a")) return; // Speedreport-Download, nicht die Details öffnen
    const row = e.target.closest(".row[data-id]");
    if (!row || e.target.closest("select")) return;
    if (e.target.closest("button[data-act=sr-copy]")) return copyReport(+row.dataset.id).catch(fail);
    const kb = e.target.closest("button[data-act=kind]");
    if (kb) return toggleKind(+row.dataset.id, kb.dataset.kind).catch(fail);
    openSheet(+row.dataset.id);
  };
  main.onchange = (e) => {
    const sel = e.target.closest("select.catsel");
    if (sel) setCategory(sel, hist.jobs.get(+sel.dataset.id));
  };
  loadHistory();
}

// bulkHistory wendet "retry" (neu starten) bzw. "clear" (aus dem Verlauf entfernen, Dateien bleiben) auf alle
// Einträge an, die zum aktuellen Filter passen – nicht nur auf die angezeigten.
async function bulkHistory(kind) {
  const p = histQuery();
  p.set("limit", 500);
  const ids = [];
  for (let off = 0; ; off += 500) {
    p.set("offset", off);
    const page = await api("GET", `/history?${p}`);
    for (const j of page) if (kind === "clear" || j.status === "failed" || j.status === "canceled") ids.push(j.id);
    if (page.length < 500) break;
  }
  if (!ids.length) return toast(t("hist.bulk_none"));
  const r = await ask({
    title: t(kind === "retry" ? "hist.retry_q" : "hist.clear_q", { n: ids.length }),
    text: kind === "clear" ? t("hist.clear_text") : "",
    ok: t(kind === "retry" ? "hist.retry_ok" : "common.remove"),
    danger: kind === "clear",
  });
  if (!r.ok) return;
  let failed = 0;
  for (const id of ids) {
    try { await api(kind === "retry" ? "POST" : "DELETE", kind === "retry" ? `/jobs/${id}/retry` : `/jobs/${id}`); } catch { failed++; }
  }
  toast(t(kind === "retry" ? "hist.retried" : "hist.cleared", { n: ids.length - failed }));
  hist.cache = null;
  route();
}

function histQuery() {
  const p = new URLSearchParams();
  if (hist.q) p.set("q", hist.q);
  if (hist.status) p.set("status", hist.status);
  if (hist.days) p.set("days", hist.days);
  return p;
}

async function loadHistory(more = false) {
  const box = $("#hl");
  if (!box) return;
  const p = histQuery();
  p.set("limit", PAGE);
  p.set("offset", more ? hist.shown : 0);
  let list, st;
  try {
    [list, st] = await Promise.all([api("GET", `/history?${p}`), more ? null : api("GET", `/history/stats?${histQuery()}`), loadCats()]);
  } catch (e) { return fail(e); }
  if (st) {
    mount($("#hstat"), histStats(st));
    // Menge steht im Balken; ist er dafür zu kurz, steht sie darüber.
    for (const em of $$("#hstat .mbar em")) em.classList.toggle("out", em.offsetHeight + 6 > em.parentElement.offsetHeight);
  }
  const filtered = hist.q || hist.status || hist.days;
  if (!more && !list.length) {
    mount(box, html`<div class="empty glass">${icon("history")}<b>${t(filtered ? "hist.none" : "hist.empty")}</b>${filtered ? "" : t("hist.empty_text")}</div>`);
    $("#hmore").hidden = true;
    return;
  }
  if (!more) hist.jobs.clear();
  for (const j of list) hist.jobs.set(j.id, j);
  const rows = html`${list.map(histRow)}`;
  if (more) box.insertAdjacentHTML("beforeend", str(rows));
  else mount(box, rows);
  hist.shown = (more ? hist.shown : 0) + list.length;
  $("#hmore").hidden = list.length < PAGE;
  if (hist.status === "failed" && !more) markFailSeen(); // Fehler angesehen: Zahl im Kopf zurück auf 0
}

function histRow(j) {
  return html`<div class="row glass click${j.moving ? " moving" : ""}" data-id="${j.id}">
    ${chip(j)}
    <div class="grow"><button type="button" class="title" title="${j.name}">${j.name}</button>
      <div class="tags">${flags(j)}${catChip(j)}${sceneChip(j)}</div>
      <div class="sub">${dateTime(j.finished)} · ${bytes(j.bytes_total)}${j.active_secs ? ` · ${duration(j.active_secs)}` : ""}${avgSpeed(j) ? ` · ${t("sheet.avg", { speed: speed(avgSpeed(j)) })}` : ""}${j.uploader ? ` · ${j.uploader}` : ""}${j.category && !sortOn() ? ` · ${j.category}` : ""}${j.status !== "done" && j.error ? ` · ${jobError(j)}` : ""}</div>
      ${moving(j) ? html`<div class="bar mv"><i data-p="${mvPercent(j)}"></i></div><div class="job-meta">${mvMeta(j)}</div>` : ""}</div>
    ${j.status === "done" ? html`<button type="button" class="icon" data-act="sr-copy" title="${t("hist.sr_copy")}" aria-label="${t("hist.sr_copy")}">${icon("copy")}</button>` : ""}
    ${j.status === "done" ? html`<a class="btn icon" href="/api/v1/jobs/${j.id}/speedreport?download=1" download title="${t("hist.sr_download")}" aria-label="${t("hist.sr_download")}">${icon("download")}</a>` : ""}
  </div>`;
}

// copyReport kopiert den Speedreport eines Eintrags mit einem Klick. Geht das nicht (alter Browser
// ohne HTTPS), öffnen die Details, dort steht er zum Markieren.
async function copyReport(id) {
  const r = await api("GET", `/jobs/${id}/speedreport`);
  if (await copyText(r.text)) return toast(t("sheet.sr_copied"));
  toast(t("hist.sr_copy_failed"), "warn");
  openSheet(id);
}

// histRowUpdate erneuert eine sichtbare Verlaufszeile (Neu einsortieren läuft oder ist fertig).
function histRowUpdate(j) {
  const row = document.querySelector(`#hl .row[data-id="${j.id}"]`);
  if (!row) return;
  const tmp = document.createElement("div");
  mount(tmp, histRow(j));
  keepFocus(row.parentElement, () => row.replaceWith(tmp.firstElementChild));
}

// histStats: große Zahlen und die letzten 12 Monate als Balken (Datenmenge).
function histStats(s) {
  if (!s.count) return html``;
  // Kachel: Median je Download (einzelne lange, langsame Downloads ziehen ihn
  // nicht herunter); der zeitgewichtete Schnitt steht im Tooltip.
  const avg = s.dl_ms > 0 ? s.dl_bytes / (s.dl_ms / 1000) : 0;
  const med = s.dl_median || 0;
  const top = Math.max(1, ...s.months.map((m) => m.bytes));
  const mon = (m) => new Date(+m.month.slice(0, 4), +m.month.slice(5) - 1, 1).toLocaleDateString(locale, { month: "short" });
  return html`<div class="hstats">
    <div class="glass tiles">
      <div class="stat"><b>${s.done}</b><span>${t("stats.done")}</span></div>
      <div class="stat"><b>${bytes(s.bytes)}</b><span>${t("stats.loaded")}</span></div>
      <div class="stat" title="${avg ? t("stats.avg_hint", { speed: speed(avg) }) : ""}"><b>${med ? speed(med) : "–"}</b><span>${t("stats.avg")}</span></div>
      <div class="stat ${s.failed ? "bad" : ""}"><b>${s.failed}</b><span>${t(s.failed === 1 ? "stats.failed_one" : "stats.failed")}</span></div>
      ${s.canceled ? html`<div class="stat"><b>${s.canceled}</b><span>${t("stats.canceled")}</span></div>` : ""}
    </div>
    <div class="glass months" title="${t("stats.months")}">${s.months.map((m) => html`<div class="mcol" title="${t("stats.month", { month: mon(m), year: m.month.slice(0, 4), n: m.count, size: bytes(m.bytes) })}">
      <div class="mbar"><i data-h="${(m.bytes / top) * 100}">${m.bytes ? html`<em>${bytes(m.bytes)}</em>` : ""}</i></div><span>${mon(m)}</span></div>`)}</div>
  </div>`;
}

// avgSpeed: Ø Bytes je Sekunde über die reine Ladezeit (0 = nicht gemessen).
function avgSpeed(j) {
  return j.dl_ms > 0 && j.dl_bytes > 0 ? j.dl_bytes / (j.dl_ms / 1000) : 0;
}

// --- Einstellungen ---

async function viewSettings(main, sub) {
  // Alte Adressen (#/settings/verify …) führen zur Seite, auf der der Bereich jetzt steht.
  const page = sub === "account" ? "security" : sub; // das Passwort steht jetzt auf der Seite „Sicherheit“
  const sec = SECTIONS.find((s) => s.key === page) || SECTIONS.find((s) => s.parts.some((p) => p.key === page)) || SECTIONS[0];
  const own = ["keys", "passwords", "about"].includes(sub);
  const cur = own ? sub : sec.key;
  const label = (k) => SECTIONS.find((s) => s.key === k)?.title || t(`set.${k}`);
  mount(main, html`<div class="settings">
    <nav class="side glass">${NAV.map((g) => html`<details class="side-g" ${g.items.includes(cur) ? "open" : ""}>
      <summary>${icon(g.icon)}<span>${t(`set.g.${g.group}`)}</span>${icon("chevron")}</summary>
      <div class="side-items">${g.items.map((k) => html`<a href="#/settings/${k}" class="${k === cur ? "on" : ""}">${label(k)}</a>`)}</div></details>`)}</nav>
    <select class="side-sel glass" id="side-sel" aria-label="${t("set.nav")}">${NAV.map((g) => html`<optgroup label="${t(`set.g.${g.group}`)}">
      ${g.items.map((k) => html`<option value="${k}" ${k === cur ? "selected" : ""}>${label(k)}</option>`)}</optgroup>`)}</select>
    <div class="panel glass" id="panel"><div class="empty">${t("common.loading")}</div></div></div>`);
  $("#side-sel").onchange = (e) => { location.hash = `#/settings/${e.target.value}`; };
  if (sub === "keys") return keysPanel($("#panel"));
  if (sub === "passwords") return viewPasswords($("#panel"));
  if (sub === "about") return aboutPanel($("#panel"));
  try { state.settings = await api("GET", "/settings"); } catch (e) { return fail(e); }
  settingsPanel($("#panel"), sec);
  if (sub === "account") $("#pw-sec").scrollIntoView();
}

// fieldLabel: Name und Hilfe links neben einem Feld, als echtes <label> (Screenreader, Klick wählt das Feld).
// Die Hilfe hängt describe() danach per aria-describedby an das Feld.
function fieldLabel(id, label, help, extra = "") {
  return html`<div class="lbl"><label for="${id}"><b>${label}</b></label>${help ? html`<span id="${id}-h">${help}</span>` : ""}${extra}</div>`;
}

function describe(root) {
  for (const h of $$(".lbl > span[id$='-h']", root)) document.getElementById(h.id.slice(0, -2))?.setAttribute("aria-describedby", h.id);
}

// Knopf neben einem gespeicherten Geheimnis: leert es, wirksam erst mit „Speichern“.
const secretClear = (v, label) => (v === MASK ? html`<button type="button" class="icon danger" data-clear title="${t("set.secret_clear")}" aria-label="${t("set.secret_clear")}: ${label}">${icon("trash")}</button>` : "");

function clearSecret(b) {
  const el = b.previousElementSibling;
  el.value = "";
  el.dataset.secret = "0";
  el.placeholder = t("set.secret_cleared");
  b.hidden = true;
  el.focus();
  el.dispatchEvent(new Event("input", { bubbles: true }));
}

function fieldControl(f, v, id) {
  switch (f.type) {
    case "bool":
      return html`<label class="switch"><input type="checkbox" id="${id}" ${v ? "checked" : ""}><span></span></label>`;
    case "select":
      return html`<select id="${id}">${f.options.map(([k, label]) => html`<option value="${k}" ${k === v ? "selected" : ""}>${label}</option>`)}</select>`;
    case "number":
      return html`<div class="unit"><input type="number" id="${id}" value="${v}" min="${f.min}" max="${f.max}" step="1">${f.unit ? html`<span>${f.unit}</span>` : ""}</div>`;
    case "textarea":
      return html`<textarea id="${id}" spellcheck="false" placeholder="${f.placeholder || ""}" rows="${f.placeholder ? 10 : 3}">${v}</textarea>`;
    case "secret":
      if (f.multiline) return html`<textarea id="${id}" spellcheck="false" placeholder="${v === MASK ? t("set.secret_ph") : ""}" data-secret="${v === MASK ? 1 : 0}"></textarea>${secretClear(v, f.label)}`;
      return html`<input id="${id}" type="password" autocomplete="off" placeholder="${v === MASK ? t("set.secret_ph") : ""}" data-secret="${v === MASK ? 1 : 0}">${secretClear(v, f.label)}`;
    case "path":
      return html`<input id="${id}" value="${v}" class="mono" spellcheck="false">`;
    default:
      return html`<input id="${id}" value="${v}" spellcheck="false">`;
  }
}

// Auswahl aus zwei Schaltern (pair in schema.js): „Erst Dateien auswählen“ geht vor, wie beim Hinzufügen im Server.
const pairValue = ([paused, pick], vals) => (vals[pick] ? "pick" : vals[paused] ? "paused" : "start");
const pairOut = ([paused, pick], v) => ({ [paused]: v === "paused", [pick]: v === "pick" });

// Ist der Dienst unter „Benachrichtigung“ eingerichtet (needs in schema.js)?
function serviceOn(name) {
  const s = state.settings;
  return { telegram: s.telegram?.enabled, mqtt: s.notify?.mqtt, webhook: s.notify?.webhook }[name];
}

function settingsPanel(panel, sec) {
  const wide = (f) => f.type === "textarea" || f.multiline;
  const part = (p) => {
    const sk = p.section || p.key;
    const row = (f) => {
      const id = `f-${f.sec}-${f.key}`, vals = state.settings[f.sec] || {};
      const need = f.needs && !serviceOn(f.needs) ? html`<a class="need" href="#/settings/notify">${t("set.need_notify")}</a>` : "";
      return html`<div class="field ${wide(f) ? "wide" : ""}" data-k="${f.sec}.${f.key}" ${f.when ? html`data-when="f-${f.sec}-${f.when}"` : ""}>
      ${fieldLabel(id, f.label, f.help, need)}
      <div class="ctl">${fieldControl(f, f.pair ? pairValue(f.pair, vals) : vals[f.key], id)}</div>
    </div>`;
    };
    const main = p.fields.filter((f) => !f.adv), adv = p.fields.filter((f) => f.adv);
    const body = html`${p.key === "telegram" ? tgGuide() : ""}
    ${p.key === "mqtt" ? html`<p class="mq-st" id="mq-st"></p>` : ""}${p.key === "telegram" ? html`<p class="mq-st" id="tg-st"></p>` : ""}
    ${main.map(row)}
    ${adv.length ? html`<details class="adv"><summary>${icon("chevron")}${t("set.adv")}</summary>${adv.map(row)}</details>` : ""}
    ${p.test ? html`<div class="test-row" ${p.testWhen ? html`data-when="f-${sk}-${p.testWhen}"` : ""}>
      <button type="button" data-test="${p.test}">${icon("play")} ${t("set.test")}</button>
      <div class="test-out" id="t-${p.test}" aria-live="polite"></div></div>` : ""}`;
    if (sec.cards) return html`<section class="set-card glass"><h3>${p.title}</h3><p class="hint">${p.text}</p>${body}</section>`;
    return html`${p.head ? html`<h3>${p.title}</h3><p class="hint">${p.text}</p>` : ""}${body}`;
  };
  // Eigene Teile, die auf der Seite direkt nach einem Bereich stehen.
  const after = {
    sort: html`<div class="cats-ed" id="cats" data-when="f-sort-enabled"></div>`,
    history: html`<section class="backup"><h3>${t("bk.title")}</h3><p class="hint">${t("bk.text")}</p>
      <div class="bk-row"><a class="btn" href="/api/v1/settings/export" download>${icon("download")} ${t("bk.export")}</a>
      <button type="button" id="bk-btn">${icon("upload")} ${t("bk.import")}</button><input type="file" id="bk-file" accept=".json,application/json" hidden></div></section>`,
  };
  mount(panel, html`<h2>${sec.title}</h2><p>${sec.text}</p>
    <form id="sf" class="${sec.cards ? "cards" : ""}">${sec.parts.map((p) => html`${part(p)}${after[p.key] || ""}`)}
    <div class="savebar glass" id="sb" hidden><span class="grow">${t("set.unsaved")}</span>
      <button type="button" id="s-reset">${t("set.discard")}</button><button class="primary" type="submit">${icon("check")} ${t("common.save")}</button></div>
    </form>${sec.key === "log" ? html`<div class="logfile" id="logf"></div>` : ""}
    ${sec.key === "paths" ? html`<section class="workdir" id="wd"></section>` : ""}
    ${sec.key === "security" ? html`<section class="pw-sec" id="pw-sec"></section>` : ""}`);
  describe(panel);
  const form = $("#sf", panel);
  // Speedreport: grau die Standardvorlage und der Standard-Dank in der gewählten Berichtssprache.
  const srLang = sec.key === "speedreport" && $("#f-speedreport-language", form);
  const srDefaults = () => {
    $("#f-speedreport-template", form).placeholder = tIn(srLang.value, "sr.template");
    const th = $("#f-speedreport-thanks", form);
    if (["de", "en"].some((l) => th.value === tIn(l, "sr.thanks"))) th.value = tIn(srLang.value, "sr.thanks");
  };
  if (srLang) { srDefaults(); srLang.addEventListener("change", srDefaults); }
  form.oninput = form.onchange = (e) => {
    if (e.target.id === "bk-file") return; // Import ist keine Änderung am Formular
    $("#sb", panel).hidden = false;
    syncWhen(form);
  };
  syncWhen(form);
  $("#s-reset", panel).onclick = () => settingsPanel(panel, sec);
  const cats = sec.key === "sort" ? categoryEditor($("#cats", form), form, panel, sec.parts[0]) : null;
  if (sec.key === "log") logPanel($("#logf", panel));
  if (sec.key === "paths") workPanel($("#wd", panel));
  if (sec.key === "security") passwordPanel($("#pw-sec", panel));
  if (sec.key === "notify") { mqttStatus($("#mq-st", panel)); tgStatus($("#tg-st", panel)); }
  // Alle Einstellungen mit den Werten dieser Seite (zum Speichern und für die Test-Knöpfe).
  const collect = () => {
    const next = structuredClone(state.settings);
    for (const p of sec.parts) {
      for (const sk of new Set(p.fields.map((f) => f.sec))) Object.assign(next[sk], readSection(p, form, sk));
    }
    if (cats) next.sort.categories = cats.list;
    return next;
  };
  for (const b of $$("button[data-clear]", form)) b.onclick = () => clearSecret(b);
  for (const b of $$("button[data-test]", form)) b.onclick = () => runTest(b, form, collect());
  if (sec.key === "log") {
    $("#bk-btn", panel).onclick = () => $("#bk-file", panel).click();
    $("#bk-file", panel).onchange = (e) => importSettings(e.target, panel, sec);
  }
  form.onsubmit = async (e) => {
    e.preventDefault();
    clearFieldErrors(form);
    const r = await api("PUT", "/settings", collect(), { allowError: true }).catch((err) => (fail(err), null));
    if (!r) return;
    if (showFieldErrors(form, r)) return;
    if (r.status >= 400) return fail(new ApiError(r.status, r.body));
    applySaved(r.body, panel, sec, t("set.saved"));
  };
}

// applySaved übernimmt gespeicherte Einstellungen (nach Speichern oder Import) und zeichnet die Seite neu.
function applySaved(body, panel, sec, msg) {
  state.settings = body;
  applyTheme(body.general?.theme);
  applyUnits(body.general?.units);
  if (body.general?.notify && typeof Notification !== "undefined" && Notification.permission === "default") Notification.requestPermission().catch(() => {});
  if (usePref(body.general?.language)) return location.reload();
  toast(msg);
  settingsPanel(panel, sec);
}

// runTest: Test-Knopf eines Teils. Prüft mit den Werten im Formular, gespeichert wird nichts.
async function runTest(btn, form, settings) {
  const out = $(`#t-${btn.dataset.test}`, form);
  btn.disabled = true;
  out.className = "test-out";
  out.textContent = t("set.testing");
  clearFieldErrors(form);
  const r = await api("POST", `/settings/test/${btn.dataset.test}`, settings, { allowError: true }).catch((err) => (fail(err), null));
  btn.disabled = false;
  out.textContent = "";
  if (!r || showFieldErrors(form, r)) return;
  if (r.status >= 400) return fail(new ApiError(r.status, r.body));
  const sym = { ok: "check", info: "chevron", warn: "alert", error: "x" };
  mount(out, html`${(r.body.lines || []).map((l) => html`<div class="${l.level}">${icon(sym[l.level] || "chevron")}<span>${refText(l.ref)}</span></div>`)}`);
}

// importSettings liest die gewählte Datei ein und schickt sie nach einer Rückfrage an den Server.
async function importSettings(input, panel, sec) {
  const f = input.files?.[0];
  input.value = "";
  if (!f) return;
  let data;
  try { data = JSON.parse(await f.text()); } catch { return toast(t("bk.bad_file"), "bad"); }
  if (!(await ask({ title: t("bk.ask"), text: t("bk.ask_text", { name: f.name }), ok: t("bk.import") })).ok) return;
  const r = await api("POST", "/settings/import", data, { allowError: true }).catch((err) => (fail(err), null));
  if (!r) return;
  if (r.status === 422 && r.body?.fields) {
    return toast(Object.entries(r.body.fields).map(([k, m]) => `${k}: ${refText(r.body.field_refs?.[k], m)}`).join(" · "), "bad", 9000);
  }
  if (r.status >= 400) return fail(new ApiError(r.status, r.body));
  applySaved(r.body, panel, sec, t("bk.done"));
}

// mqttStatus zeigt, ob MQTT verbunden ist. Nach dem Speichern baut sich die Verbindung im
// Hintergrund neu auf, deshalb wird ein paar Mal nachgefragt, solange die Seite offen ist.
async function mqttStatus(el, n = 0) {
  if (!el.isConnected) return;
  let s;
  try { s = await api("GET", "/system/mqtt"); } catch { return; }
  el.className = `mq-st ${!s.enabled ? "" : s.connected ? "ok" : s.error ? "bad" : ""}`;
  el.textContent = !s.enabled ? t("mq.off") : s.connected ? t("mq.ok") : s.error ? t("mq.bad", { error: s.error }) : t("mq.wait");
  if (n < 5 && s.enabled && !s.connected) setTimeout(() => mqttStatus(el, n + 1), 2000);
}

// syncWhen blendet Felder aus, deren Schalter (data-when = id der Checkbox) aus oder selbst verborgen ist.
// Bei einem Textfeld zählt, ob etwas darin steht oder gespeichert ist.
function syncWhen(form) {
  const on = (el) => (el.type === "checkbox" ? el.checked : el.value.trim() !== "" || el.dataset.secret === "1");
  for (const el of $$("[data-when]", form)) {
    if (el.classList.contains("bad")) continue;
    const sw = $(`#${el.dataset.when}`, form);
    const field = sw?.closest(".field");
    el.hidden = !!sw && (!on(sw) || !!field?.hidden);
  }
  // „Erweitert“ nur zeigen, wenn darin etwas sichtbar ist.
  for (const d of $$("details.adv", form)) d.hidden = $$(".field", d).every((f) => f.hidden);
}

// tgGuide: kurze Anleitung zum eigenen Bot, aufklappbar über den Feldern.
function tgGuide() {
  const steps = [1, 2, 3, 4, 5];
  return html`<details class="guide glass"><summary>${icon("chevron")}<b>${t("tgg.title")}</b></summary>
    <ol>${steps.map((n) => html`<li>${raw(t(`tgg.${n}`))}</li>`)}</ol>
    <p class="hint">${raw(t("tgg.note"))}</p></details>`;
}

// tgStatus zeigt, ob der Telegram-Bot läuft (wie mqttStatus, mit ein paar Nachfragen nach dem Speichern).
async function tgStatus(el, n = 0) {
  if (!el?.isConnected) return;
  let s;
  try { s = await api("GET", "/system/telegram"); } catch { return; }
  el.className = `mq-st ${!s.enabled ? "" : s.connected ? "ok" : s.error ? "bad" : ""}`;
  el.textContent = !s.enabled ? t("tgs.off") : s.connected ? t("tgs.ok", { bot: s.bot || "" })
    : s.error === "token" ? t("tgs.token") : s.error === "conflict" ? t("tgs.conflict") : s.error ? t("tgs.other", { detail: s.detail || "" }) : t("tgs.wait");
  if (n < 5 && s.enabled && !s.connected) setTimeout(() => tgStatus(el, n + 1), 2000);
}

// Werte der Felder eines Teils aus dem Formular, die zum Bereich sk der Einstellungen gehören.
function readSection(sec, form, sk = sec.section || sec.key) {
  const out = {};
  for (const f of sec.fields) {
    if (f.sec !== sk) continue;
    const el = $(`#f-${sk}-${f.key}`, form);
    if (f.pair) Object.assign(out, pairOut(f.pair, el.value));
    else if (f.type === "bool") out[f.key] = el.checked;
    else if (f.type === "number") out[f.key] = el.value === "" ? 0 : Math.round(+el.value);
    else if (f.type === "secret") out[f.key] = el.value === "" && el.dataset.secret === "1" ? MASK : el.value;
    else out[f.key] = el.value;
  }
  return out;
}

function clearFieldErrors(form) {
  for (const el of $$(".field", form)) {
    el.classList.remove("bad");
    const m = $(".msg", el);
    if (!m) continue;
    const inp = $("[aria-invalid]", el);
    if (inp) {
      inp.removeAttribute("aria-invalid");
      const rest = (inp.getAttribute("aria-describedby") || "").split(" ").filter((x) => x && x !== m.id).join(" ");
      if (rest) inp.setAttribute("aria-describedby", rest); else inp.removeAttribute("aria-describedby");
    }
    m.remove();
  }
}

// Feldfehler (422) an die Felder schreiben. true = es waren Feldfehler.
function showFieldErrors(form, r) {
  if (r.status !== 422 || !r.body?.fields) return false;
  let shown = 0;
  const msgs = Object.fromEntries(Object.entries(r.body.fields).map(([k, m]) => [k, refText(r.body.field_refs?.[k], m)]));
  for (const [k, msg] of Object.entries(msgs)) {
    const el = form.querySelector(`.field[data-k="${k}"]`);
    if (!el) continue;
    el.classList.add("bad");
    el.hidden = false; // auch wenn der Schalter aus ist: der Fehler muss sichtbar sein
    const mid = `fe-${k.replace(/[^a-z0-9_-]/gi, "_")}`;
    el.insertAdjacentHTML("beforeend", str(html`<div class="msg" id="${mid}">${msg}</div>`));
    const inp = $("input, select, textarea", el);
    if (inp) {
      inp.setAttribute("aria-invalid", "true");
      inp.setAttribute("aria-describedby", `${inp.getAttribute("aria-describedby") || ""} ${mid}`.trim());
    }
    for (let d = el.closest("details"); d; d = d.parentElement.closest("details")) d.open = true;
    shown++;
  }
  toast(shown ? t("set.check_fields") : Object.entries(msgs).map(([k, m]) => `${k}: ${m}`).join(" · "), "bad", 7000);
  return true;
}

// --- Kategorien (Einstellungen → Einsortieren) ---

const CAT_MAIN = ["name", "target", "any", "uploader", "no_extract"]; // immer sichtbar
const CAT_GROUPS = { rules: ["also", "not", "ext", "xrel", "learned"], naming: ["rename_dir", "rename_file", "nfo"], queue: ["priority", "start_paused"] };
const CAT_FIELDS = [...CAT_MAIN, ...Object.values(CAT_GROUPS).flat()];
const CAT_BOOL = new Set(["no_extract", "start_paused", "nfo"]);
const CAT_LINE = new Set(["name", "target", "rename_dir", "rename_file"]); // einzeilige Felder
const CAT_PRIO = ["", "high", "low"];
const newCategory = () => Object.fromEntries(CAT_FIELDS.map((k) => [k, CAT_BOOL.has(k) ? false : ""]));
const hasRule = (c) => [c.any, c.also, c.uploader, c.ext, c.xrel, c.learned].some((v) => (v || "").trim());

// Karten zum Aufklappen, Reihenfolge = Priorität. Gespeichert wird mit dem Formular darüber.
function categoryEditor(box, form, panel, sec) {
  const list = structuredClone(state.settings.sort?.categories || []);
  const open = new Set(); // aufgeklappte Karten
  const groups = new WeakMap(); // Karte → { Gruppe: offen }; ohne Eintrag ist eine Gruppe mit Inhalt offen
  const groupOpen = (c, g) => groups.get(c)?.[g] ?? CAT_GROUPS[g].some((k) => (typeof c[k] === "string" ? c[k].trim() : c[k]));
  const sum = (c) => [c.target, hasRule(c) ? "" : t("cat.manual"), c.rename_dir || c.rename_file ? t("cat.s.naming") : "", c.priority ? t(`cat.s.${c.priority}`) : "",
    c.no_extract ? t("cat.s.no_extract") : "", c.start_paused ? t("cat.s.start_paused") : "", c.nfo ? t("cat.s.nfo") : ""].filter(Boolean).join(" · ");
  const ctl = (c, k, id) => {
    if (CAT_BOOL.has(k)) return html`<label class="switch"><input type="checkbox" id="${id}" data-c="${k}" ${c[k] ? "checked" : ""}><span></span></label>`;
    if (k === "priority") return html`<select id="${id}" data-c="${k}">${CAT_PRIO.map((p) => html`<option value="${p}" ${p === (c[k] || "") ? "selected" : ""}>${t(`cat.f.priority.${p || "normal"}`)}</option>`)}</select>`;
    if (CAT_LINE.has(k)) return html`<input id="${id}" data-c="${k}" value="${c[k] || ""}" spellcheck="false" class="${k === "name" ? "" : "mono"}">`;
    return html`<textarea id="${id}" data-c="${k}" spellcheck="false" rows="3">${c[k] || ""}</textarea>`;
  };
  const btn = (act, ic, title, cls = "icon") => html`<button type="button" class="${cls}" data-cat="${act}" title="${title}" aria-label="${title}">${icon(ic)}</button>`;
  const row = (c, i, k) => html`<div class="field" data-k="sort.categories.${i}.${k}">
    ${fieldLabel(`c-${i}-${k}`, t(`cat.f.${k}`), has(`cat.f.${k}.help`) ? t(`cat.f.${k}.help`) : "")}
    <div class="ctl">${ctl(c, k, `c-${i}-${k}`)}</div></div>`;
  const group = (c, i, g) => html`<details class="adv" data-g="${g}" ${groupOpen(c, g) ? "open" : ""}><summary>${icon("chevron")}${t(`cat.g.${g}`)}</summary>
    ${CAT_GROUPS[g].map((k) => row(c, i, k))}</details>`;
  const card = (c, i) => html`<details class="cat" data-i="${i}" ${open.has(c) ? "open" : ""}>
    <summary>${icon("chevron")}<b class="cn">${c.name}</b><span class="cs">${sum(c)}</span><span class="grow"></span>
      ${i > 0 ? btn("up", "up", t("common.up")) : ""}${i < list.length - 1 ? btn("down", "down", t("common.down")) : ""}
      ${btn("del", "trash", t("common.remove"), "icon danger")}</summary>
    <div class="cat-body">${CAT_MAIN.map((k) => row(c, i, k))}${Object.keys(CAT_GROUPS).map((g) => group(c, i, g))}</div></details>`;
  const render = () => {
    mount(box, html`<h2>${t("cat.title")}</h2><p class="hint">${t("cat.text")}</p>
    <div class="cats">${list.map(card)}</div>
    <div class="actions"><button type="button" data-cat="new">${icon("plus")} ${t("cat.new")}</button>
      <button type="button" data-cat="preview">${icon("eye")} ${t("cat.preview")}</button></div>
    <div id="cat-pv"></div>`);
    describe(box);
  };

  const preview = async () => {
    const out = $("#cat-pv", box);
    clearFieldErrors(form);
    const draft = { ...state.settings.sort, ...readSection(sec, form), categories: list };
    const r = await api("POST", "/categories/preview", draft, { allowError: true }).catch((err) => (fail(err), null));
    if (!r || showFieldErrors(form, r)) return;
    if (r.status >= 400) return fail(new ApiError(r.status, r.body));
    const rows = r.body || [];
    mount(out, rows.length ? html`<p class="hint">${t("cat.preview_text")}</p><div class="pv-wrap"><table class="pv">
      <thead><tr><th>${t("cat.col_name")}</th><th>${t("cat.col_old")}</th><th>${t("cat.col_new")}</th><th>${t("cat.col_target")}</th></tr></thead>
      <tbody>${rows.map((x) => html`<tr class="${x.old !== x.new ? "chg" : ""}">
        <td class="mono nm" title="${x.name}">${x.name}</td><td>${x.old || "–"}</td>
        <td>${x.new || html`<i>${t("cat.none")}</i>`}${x.by === "xrel" ? html` <small>${t("cat.by_xrel")}</small>` : x.by === "tmdb" ? html` <small>${t("cat.by_tmdb")}</small>` : x.by === "learned" ? html` <small>${t("cat.by_learned")}</small>` : ""}${x.review ? html` <span class="chip review">${t("status.review")}</span>` : ""}</td>
        <td class="mono">${x.target}</td></tr>`)}</tbody></table></div>` : html`<p class="hint">${t("cat.preview_empty")}</p>`);
  };

  box.addEventListener("toggle", (e) => {
    const d = e.target;
    const c = list[+d.closest("details.cat")?.dataset.i];
    if (!c) return;
    if (d.dataset.g) groups.set(c, { ...groups.get(c), [d.dataset.g]: d.open });
    else d.open ? open.add(c) : open.delete(c);
  }, true);
  box.addEventListener("input", (e) => {
    const el = e.target.closest("[data-c]");
    if (!el) return;
    const d = el.closest("details.cat");
    const c = list[+d.dataset.i];
    c[el.dataset.c] = el.type === "checkbox" ? el.checked : el.value;
    $(".cn", d).textContent = c.name;
    $(".cs", d).textContent = sum(c);
  });
  box.onclick = async (e) => {
    const b = e.target.closest("button[data-cat]");
    if (!b) return;
    e.preventDefault(); // Knöpfe in <summary> sollen die Karte nicht auf- oder zuklappen
    const i = +(b.closest("details.cat")?.dataset.i ?? -1);
    switch (b.dataset.cat) {
      case "preview": return preview();
      case "up": case "down": {
        const k = i + (b.dataset.cat === "up" ? -1 : 1);
        [list[i], list[k]] = [list[k], list[i]];
        break;
      }
      case "del": {
        const r = await ask({ title: t("cat.delete_q"), text: list[i].name, ok: t("common.remove"), danger: true });
        if (!r.ok) return;
        list.splice(i, 1);
        break;
      }
      case "new": {
        let n = 1;
        while (list.some((c) => c.name === t("cat.new_name", { n }))) n++;
        const c = newCategory();
        c.name = t("cat.new_name", { n });
        list.push(c);
        open.add(c);
        break;
      }
    }
    $("#sb", panel).hidden = false;
    render();
  };
  render();
  return { list };
}

// Passwort ändern (unter den Feldern von Einstellungen → Sicherheit), mit eigenem Formular.
function passwordPanel(panel) {
  mount(panel, html`<h3>${t("acc.title")}</h3><p class="hint">${th("acc.as", { user: html`<b>${state.user}</b>` })}</p>
    <form id="pw" class="stack">
      <div class="field">${fieldLabel("acc-old", t("acc.old"))}<div class="ctl"><input id="acc-old" name="old" type="password" autocomplete="current-password" required></div></div>
      <div class="field">${fieldLabel("acc-nw", t("acc.new"), t("acc.min"))}<div class="ctl"><input id="acc-nw" name="nw" type="password" minlength="8" autocomplete="new-password" required aria-describedby="acc-nw-h"></div></div>
      <div class="field">${fieldLabel("acc-nw2", t("acc.repeat"))}<div class="ctl"><input id="acc-nw2" name="nw2" type="password" autocomplete="new-password" required></div></div>
      <div class="actions"><button class="primary" type="submit">${icon("lock")} ${t("acc.submit")}</button></div>
    </form>`);
  const f = $("#pw", panel);
  f.onsubmit = async (e) => {
    e.preventDefault();
    if (f.nw.value !== f.nw2.value) return toast(t("acc.mismatch"), "bad");
    try {
      await api("POST", "/auth/password", { old: f.old.value, new: f.nw.value });
      toast(t("acc.changed"));
      f.reset();
    } catch (err) { fail(err); }
  };
}

// Arbeitsordner (unter den Feldern von Einstellungen → Ordner): was darin liegt, wozu es gehört und was weg darf.
// Aufgeräumt wird nur Verwaistes und Abgebrochenes; laufende, wartende, fehlgeschlagene und „Zu prüfen“ bleiben liegen.
async function workPanel(box, rep) {
  try {
    rep = rep || await api("GET", "/system/work");
  } catch (e) {
    return mount(box, html`<h3>${t("wd.title")}</h3><p class="hint">${e.message || t("wd.unreadable")}</p>`);
  }
  const list = rep.entries || [];
  mount(box, html`<h3>${t("wd.title")}</h3>
    <p class="hint">${t("wd.text")}</p>
    <p class="hint mono">${rep.path || ""}</p>
    <div class="toolbar"><span class="grow">${list.length
      ? t("wd.summary", { n: list.length, size: bytes(rep.bytes), removable: rep.removable, rsize: bytes(rep.removable_bytes) })
      : t("wd.empty")}</span>
      <button type="button" id="wd-r">${icon("retry")} ${t("wd.recheck")}</button>
      <button type="button" id="wd-c" ${rep.removable ? "" : "disabled"}>${icon("trash")} ${t("wd.clean", { n: rep.removable })}</button></div>
    ${list.length ? html`<div class="wd-list">${list.map((e) => html`<div class="wd-row">
      <span class="chip ${e.state}">${t(`wd.state.${e.state}`)}</span>
      <span class="wd-name" title="${e.name}">${e.job_name || e.name}</span>
      <span class="wd-meta">${bytes(e.bytes)} · ${dateTime(e.modified)}</span>
      ${e.removable ? html`<button type="button" data-wd="${e.name}" title="${t("common.remove")}" aria-label="${t("common.remove")}">${icon("trash")}</button>` : ""}</div>`)}</div>` : ""}
    <p class="hint">${rep.clean_days > 0 ? t("wd.auto", { n: rep.clean_days }) : t("wd.auto_off")}</p>`);
  const run = async (names, title) => {
    const r = await ask({ title, text: t("wd.clean_text"), ok: t("common.remove"), danger: true });
    if (!r.ok) return;
    try {
      const out = await api("POST", "/system/work/clean", { names });
      toast(t("wd.cleaned", { n: out.removed, size: bytes(out.freed) }));
      workPanel(box, out.report);
    } catch (e) { fail(e); }
  };
  $("#wd-r", box).onclick = () => workPanel(box).catch(fail);
  $("#wd-c", box).onclick = () => run([], t("wd.clean_q", { n: rep.removable, size: bytes(rep.removable_bytes) }));
  for (const b of $$("[data-wd]", box)) b.onclick = () => run([b.dataset.wd], t("wd.one_q"));
}

// Protokolldatei (unter den Feldern von Einstellungen → Wartung): letzte Zeilen, Aktualisieren,
// Herunterladen. Zugangsdaten aus SFDL-Dateien sind darin schon geschwärzt.
function logPanel(panel, lines = 300) {
  mount(panel, html`<h3>${t("log.file")}</h3>
    <p class="hint">${t("log.text")}</p>
    <div class="toolbar"><select id="lg-n">${[100, 300, 1000, 5000].map((n) => html`<option value="${n}" ${n === lines ? "selected" : ""}>${t("log.lines", { n })}</option>`)}</select>
      <label class="lg-dbg"><span class="switch"><input type="checkbox" id="lg-dbg"><span></span></span> ${t("common.details")}</label>
      <div class="grow"></div>
      <button type="button" id="lg-r">${icon("retry")} ${t("common.refresh")}</button>
      <a class="btn" href="/api/v1/system/log?download=1" download="sfdockl.log">${icon("download")} ${t("common.download")}</a></div>
    <div class="log big" id="lg"><div class="empty">${t("common.loading")}</div></div>
    <p class="hint mono" id="lg-p"></p>`);
  const box = $("#lg", panel);
  let all = [];
  const show = () => {
    const dbg = $("#lg-dbg", panel).checked;
    const list = all.filter((l) => dbg || !l.includes("level=DEBUG"));
    mount(box, list.length ? html`${list.map((l) => html`<div class="${l.includes("level=ERROR") ? "error" : l.includes("level=WARN") ? "warn" : ""}"><span>${l}</span></div>`)}` : html`<div class="empty">${t("log.empty")}</div>`);
    box.scrollTop = box.scrollHeight;
  };
  const load = async () => {
    try {
      const r = await api("GET", `/system/log?lines=${$("#lg-n", panel).value}`);
      all = r.lines || [];
      $("#lg-p", panel).textContent = r.path || "";
      show();
    } catch (e) {
      mount(box, html`<div class="empty">${e.message || t("log.unreadable")}</div>`);
    }
  };
  $("#lg-n", panel).onchange = load;
  $("#lg-dbg", panel).onchange = show;
  $("#lg-r", panel).onclick = load;
  load();
}

// --- Farbschema ---

function applyUnits(u) {
  setUnits(u);
  try { localStorage.setItem("sfdockl-units", u || "decimal"); } catch { /* egal */ }
}

// syncThemeColor: Farbe der Browserleiste (theme-color) passend zum Hintergrund des gewählten Themas.
function syncThemeColor() {
  const bg = getComputedStyle(document.body).backgroundColor;
  document.querySelector('meta[name="theme-color"]')?.setAttribute("content", bg);
}
matchMedia("(prefers-color-scheme: dark)").addEventListener("change", syncThemeColor);
try { applyTheme(localStorage.getItem("sfdockl-theme")); } catch { /* egal */ } // vor der Anmeldung: zuletzt gewähltes Thema

function applyTheme(theme) {
  const root = document.documentElement;
  if (theme === "dark" || theme === "light") root.dataset.theme = theme;
  else delete root.dataset.theme;
  try { localStorage.setItem("sfdockl-theme", theme || "auto"); } catch { /* egal */ }
  syncThemeColor();
}

async function loadTheme() {
  try { applyTheme(localStorage.getItem("sfdockl-theme")); setUnits(localStorage.getItem("sfdockl-units")); } catch { /* egal */ }
  try {
    state.settings = await api("GET", "/settings");
    applyTheme(state.settings.general?.theme);
    applyUnits(state.settings.general?.units);
    askNotify();
    if (usePref(state.settings.general?.language)) location.reload();
  } catch { /* API-Key-Sitzungen dürfen das nicht – egal */ }
}

// --- Passwörter ---

async function viewPasswords(main) {
  let reveal = false;
  mount(main, html`<div class="toolbar"><h2>${t("set.passwords")}</h2><div class="grow"></div>
      <button id="p-reveal">${icon("eye")} ${t("pw.show")}</button>
      <button id="p-import">${icon("upload")} ${t("pw.import")}</button></div>
    <p class="hint">${t("pw.hint")}</p>
    <form id="p-add" class="row glass"><input name="value" placeholder="${t("pw.new_ph")}" required autocomplete="off">
      <input name="note" placeholder="${t("pw.note_ph")}"><button class="primary" type="submit">${icon("plus")} ${t("common.add")}</button></form>
    <div class="list" id="pl"></div>`);
  const load = async () => {
    let list;
    try { list = await api("GET", `/passwords${reveal ? "?reveal=1" : ""}`); } catch (e) { return fail(e); }
    const box = $("#pl");
    if (!box) return;
    if (!list.length) return mount(box, html`<div class="empty glass">${icon("lock")}<b>${t("pw.empty")}</b>${t("pw.empty_text")}</div>`);
    mount(box, html`${list.map((p, i) => html`<div class="row glass" data-id="${p.id}">
      <div class="grow"><div class="title mono">${p.value}</div>
        <div class="sub">${p.note || "–"} · ${p.hits ? t("pw.hits", { n: p.hits, date: dateTime(p.last_used) }) : t("pw.never")}</div></div>
      ${i > 0 ? html`<button class="icon" data-act="up" title="${t("common.up")}" aria-label="${t("common.up")}">${icon("up")}</button>` : ""}
      ${i < list.length - 1 ? html`<button class="icon" data-act="down" title="${t("common.down")}" aria-label="${t("common.down")}">${icon("down")}</button>` : ""}
      <button class="icon danger" data-act="del" title="${t("common.delete")}" aria-label="${t("common.delete")}">${icon("trash")}</button>
    </div>`)}`);
    box.onclick = async (e) => {
      const b = e.target.closest("button[data-act]");
      if (!b) return;
      const id = +b.closest(".row").dataset.id;
      try {
        if (b.dataset.act === "del") {
          if (!(await ask({ title: t("pw.delete_q"), ok: t("common.delete"), danger: true })).ok) return;
          await api("DELETE", `/passwords/${id}`);
        } else {
          const ids = list.map((p) => p.id);
          const i = ids.indexOf(id), k = i + (b.dataset.act === "up" ? -1 : 1);
          [ids[i], ids[k]] = [ids[k], ids[i]];
          await api("PUT", "/passwords/order", { ids });
        }
        load();
      } catch (err) { fail(err); }
    };
  };
  $("#p-reveal").onclick = (e) => {
    reveal = !reveal;
    e.currentTarget.innerHTML = str(html`${icon("eye")} ${t(reveal ? "pw.hide" : "pw.show")}`);
    load();
  };
  $("#p-add").onsubmit = async (e) => {
    e.preventDefault();
    const f = e.target;
    try {
      await api("POST", "/passwords", { value: f.value.value, note: f.note.value });
      f.reset();
      toast(t("pw.added"));
      load();
    } catch (err) { fail(err); }
  };
  $("#p-import").onclick = () => {
    const m = document.createElement("div");
    m.className = "modal";
    m.innerHTML = str(html`<form class="card glass wide" role="dialog" aria-modal="true" aria-labelledby="pw-imp-title"><h1 id="pw-imp-title">${icon("upload")} ${t("pw.import")}</h1>
      <p>${t("pw.import_text")}</p>
      <textarea name="t" required></textarea>
      <div class="actions"><button type="button" data-v="0">${t("common.cancel")}</button><button class="primary" type="submit">${t("pw.apply")}</button></div></form>`);
    document.body.append(m);
    const f = $("form", m);
    f.t.focus();
    const close = () => { release(); m.remove(); };
    const release = trapModal(m, close);
    m.addEventListener("click", (e) => { if (e.target === m || e.target.closest("[data-v='0']")) close(); });
    f.onsubmit = async (e) => {
      e.preventDefault();
      try {
        const r = await api("POST", "/passwords/import", f.t.value);
        toast(t("pw.imported", { n: r.imported }));
        close();
        load();
      } catch (err) { fail(err); }
    };
  };
  load();
}

// --- API-Keys (Einstellungen → API-Keys, darunter die API-Doku) ---

function keysPanel(panel) {
  mount(panel, html`<h2>${t("set.keys")}</h2>
    <p>${t("key.hint")}</p>
    <form id="k-add" class="row glass"><input name="name" placeholder="${t("key.name_ph")}" required maxlength="64">
      <select name="scope"><option value="upload">${t("key.upload")}</option><option value="control">${t("key.control")}</option></select>
      <button class="primary" type="submit">${icon("plus")} ${t("key.create")}</button></form>
    <div id="k-new"></div>
    <div class="list" id="kl"></div>
    <details class="apidoc" id="k-doc"><summary>${icon("chevron")}<b>${t("key.doc")}</b></summary><div class="md" id="k-md"></div></details>`);
  $("#k-doc", panel).addEventListener("toggle", async (e) => {
    const box = $("#k-md", panel);
    if (!e.target.open || box.firstChild) return;
    try {
      const r = await fetch(`docs/api.${lang}.md`);
      if (!r.ok) throw new Error(r.statusText);
      mount(box, html`${raw(markdown(await r.text()))}`);
    } catch { mount(box, html`<p class="hint">${t("key.doc_missing")}</p>`); }
  });
  const load = async () => {
    let list;
    try { list = await api("GET", "/apikeys"); } catch (e) { return fail(e); }
    const box = $("#kl");
    if (!box) return;
    if (!list.length) return mount(box, html`<div class="empty glass">${icon("key")}<b>${t("key.empty")}</b>${t("key.empty_text")}</div>`);
    mount(box, html`${list.map((k) => html`<div class="row glass" data-id="${k.id}">
      <div class="grow"><div class="title">${k.name}</div>
        <div class="sub"><span class="mono">${k.prefix}…</span> · ${t(k.scope === "control" ? "key.control" : "key.upload")} · ${t("key.created", { date: dateTime(k.created) })} · ${isZero(k.last_used) ? t("key.never") : t("key.last", { date: dateTime(k.last_used) })}</div></div>
      <button class="icon danger" data-act="del" title="${t("common.delete")}" aria-label="${t("common.delete")}">${icon("trash")}</button></div>`)}`);
    box.onclick = async (e) => {
      const b = e.target.closest("button[data-act]");
      if (!b) return;
      const id = +b.closest(".row").dataset.id;
      if (!(await ask({ title: t("key.delete_q"), text: t("key.delete_text"), ok: t("common.delete"), danger: true })).ok) return;
      try { await api("DELETE", `/apikeys/${id}`); load(); } catch (err) { fail(err); }
    };
  };
  $("#k-add").onsubmit = async (e) => {
    e.preventDefault();
    const f = e.target;
    try {
      const r = await api("POST", "/apikeys", { name: f.name.value.trim(), scope: f.scope.value });
      f.reset();
      mount($("#k-new"), html`<div class="glass newkey"><b>${t("key.new")}</b>
        <div class="keybox"><input readonly value="${r.key}" id="k-val"><button id="k-copy">${icon("copy")} ${t("common.copy")}</button></div></div>`);
      $("#k-copy").onclick = async () => {
        const v = $("#k-val");
        try { await navigator.clipboard.writeText(v.value); } catch { v.select(); document.execCommand?.("copy"); }
        toast(t("common.copied"));
      };
      load();
    } catch (err) { fail(err); }
  };
  load();
}

// --- Über ---

// thirdParty liest aus der Kopie von THIRD_PARTY.md (static/about/) die Bibliotheken (erste Tabelle, Spalten
// Modul und Lizenz ohne Zusatz in Klammern) und den Lizenztext von SFDL.NET (Code-Block unter „Lizenztext SFDL.NET“).
function thirdParty(src) {
  const lines = src.replace(/\r/g, "").split("\n");
  const cells = (row) => row.trim().replace(/^\||\|$/g, "").split("|").map((c) => c.trim());
  const libs = [];
  const start = lines.findIndex((l) => l.startsWith("| Modul"));
  for (let i = start + 2; start >= 0 && i < lines.length && lines[i].startsWith("|"); i++) {
    const [mod, , lic = ""] = cells(lines[i]);
    libs.push({ mod, lic: lic.replace(/\s*\(.*$/, "") });
  }
  const h = lines.findIndex((l) => l.startsWith("## Lizenztext SFDL.NET"));
  const a = h < 0 ? -1 : lines.indexOf("```text", h);
  const b = a < 0 ? -1 : lines.indexOf("```", a + 1);
  return { libs, sfdlnet: b > a ? lines.slice(a + 1, b).join("\n") : "" };
}

async function aboutPanel(panel) {
  const get = async (p) => { try { const r = await fetch(p); return r.ok ? await r.text() : ""; } catch { return ""; } };
  const [own, third] = await Promise.all([get("about/license.txt"), get("about/third_party.md")]);
  const tp = thirdParty(third);
  const link = (url, txt) => html`<a href="${url}" target="_blank" rel="noopener noreferrer">${txt}</a>`;
  const cc = link("https://creativecommons.org/licenses/by/4.0/", "CC BY 4.0");
  const more = (label, body) => html`<details class="about-more"><summary>${icon("chevron")}${label}</summary>${body}</details>`;
  const libs = tp.libs.length
    ? html`<p class="hint">${t("about.libs_text")}</p><table class="about-libs"><tbody>${tp.libs.map((l) => html`<tr><td>${l.mod.split(/,\s*/).map((m) => html`<div>${m}</div>`)}</td><td>${l.lic}</td></tr>`)}</tbody></table>`
    : html`<p class="hint">${t("about.missing")}</p>`;
  // Kurze Info: Kopf, Dienste, Danksagung; Lizenztexte und Bibliotheken nur aufklappbar.
  mount(panel, html`<h2>${t("set.about")}</h2>
    <div class="about">
      <div class="about-head"><img src="logo/sfdockl-icon.svg" alt="" width="40" height="40">
        <div><b>SFDockL ${state.version}</b><span>${t("about.tag")}</span><span>${t("about.license")}</span></div></div>
      <h3 class="about-h">${t("about.services")}<span>${t("about.services_text")}</span></h3>
      <dl class="about-list">
        <dt><img class="about-tmdb" src="about/tmdb.svg" alt="TMDB" height="10"></dt>
        <dd>${t("about.tmdb")} ${link("https://www.themoviedb.org", "themoviedb.org")}<details class="legal"><summary>${t("about.legal")}</summary><small>This product uses the TMDB API but is not endorsed or certified by TMDB.</small></details></dd>
        <dt>xREL</dt><dd>${t("about.xrel")} ${link("https://www.xrel.to", "xrel.to")}</dd>
        <dt>srrDB</dt><dd>${t("about.srrdb")} ${link("https://www.srrdb.com", "srrdb.com")}</dd>
        <dt>Plex</dt><dd>${t("about.plex")}</dd>
      </dl>
      <h3 class="about-h">${t("about.thanks")}</h3>
      <dl class="about-list">
        <dt>SFDL.NET</dt><dd>${t("about.sfdlnet")} · ${link("https://github.com/n0ix/SFDL.NET", "GitHub")}</dd>
        <dt>Solar Icons</dt><dd>${t("about.solar")} ${cc}</dd>
        <dt>Twemoji</dt><dd>${t("about.twemoji")} ${cc}</dd>
      </dl>
      <div class="about-links">
        ${own ? more(t("about.license_text"), html`<pre>${own}</pre>`) : ""}
        ${tp.sfdlnet ? more(t("about.sfdlnet_text"), html`<pre>${tp.sfdlnet}</pre>`) : ""}
        ${more(t("about.libs"), libs)}
      </div>
    </div>`);
}

boot();
