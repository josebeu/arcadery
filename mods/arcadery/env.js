// Zero-UI-dependency cross-platform path and helper binary resolvers for mods/arcadery.
import { appHome } from "herdr";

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
