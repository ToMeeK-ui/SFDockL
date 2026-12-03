// SPDX-License-Identifier: MIT
// Watchlist: Serien bei xREL beobachten und sehen, welche Folgen noch fehlen.
// Suchen und Hinzufügen oben, darunter je Serie eine Karte mit großer Zahl „fehlen“.

import { html, raw, icon, $, mount, api, toast, fail, ask, debounce, hhmm, isZero, copyText } from "./lib.js";
import { t, locale } from "./i18n.js";

const RES = [0, 720, 1080, 2160];
const LANGS = ["", "german", "english"];

// Zustand bleibt beim Wechsel der Reiter erhalten (nicht beim Neuladen der Seite).
const wl = { q: "", results: [], open: new Set(), data: null, timer: 0, res: 1080, lang: "german" };

const resText = (r) => (r ? (r >= 2160 ? "2160p" : `${r}p`) : t("wl.res_all"));
const langText = (l) => (l ? t(`wl.lang_${l}`) : t("wl.lang_all"));
const two = (n) => String(n).padStart(2, "0");
const ep = (s, e) => (e ? `S${two(s)}E${two(e)}` : `S${two(s)}`);
const day = (unix) => new Date(unix * 1000).toLocaleDateString(locale, { dateStyle: "medium" });
const xlink = (href, text) => (href ? html`<a href="${href}" target="_blank" rel="noopener noreferrer">${text}</a>` : text);

const resSel = (cur, k) => html`<select ${raw(`data-k="${k}"`)} title="${t("wl.res_all")}">${RES.map((r) => html`<option value="${r}" ${r === cur ? "selected" : ""}>${resText(r)}</option>`)}</select>`;
const langSel = (cur, k) => html`<select ${raw(`data-k="${k}"`)} title="${t("wl.lang_all")}">${LANGS.map((l) => html`<option value="${l}" ${l === cur ? "selected" : ""}>${langText(l)}</option>`)}</select>`;

export function viewWatchlist(main) {
  mount(main, html`<div class="toolbar"><h2>${t("nav.watchlist")}</h2><div class="grow"></div>
      <span class="hint" id="wl-last"></span>
      <button id="wl-refresh">${icon("retry")} ${t("wl.refresh")}</button></div>
    <div class="glass wl-search"><input id="wl-q" type="search" class="search" placeholder="${t("wl.search_ph")}" value="${wl.q}" autocomplete="off">
      ${resSel(wl.res, "new-res")}${langSel(wl.lang, "new-lang")}</div>
    <div class="list" id="wl-results"></div>
    <div id="wl-note"></div>
    <div class="wl-shows" id="wl-shows"><div class="empty">${t("common.loading")}</div></div>`);
  const q = $("#wl-q");
  q.oninput = debounce(() => { wl.q = q.value.trim(); search(); }, 400);
  $("#wl-refresh").onclick = refresh;
  main.onclick = onClick;
  main.onchange = onChange;
  drawResults();
  load();
}

// --- Suche ---

async function search() {
  if (wl.q.length < 2) { wl.results = []; return drawResults(); }
  const q = wl.q;
  try {
    const list = await api("GET", `/watchlist/search?q=${encodeURIComponent(q)}`);
    if (q !== wl.q) return; // inzwischen weitergetippt
    wl.results = list;
  } catch (e) { fail(e); wl.results = []; }
  drawResults();
}

function drawResults() {
  const box = $("#wl-results");
  if (!box) return;
  if (!wl.q || wl.q.length < 2) return mount(box, html``);
  if (!wl.results.length) return mount(box, html`<div class="hint wl-none">${t("wl.search_none")}</div>`);
  const have = new Set((wl.data?.shows || []).map((s) => s.ext_id));
  mount(box, html`${wl.results.slice(0, 8).map((r, i) => html`<div class="row glass wl-hit" data-i="${i}">
    <div class="grow"><div class="title">${r.title}</div>
      <div class="sub">${[r.alt && r.alt !== r.title ? r.alt : "", r.genre].filter(Boolean).join(" · ")}</div></div>
    ${have.has(r.id) ? html`<span class="chip done">${icon("check")}${t("nav.watchlist")}</span>`
      : html`<button class="primary" data-act="add">${icon("plus")} ${t("wl.add")}</button>`}
  </div>`)}`);
}

async function add(row) {
  const r = wl.results[+row.dataset.i];
  if (!r) return;
  try {
    const sh = await api("POST", "/watchlist", { ext_id: r.id, title: r.title, link: r.link || "", imdb: r.imdb || "", res: wl.res, lang: wl.lang });
    toast(t("wl.added", { title: r.title }));
    wl.open.add(sh.id);
    wl.q = "";
    wl.results = [];
    const q = $("#wl-q");
    if (q) q.value = "";
    drawResults();
    await load();
    poll();
  } catch (e) { fail(e); }
}

// --- Liste ---

async function load() {
  try { wl.data = await api("GET", "/watchlist"); } catch (e) { return fail(e); }
  draw();
  if (wl.data.busy || wl.data.shows.some((s) => !s.synced && !s.error)) poll();
}

// poll lädt nach, solange xREL gefragt wird (neu hinzugefügt oder „Jetzt prüfen“).
function poll() {
  clearTimeout(wl.timer);
  wl.timer = setTimeout(() => { if ($("#wl-shows")) load(); }, 3000);
}

async function refresh() {
  try {
    await api("POST", "/watchlist/refresh");
    toast(t("wl.refresh_started"));
    if (wl.data) wl.data.busy = true;
    draw();
    poll();
  } catch (e) { fail(e); }
}

function draw() {
  const d = wl.data;
  const box = $("#wl-shows");
  if (!box || !d) return;
  $("#wl-last").textContent = d.busy ? t("wl.busy") : isZero(d.last_run) ? "" : t("wl.last", { time: hhmm(d.last_run) });
  $("#wl-refresh").disabled = !!d.busy || !d.enabled || !d.shows.length;
  const err = d.error ? t(`wl.err.${["limit", "timeout"].includes(d.error) ? d.error : "other"}`) : "";
  mount($("#wl-note"), html`${!d.enabled ? html`<p class="hint warn">${t("wl.disabled")}</p>` : err ? html`<p class="hint warn">${err}</p>` : ""}`);
  if (!d.shows.length) {
    return mount(box, html`<div class="empty glass">${icon("tv")}<b>${t("wl.empty")}</b>${t("wl.empty_text")}</div>`);
  }
  // Serien mit fehlenden Folgen zuerst, dann nach Titel.
  const shows = [...d.shows].sort((a, b) => (b.missing > 0) - (a.missing > 0) || a.title.localeCompare(b.title));
  mount(box, html`${shows.map(card)}`);
  drawResults(); // „schon auf der Watchlist“ in den Treffern
}

function card(s) {
  const open = wl.open.has(s.id);
  const pending = !s.synced && !s.error;
  const big = pending ? html`<b class="wl-big muted">…</b><span>${t("wl.pending")}</span>`
    : s.missing ? html`<b class="wl-big warn">${s.missing}</b><span>${t(s.missing === 1 ? "wl.missing_one" : "wl.missing")}</span>`
    : s.total ? html`<b class="wl-big ok">${icon("check")}</b><span>${t("wl.complete")}</span>`
    : html`<b class="wl-big muted">–</b><span>${t("wl.no_releases")}</span>`;
  const sub = [resText(s.res), langText(s.lang), s.total ? t("wl.have", { have: s.have, total: s.total }) : ""].filter(Boolean).join(" · ");
  return html`<article class="glass wl-card${open ? " open" : ""}" data-id="${s.id}">
    <div class="wl-head">
      <button class="icon tog" data-act="toggle" aria-expanded="${open}" title="${s.title}">${icon("chevron")}</button>
      <div class="grow"><button type="button" class="wl-title" data-act="toggle">${s.title}</button>
        <div class="sub">${sub}${s.in_plex ? html` · <span class="plex have">${t("wl.in_plex")}</span>` : ""}</div></div>
      <div class="stat wl-count">${big}</div>
    </div>
    ${s.total ? html`<div class="bar wl-bar"><i data-p="${(s.have / s.total) * 100}"></i></div>` : ""}
    ${open ? details(s) : ""}
  </article>`;
}

function details(s) {
  return html`<div class="wl-body">
    ${s.seasons.map((se) => html`<section class="wl-season">
      <h4>${t("wl.season", { n: se.season })} <small>${se.have}/${se.total}</small></h4>
      <div class="wl-eps">${se.episodes.map((e) => html`<span class="wl-ep ${e.state}" title="${ep(se.season, e.episode)} · ${t(`wl.state.${e.state}`)}">${two(e.episode)}</span>`)}</div>
      <div class="wl-rels">
        ${se.packs?.length ? group(t("wl.pack"), se.packs) : ""}
        ${se.episodes.filter((e) => e.state === "missing").map((e) => group(ep(se.season, e.episode), e.releases))}
      </div>
    </section>`)}
    <div class="wl-foot">
      ${resSel(s.res, "res")}${langSel(s.lang, "lang")}
      <div class="grow"></div>
      ${s.link ? html`<a class="btn" href="${s.link}" target="_blank" rel="noopener noreferrer">${t("wl.on_xrel")}</a>` : ""}
      <button class="danger" data-act="remove">${icon("trash")} ${t("wl.remove")}</button>
    </div>
  </div>`;
}

// group: neuestes Release in einer Zeile, weitere zum Aufklappen.
function group(label, list) {
  return html`${rel(list[0], label)}${list.length > 1 ? html`<details class="wl-more"><summary>${t("wl.more", { n: list.length - 1 })}</summary>
    ${list.slice(1).map((r) => rel(r, ""))}</details>` : ""}`;
}

function rel(r, label) {
  const tags = [r.res ? `${r.res}p` : "", r.lang ? t(`wl.lang_${r.lang}`) : "", r.p2p ? "P2P" : "", r.time > 0 ? day(r.time) : ""].filter(Boolean).join(" · ");
  return html`<div class="wl-rel">
    <span class="wl-what">${label}</span>
    <span class="grow mono" title="${r.dirname}">${xlink(r.link, r.dirname)}</span>
    <small>${tags}</small>
    <button class="icon" data-act="copy" data-name="${r.dirname}" title="${t("wl.copy")}" aria-label="${t("wl.copy")}">${icon("copy")}</button>
  </div>`;
}

// --- Klicks ---

async function onClick(e) {
  const b = e.target.closest("[data-act]");
  if (!b) return;
  const act = b.dataset.act;
  if (act === "add") return add(b.closest(".wl-hit"));
  if (act === "copy") {
    if (await copyText(b.dataset.name)) toast(t("wl.copied"));
    else toast(t("wl.copy_failed"), "bad");
    return;
  }
  const c = b.closest(".wl-card");
  if (!c) return;
  const id = +c.dataset.id;
  if (act === "toggle") {
    if (wl.open.has(id)) wl.open.delete(id); else wl.open.add(id);
    return draw();
  }
  if (act === "remove") {
    const s = wl.data?.shows.find((x) => x.id === id);
    const r = await ask({ title: t("wl.remove_q"), text: s?.title || "", ok: t("common.remove"), danger: true });
    if (!r.ok) return;
    try { await api("DELETE", `/watchlist/${id}`); wl.open.delete(id); load(); } catch (err) { fail(err); }
  }
}

async function onChange(e) {
  const nf = e.target.closest(".wl-search select[data-k]");
  if (nf) {
    if (nf.dataset.k === "new-res") wl.res = +nf.value; else wl.lang = nf.value;
    return;
  }
  const sel = e.target.closest(".wl-card select[data-k]");
  if (!sel) return;
  const c = sel.closest(".wl-card");
  try {
    await api("PATCH", `/watchlist/${c.dataset.id}`, { res: +$('select[data-k="res"]', c).value, lang: $('select[data-k="lang"]', c).value });
    toast(t("common.saved"));
    load();
  } catch (err) { fail(err); }
}

