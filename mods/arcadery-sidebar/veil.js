// Quiet fills and lines over the window's picture: white on a dark theme, the theme's own ink on
// a light one. main.js calls tune() before each draw. The same as in mods/arcadery/ui.js.
import { appHome } from "herdr";

let ink = "#ffffff";
export const isLight = (t) => [1, 3, 5].reduce((sum, i) => sum + parseInt(t.background.slice(i, i + 2), 16), 0) > 384;
export const tune = (t) => { ink = isLight(t) ? t.foreground : "#ffffff"; };
export const veil = (alpha) => ink + alpha;

export const isWindows = (base = appHome()) => /^[A-Za-z]:/.test(String(base ?? "")) || String(base ?? "").includes("\\");
export const normPath = (p) => {
  const s = String(p ?? "").replace(/\\/g, "/");
  if (/^[A-Za-z]:\/?$/.test(s)) return s.slice(0, 2).toLowerCase() + "/";
  const trimmed = s.length > 1 ? s.replace(/\/+$/, "") : s;
  return /^[A-Za-z]:/.test(trimmed) ? trimmed[0].toLowerCase() + trimmed.slice(1) : trimmed;
};
export const samePath = (a, b) => {
  const na = normPath(a), nb = normPath(b);
  if (!na || !nb) return false;
  return isWindows(a) || isWindows(b) ? na.toLowerCase() === nb.toLowerCase() : na === nb;
};
export const helper = (base = appHome()) => {
  const raw = String(base ?? "").replace(/[/\\]+$/, "");
  return isWindows(raw) ? `${raw}\\mine\\bin\\arcadery.exe` : `${raw}/mine/bin/arcadery`;
};
