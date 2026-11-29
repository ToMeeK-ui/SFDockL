// SPDX-License-Identifier: MIT
// Sprache der Oberfläche: Deutsch oder Englisch. Gewählt in Einstellungen → Darstellung,
// gemerkt im Browser (auch für Anmeldung und Einrichtung). „auto“ folgt der Browsersprache.

import de from "./i18n/de.js";
import en from "./i18n/en.js";

const DICT = { de, en };
const KEY = "sfdockl-lang";

function stored() {
  try { return localStorage.getItem(KEY) || "auto"; } catch { return "auto"; }
}

/** resolve macht aus der Einstellung (auto, de, en) die angezeigte Sprache. */
export function resolve(pref) {
  if (DICT[pref]) return pref;
  for (const l of navigator.languages?.length ? navigator.languages : [navigator.language || ""]) {
    const b = String(l).slice(0, 2).toLowerCase();
    if (DICT[b]) return b;
  }
  return "en";
}

export const lang = resolve(stored());

// Zahlen und Daten im Format des Browsers, wenn er dieselbe Sprache spricht (de-AT, en-GB, …).
const nav = navigator.language || "";
export const locale = nav.toLowerCase().startsWith(lang) ? nav : lang === "de" ? "de-DE" : "en-US";

document.documentElement.lang = lang;

export const has = (k) => k in DICT[lang] || k in de;

/** tIn liefert den Text zu key in der Sprache l (ohne Platzhalter zu ersetzen). */
export const tIn = (l, key) => (DICT[l] ?? de)[key] ?? de[key] ?? key;

/** t liefert den Text zu key; {name} wird durch vars.name ersetzt. */
export function t(key, vars) {
  const s = DICT[lang][key] ?? de[key];
  if (s == null) {
    console.warn("i18n: Text fehlt:", key);
    return key;
  }
  return vars ? s.replace(/\{(\w+)\}/g, (m, n) => (n in vars ? String(vars[n]) : m)) : s;
}

/** usePref merkt sich die Sprache aus den Einstellungen. true = die Seite muss neu laden. */
export function usePref(pref) {
  pref = DICT[pref] ? pref : "auto";
  if (pref === stored()) return false;
  try { localStorage.setItem(KEY, pref); } catch { /* egal */ }
  // Ohne Speicher kein Neuladen, sonst liefe es im Kreis.
  return stored() === pref && resolve(pref) !== lang;
}
