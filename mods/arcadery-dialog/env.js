// Self-contained environment & path helpers for mods/arcadery-dialog (Windows + Unix safe).
import { appHome, terminals, window } from "herdr";

export const isWindows = () => window()?.platform === "windows";

export const helper = () => `${appHome()}/mine/bin/arcadery${isWindows() ? ".exe" : ""}`;

export const normPath = (p) => {
  if (!p) return "";
  let s = String(p).replace(/\\/g, "/");
  if (/^[A-Za-z]:\//.test(s)) s = s[0].toLowerCase() + s.slice(1);
  return s.replace(/\/+$/, "");
};

export const findPan = () => terminals().find((x) => (x.name === "pan" || x.name === "jack") && x.state === "live") ?? null;
