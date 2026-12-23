// SPDX-License-Identifier: MIT
// „SFDL erstellen“: Verbindung wählen oder eingeben, FTP durchsuchen, Pakete zusammenstellen,
// SFDL herunterladen oder direkt in die Warteschlange legen.

import { html, icon, $, $$, mount, bytes, api, toast, fail, ask, refText, combo, comboField } from "./lib.js";
import { MASK } from "./schema.js";
import { t } from "./i18n.js";

const OPTS = {
  tls: ["none", "explicit", "implicit"],
  data_mode: ["AutoPassive", "PASV", "EPSV"],
  encoding: ["Standard", "UTF8", "ASCII", "UTF7"],
  list_method: ["ForceList", "NameList"],
};
const EMPTY = { id: 0, name: "", host: "", port: 21, user: "", pass: "", tls: "none", path: "", data_mode: "AutoPassive", encoding: "Standard", list_method: "ForceList", single: false, threads: 0, info: "" };

// Zustand bleibt beim Wechsel der Reiter erhalten (nicht beim Neuladen der Seite).
const cr = { conns: [], conn: { ...EMPTY }, listing: null, sel: new Map(), pkgs: [], out: null, busy: false };

// parseURL liest ftp://benutzer:passwort@server:port/ordner (ftps:// = implizit, ftpes:// = explizit).
export function parseURL(s) {
  const m = /^(ftps?|ftpes):\/\/(?:([^:@/]*)(?::([^@/]*))?@)?([^:/]+)(?::(\d+))?(\/.*)?$/i.exec(s.trim());
  if (!m) return null;
  const dec = (v) => { try { return decodeURIComponent(v || ""); } catch { return v || ""; } };
  const scheme = m[1].toLowerCase();
  return {
    user: dec(m[2]), pass: dec(m[3]), host: m[4], port: +(m[5] || (scheme === "ftps" ? 990 : 21)), path: dec(m[6]),
    tls: scheme === "ftps" ? "implicit" : scheme === "ftpes" ? "explicit" : "none",
  };
}

export async function viewCreate(main, settings) {
  const def = settings?.create || {};
  cr.out ??= { description: "", uploader: def.uploader || "", encrypt: def.encrypt !== false, password: def.password ? MASK : "", threads: 0, exclude: def.exclude || "" };
  mount(main, html`<div class="toolbar"><h2>${t("cr.title")}</h2></div>
    <p class="hint">${t("cr.hint")}</p>
    <div class="create">
      <div class="cr-col"><section class="glass pad" id="cr-conn"></section><section class="glass pad" id="cr-out"></section></div>
      <div class="cr-col"><section class="glass pad" id="cr-browse"></section><section class="glass pad" id="cr-pkgs"></section></div>
    </div>`);
  try { cr.conns = await api("GET", "/connections"); } catch (e) { fail(e); }
  drawConn();
  drawBrowse();
  drawPkgs();
  drawOut();
}

// --- Verbindung ---

function connBody() {
  const c = cr.conn;
  const body = { ...c };
  delete body.id;
  return { id: c.id, conn: body };
}

function drawConn() {
  const box = $("#cr-conn");
  if (!box) return;
  const c = cr.conn;
  const sel = (k) => html`<select name="${k}">${OPTS[k].map((o) => html`<option value="${o}" ${c[k] === o ? "selected" : ""}>${t(`cr.${k}.${o}`)}</option>`)}</select>`;
  mount(box, html`<h3>${icon("key")} ${t("cr.conn")}</h3>
    <div class="actions start"><select id="cr-pick" aria-label="${t("cr.conn")}"><option value="0">${t("cr.conn_new")}</option>
      ${cr.conns.map((x) => html`<option value="${x.id}" ${x.id === c.id ? "selected" : ""}>${x.name}</option>`)}</select>
      ${c.id ? html`<button type="button" class="icon danger" id="cr-del" title="${t("common.delete")}" aria-label="${t("common.delete")}">${icon("trash")}</button>` : ""}</div>
    <form id="cr-form" class="grid2" autocomplete="off">
      <label class="span2"><span>${t("cr.url")}</span><input id="cr-url" placeholder="${t("cr.url_ph")}"></label>
      <label><span>${t("cr.name")}</span><input name="name" value="${c.name}" maxlength="100"></label>
      <label><span>${t("cr.host")}</span><input name="host" value="${c.host}" required></label>
      <label><span>${t("cr.port")}</span><input name="port" type="number" min="1" max="65535" value="${c.port}"></label>
      <label><span>${t("cr.path")}</span><input name="path" value="${c.path}" placeholder="/"></label>
      <label><span>${t("cr.user")}</span><input name="user" value="${c.user}" placeholder="${t("cr.user_ph")}"></label>
      <label><span>${t("cr.pass")}</span><input name="pass" type="password" value="${c.pass}" autocomplete="new-password"></label>
      <details class="span2 more"><summary>${icon("chevron")} ${t("cr.more")}</summary><div class="grid2">
        <label><span>${t("cr.tls")}</span>${sel("tls")}</label>
        <label><span>${t("cr.data_mode")}</span>${sel("data_mode")}</label>
        <label><span>${t("cr.encoding")}</span>${sel("encoding")}</label>
        <label><span>${t("cr.list_method")}</span>${sel("list_method")}</label>
        <label><span>${t("cr.threads")}</span><input name="threads" type="number" min="0" max="50" value="${c.threads || ""}" placeholder="${t("cr.threads_ph")}"></label>
        <label class="check"><input type="checkbox" name="single" ${c.single ? "checked" : ""}><span>${t("cr.single")}</span></label>
        <label class="span2"><span>${t("cr.info")}</span><input name="info" value="${c.info}" maxlength="1000"></label>
      </div></details>
      <div class="actions span2"><button type="button" id="cr-save">${icon("check")} ${t(c.id ? "cr.save" : "cr.save_new")}</button>
        <button type="submit" class="primary">${icon("play")} ${t("cr.connect")}</button></div>
    </form>`);
  const f = $("#cr-form");
  const read = () => {
    for (const el of f.elements) {
      if (!el.name) continue;
      c[el.name] = el.type === "checkbox" ? el.checked : el.type === "number" ? +el.value || 0 : el.value.trim();
    }
  };
  f.oninput = read;
  $("#cr-url").onchange = (e) => {
    const u = parseURL(e.target.value);
    if (!u) return toast(t("cr.url_bad"), "bad");
    Object.assign(c, u);
    drawConn();
  };
  $("#cr-pick").onchange = (e) => {
    const x = cr.conns.find((k) => k.id === +e.target.value);
    cr.conn = x ? { ...EMPTY, ...x } : { ...EMPTY };
    cr.listing = null;
    cr.sel.clear();
    drawConn();
    drawBrowse();
  };
  const del = $("#cr-del");
  if (del) del.onclick = async () => {
    if (!(await ask({ title: t("cr.delete_q"), text: c.name, ok: t("common.delete"), danger: true })).ok) return;
    try {
      await api("DELETE", `/connections/${c.id}`);
      cr.conns = cr.conns.filter((k) => k.id !== c.id);
      cr.conn = { ...EMPTY };
      drawConn();
    } catch (err) { fail(err); }
  };
  $("#cr-save").onclick = async () => {
    read();
    try {
      const body = connBody().conn;
      const r = await api(c.id ? "PUT" : "POST", c.id ? `/connections/${c.id}` : "/connections", body);
      cr.conns = await api("GET", "/connections");
      cr.conn = { ...EMPTY, ...cr.conns.find((k) => k.id === r.id) };
      toast(t("cr.saved"));
      drawConn();
    } catch (err) { fieldErrors(f, err); }
  };
  f.onsubmit = (e) => {
    e.preventDefault();
    read();
    browse("");
  };
}

// fieldErrors markiert Felder mit Prüffehlern (conn.<feld>), sonst normale Meldung.
function fieldErrors(form, err) {
  const refs = err?.body?.field_refs;
  if (!refs) return fail(err);
  for (const el of $$("[aria-invalid]", form)) el.removeAttribute("aria-invalid");
  const msgs = [];
  for (const [k, r] of Object.entries(refs)) {
    const name = k.replace(/^conn\./, "");
    const el = form.elements[name];
    if (el) el.setAttribute("aria-invalid", "true");
    msgs.push(`${t(`cr.${name}`)}: ${refText(r, "")}`);
  }
  toast(msgs.join(" · "), "bad", 7000);
}

// --- Durchsuchen ---

async function browse(path) {
  if (cr.busy) return;
  cr.busy = true;
  drawBrowse(true);
  try {
    cr.listing = await api("POST", "/create/browse", { ...connBody(), path });
    cr.sel.clear();
  } catch (err) {
    if (err?.body?.field_refs) fieldErrors($("#cr-form"), err);
    else fail(err);
  } finally {
    cr.busy = false;
    drawBrowse();
  }
}

function drawBrowse(loading = false) {
  const box = $("#cr-browse");
  if (!box) return;
  const l = cr.listing;
  if (!l) {
    mount(box, html`<h3>${icon("folder")} ${t("cr.server")}</h3><div class="empty">${loading ? t("common.loading") : t("cr.server_empty")}</div>`);
    return;
  }
  const up = l.path !== "/" ? l.path.replace(/\/[^/]*$/, "") || "/" : "";
  mount(box, html`<h3>${icon("folder")} ${t("cr.server")}</h3>
    <div class="actions start crumbs">
      <button type="button" class="icon" data-go="${up}" ${up ? "" : "disabled"} title="${t("cr.up")}" aria-label="${t("cr.up")}">${icon("up")}</button>
      <button type="button" class="icon" data-go="${l.path}" title="${t("cr.refresh")}" aria-label="${t("cr.refresh")}">${icon("retry")}</button>
      <span class="mono grow path" title="${l.path}">${l.path}</span>${loading ? html`<span class="hint">${t("common.loading")}</span>` : ""}</div>
    <div class="cr-list">${l.items.length ? l.items.map((it) => html`<label class="cr-item">
      <input type="checkbox" data-p="${it.path}" ${cr.sel.has(it.path) ? "checked" : ""}>
      ${icon(it.dir ? "folder" : "file")}
      ${it.dir ? html`<a href="#" class="grow" data-go="${it.path}">${it.name}</a>` : html`<span class="grow">${it.name}</span>`}
      <span class="sub">${it.dir ? "" : bytes(it.size)}</span></label>`) : html`<div class="empty">${t("cr.dir_empty")}</div>`}</div>
    <div class="actions"><span class="hint grow">${t("cr.selected", { n: cr.sel.size })}</span>
      <button type="button" data-add="bulk" ${cr.sel.size ? "" : "disabled"}>${icon("folder")} ${t("cr.add_bulk")}</button>
      <button type="button" data-add="files" ${cr.sel.size ? "" : "disabled"}>${icon("file")} ${t("cr.add_files")}</button></div>`);
  box.onclick = (e) => {
    const go = e.target.closest("[data-go]");
    if (go && !go.disabled) { e.preventDefault(); return browse(go.dataset.go); }
    const add = e.target.closest("[data-add]");
    if (add) addPackage(add.dataset.add === "bulk");
  };
  box.onchange = (e) => {
    const c = e.target.closest("input[data-p]");
    if (!c) return;
    const it = l.items.find((x) => x.path === c.dataset.p);
    if (c.checked) cr.sel.set(it.path, { path: it.path, dir: it.dir, size: it.size });
    else cr.sel.delete(it.path);
    drawBrowse();
  };
}

// addPackage legt die Auswahl als neues Paket an. Bulk geht nur mit Ordnern.
function addPackage(bulk) {
  const items = [...cr.sel.values()];
  if (bulk && items.some((i) => !i.dir)) return toast(t("cr.bulk_only_dirs"), "bad");
  const name = items[0].path.replace(/\/+$/, "").split("/").pop();
  cr.pkgs.push({ name, bulk, items });
  if (!cr.out.description) cr.out.description = name;
  cr.sel.clear();
  drawBrowse();
  drawPkgs();
  drawOut();
}

// --- Pakete ---

function drawPkgs() {
  const box = $("#cr-pkgs");
  if (!box) return;
  mount(box, html`<h3>${icon("list")} ${t("cr.pkgs")}</h3>
    ${cr.pkgs.length ? html`<div class="list">${cr.pkgs.map((p, i) => html`<div class="cr-pkg" data-i="${i}">
      <div class="actions start"><input class="grow" data-name value="${p.name}" aria-label="${t("cr.pkg_name")}" maxlength="200">
        <span class="chip ${p.bulk ? "running" : "done"}">${icon(p.bulk ? "folder" : "file")}${t(p.bulk ? "cr.bulk" : "cr.files")}</span>
        <button type="button" class="icon danger" data-del title="${t("common.remove")}" aria-label="${t("common.remove")}">${icon("trash")}</button></div>
      ${p.items.map((it, k) => html`<div class="cr-item"><span class="mono grow" title="${it.path}">${it.path}${it.dir ? "/" : ""}</span>
        <span class="sub">${it.dir ? "" : bytes(it.size)}</span>
        <button type="button" class="icon" data-rm="${k}" title="${t("common.remove")}" aria-label="${t("common.remove")}">${icon("x")}</button></div>`)}
    </div>`)}</div><p class="hint">${t(cr.pkgs.some((p) => !p.bulk) ? "cr.pkgs_hint_files" : "cr.pkgs_hint")}</p>`
    : html`<div class="empty">${t("cr.pkgs_empty")}</div>`}`);
  box.oninput = (e) => {
    const el = e.target.closest("[data-name]");
    if (el) cr.pkgs[+el.closest("[data-i]").dataset.i].name = el.value;
  };
  box.onclick = (e) => {
    const b = e.target.closest("button");
    if (!b) return;
    const i = +b.closest("[data-i]").dataset.i;
    if (b.hasAttribute("data-del")) cr.pkgs.splice(i, 1);
    else if (b.dataset.rm) {
      cr.pkgs[i].items.splice(+b.dataset.rm, 1);
      if (!cr.pkgs[i].items.length) cr.pkgs.splice(i, 1);
    }
    drawPkgs();
    drawOut();
  };
}

// --- Container und Ausgabe ---

function drawOut() {
  const box = $("#cr-out");
  if (!box) return;
  const o = cr.out;
  const ready = cr.pkgs.length > 0;
  mount(box, html`<h3>${icon("lock")} ${t("cr.out")}</h3>
    <form id="cr-of" class="grid2" autocomplete="off">
      <label class="span2"><span>${t("cr.description")}</span><input name="description" value="${o.description}" maxlength="300"></label>
      ${comboField({ id: "cr-up", name: "uploader", label: t("cr.uploader"), value: o.uploader })}
      <label><span>${t("cr.threads")}</span><input name="threads" type="number" min="0" max="50" value="${o.threads || ""}" placeholder="${t("cr.threads_ph")}"></label>
      <label class="check"><input type="checkbox" name="encrypt" ${o.encrypt ? "checked" : ""}><span>${t("cr.encrypt")}</span></label>
      <label><span>${t("cr.password")}</span><input name="password" type="password" value="${o.password}" placeholder="${t("cr.password_ph")}" autocomplete="new-password" ${o.encrypt ? "" : "disabled"}></label>
      <label class="span2"><span>${t("cr.exclude")}</span><textarea name="exclude" rows="2" placeholder="*.nfo&#10;Sample">${o.exclude}</textarea></label>
      <p class="hint span2">${t("cr.exclude_hint")}</p>
      <div class="actions span2">
        <button type="button" data-go="download" ${ready ? "" : "disabled"}>${icon("download")} ${t("cr.download")}</button>
        <button type="button" class="primary" data-go="queue" ${ready ? "" : "disabled"}>${icon("list")} ${t("cr.queue")}</button></div>
    </form>`);
  const f = $("#cr-of");
  combo($(".combo", f), () => api("GET", "/uploaders"), (n) => api("DELETE", `/uploaders?name=${encodeURIComponent(n)}`));
  f.oninput = () => {
    o.description = f.description.value.trim();
    o.uploader = f.uploader.value.trim();
    o.threads = +f.threads.value || 0;
    o.encrypt = f.encrypt.checked;
    o.password = f.password.value;
    o.exclude = f.exclude.value;
    f.password.disabled = !o.encrypt;
  };
  f.onclick = async (e) => {
    const b = e.target.closest("button[data-go]");
    if (!b || b.disabled) return;
    const queue = b.dataset.go === "queue";
    for (const x of $$("button[data-go]", f)) x.disabled = true;
    try {
      const r = await api("POST", "/create", {
        ...connBody(), queue, description: o.description, uploader: o.uploader, encrypt: o.encrypt,
        password: o.encrypt ? o.password : "", threads: o.threads, exclude: o.exclude,
        packages: cr.pkgs.map((p) => ({ name: p.name, bulk: p.bulk, items: p.items })),
      });
      done(r, queue);
    } catch (err) {
      if (err?.body?.field_refs) fieldErrors($("#cr-form"), err);
      else fail(err);
    } finally {
      for (const x of $$("button[data-go]", f)) x.disabled = !cr.pkgs.length;
    }
  };
}

function done(r, queue) {
  const what = t("cr.made", { files: r.files, folders: r.folders, size: bytes(r.bytes) });
  if (!queue) {
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([r.sfdl], { type: "application/xml" }));
    a.download = r.filename;
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(a.href), 10000);
    return toast(t("cr.downloaded", { file: r.filename, what }));
  }
  const q = r.queued || {};
  if (q.job) toast(t("cr.queued", { file: r.filename, what }));
  else toast(`${r.filename}: ${q.code ? t(`code.${q.code}`, { file: r.filename }) : "?"}`, q.code === "duplicate" ? "warn" : "bad", 8000);
}
