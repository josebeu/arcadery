// Shared helpers for workflow stages, formatting and live roadmap stage summaries.
// Publishes per-folder stage summaries to shared("mine.stages") so both the sidebar
// and the Roadmap / Diagram views stay in sync without polling.
import { appHome, checking, exec, readTextFile, setShared, shared, watchFolder } from "herdr";
import { helper, normPath } from "./env.js";

export const FLOW = [
  { key: "build", label: "Build", skill: "build-spec" },
  { key: "review", label: "Review", skill: "adversarial-review" },
  { key: "test", label: "Test", skill: "test-as-user" },
  { key: "ship", label: "Ship", skill: "deliver" },
  { key: "live", label: "Live check", short: "Live", skill: "test-as-user" },
  { key: "retro", label: "Retro", skill: "retro" },
];

// The three ways to start a version: its canonical `way` slug in roadmap.json (`barrage` | `flock` | `solo`).
export const WAYS = {
  barrage: {
    name: "Pipeline",
    what: "Automated Go runner handles Build, Review and Test in its own tab; shepherd ships",
    more: "Falls back to Single-Harness once if the runner breaks down",
    help: "A deterministic flow written in Go. Compiled code decides when each harness is called, with which skills, prompts, models/efforts, isolation, and hard caps — not LLM prompts.",
    act: "Run Pipeline",
  },
  flock: {
    name: "Multi-Harness",
    what: "Shepherd opens a separate tab for each step on its chosen harness, then ships",
    help: "The shepherd opens a separate live session per step on each step's configured harness, then ships.",
    act: "Run Multi-Harness",
  },
  solo: {
    name: "Single-Harness",
    what: "Shepherd does every step in its own chat, using subagents for review and parallel work",
    help: "One harness runs every step inside the shepherd's session using its native subagents or swarms.",
    act: "Run Single-Harness",
  },
};

export const modeLabel = (way) => {
  if (!way || !WAYS[way]) return "";
  const custom = shared("mine.modeLabels")?.[way];
  return typeof custom === "string" && custom.trim() ? custom.trim() : WAYS[way].name;
};
export const modeHelp = (way) => WAYS[way]?.help ?? "";
export const modeAct = (way) => WAYS[way] ? `Run ${modeLabel(way)}` : "";
export const wayName = (x) => modeLabel(x?.way);
// What Solo took over from Barrage (mine/takeover.go), null when it didn't or that is over.
export const takeoverOf = (v) => v?.takeover && !v.takeover.over ? v.takeover : null;
// A version's stage as the views use it: with its way, and the takeover it is under.
export const stageOf = (v) => v?.stage?.at ? { ...v.stage, way: v.way, takeover: takeoverOf(v) } : null;
// Ship, live and retro are the shepherd's; in Solo every step is.
export const byShepherd = (at, way) => way === "solo" || ["plan", "ship", "live", "retro"].includes(at);

export const STAGE_LABEL = Object.fromEntries(FLOW.map((s) => [s.key, s.short ?? s.label]));
export const STAGE_INDEX = Object.fromEntries(FLOW.map((s, i) => [s.key, i]));

export function shortStage(st) {
  if (!st?.at) return "";
  if (st.waiting) return `Waiting: ${st.waiting}`;
  const name = STAGE_LABEL[st.at] ?? st.at;
  const r = Number(st.round ?? 1);
  return r > 1 ? `${name}, r${r}` : name;
}

export function summarizeMap(map) {
  const versions = Array.isArray(map?.versions) ? map.versions : [];
  const kind = map?.kind === "jira" ? "jira" : "semver";
  const epics = Array.isArray(map?.epics) ? map.epics : [];
  const meta = (v) => {
    const out = { kind };
    if (v?.epic) {
      out.epic = v.epic;
      const e = epics.find((x) => x?.key === v.epic);
      if (e?.name) out.epicName = e.name;
    }
    return out;
  };
  const running = versions.find((v) => v.stage?.at);
  if (running) {
    return {
      ...meta(running),
      version: running.version,
      at: running.stage.at,
      round: Number(running.stage.round ?? 1),
      from: running.stage.from ?? "",
      why: running.stage.why ?? "",
      waiting: running.stage.waiting ?? "",
      name: running.name ?? "",
      way: running.way ?? "",
    };
  }
  const ready = versions.find((v) => v.ready === true && (v.status === "planned" || v.status === "proposed"));
  if (ready) return { ...meta(ready), version: ready.version, ready: true, name: ready.name ?? "" };
  const flagged = versions.find((v) => v.flagged && (v.status === "planned" || v.status === "proposed"));
  if (flagged) return { ...meta(flagged), version: flagged.version, flagged: String(flagged.flagged), name: flagged.name ?? "" };
  // Nothing on the way or ready: the next version on the roadmap, so the Line always has one to show.
  const next = versions.find((v) => v.status === "planned" || v.status === "proposed");
  if (next) return { ...meta(next), version: next.version, next: true, name: next.name ?? "" };
  return null;
}

// The versions `v` waits for: they hold a spec that one of its specs comes `after` and haven't
// shipped. `arcadery roadmap` (needs.go) works it out the same way and refuses the start.
export function unmet(versions, v) {
  const out = new Set();
  for (const s of v?.specs ?? []) {
    if (s.status === "complete") continue;
    for (const id of Array.isArray(s.after) ? s.after : []) {
      const home = versions.find((x) => (x.specs ?? []).some((y) => y.id === id));
      if (home && home !== v && home.status !== "released" && home.status !== "current") out.add(home.version);
    }
  }
  return [...out];
}

export function summarizeCosts(map) {
  const versions = Array.isArray(map?.versions) ? map.versions : [];
  const acc = { old: [], go: [], flock: [], solo: [] };
  for (const v of versions) {
    const hist = Array.isArray(v?.history) ? v.history : [];
    let inp = 0, cac = 0, out = 0, hasBy = false;
    for (const h of hist) {
      if (Array.isArray(h?.by) && h.by.length > 0) hasBy = true;
      const tk = h?.tokens;
      if (!tk) continue;
      inp += Number(tk.input ?? 0);
      cac += Number(tk.cached ?? 0);
      out += Number(tk.output ?? 0);
    }
    if (inp + cac + out === 0) continue;
    const cacheHit = inp + cac > 0 ? Math.round((100 * cac) / (inp + cac)) : 0;
    // Under its own way; one from before the ways is told by whether the runner carried it.
    const under = { barrage: "go", flock: "flock", solo: "solo" }[v.way] ?? (hasBy ? "go" : "old");
    acc[under].push({ version: v.version, input: inp, cached: cac, output: out, cacheHit });
  }
  const med = (xs) => {
    if (!xs.length) return 0;
    const s = [...xs].sort((a, b) => a - b), m = Math.floor(s.length / 2);
    return s.length % 2 ? s[m] : Math.round((s[m - 1] + s[m]) / 2);
  };
  const finish = (list) => {
    if (!list.length) return null;
    const sum = (k) => list.reduce((a, x) => a + x[k], 0);
    const totalIn = sum("input"), totalCac = sum("cached"), totalOut = sum("output");
    const medInput = med(list.map((x) => x.input));
    const medOutput = med(list.map((x) => x.output));
    const medCacheHit = med(list.map((x) => x.cacheHit));
    const max = list.reduce((a, x) => x.input > a.input ? x : a, list[0]);
    return {
      versions: list.length,
      avgInput: Math.round(totalIn / list.length),
      avgCached: Math.round(totalCac / list.length),
      avgOutput: Math.round(totalOut / list.length),
      cacheHit: totalIn + totalCac > 0 ? Math.round((100 * totalCac) / (totalIn + totalCac)) : 0,
      medInput,
      medOutput,
      medCacheHit,
      outlier: list.length >= 3 && max.input > medInput * 3 ? { version: max.version, input: max.input } : null,
    };
  };
  const old = finish(acc.old), go = finish(acc.go), flock = finish(acc.flock), solo = finish(acc.solo);
  return old || go || flock || solo ? { old, go, flock, solo } : null;
}

export function publishStage(folder, map) {
  if (!folder) return;
  const key = normPath(folder);
  const all = { ...(shared("mine.stages") ?? {}) };
  const next = summarizeMap(map);
  if (JSON.stringify(all[key] ?? null) !== JSON.stringify(next)) {
    if (next) all[key] = next;
    else delete all[key];
    setShared("mine.stages", all);
  }
  // The versions being planned, for the watch that takes the mark off (planning.js).
  const plans = { ...(shared("mine.planning") ?? {}) };
  const marked = (Array.isArray(map?.versions) ? map.versions : []).filter((v) => v.planning).map((v) => ({ version: v.version, since: v.planning }));
  if (JSON.stringify(plans[key] ?? []) !== JSON.stringify(marked)) {
    if (marked.length) plans[key] = marked;
    else delete plans[key];
    setShared("mine.planning", plans);
  }
  const allCosts = { ...(shared("mine.costs") ?? {}) };
  const nextCost = summarizeCosts(map);
  if (JSON.stringify(allCosts[key] ?? null) !== JSON.stringify(nextCost)) {
    if (nextCost) allCosts[key] = nextCost;
    else delete allCosts[key];
    setShared("mine.costs", allCosts);
  }
}

const cleanDir = (folder) => String(folder ?? "").replace(/[/\\]+$/, "");
const lastRaw = new Map(); // folder -> last valid raw roadmap.json text

// Stable summary of a folder's shared stage + planning state so Roadmap/Diagram sync immediately when StageWatch/PlanWatch updates.
export function stageSignature(folder) {
  const key = normPath(folder);
  if (!key) return "";
  return JSON.stringify([shared("mine.stages")?.[key] ?? null, shared("mine.planning")?.[key] ?? null]);
}

function classifyRoadmapPaths(folder, paths) {
  if (!Array.isArray(paths) || paths.length === 0) return "other";
  const base = cleanDir(folder);
  const name = base.split(/[/\\]/).pop() ?? "";
  let kind = "other";
  for (const raw of paths) {
    const p = String(raw ?? "");
    const norm = p.replace(/\\/g, "/");
    const normBase = base.replace(/\\/g, "/");
    if (norm.endsWith("/roadmap.json") || norm === "roadmap.json" || (!norm.startsWith(`${normBase}/`) && name && norm.split("/").pop() === name)) {
      return "direct";
    }
    if (/(?:^|\/)\.mine-/.test(norm)) {
      kind = "temp";
    }
  }
  return kind;
}

// Resilient watcher loop shared by StageWatch, Roadmap, and Diagram:
// - never drops atomic replaceFile() temp-file renames (.mine-*)
// - never drops a roadmap.json rename that lands during an unrelated-event debounce
// - backs off, reloads, and re-subscribes if watchFolder rejects (e.g. reclaimed idle watch)
// - exposes the active FolderWatch handle via setWatch so folder switches cancel immediately
export async function watchRoadmap(folder, cx, onChange, { isActive = () => true, setWatch = () => {}, settleMs = 50, debounceMs = 250, retryMs = 2_000 } = {}) {
  let current = null;
  const clear = () => {
    if (!current) return;
    current = null;
    if (isActive()) setWatch(null);
  };
  try {
    while (isActive()) {
      let paths;
      try {
        const handle = watchFolder(folder);
        if (!isActive()) {
          handle?.cancel?.();
          return;
        }
        current = handle;
        setWatch(handle);
        paths = await handle;
      } catch {
        clear();
        if (!isActive()) return;
        await cx.sleep(retryMs);
        if (!isActive()) return;
        await onChange();
        continue;
      }
      clear();
      if (!isActive()) return;
      const kind = classifyRoadmapPaths(folder, paths);
      if (kind === "direct") {
        await onChange();
      } else if (kind === "temp") {
        await cx.sleep(settleMs);
        if (!isActive()) return;
        await onChange();
      } else {
        await cx.sleep(debounceMs);
        if (!isActive()) return;
        await onChange();
      }
    }
  } finally {
    clear();
  }
}

// Reads a folder's roadmap.json and publishes mine.stages / mine.planning / mine.costs.
// With force: true, re-publishes even when disk matches the last cached text (so stale shared state converges immediately).
export async function refreshRoadmap(folder, { force = false, triedTokens = null } = {}) {
  const key = cleanDir(folder);
  if (!key) return false;
  const text = await readTextFile(`${key}/roadmap.json`).catch(() => null);
  if (!text) return false;
  if (!force && lastRaw.get(key) === text) return false;
  try {
    const map = JSON.parse(text);
    if (!Array.isArray(map?.versions)) return false;
    lastRaw.set(key, text);
    publishStage(key, map);
    if (triedTokens) {
      const missing = map.versions
        .flatMap((v) => Array.isArray(v.history) ? v.history : [])
        .filter((h) => !h.tokens && !h.by && Number(h.seconds ?? 0) > 0 && h.started && h.ended)
        .map((h) => `${h.step}:${h.ended}`)
        .join(",");
      if (missing && triedTokens.get(key) !== missing) {
        triedTokens.set(key, missing);
        exec(helper(), ["roadmap", "tokens", "--folder", key]).catch(() => null);
      }
    }
    return true;
  } catch {
    return false;
  }
}

// Watches each led project's roadmap.json in the background so the sidebar
// always shows live stage text even when the Roadmap panel is closed, and
// fills missing step token counts from outside any agent sandbox.
export class StageWatch {
  watching = new Set();
  triedTokens = new Map(); // folder -> signature of missing-token history entries
  busy = false;

  look(cx) {
    if (checking()) return;
    // Each lead's project, and Arcadery's own roadmap (Pan's), which the Line shows over Pan.
    for (const lead of [...(shared("leads") ?? []), { folder: `${appHome()}/mine/pan` }]) {
      const folder = cleanDir(lead?.folder);
      if (!folder || this.watching.has(folder)) continue;
      this.watching.add(folder);
      cx.spawn(async (cx) => {
        const read = () => refreshRoadmap(folder, { triedTokens: this.triedTokens });
        await read();
        await watchRoadmap(folder, cx, read, { isActive: () => this.watching.has(folder) });
      });
    }
  }

  // Unconditional background poll (called from Bar.init even when hidden) so mine.stages and mine.planning never stay stale.
  tick(cx) {
    if (checking()) return;
    this.look(cx);
    if (this.busy) return;
    const folders = [...this.watching];
    if (!folders.length) return;
    this.busy = true;
    cx.spawn(async (cx) => {
      try {
        let changed = false;
        for (const folder of folders) {
          if (await refreshRoadmap(folder, { triedTokens: this.triedTokens })) changed = true;
        }
        if (changed) cx.notify?.();
      } finally {
        this.busy = false;
      }
    });
  }
}

export function fmtTokens(n) {
  const x = Number(n ?? 0);
  if (x >= 1_000_000) return `${(x / 1_000_000).toFixed(1)}M`;
  if (x >= 1_000) return `${(x / 1_000).toFixed(x >= 10_000 ? 0 : 1)}k`;
  return String(Math.round(x));
}

export function fmtDuration(secs) {
  const s = Math.max(0, Math.round(Number(secs ?? 0)));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m`;
  const h = Math.floor(m / 60), rem = m % 60;
  if (h < 24) return rem ? `${h}h ${rem}m` : `${h}h`;
  return `${(s / 86400).toFixed(1)}d`;
}
