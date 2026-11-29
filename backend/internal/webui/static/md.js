// SPDX-License-Identifier: MIT
// Kleiner Markdown-Leser für die API-Doku unter Einstellungen → API-Keys (Kopie von docs/<sprache>/api.md
// in static/docs/). Kann genau das, was die Doku braucht: Überschriften, Absätze, Listen, Tabellen,
// Code-Blöcke, Zitate, `Code`, **fett** und Links. Alles wird maskiert. Links gehen nur nach http(s),
// relative Links (auf andere Doku-Seiten) bleiben reiner Text.

import { esc } from "./lib.js";

function inline(s) {
  // Code zuerst abtrennen, damit darin nichts ersetzt wird.
  return s.split(/(`[^`]+`)/).map((p, i) => (i % 2
    ? `<code>${esc(p.slice(1, -1))}</code>`
    : esc(p)
      .replace(/\*\*(.+?)\*\*/g, "<b>$1</b>")
      .replace(/\[([^\]]+)\]\(([^)\s]+)\)/g, (m, txt, url) => (/^https?:\/\//.test(url) ? `<a href="${url}" target="_blank" rel="noopener noreferrer">${txt}</a>` : txt))
  )).join("");
}

const cells = (row) => row.trim().replace(/^\||\|$/g, "").split("|").map((c) => c.trim());
const LIST = /^([-*]|\d+\.) /;

/** markdown macht aus dem Text HTML. Alles vor der ersten Überschrift # (Sprachumschalter) und
 * die Überschrift selbst fallen weg; ## wird h4, ### wird h5. */
export function markdown(src) {
  const lines = src.replace(/\r/g, "").split("\n");
  let i = lines.findIndex((l) => l.startsWith("# ")) + 1;
  const out = [];
  while (i < lines.length) {
    const l = lines[i];
    if (l.startsWith("```")) {
      const code = [];
      for (i++; i < lines.length && !lines[i].startsWith("```"); i++) code.push(lines[i]);
      i++;
      out.push(`<pre><code>${esc(code.join("\n"))}</code></pre>`);
    } else if (/^#{2,4} /.test(l)) {
      const n = l.indexOf(" ");
      out.push(`<h${n + 2}>${inline(l.slice(n + 1))}</h${n + 2}>`);
      i++;
    } else if (l.startsWith("|")) {
      const rows = [];
      for (; i < lines.length && lines[i].startsWith("|"); i++) rows.push(cells(lines[i]));
      const body = /^:?-+:?$/.test(rows[1]?.[0] || "") ? rows.slice(2) : rows.slice(1);
      out.push(`<div class="md-table"><table><thead><tr>${rows[0].map((c) => `<th>${inline(c)}</th>`).join("")}</tr></thead>`
        + `<tbody>${body.map((r) => `<tr>${r.map((c) => `<td>${inline(c)}</td>`).join("")}</tr>`).join("")}</tbody></table></div>`);
    } else if (LIST.test(l)) {
      const tag = /^\d/.test(l) ? "ol" : "ul";
      const items = [];
      for (; i < lines.length && LIST.test(lines[i]); i++) items.push(lines[i].replace(LIST, ""));
      out.push(`<${tag}>${items.map((x) => `<li>${inline(x)}</li>`).join("")}</${tag}>`);
    } else if (l.startsWith(">")) {
      const q = [];
      for (; i < lines.length && lines[i].startsWith(">"); i++) q.push(lines[i].replace(/^> ?/, ""));
      out.push(`<blockquote>${inline(q.join(" "))}</blockquote>`);
    } else if (!l.trim()) {
      i++;
    } else {
      const p = [l];
      for (i++; i < lines.length && lines[i].trim() && !/^(```|#|\||>)/.test(lines[i]) && !LIST.test(lines[i]); i++) p.push(lines[i]);
      out.push(`<p>${inline(p.join(" "))}</p>`);
    }
  }
  return out.join("\n");
}
