// SPDX-License-Identifier: MIT
// Beschreibung aller Einstellungen für das Formular. Reihenfolge = Anzeige.
// type: text, path, number, bool, select, textarea, secret
// when: Feld nur zeigen, wenn der Schalter <when> desselben Bereichs an ist.
// adv:  Feld steht zugeklappt unter „Erweitert“ (Fehler klappen es auf).
// section: Bereich in den Einstellungen, wenn der Teil anders heißt (z. B. mqtt und webhook → notify), auch je Feld.
// test: Knopf „Testen“ unter dem Teil (POST /settings/test/<test>), testWhen: nur sichtbar, wenn dieser Schalter an ist.
// testWhen darf auch ein Textfeld sein: dann zählt, ob etwas eingetragen oder gespeichert ist.
// needs: Dienst unter „Benachrichtigung“, den der Schalter braucht. Ist er aus, steht ein Hinweis mit Link am Feld.
// pair: Auswahl nur in der Oberfläche, gespeichert wird sie in diesen zwei Schaltern (siehe pairValue in app.js).
// Texte stehen in i18n/*.js: s.<bereich> (Titel), s.<bereich>.text, s.<bereich>.<feld> (Bezeichnung),
// s.<bereich>.<feld>.help (Hilfe, wenn vorhanden) und s.<bereich>.<feld>.<option>.

import { t, has } from "./i18n.js";

// Seiten der Einstellungen (#/settings/<key>), jede mit einem oder mehreren Bereichen aus FORM.
// Titel und Text: s.<key>, s.<key>.text. Bereiche mit anderem Namen bekommen eine eigene Überschrift.
const GROUPS = [
  { key: "paths", parts: ["paths"] },
  { key: "downloads", parts: ["downloads", "verify"] },
  { key: "connection", parts: ["speed", "conns", "restart", "connection"] },
  { key: "files", parts: ["extract", "cleanup"] },
  { key: "sort", parts: ["sort", "plex"] },
  { key: "watchlist", parts: ["watchlist"] },
  { key: "security", parts: ["security"] },
  { key: "speedreport", parts: ["speedreport"] },
  { key: "notify", parts: ["mqtt", "webhook", "telegram"], cards: true },
  { key: "create", parts: ["create"] },
  { key: "general", parts: ["general"] },
  { key: "log", parts: ["history", "maintenance"] },
];

const FORM = [
  {
    key: "paths",
    test: "paths",
    fields: [
      { key: "watch_enabled", type: "bool" },
      { key: "watch", type: "path", when: "watch_enabled" },
      { key: "watch_interval", type: "number", min: 2, max: 3600, unit: "s", when: "watch_enabled", adv: true },
      { key: "watch_done", type: "select", options: ["move", "delete"], when: "watch_enabled", adv: true },
      { key: "watch_dirs", type: "select", options: ["de", "en"], when: "watch_enabled", adv: true },
      { key: "work", type: "path" },
      { key: "work_clean_days", type: "number", min: 0, max: 3650, unit: "days", adv: true },
      { key: "target", type: "path" },
      { key: "sfdl_copy", type: "bool", adv: true },
    ],
  },
  {
    key: "downloads",
    fields: [
      { key: "max_jobs", type: "number", min: 1, max: 20 },
      { key: "new_jobs", type: "select", options: ["start", "paused", "pick"], pair: ["start_paused", "pick_files"] },
      { key: "preview", type: "bool" },
      { key: "skip", type: "textarea", adv: true },
      { key: "existing", type: "select", options: ["resume", "overwrite", "skip"], adv: true },
      { key: "duplicate_sfdl", type: "select", options: ["skip", "allow"], adv: true },
      { key: "already_loaded", type: "select", options: ["warn", "skip", "allow"], adv: true },
      { key: "delete_on_cancel", type: "bool", adv: true },
      { key: "space_check", type: "bool", adv: true },
      { key: "min_free_mb", type: "number", min: 0, max: 1048576, unit: "MB", adv: true, when: "space_check" },
    ],
  },
  {
    key: "verify",
    fields: [
      { key: "enabled", type: "bool" },
      { key: "retries", type: "number", min: 0, max: 5, when: "enabled" },
      { key: "srrdb", type: "bool", when: "enabled" },
      { key: "srrdb_restore", type: "bool", when: "srrdb" },
    ],
  },
  {
    key: "speed",
    fields: [
      { key: "limit_kbs", type: "number", min: 0, max: 10000000, unit: "KB/s" },
    ],
  },
  {
    key: "conns",
    section: "downloads",
    fields: [
      { key: "max_conn_total", type: "number", min: 1, max: 64 },
      { key: "max_conn_per_job", type: "number", min: 1, max: 32 },
      { key: "max_conn_per_server", type: "number", min: 0, max: 64 },
    ],
  },
  {
    key: "restart",
    section: "connection",
    fields: [
      { key: "auto_retry", type: "bool" },
      { key: "auto_retry_min", type: "number", min: 1, max: 1440, unit: "min", when: "auto_retry" },
      { key: "auto_retry_max", type: "number", min: 1, max: 100, unit: "times", when: "auto_retry" },
    ],
  },
  {
    key: "connection",
    fields: [
      { key: "respect_sfdl", section: "downloads", type: "bool", adv: true },
      { key: "timeout_sec", type: "number", min: 3, max: 300, unit: "s", adv: true },
      { key: "stall_sec", type: "number", min: 5, max: 900, unit: "s", adv: true },
      { key: "retry_max", type: "number", min: 0, max: 1000, adv: true },
      { key: "retry_pause_sec", type: "number", min: 1, max: 3600, unit: "s", adv: true },
      { key: "retry_pause_max_sec", type: "number", min: 1, max: 86400, unit: "s", adv: true },
      { key: "server_full_sec", type: "number", min: 5, max: 3600, unit: "s", adv: true },
      { key: "disable_epsv", type: "bool", adv: true },
      { key: "tls_verify", type: "bool", adv: true },
      { key: "proxy", type: "secret", adv: true },
    ],
  },
  {
    key: "extract",
    fields: [
      { key: "enabled", type: "bool" },
      { key: "delete_archives", type: "bool", when: "enabled" },
      { key: "nested", type: "bool", when: "enabled", adv: true },
      { key: "passwords", type: "secret", multiline: true, when: "enabled" },
    ],
  },
  {
    key: "cleanup",
    fields: [
      { key: "delete_sfv", type: "bool" },
      { key: "delete_nfo", type: "bool" },
      { key: "delete_url", type: "bool" },
      { key: "delete_samples", type: "bool" },
      { key: "blocklist", type: "textarea" },
      { key: "remove_empty", type: "bool", adv: true },
      { key: "file_mode", type: "text", adv: true },
      { key: "dir_mode", type: "text", adv: true },
    ],
  },
  {
    // Die Liste der Kategorien bearbeitet ein eigener Teil unter den Feldern (categoryEditor in app.js).
    key: "sort",
    test: "sort",
    testWhen: "enabled",
    fields: [
      { key: "enabled", type: "bool" },
      { key: "media_dir", type: "path", when: "enabled" },
      { key: "review", type: "select", options: ["unsure", "always", "never"], when: "enabled" },
      { key: "xrel", type: "bool", when: "enabled" },
      { key: "xrel_alternate", type: "bool", when: "xrel", adv: true },
      { key: "tmdb_key", type: "secret", when: "enabled" },
    ],
  },
  {
    key: "plex",
    test: "plex",
    testWhen: "enabled",
    fields: [
      { key: "enabled", type: "bool" },
      { key: "url", type: "text", placeholder: "http://192.168.1.10:32400", when: "enabled" },
      { key: "token", type: "secret", when: "enabled" },
    ],
  },
  {
    key: "watchlist",
    fields: [
      { key: "enabled", type: "bool" },
      { key: "hours", type: "number", min: 1, max: 168, unit: "h", when: "enabled" },
      { key: "p2p", type: "bool", when: "enabled" },
      { key: "telegram", type: "bool", when: "enabled", needs: "telegram" },
      { key: "mqtt", type: "bool", when: "enabled", needs: "mqtt" },
      { key: "webhook", type: "bool", when: "enabled", needs: "webhook" },
    ],
  },
  {
    key: "security",
    fields: [
      { key: "session_days", type: "number", min: 1, max: 365, unit: "days" },
      { key: "login_per_minute", type: "number", min: 1, max: 100, adv: true },
      { key: "secure_cookie", type: "bool", adv: true },
      { key: "trust_proxy_header", type: "bool", adv: true },
      { key: "max_upload_kb", type: "number", min: 64, max: 65536, unit: "KB", adv: true },
    ],
  },
  {
    key: "speedreport",
    fields: [
      { key: "write_file", type: "bool" },
      { key: "format", type: "select", options: ["bbcode", "text"] },
      { key: "language", type: "select", options: ["de", "en"] },
      { key: "user", type: "text" },
      { key: "thanks", type: "text" },
      { key: "enabled", type: "bool", adv: true },
      { key: "connection", type: "text", adv: true },
      { key: "comment", type: "textarea", adv: true },
      // Platzhalter: Standardvorlage (sr.template) in der gewählten Sprache des Berichts, siehe settingsPanel.
      { key: "template", type: "textarea", placeholder: " ", adv: true },
    ],
  },
  {
    key: "mqtt",
    section: "notify",
    test: "mqtt",
    testWhen: "mqtt",
    fields: [
      { key: "mqtt", type: "bool" },
      { key: "mqtt_host", type: "text", when: "mqtt" },
      { key: "mqtt_port", type: "number", min: 1, max: 65535, when: "mqtt" },
      { key: "mqtt_tls", type: "bool", when: "mqtt", adv: true },
      { key: "mqtt_proxy", type: "bool", when: "mqtt", adv: true },
      { key: "mqtt_user", type: "text", when: "mqtt" },
      { key: "mqtt_password", type: "secret", when: "mqtt" },
      { key: "mqtt_topic", type: "text", when: "mqtt", adv: true },
      { key: "discovery", type: "bool", when: "mqtt" },
      { key: "discovery_prefix", type: "text", when: "mqtt", adv: true },
    ],
  },
  {
    key: "webhook",
    section: "notify",
    test: "webhook",
    testWhen: "webhook",
    fields: [
      { key: "webhook", type: "secret" },
    ],
  },
  {
    key: "telegram",
    test: "telegram",
    testWhen: "enabled",
    fields: [
      { key: "enabled", type: "bool" },
      { key: "token", type: "secret", when: "enabled" },
      { key: "chats", type: "text", placeholder: "123456789", when: "enabled" },
      { key: "review", type: "bool", when: "enabled" },
      { key: "done", type: "bool", when: "enabled" },
      { key: "failed", type: "bool", when: "enabled" },
      { key: "proxy", type: "bool", when: "enabled", adv: true },
    ],
  },
  {
    key: "create",
    fields: [
      { key: "uploader", type: "text" },
      { key: "encrypt", type: "bool" },
      { key: "password", type: "secret", when: "encrypt" },
      { key: "max_threads", type: "number", min: 1, max: 50 },
      { key: "exclude", type: "textarea", placeholder: "*.nfo", adv: true },
    ],
  },
  {
    key: "general",
    fields: [
      { key: "theme", type: "select", options: ["auto", "dark", "light"] },
      { key: "language", type: "select", options: ["auto", "de", "en"] },
      { key: "units", type: "select", options: ["decimal", "binary"] },
      { key: "notify", type: "bool" },
      { key: "notify_sound", type: "bool", when: "notify" },
    ],
  },
  {
    key: "history",
    section: "maintenance",
    fields: [
      { key: "history_days", type: "number", min: 0, max: 36500, unit: "days" },
    ],
  },
  {
    key: "maintenance",
    fields: [
      { key: "log_level", type: "select", options: ["info", "debug", "warn"] },
    ],
  },
];

const field = (part, f) => {
  const k = `s.${part.key}.${f.key}`;
  return {
    ...f,
    sec: f.section || part.section || part.key,
    label: t(k),
    help: has(`${k}.help`) ? t(`${k}.help`) : "",
    unit: has(`unit.${f.unit}`) ? t(`unit.${f.unit}`) : f.unit,
    options: f.options?.map((o) => [o, t(`${k}.${o}`)]),
  };
};

const PARTS = Object.fromEntries(FORM.map((s) => [s.key, { ...s, title: t(`s.${s.key}`), text: t(`s.${s.key}.text`), fields: s.fields.map((f) => field(s, f)) }]));

export const SECTIONS = GROUPS.map((g) => ({
  key: g.key,
  cards: !!g.cards,
  title: t(`s.${g.key}`),
  text: t(`s.${g.key}.text`),
  parts: g.parts.map((p) => ({ ...PARTS[p], head: !!g.cards || (g.parts.length > 1 && p !== g.key) })),
}));

export const MASK = "••••••••";

// Seitenleiste der Einstellungen in Gruppen (Überschrift set.g.<key>, Symbol icon). Einträge sind Seiten aus
// GROUPS oder eigene Seiten (passwords, keys, about).
export const NAV = [
  { group: "load", icon: "g-load", items: ["paths", "downloads", "connection", "passwords"] },
  { group: "after", icon: "g-after", items: ["files", "sort", "watchlist", "speedreport"] },
  { group: "out", icon: "g-out", items: ["notify", "create"] },
  { group: "system", icon: "g-system", items: ["general", "security", "keys", "log", "about"] },
];
