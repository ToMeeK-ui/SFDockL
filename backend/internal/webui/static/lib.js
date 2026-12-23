// SPDX-License-Identifier: MIT
// Kleine Hilfen: sicheres HTML, Formatierung, API-Aufrufe, Meldungen, Rückfragen.

import { t, has, locale } from "./i18n.js";

const RAW = Symbol("raw");

/** raw markiert vertrauenswürdiges HTML, das nicht maskiert wird. */
export const raw = (s) => ({ [RAW]: String(s) });

export function esc(v) {
  return String(v ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
}

function part(v) {
  if (v == null || v === false) return "";
  if (Array.isArray(v)) return v.map(part).join("");
  if (typeof v === "object" && RAW in v) return v[RAW];
  return esc(v);
}

/** html`…` baut HTML; alle eingesetzten Werte werden maskiert, außer raw(…) und verschachteltes html. */
export function html(strings, ...vals) {
  let out = strings[0];
  vals.forEach((v, i) => { out += part(v) + strings[i + 1]; });
  return raw(out);
}

/** th setzt vars in den Text zu key ein; der Text wird maskiert, die Werte wie bei html`…`. */
export function th(key, vars = {}) {
  return raw(t(key).split(/(\{\w+\})/).map((p) => {
    const m = /^\{(\w+)\}$/.exec(p);
    return m && m[1] in vars ? part(vars[m[1]]) : esc(p);
  }).join(""));
}

export const str = (h) => h[RAW];
export const icon = (name) => raw(`<svg><use href="#i-${name}"/></svg>`);

export function $(sel, root = document) { return root.querySelector(sel); }
export function $$(sel, root = document) { return [...root.querySelectorAll(sel)]; }

export function mount(el, h) {
  el.innerHTML = str(h);
  bars(el);
}

/** setBar setzt einen Balken (das <i> darin) auf pct Prozent und macht den Rahmen für Screenreader zum Fortschrittsbalken. */
export function setBar(i, pct) {
  const p = Math.max(0, Math.min(100, Number.isFinite(pct) ? pct : 0));
  i.style.width = p + "%";
  const bar = i.parentElement;
  if (!bar) return;
  if (bar.getAttribute("role") !== "progressbar") {
    bar.setAttribute("role", "progressbar");
    bar.setAttribute("aria-valuemin", "0");
    bar.setAttribute("aria-valuemax", "100");
    bar.setAttribute("aria-label", t("job.progress"));
  }
  bar.setAttribute("aria-valuenow", String(Math.round(p)));
}

/** bars setzt die Breite der Fortschrittsbalken (kein style-Attribut wegen CSP). */
export function bars(root) {
  for (const i of root.querySelectorAll("[data-p]")) setBar(i, +i.dataset.p);
  for (const i of root.querySelectorAll("[data-h]")) i.style.height = Math.max(0, Math.min(100, +i.dataset.h)) + "%";
}

// --- Formatierung (in der Sprache der Oberfläche) ---

const nf1 = new Intl.NumberFormat(locale, { maximumFractionDigits: 1, minimumFractionDigits: 1 });
const nf0 = new Intl.NumberFormat(locale, { maximumFractionDigits: 0 });

// Größen dezimal (MB) oder binär (MiB), Einstellung general.units.
let binary = false;
export const setUnits = (u) => { binary = u === "binary"; };

export function bytes(n) {
  n = +n || 0;
  const step = binary ? 1024 : 1000;
  if (n < step) return nf0.format(n) + " B";
  const u = binary ? ["KiB", "MiB", "GiB", "TiB"] : ["KB", "MB", "GB", "TB"];
  let i = -1;
  do { n /= step; i++; } while (n >= step && i < u.length - 1);
  return (n < 100 ? nf1.format(n) : nf0.format(n)) + " " + u[i];
}

export const speed = (n) => bytes(n) + "/s";

export function duration(s) {
  s = Math.round(+s || 0);
  if (s <= 0) return "–";
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), sec = s % 60;
  if (h > 0) return `${h} h ${m} min`;
  if (m > 0) return `${m} min ${sec < 10 ? "0" : ""}${sec} s`;
  return `${sec} s`;
}

const zero = (t) => !t || t.startsWith("0001-");
const dtf = new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" });
const tf = new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit", second: "2-digit" });
export const dateTime = (t) => (zero(t) ? "–" : dtf.format(new Date(t)));
export const time = (t) => (zero(t) ? "" : tf.format(new Date(t)));
export const hhmm = (t) => (zero(t) ? "" : new Date(t).toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit" }));
export const isZero = zero;

// --- Meldungen aus dem Backend ---

// Werte mit diesen Namen sind Größe, Dauer in Sekunden, Datum (gleich wie im Go-Paket i18n).
const SIZE = new Set(["size", "need", "reserve", "free", "loaded", "speed"]), DUR = new Set(["pause", "took"]), DATE = new Set(["date"]);
const df = new Intl.DateTimeFormat(locale, { dateStyle: "medium" });
const nf = new Intl.NumberFormat(locale, { maximumFractionDigits: 1 });

function refVal(k, v) {
  if (v && typeof v === "object" && v.key) return refText(v, "");
  if (SIZE.has(k)) return bytes(v);
  if (DUR.has(k)) return duration(v);
  if (DATE.has(k)) return zero(v) ? "–" : df.format(new Date(v));
  return typeof v === "number" ? nf.format(v) : v;
}

/** refText übersetzt eine Meldung {key, args} aus dem Backend; ohne bekannten Schlüssel kommt fallback. */
export function refText(r, fallback = "") {
  if (!r?.key || !has(r.key)) return fallback ?? "";
  const vars = {};
  for (const [k, v] of Object.entries(r.args || {})) vars[k] = refVal(k, v);
  return t(r.key, vars);
}

// --- API ---

export const session = { csrf: "", onAuthLost: () => {} };

export class ApiError extends Error {
  constructor(status, body) {
    super((body?.code && refText({ key: `err.${body.code}`, args: body.args })) || body?.error || t("common.error", { status }));
    this.status = status;
    this.body = body || {};
  }
}

export async function api(method, path, body, opts = {}) {
  const headers = {};
  let data = body;
  if (body !== undefined && !(body instanceof FormData) && typeof body !== "string") {
    headers["Content-Type"] = "application/json";
    data = JSON.stringify(body);
  } else if (typeof body === "string") {
    headers["Content-Type"] = opts.type || "text/plain";
  }
  if (session.csrf) headers["X-CSRF-Token"] = session.csrf;
  const res = await fetch("/api/v1" + path, { method, headers, body: data, credentials: "same-origin" });
  let out = null;
  const ct = res.headers.get("Content-Type") || "";
  if (ct.includes("application/json")) out = await res.json().catch(() => null);
  if (res.status === 401 && !opts.noAuthRedirect) session.onAuthLost();
  if (!res.ok && !opts.allowError) throw new ApiError(res.status, out);
  return opts.allowError ? { status: res.status, body: out } : out;
}

// --- Meldungen ---

export function toast(msg, kind = "ok", ms = 4200) {
  const box = document.getElementById("toasts");
  const el = document.createElement("div");
  el.className = `toast glass ${kind}`;
  el.innerHTML = str(html`${icon(kind === "bad" ? "alert" : kind === "warn" ? "alert" : "check")}<div>${msg}</div>`);
  box.append(el);
  setTimeout(() => el.remove(), ms);
}

export function fail(e) {
  toast(e?.message || String(e), "bad", 6000);
}

/** trapModal: hält Tab im Fenster, Esc schließt nur dieses Fenster (nicht das Detailfenster dahinter) und der Fokus
 *  geht beim Schließen zurück. Gibt die Aufräum-Funktion zurück, die beim Schließen aufzurufen ist. */
export function trapModal(m, close) {
  const opener = document.activeElement;
  const items = () => [...m.querySelectorAll('button:not([disabled]), input:not([disabled]), select, textarea, a[href], [tabindex]:not([tabindex="-1"])')].filter((el) => el.offsetParent !== null);
  const key = (e) => {
    if (!m.isConnected) return;
    if (e.key === "Escape") { e.preventDefault(); e.stopImmediatePropagation(); close(); return; }
    if (e.key !== "Tab") return;
    const l = items();
    if (!l.length) return;
    const first = l[0], last = l[l.length - 1], at = document.activeElement;
    if (!m.contains(at)) { e.preventDefault(); first.focus(); }
    else if (e.shiftKey && at === first) { e.preventDefault(); last.focus(); }
    else if (!e.shiftKey && at === last) { e.preventDefault(); first.focus(); }
  };
  document.addEventListener("keydown", key, true);
  return () => { document.removeEventListener("keydown", key, true); if (opener?.isConnected) opener.focus(); };
}

/** ask zeigt eine Rückfrage. Optional mit Kontrollkästchen; Ergebnis {ok, checked}.
 *  cancel ist der Text des Knopfs, der nichts tut. Bei danger liegt der Fokus darauf. */
export function ask({ title, text = "", ok = t("common.ok"), cancel = t("common.back"), danger = false, check = "" }) {
  return new Promise((resolve) => {
    const m = document.createElement("div");
    m.className = "modal";
    m.innerHTML = str(html`<div class="card glass" role="dialog" aria-modal="true" aria-labelledby="ask-title">
      <h1 id="ask-title">${title}</h1>${text ? html`<p>${text}</p>` : ""}
      ${check ? html`<label class="row"><input type="checkbox" id="ask-check"> ${check}</label>` : ""}
      <div class="actions"><button data-v="0">${cancel}</button><button data-v="1" class="${danger ? "danger" : "primary"}">${ok}</button></div>
    </div>`);
    const checked = () => !!m.querySelector("#ask-check")?.checked;
    const done = (v) => { const c = checked(); release(); m.remove(); resolve({ ok: v, checked: c }); };
    const release = trapModal(m, () => done(false));
    m.addEventListener("click", (e) => {
      if (e.target === m) return done(false);
      const b = e.target.closest("button[data-v]");
      if (b) done(b.dataset.v === "1");
    });
    document.body.append(m);
    m.querySelector(danger ? 'button[data-v="0"]' : "button.primary")?.focus();
  });
}

/** pickMenu: Auswahlfelder (selector) öffnen statt der Browser-Liste eine eigene Liste im Glas-Stil.
 *  Das <select> bleibt die Quelle: Auswahl setzt value und löst „change“ aus. Auf Touch-Geräten bleibt
 *  die Liste des Systems (dort passt sie besser). Bedienung: Pfeile, Enter/Leertaste, Esc, Tab. */
export function pickMenu(selector) {
  let menu = null, sel = null, active = -1;
  const items = () => (menu ? [...menu.children] : []);
  const mark = (i) => {
    active = Math.max(0, Math.min(i, items().length - 1));
    items().forEach((el, n) => el.classList.toggle("on", n === active));
    items()[active]?.scrollIntoView({ block: "nearest" });
  };
  const close = (refocus) => {
    if (!menu) return;
    menu.remove();
    menu = null;
    if (refocus && sel?.isConnected) sel.focus();
    sel?.removeAttribute("aria-expanded");
    sel = null;
  };
  const choose = (i) => {
    const s = sel, o = s?.options[i];
    close(true);
    if (!o || !s.isConnected || o.disabled || s.selectedIndex === i) return;
    s.selectedIndex = i;
    s.dispatchEvent(new Event("change", { bubbles: true }));
  };
  const open = (s) => {
    close(false);
    sel = s;
    menu = document.createElement("div");
    menu.className = "pick";
    menu.setAttribute("role", "listbox");
    menu.innerHTML = [...s.options].map((o, i) => `<div role="option" data-i="${i}" class="${o.value ? "" : "none"}${i === s.selectedIndex ? " sel" : ""}" aria-selected="${i === s.selectedIndex}">${esc(o.text)}</div>`).join("");
    document.body.append(menu);
    const r = s.getBoundingClientRect(), h = menu.offsetHeight;
    const below = innerHeight - r.bottom - 8, up = h > below && r.top - 8 > below;
    menu.style.minWidth = `${r.width}px`;
    menu.style.maxHeight = `${Math.max(120, (up ? r.top : innerHeight - r.bottom) - 16)}px`;
    menu.style.left = `${Math.max(8, Math.min(r.left, innerWidth - menu.offsetWidth - 8))}px`;
    menu.style.top = `${up ? Math.max(8, r.top - Math.min(h, menu.offsetHeight) - 4) : r.bottom + 4}px`;
    s.setAttribute("aria-expanded", "true");
    mark(Math.max(0, s.selectedIndex));
    menu.addEventListener("mousedown", (e) => e.preventDefault()); // Fokus bleibt auf dem Feld
    menu.addEventListener("click", (e) => { const it = e.target.closest("[data-i]"); if (it) choose(+it.dataset.i); });
    menu.addEventListener("mousemove", (e) => { const it = e.target.closest("[data-i]"); if (it && +it.dataset.i !== active) mark(+it.dataset.i); });
  };
  const fine = () => matchMedia("(pointer: fine)").matches;
  document.addEventListener("mousedown", (e) => {
    if (menu && !menu.contains(e.target) && e.target !== sel) close(false);
    const s = e.target.closest?.(selector);
    if (!s || e.button !== 0 || !fine() || s.disabled) return;
    e.preventDefault();
    if (menu && sel === s) return close(true);
    s.focus();
    open(s);
  }, true);
  document.addEventListener("keydown", (e) => {
    if (menu) {
      if (e.key === "ArrowDown") mark(active + 1);
      else if (e.key === "ArrowUp") mark(active - 1);
      else if (e.key === "Home") mark(0);
      else if (e.key === "End") mark(items().length - 1);
      else if (e.key === "Enter" || e.key === " ") choose(active);
      else if (e.key === "Escape") close(true);
      else if (e.key === "Tab") return close(false);
      else return;
      e.preventDefault();
      e.stopPropagation();
      return;
    }
    const s = e.target.closest?.(selector);
    if (s && fine() && !s.disabled && (e.key === " " || e.key === "Enter" || (e.key === "ArrowDown" && e.altKey))) {
      e.preventDefault();
      open(s);
    }
  }, true);
  addEventListener("scroll", (e) => { if (menu && !menu.contains(e.target)) close(false); }, true);
  addEventListener("resize", () => close(false));
  addEventListener("hashchange", () => close(false));
}

/** comboField: Textfeld mit Auswahl bekannter Werte (Verhalten: combo). id muss auf der Seite eindeutig sein. */
export const comboField = ({ id, name, label, value = "", placeholder = "", maxlength = 200 }) => html`<div class="combo grow">
  <label for="${id}"><span>${label}</span></label>
  <div class="combo-in"><input id="${id}" name="${name}" value="${value}" maxlength="${maxlength}" placeholder="${placeholder}" autocomplete="off" spellcheck="false"
      role="combobox" aria-autocomplete="list" aria-expanded="false" aria-controls="${id}-list">
    <button type="button" class="icon" id="${id}-btn" tabindex="-1" aria-label="${t("combo.show")}" title="${t("combo.show")}">${icon("chevron")}</button></div>
  <div class="pick" id="${id}-list" role="listbox" aria-label="${label}" hidden></div></div>`;

/** combo belebt ein comboField. load() liefert die Vorschläge (einmal, beim ersten Öffnen).
 *  Tippen filtert, der Pfeil-Knopf und ↓ zeigen alle; Enter übernimmt, Esc schließt nur die Liste.
 *  remove(name) nimmt einen Namen dauerhaft aus der Liste: × am Eintrag oder Entf auf dem gewählten Eintrag.
 *  Eine Auswahl löst „input“ aus. state()/restore() retten die offene Liste über ein Neuzeichnen. */
export function combo(wrap, load, remove) {
  const inp = wrap.querySelector("input"), btn = wrap.querySelector("button"), list = wrap.querySelector(".pick");
  let names = null, shown = [], active = -1, all = false;
  const isOpen = () => !list.hidden;
  const mark = (i) => {
    active = shown.length ? Math.max(-1, Math.min(i, shown.length - 1)) : -1;
    [...list.children].forEach((el, n) => el.classList.toggle("on", n === active));
    if (active < 0) return inp.removeAttribute("aria-activedescendant");
    inp.setAttribute("aria-activedescendant", list.children[active].id);
    list.children[active].scrollIntoView({ block: "nearest" });
  };
  const outside = (e) => { if (!wrap.contains(e.target)) close(); };
  const close = () => {
    list.hidden = true;
    active = -1;
    inp.setAttribute("aria-expanded", "false");
    inp.removeAttribute("aria-activedescendant");
    document.removeEventListener("pointerdown", outside, true);
  };
  const open = async (showAll) => {
    all = showAll;
    if (!names) {
      try { names = await load(); } catch (e) { return fail(e); }
      if (!wrap.isConnected) return;
    }
    const q = inp.value.trim().toLowerCase();
    shown = all || !q ? names : names.filter((n) => n.toLowerCase().includes(q));
    if (!shown.length && !all) return close();
    list.innerHTML = shown.length
      ? shown.map((n, i) => `<div role="option" id="${list.id}-${i}" data-i="${i}" class="${n.toLowerCase() === q ? "sel" : ""}" aria-selected="${n.toLowerCase() === q}"><span>${esc(n)}</span><i class="del" title="${esc(t("combo.remove"))}">${str(icon("x"))}</i></div>`).join("")
      : `<div class="none">${esc(t("combo.none"))}</div>`;
    list.hidden = false;
    inp.setAttribute("aria-expanded", "true");
    document.addEventListener("pointerdown", outside, true);
    mark(-1);
  };
  const choose = (i) => {
    inp.value = shown[i];
    close();
    inp.dispatchEvent(new Event("input", { bubbles: true }));
  };
  const drop = async (i) => {
    const name = shown[i], at = active;
    try { await remove(name); } catch (e) { return fail(e); }
    names = names.filter((n) => n !== name);
    toast(t("combo.removed", { name }));
    if (!wrap.isConnected || !isOpen()) return;
    const y = list.scrollTop;
    await open(all);
    list.scrollTop = y;
    if (at >= 0) mark(at);
  };
  // Eine Auswahl löst selbst „input“ aus (isTrusted = false) und soll die Liste nicht wieder öffnen.
  inp.addEventListener("input", (e) => { if (e.isTrusted) open(false); });
  btn.addEventListener("click", () => {
    if (isOpen()) return close();
    if (matchMedia("(pointer: fine)").matches) inp.focus(); // am Handy keine Tastatur über die Liste legen
    open(true);
  });
  list.addEventListener("mousedown", (e) => e.preventDefault()); // Fokus bleibt auf dem Feld
  list.addEventListener("click", (e) => { const it = e.target.closest("[data-i]"); if (it) (e.target.closest(".del") ? drop : choose)(+it.dataset.i); });
  wrap.addEventListener("focusout", (e) => { if (e.relatedTarget && !wrap.contains(e.relatedTarget)) close(); });
  wrap.addEventListener("keydown", async (e) => {
    if (e.isComposing) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      if (!isOpen()) { await open(true); return mark(e.key === "ArrowDown" ? 0 : shown.length - 1); }
      mark(e.key === "ArrowDown" ? active + 1 : active < 0 ? shown.length - 1 : active - 1);
    } else if (e.key === "Enter" && isOpen() && active >= 0) {
      e.preventDefault();
      choose(active);
    } else if (e.key === "Delete" && isOpen() && active >= 0) {
      e.preventDefault();
      drop(active);
    } else if (e.key === "Escape" && isOpen()) {
      e.preventDefault();
      e.stopPropagation();
      close();
    }
  });
  return {
    close,
    state: () => (isOpen() ? { names, all, active } : null),
    restore: async (s) => { if (!s) return; names = s.names; await open(s.all); mark(s.active); },
  };
}

// copyText legt text in die Zwischenablage. Ohne HTTPS (z. B. http://nas:3002) gibt es
// navigator.clipboard nicht, dann hilft ein unsichtbares Textfeld. false = ging nicht.
export async function copyText(text) {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {}
  const back = document.activeElement;
  const ta = document.createElement("textarea");
  ta.value = text;
  ta.setAttribute("readonly", "");
  ta.style.cssText = "position:fixed;top:0;left:0;opacity:0";
  document.body.append(ta);
  ta.select();
  ta.setSelectionRange(0, text.length);
  let ok = false;
  try { ok = document.execCommand("copy"); } catch {}
  ta.remove();
  back?.focus?.();
  return ok;
}

export function debounce(fn, ms = 250) {
  let t;
  return (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); };
}
