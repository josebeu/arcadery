// Which subagents the running Solo versions have at work: `arcadery roadmap working --json` (mine/working.go), kept
// in shared("mine.working"). RunWatch (runner.js) asks; driverOf and stageBadge read it, so every view says the same.
import { exec, setShared, shared, window } from "herdr";
import { helper, normPath, samePath } from "./env.js";

const STORE = "mine.working";
let asking = false;

const list = (x) => (Array.isArray(x) ? x : []);
const put = (versions) => {
  if (JSON.stringify(shared(STORE) ?? []) !== JSON.stringify(versions)) setShared(STORE, versions);
};

// The versions of an answer. Anything else than an answer of schema 1 gives none, and the views show what they
// show without it.
function parse(r) {
  if (!r || r.code) return [];
  let j;
  try { j = JSON.parse(String(r.stdout ?? "")); } catch { return []; }
  if (j?.schema !== 1) return [];
  return list(j.versions).filter((v) => v?.known === true).map((v) => ({
    folder: String(v.folder ?? ""),
    version: String(v.version ?? ""),
    names: list(v.working).map((w) => String(w?.name ?? "").trim() || "A subagent"),
    shared: list(v.shared_with).map(String),
    done: Number(v.done) || 0,
  }));
}

// Asks once for the projects that have a Solo version running: only while the window is visible, and never
// beside a question that is still unanswered.
export async function readWorking(projects) {
  if (asking || !window()?.visible) return;
  const stages = shared("mine.stages") ?? {};
  const solo = list(projects).filter((f) => stages[normPath(f)]?.solo === true);
  if (!solo.length) { put([]); return; }
  asking = true;
  try {
    const r = await exec(helper(), ["roadmap", "working", "--json", ...solo.flatMap((f) => ["--folder", f])]).catch(() => null);
    put(parse(r));
  } finally {
    asking = false;
  }
}

// What a version has at work, or null when nothing is or nobody knows.
export function workingOf(folder, version) {
  const w = list(shared(STORE)).find((x) => x.version === version && samePath(x.folder, folder));
  return w?.names.length ? w : null;
}

// The running version a view with room for one shows: what waits for the person, then one with subagents at
// work, otherwise the first on the roadmap.
export function shownStage(folder, st) {
  if (!st?.beside?.length) return st;
  const all = [st, ...st.beside];
  return all.find((x) => x.waiting) ?? all.find((x) => x.way === "solo" && workingOf(folder, x.version)) ?? st;
}

export const workingText = (w) => `${w.names.length} working`;
export const workingCount = (w) => w.done ? `${workingText(w)}, ${w.done} done` : workingText(w);
export const workingTip = (w) => [...w.names, ...(w.shared.length ? [`Shared with ${w.shared.join(", ")}: one session leads them, so they can't be told apart`] : [])].join("\n");
