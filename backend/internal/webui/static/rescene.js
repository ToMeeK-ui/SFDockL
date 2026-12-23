// SPDX-License-Identifier: MIT
// Original-RARs wiederherstellen: Knopf, Fortschritt und Ergebnis im Abschnitt „Scene-Prüfung“ der Detailansicht.

import { html, th, str, icon, $, mount, bytes, speed, duration, api, toast, fail, ask, setBar } from "./lib.js";
import { t } from "./i18n.js";

const plans = new Map(); // Job-ID → letzte Antwort, damit beim Neuzeichnen nichts springt

const percent = (r) => (r.total ? Math.min(99.9, Math.floor((r.done / r.total) * 1000) / 10) : 0);

const progress = (r) => html`<span>${t(`rescene.phase_${r.phase}`)}</span>${r.total ? html`<span>${th("rescene.progress", { done: html`<b>${bytes(r.done)}</b>`, total: bytes(r.total) })}</span>` : ""}
  ${r.speed ? html`<span>${speed(r.speed)}</span>` : ""}${r.eta ? html`<span>${t("rescene.eta", { time: duration(r.eta) })}</span>` : ""}`;

function result(h) {
  if (!h) return "";
  if (h.state !== "ok") {
    const text = h.state === "space" && h.need ? t("rescene.space_n", { need: bytes(h.need), free: bytes(h.free) }) : t(`rescene.${h.state}`);
    return html`<p class="hint warn">${t("rescene.not_done", { reason: text })}</p>`;
  }
  return html`<p class="hint">${t("rescene.done", { n: h.parts })}${h.skipped ? ` ${t("rescene.skipped", { n: h.skipped })}` : ""}</p><p class="mono rescene-dir">${h.dir}</p>`;
}

const inner = (j, plan) => {
  const r = j.rescene;
  if (r) {
    return html`<div class="bar mv"><i data-p="${percent(r)}"></i></div><div class="job-meta" id="rescene-meta">${progress(r)}</div>
      <div class="actions"><button type="button" id="rescene-stop">${icon("x")} ${t("rescene.stop")}</button></div>`;
  }
  return html`${result(j.meta?.rescene)}${plan?.possible ? html`<div class="actions"><button type="button" id="rescene-go" title="${t("rescene.go_hint")}">${icon("list")} ${t("rescene.go")}</button></div>` : ""}`;
};

/** resceneSlot: Platz im Abschnitt, bindRescene füllt ihn. */
export const resceneSlot = () => html`<div id="rescene" hidden></div>`;

/** bindRescene füllt den Platz in der Detailansicht el. Ob es etwas wiederherzustellen gibt, sagt der Server. */
export async function bindRescene(el, j) {
  const box = $("#rescene", el);
  if (!box) return;
  const draw = () => {
    const had = document.activeElement?.id;
    mount(box, inner(j, plans.get(j.id)));
    box.hidden = !box.children.length;
    const sec = box.closest("section");
    if (sec.dataset.only) sec.hidden = box.hidden; // Abschnitt gibt es nur für den Knopf
    if (/^rescene-/.test(had || "")) ($(`#${had}`, box) || $("#sheet-nm", el))?.focus({ preventScroll: true });
  };
  box.onclick = (e) => {
    const b = e.target.closest("button");
    if (b?.id === "rescene-go") start(j, b);
    if (b?.id === "rescene-stop") { b.disabled = true; api("DELETE", `/jobs/${j.id}/rescene`).catch(fail); }
  };
  draw();
  if (j.status !== "done" || j.rescene || j.moving) return;
  try {
    const plan = await api("GET", `/jobs/${j.id}/rescene`);
    const old = plans.get(j.id);
    plans.set(j.id, plan);
    if (box.isConnected && !!old?.possible !== plan.possible) draw();
  } catch { /* dann eben ohne Knopf */ }
}

async function start(j, b) {
  const p = plans.get(j.id) || {};
  const r = await ask({ title: t("rescene.ask"), text: t("rescene.ask_text", { file: p.file || "", size: bytes(p.size || 0) }), ok: t("rescene.ask_ok"), check: t("rescene.ask_delete") });
  if (!r.ok) return;
  b.disabled = true;
  try { await api("POST", `/jobs/${j.id}/rescene`, { delete_video: r.checked }); } catch (e) { b.disabled = false; fail(e); }
}

/** updateRescene erneuert nur Balken und Zahlen. false: Der Abschnitt muss neu gezeichnet werden. */
export function updateRescene(el, j) {
  const meta = $("#rescene-meta", el);
  if (!meta || !j.rescene) return false;
  setBar($("#rescene .bar i", el), percent(j.rescene));
  meta.innerHTML = str(progress(j.rescene));
  return true;
}

/** resceneEnded meldet das Ende, auch wenn die Detailansicht zu ist. */
export function resceneEnded(r) {
  plans.delete(r.id);
  const name = html`<b>${r.name}</b>`;
  if (r.ok) toast(th("rescene.toast_ok", { name }), "ok", 6000);
  else if (r.state === "canceled") toast(t("rescene.canceled"));
  else toast(th("rescene.toast_failed", { name, reason: t(`rescene.${r.state}`) }), "bad", 10000);
}
