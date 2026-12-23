// SPDX-License-Identifier: MIT
// Player für Samples und fertige Videos. Kann der Browser die Datei, bekommt er sie direkt. Sonst wandelt
// der Server den Ton um und sendet einen laufenden Strom; Springen heißt dann: Strom an neuer Stelle beginnen.

import { html, str, icon, $, api, trapModal } from "./lib.js";
import { t, locale } from "./i18n.js";

const lists = new Map(); // Job → zuletzt gelesene Videos, damit die Knöpfe beim Neuzeichnen nicht springen
let volume = 1;

/** clock: 3725 → 1:02:05 */
function clock(s) {
  s = Math.max(0, Math.floor(s || 0));
  const p = (n) => String(n).padStart(2, "0");
  const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60;
  return h ? `${h}:${p(m)}:${p(s % 60)}` : `${m}:${p(s % 60)}`;
}

function buttons(slot, videos) {
  const sample = videos.find((v) => v.sample), film = videos.find((v) => !v.sample);
  slot.hidden = !videos.length;
  slot.innerHTML = str(html`
    ${sample ? html`<button type="button" id="play-sample" data-video="${sample.id}">${icon("play")} ${t("play.sample")}</button>` : ""}
    ${film ? html`<button type="button" id="play-film" data-video="${film.id}">${icon("play")} ${t("play.film")}</button>` : ""}`);
}

/** playSlot füllt den Platz im Detailfenster mit „Sample ansehen“ und „Film ansehen“. Ein neuer Aufruf für
 *  denselben Job fragt nur nach, wenn inzwischen Dateien fertig wurden oder sich der Status geändert hat. */
export async function playSlot(slot, j) {
  if (!slot) return;
  // Solange geladen wird und noch ein Knopf fehlt, alle vier Sekunden nachsehen: Auch halbe Dateien zählen.
  const known = lists.get(j.id) || [];
  const wait = j.status === "running" && !(known.some((v) => v.sample) && known.some((v) => !v.sample));
  const state = `${j.status}/${j.files_done}/${j.target}/${!!j.moving}/${wait ? Math.floor(Date.now() / 4000) : ""}`;
  if (slot.dataset.state === state) return;
  slot.dataset.state = state;
  if (lists.has(j.id)) buttons(slot, lists.get(j.id));
  slot.onclick = (e) => {
    const b = e.target.closest("button[data-video]");
    if (b) openPlayer(j.id, lists.get(j.id), +b.dataset.video);
  };
  let videos = [];
  try { videos = (await api("GET", `/jobs/${j.id}/play`)).videos; } catch { /* dann ohne Knöpfe */ }
  if (slot.dataset.state !== state) return;
  const ids = (l) => (l || []).map((v) => v.id).join();
  const same = ids(lists.get(j.id)) === ids(videos) && slot.childElementCount;
  lists.set(j.id, videos);
  if (!same) buttons(slot, videos);
}

const lang = (code) => {
  try { return code && code !== "und" ? new Intl.DisplayNames([locale], { type: "language" }).of(code) : ""; } catch { return code; }
};
const channels = (n) => ({ 1: "Mono", 2: "Stereo", 6: "5.1", 8: "7.1" })[n] || "";
const trackName = (a, i) => [lang(a.lang) || t("play.track", { n: i + 1 }), a.title, `${a.codec.toUpperCase()} ${channels(a.channels)}`.trim()].filter(Boolean).join(" · ");

/** choose: wie spielt dieser Browser das Video? {direct} oder {error}. */
function choose(v, info, audio, noDirect) {
  // Safari (und jeder Browser auf iPhone/iPad) nimmt keinen laufenden MP4-Strom an.
  if (navigator.vendor.startsWith("Apple")) return { error: t("play.safari") };
  const can = (mime, ...codecs) => codecs.every(Boolean) && v.canPlayType(`${mime}; codecs="${codecs.join(",")}"`) !== "";
  if (!info.convert) return info.mime && !noDirect ? { direct: true } : { error: t("play.no_tool") };
  if (!info.video) return { error: t("err.play_failed") };
  const a = info.audio.find((x) => x.index === audio);
  const first = !a || a === info.audio[0]; // eine andere Tonspur kann der Browser nicht wählen
  if (!noDirect && first && info.mime && can(info.mime, info.video.codecs, ...(a ? [a.codecs] : []))) return { direct: true };
  if (can("video/mp4", info.video.codecs, ...(a ? ["mp4a.40.2"] : []))) return { direct: false };
  return { error: t("play.codec", { codec: ({ h264: "H.264", hevc: "H.265 (HEVC)", av1: "AV1" })[info.video.codec] || info.video.codec.toUpperCase() }) };
}

export function openPlayer(job, videos, id) {
  const m = document.createElement("div");
  m.className = "modal player";
  m.innerHTML = str(html`<div class="card glass" role="dialog" aria-modal="true" aria-labelledby="pl-name">
    <div class="pl-head"><h1 id="pl-name"></h1><button type="button" class="icon" data-pl="close" title="${t("common.close")}" aria-label="${t("common.close")}">${icon("x")}</button></div>
    <div class="pl-box">
      <video playsinline></video>
      <p class="pl-msg" role="status"></p>
      <div class="pl-bar">
        <input type="range" class="pl-seek" min="0" max="0" step="1" value="0" aria-label="${t("play.seek")}">
        <div class="pl-have" hidden></div>
        <button type="button" class="icon" data-pl="play"></button>
        <span class="pl-time"></span><div class="grow"></div>
        <button type="button" class="icon" data-pl="mute"></button>
        <input type="range" class="pl-vol" min="0" max="1" step="0.05" value="${volume}" aria-label="${t("play.volume")}">
        <button type="button" class="icon" data-pl="full" title="${t("play.full")}" aria-label="${t("play.full")}">${icon("full")}</button>
      </div>
    </div>
    <div class="pl-more">
      <label class="pl-file"><span>${t("play.file")}</span><select>${videos.map((v) => html`<option value="${v.id}" ${v.id === id ? "selected" : ""}>${v.name}</option>`)}</select></label>
      <label class="pl-audio"><span>${t("play.audio")}</span><select></select></label>
    </div></div>`);
  document.body.append(m);
  const v = $("video", m), box = $(".pl-box", m), msg = $(".pl-msg", m), bar = $(".pl-seek", m), have = $(".pl-have", m), vol = $(".pl-vol", m);
  const file = $(".pl-file select", m), aud = $(".pl-audio select", m);
  $(".pl-file", m).hidden = videos.length < 2;

  let info = null, base = "", mode = null, audio = -1;
  let off = 0;        // Beginn des laufenden Stroms im Film
  let run = 0;        // zählt jeden Start, Antworten zu einem älteren werden verworfen
  let want = true;    // soll spielen (nicht angehalten)
  let failedAt = -1;  // Stelle des letzten Abbruchs, gegen endloses Neustarten
  let drag = false, timer = 0, dead = false;
  let heard = false;  // Ton geprüft (nur ohne ffmpeg)
  let poll = 0;       // fragt nach, wie viel geladen ist
  const cur = () => videos.find((x) => x.id === +file.value);
  const live = () => { const c = cur(); return (c.live ||= c.rar || c.have < c.size); }; // lädt noch oder zieht noch um
  const part = () => { const c = cur(); return c.size > c.have ? c.have / c.size : 1; };

  const total = () => info?.duration || (Number.isFinite(v.duration) ? v.duration : 0);
  const at = () => off + v.currentTime;
  const say = (text, busy = false) => { msg.textContent = text; msg.classList.toggle("busy", busy); msg.hidden = !text && !busy; };
  const btn = (act, ic, title) => {
    const b = $(`[data-pl="${act}"]`, m);
    if (b.dataset.ic === ic) return;
    b.dataset.ic = ic;
    b.innerHTML = str(icon(ic));
    b.title = title;
    b.setAttribute("aria-label", title);
  };
  const paint = () => {
    const d = total(), pos = drag ? +bar.value : Math.min(at(), d || Infinity);
    bar.max = Math.max(1, Math.floor(d));
    bar.disabled = !d || !mode;
    if (!drag) bar.value = pos;
    bar.setAttribute("aria-valuetext", clock(pos));
    have.hidden = part() === 1;
    have.style.setProperty("--have", `${part() * 100}%`);
    have.title = t("play.loaded", { n: Math.floor(part() * 100) });
    $(".pl-time", m).textContent = `${clock(pos)} / ${d ? clock(d) : "–"}`;
    btn("play", want ? "pause" : "play", want ? t("play.pause") : t("play.play"));
    btn("mute", v.muted || !v.volume ? "mute" : "sound", v.muted ? t("play.unmute") : t("play.mute"));
  };
  const stop = () => { v.pause(); v.removeAttribute("src"); v.load(); };
  const go = () => {
    if (want) v.play().catch((e) => { if (e.name === "NotAllowedError") { want = false; say(""); paint(); } });
    paint();
  };

  /** refresh holt den Ladestand. Nach dem Entpacken und Verschieben liegt das Video woanders. */
  async function refresh() {
    const c = cur();
    if (!live()) return;
    let list;
    try { list = (await api("GET", `/jobs/${job}/play`)).videos; } catch { return; }
    const films = list.filter((x) => !x.sample);
    const now = list.find((x) => x.id === c.id) || list.find((x) => x.name === c.name) || (films.length === 1 && !c.sample ? films[0] : null);
    if (!now || dead || c !== cur()) return;
    const o = file.selectedOptions[0];
    Object.assign(c, now);
    o.value = c.id;
    base = `/api/v1${path()}`;
    paint();
  }
  const watch = () => {
    clearInterval(poll);
    if (live()) poll = setInterval(refresh, 10000);
  };

  /** wait: Der geladene Teil ist zu Ende. Sobald mehr da ist, geht es an der Stelle s weiter. */
  async function wait(s) {
    const n = ++run, had = cur().have;
    stop();
    off = s;
    failedAt = -1;
    say(t("play.waiting"));
    paint();
    while (n === run && !dead) {
      await new Promise((r) => setTimeout(r, 4000));
      if (n !== run || dead) return;
      if (!want) continue;
      await refresh();
      if (n === run && !dead && cur().have > had) return start(s);
    }
  }

  /** start beginnt an der Stelle s (Sekunden im Film). */
  async function start(s) {
    const n = ++run;
    stop();
    say("", true);
    if (live()) {
      off = s;
      await refresh();
      if (n !== run || dead) return;
      if (part() < 1 && total() && s > total() * part()) return wait(s);
    }
    if (mode.direct) {
      off = 0;
      v.src = `${base}/file`;
      v.currentTime = s;
      return go();
    }
    off = s; // bis die Antwort da ist, zeigt die Leiste die gewünschte Stelle
    paint();
    try {
      const from = s > 0 ? (await api("GET", `${path()}/seek?t=${s.toFixed(3)}`)).start : 0;
      if (n !== run || dead) return;
      // Ohne das Sprungverzeichnis am Ende der Datei (AVI) geht es erst weiter, wenn alles da ist.
      if (part() < 1 && s - from > 60) return void wait(s);
      off = from;
      v.src = `${base}/stream?t=${from}${audio >= 0 ? `&audio=${audio}` : ""}`;
      go();
    } catch (e) { if (n === run) { want = false; say(e.message); paint(); } }
  }

  const path = () => `/jobs/${job}/play/${file.value}`;

  function begin(s, noDirect = false) {
    mode = choose(v, info, audio, noDirect);
    if (mode.error) { ++run; stop(); say(mode.error); mode = null; want = false; return paint(); }
    start(s);
  }

  async function load() {
    const n = ++run;
    stop();
    info = null; mode = null; off = 0; failedAt = -1; want = true; heard = false;
    base = `/api/v1${path()}`;
    $("#pl-name", m).textContent = cur().name;
    watch();
    $(".pl-audio", m).hidden = true;
    say("", true);
    paint();
    try {
      const d = await api("GET", path());
      if (n !== run || dead) return;
      info = d;
    } catch (e) { if (n === run) { want = false; say(e.message); paint(); } return; }
    audio = info.audio[0]?.index ?? -1;
    aud.innerHTML = str(html`${info.audio.map((a, i) => html`<option value="${a.index}">${trackName(a, i)}</option>`)}`);
    $(".pl-audio", m).hidden = info.audio.length < 2 || !info.convert;
    begin(0);
  }

  const seek = (s) => {
    if (!mode) return;
    s = Math.max(0, Math.min(s, Math.max(0, total() - 1)));
    failedAt = -1;
    if (mode.direct) { v.currentTime = s; return paint(); }
    // Mehrere Sprünge kurz hintereinander (Pfeiltasten, Ziehen) starten nur einen Strom.
    ++run;
    stop();
    off = s;
    say("", true);
    paint();
    clearTimeout(timer);
    timer = setTimeout(() => start(s), 250);
  };
  const toggle = () => {
    if (!mode) return;
    want = !want;
    if (!want) v.pause();
    else if (v.ended) return seek(0);
    else go();
    paint();
  };
  const full = () => (document.fullscreenElement ? document.exitFullscreen() : box.requestFullscreen?.())?.catch(() => {});
  const mute = () => { v.muted = !v.muted; paint(); };

  // Ohne ffmpeg kennt niemand die Tonspur: Kommt nach zwei Sekunden kein Ton an, den Grund kurz zeigen.
  const silent = () => {
    if (heard || !mode?.direct || info.convert || v.currentTime < 2) return;
    heard = true;
    if (v.webkitAudioDecodedByteCount !== 0 && v.mozHasAudio !== false) return;
    say(t("play.no_sound"));
    setTimeout(() => { if (msg.textContent === t("play.no_sound")) say(""); }, 8000);
  };

  v.volume = volume;
  v.addEventListener("timeupdate", silent);
  v.ontimeupdate = v.ondurationchange = v.onvolumechange = paint;
  v.onwaiting = () => { if (want) say("", true); };
  v.onplaying = v.onseeked = v.onloadeddata = () => { if (mode) say(""); };
  // Der Server beendet einen Strom, der lange angehalten war. Dann an der Stelle neu beginnen, aber nur
  // einmal je Stelle.
  const again = (s) => {
    if (Math.abs(s - failedAt) <= 1) return false;
    failedAt = s;
    start(s);
    return true;
  };
  v.onended = () => {
    // Chrome meldet auch einen abgebrochenen Strom als Ende.
    if (mode && !mode.direct && total() - at() > 5) {
      if (part() < 1) return void wait(at());
      if (again(at())) return;
    }
    want = false;
    paint();
  };
  v.onerror = () => {
    if (!mode || !v.getAttribute("src")) return;
    const s = at();
    if (mode.direct) {
      if (info.convert) return begin(s, true); // doch nicht abspielbar: umwandeln
      mode = null; want = false; say(t("play.no_tool")); return paint();
    }
    if (part() < 1 && s > 0 && total() - s > 5) return void wait(s);
    if (again(s)) return;
    want = false;
    say(t("err.play_failed"));
    paint();
    // Der Grund steht nur in der Antwort des Servers, nicht im <video>.
    api("GET", `${path()}/seek?t=0`).catch((e) => say(e.message));
  };
  v.onclick = toggle;
  bar.oninput = () => { drag = true; paint(); };
  bar.onchange = () => { drag = false; seek(+bar.value); };
  vol.oninput = () => { v.muted = false; v.volume = volume = +vol.value; };
  file.onchange = load;
  aud.onchange = () => { audio = +aud.value; const s = at(); if (info) begin(s); };

  const close = () => {
    if (dead) return;
    dead = true;
    ++run;
    clearTimeout(timer);
    clearInterval(poll);
    mode = null;
    stop(); // beendet auch den Strom auf dem Server
    if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
    window.removeEventListener("hashchange", close);
    release();
    m.remove();
  };
  const release = trapModal(m, close);
  window.addEventListener("hashchange", close);
  m.onclick = (e) => {
    if (e.target === m) return close();
    ({ close, play: toggle, mute, full })[e.target.closest("[data-pl]")?.dataset.pl]?.();
  };
  m.onkeydown = (e) => {
    if (e.ctrlKey || e.altKey || e.metaKey || e.target.matches("select, input")) return;
    if (e.key === " " && e.target.closest("button")) return;
    const act = { " ": toggle, k: toggle, m: mute, f: full, ArrowLeft: () => seek(at() - 10), ArrowRight: () => seek(at() + 10) }[e.key];
    if (act) { e.preventDefault(); act(); }
  };
  $('[data-pl="play"]', m).focus();
  load();
}
