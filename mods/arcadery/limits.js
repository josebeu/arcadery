// Usage limits, as the native helper (`mine`, beside `mods`) leaves them in
// ~/.cache/mine, and what they mean at the present pace.
import { div } from "gpui-kit";
import { checking, exec, home, readTextFile, watchFolder } from "herdr";
import { helper } from "./env.js";
import { span } from "./agents.js";

const SERVICES = [["claude", "Claude"], ["codex", "Codex"], ["gemini", "Gemini"], ["grok", "Grok Build"]];
const folder = () => `${home()}/.cache/mine`;

export async function readLimits() {
  const read = async ([key, name]) => {
    try { return { key, name, ...JSON.parse(await readTextFile(`${folder()}/${key}.json`)) }; } catch { return null; }
  };
  return (await Promise.all(SERVICES.map(read))).filter((s) => s?.limits?.length);
}

// Calls back with the limits now and whenever a file changes. No polling: the helper
// writes only when a number moved.
export function followLimits(cx, changed) {
  cx.spawn(async (cx) => {
    for (;;) {
      const watch = checking() ? null : watchFolder(folder());
      changed(await readLimits(), cx);
      if (!watch) return;
      try { await watch; } catch { await cx.sleep(60_000); }
    }
  });
}

// Codex has no status line to tell us: ask the helper to look in its sessions.
export const refreshCodex = () => checking() ? null : exec(helper(), ["codex"]).catch(() => null);

// Grok's limit is the plan figure from `grok usage`, not a status line.
export const refreshGrok = () => checking() ? null : exec(helper(), ["grok"]).catch(() => null);

const NAMES = { 300: "5h", 10080: "week", 43200: "month" };
export const windowName = (l) => NAMES[l.minutes] ?? (l.minutes % 1440 ? `${Math.round(l.minutes / 60)}h` : `${l.minutes / 1440}d`);

// Where a limit stands: used %, ms left, the share of its window gone (even), and
// when it runs out at this pace (null: not before it resets).
export function standing(l, now = Date.now()) {
  const length = l.minutes * 60_000, resets = l.resets * 1000;
  if (!l.resets || resets <= now) return { used: l.resets ? 0 : l.used, left: null, even: null, out: null };
  const left = resets - now, gone = length - left, even = Math.min(1, Math.max(0, gone / length));
  // The first tenth of a window says little about the rest.
  const out = l.used > 0 && l.used < 100 && even > 0.1 ? now + gone * (100 / l.used - 1) : null;
  return { used: l.used, left, even, out: out && out < resets ? out : null };
}

const DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
function clock(at) {
  const d = new Date(at), time = `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
  if (d.toDateString() === new Date().toDateString()) return time;
  return at - Date.now() < 6 * 86_400_000 ? `${DAYS[d.getDay()]} ${time}` : `in ${span(at - Date.now())}`;
}

// The forecast in words.
export function forecast(s) {
  if (s.used >= 100) return s.left ? `Used up until ${clock(Date.now() + s.left)}` : "Used up";
  if (s.out) return `Runs out ${clock(s.out)} at this pace`;
  if (s.left == null) return "Not started";
  return s.even > 0.1 && s.used > 0 ? `On pace for ${Math.round(s.used / s.even)}%` : "Plenty left";
}

// Color only when there is something to say.
export const tone = (t, s) => (s.used >= 80 ? t.ansi1 : s.out ? t.ansi3 : t.foreground);

// A meter. The notch is where even use would be by now: fill past it is too fast.
export function meter(t, s, width) {
  return div().relative().w(width).h(8).flex_none()
    .child(div().absolute().left(0).top(2).w(width).h(4).rounded(2).bg(t.selected))
    .when(s.used > 0, (el) => el.child(div().absolute().left(0).top(2).h(4).rounded(2).bg(tone(t, s))
      .w(Math.max(2, Math.min(1, s.used / 100) * width))))
    .when(s.even != null, (el) => el.child(div().absolute().top(0).left(Math.min(width - 1, Math.round(s.even * width))).w(1).h(8).bg(t.muted)));
}
