// What the panels know of a version's place among the others: `arcadery roadmap order --json` (ARC-254), with
// `plan` in it (ARC-255), asked for each project. Its state is kept in shared("mine.startable") by folder, the
// answer itself in this file's memory. The helper decides what may start and be planned; this file asks, keeps
// only the latest answer, and says what the panels draw. Setting shared state re-renders every mod, so the
// panels ask again from their render when the roadmap, a runner or the mode changes.
import { appHome, checking, exec, readTextFile, setShared, shared } from "herdr";
import { helper, normPath, samePath } from "./env.js";

const STORE = "mine.startable", MODE = "mine.startMode";
// A question still unanswered after this long is asked again: its task may have died with a mod reload.
const STALE = 15_000;
const CHECKING = "Checking what runs", FAILED = "Couldn't check whether it can start";
// Ways being picked, by folder and version: a press while its check is under way sends nothing.
const picking = new Set();
let lastSeq = 0; // numbers questions past any entry that was dropped, so an old answer can't match a new question

const list = (x) => (Array.isArray(x) ? x : []);
const oneLine = (s) => String(s ?? "").replace(/\s+/g, " ").trim();
const store = () => shared(STORE) ?? {};
const keyOf = (folder) => normPath(folder);
// The answers themselves, by folder, in this mod's memory, which all its panels share: an answer is tens of KB,
// every row of a panel looks at it, and each shared() read copies what it returns.
const answers = new Map();
const put = (key, entry) => {
  const all = { ...store() };
  if (entry) all[key] = entry;
  else delete all[key];
  setShared(STORE, all);
};

const row = (x) => ({
  version: oneLine(x?.version),
  needs: list(x?.needs).map((n) => ({ spec: oneLine(n?.spec), on: oneLine(n?.on), version: oneLine(n?.version) })),
  needed_by: list(x?.needed_by).map((v) => oneLine(v)),
  clashes: list(x?.clashes).map((c) => ({ version: oneLine(c?.version), paths: list(c?.paths).map((p) => oneLine(p)) })),
  unknown: list(x?.unknown).map((v) => oneLine(v)),
  start: { ok: x?.start?.ok === true, reasons: list(x?.start?.reasons).map((r) => ({ kind: oneLine(r?.kind), text: oneLine(r?.text) })) },
  plan: { ok: x?.plan?.ok !== false, // an older helper doesn't say
    reasons: list(x?.plan?.reasons).map((r) => ({ kind: oneLine(r?.kind), text: oneLine(r?.text) })) },
  barrage: oneLine(x?.barrage),
});

// The answer as the helper gave it, or null: it failed, printed no JSON, or is another schema.
function parse(r) {
  if (!r || r.code) return null;
  let j;
  try { j = JSON.parse(String(r.stdout ?? "")); } catch { return null; }
  if (j?.schema !== 1 || !Array.isArray(j.versions)) return null;
  return { versions: j.versions.map(row), running: list(j.running).map((v) => oneLine(v)) };
}

// What the answer depends on: the roadmap's text, this project's runners and the mode. A change asks again.
function sigOf(folder, text) {
  const runs = list(shared("mine.runs"))
    .filter((r) => samePath(r.folder, folder))
    .map((r) => JSON.stringify([String(r.version ?? ""), Boolean(r.alive), String(r.state ?? "")]))
    .sort();
  return JSON.stringify([printOf(keyOf(folder), text), runs, shared(MODE) ?? ""]);
}

// A short mark for the roadmap's text: shared state is saved to disk and read on every render, so the text
// itself, which can be hundreds of KB, stays out of it. Never go through the text here: the app cuts off a
// render that takes too long, and a loop over 700 KB does. Comparing it is native, and instant for the same one.
// The last few are kept, since two panels can have read the file at different moments.
const born = Date.now().toString(36), prints = new Map();
let printed = 0;
function printOf(key, text) {
  if (text == null) return null;
  const s = String(text), kept = prints.get(key) ?? [], had = kept.find((x) => x.s === s);
  if (had) return had.print;
  const print = born + "-" + ++printed;
  prints.set(key, [{ s, print }, ...kept].slice(0, 4));
  return print;
}

// Marks a new question as the latest for the folder. It runs at once, so the render that asked already sees it.
function open(folder, sig) {
  const key = keyOf(folder), prev = store()[key];
  const seq = Math.max(prev?.seq ?? 0, lastSeq) + 1;
  lastSeq = seq;
  if (!prev) answers.delete(key);
  put(key, { seq, sig, folder: String(folder), state: "checking", at: Date.now() });
  return seq;
}

// Waits for the helper. The answer counts only if no newer question went out for the folder and the panel
// still shows it; otherwise it is dropped. It is returned either way, so a press decides on its own answer.
async function settle(folder, seq, sig, still) {
  const r = await exec(helper(), ["roadmap", "order", "--json", "--folder", folder]).catch((e) => ({ code: 1, stderr: String(e) }));
  const answer = parse(r);
  const key = keyOf(folder), cur = store()[key];
  if (cur?.seq === seq) {
    if (!still()) put(key, null);
    else {
      if (answer) answers.set(key, answer);
      else answers.delete(key);
      put(key, { seq, sig, folder: String(folder), state: answer ? "ok" : "failed" });
    }
  }
  return answer;
}

function askInBackground(folder, text, cx, still) {
  const sig = sigOf(folder, text), seq = open(folder, sig);
  cx.spawn(async () => { await settle(folder, seq, sig, still); });
}

// Asks when the roadmap, a runner or the mode differs from what the shown answer was asked with. Panels call it
// from render: nothing is asked while nothing changed, and a failed answer waits for Try again.
export function refreshStartable(folder, text, cx, still = () => true) {
  if (!folder || checking()) return;
  const e = store()[keyOf(folder)];
  if (e?.sig === sigOf(folder, text) && !(e.state === "checking" && Date.now() - (e.at ?? 0) > STALE)) return;
  askInBackground(folder, text, cx, still);
}

export function retryStartable(folder, text, cx, still = () => true) {
  if (!folder || checking()) return;
  askInBackground(folder, text, cx, still);
}

// The answer the panels show for a folder: "checking" until one arrives, then "ok" or "failed". A checking
// answer keeps the last one for the lines under a version, but Start never uses it.
export function startableNow(folder) {
  const key = keyOf(folder), e = store()[key], answer = (e && answers.get(key)) ?? null;
  if (!e || (e.state === "ok" && !answer)) return { state: "checking", answer: null }; // the mod was loaded anew
  return { state: e.state, answer };
}

// Keeps the mode the person set (mine/mode) in shared("mine.startMode"), where a change asks again.
export function readStartMode() {
  if (checking()) return Promise.resolve();
  return readTextFile(`${appHome()}/mine/mode`).then((x) => {
    const next = String(x ?? "").trim();
    if (next !== (shared(MODE) ?? "")) setShared(MODE, next);
  }).catch(() => {});
}

const reasonsOf = (start) => {
  const texts = start.reasons.map((r) => r.text.charAt(0).toUpperCase() + r.text.slice(1)).filter(Boolean);
  return texts.length ? texts : [FAILED];
};

// The helper gives no reason for a version that has begun, also one that Barrage carries before its first step.
const hasBegun = (row) => Boolean(row) && !row.start.ok && !row.start.reasons.length;

// What Start shows for a version, when the panel's own rule (show) says it belongs on the row.
export function startLook(folder, version, { show }) {
  const none = { show: false, enabled: false, text: "", reasons: [], tip: "", retry: false };
  if (!show) return none;
  const { state, answer } = startableNow(folder);
  const row = answer?.versions.find((x) => x.version === version) ?? null;
  if (hasBegun(row)) return none;
  if (state === "checking") return { ...none, show: true, text: CHECKING, tip: CHECKING };
  if (state !== "ok" || !row) return { ...none, show: true, text: FAILED, tip: FAILED, retry: true };
  if (row.start.ok) return { ...none, show: true, enabled: true };
  const reasons = reasonsOf(row.start);
  return { ...none, show: true, reasons, tip: reasons.join("; ") };
}

// What Plan does on a version that shows it: nothing at all (show false) once the version has begun; off, with the reasons as its tooltip, while the version needs one that
// hasn't shipped or can't run beside one that runs. Without an answer because the question failed it stays
// pressable: the helper refuses the order too.
export function planLook(folder, version) {
  const { state, answer } = startableNow(folder);
  const row = answer?.versions.find((x) => x.version === version);
  if (!row) return state === "checking" ? { show: true, enabled: false, tip: CHECKING } : { show: true, enabled: true, tip: "" };
  if (hasBegun(row)) return { show: false, enabled: false, tip: "" };
  return row.plan.ok ? { show: true, enabled: true, tip: "" } : { show: true, enabled: false, tip: reasonsOf(row.plan).join("\n") };
}

// Barrage is disabled while the answer names its reason. Without an answer it stays pressable: the press asks.
export function barrageLook(folder, version) {
  const row = startableNow(folder).answer?.versions.find((x) => x.version === version);
  const why = row?.barrage ?? "";
  return { enabled: !why, why };
}

// Whether one of the reasons names the version as a whole word: 1.3.10 does not name 1.3.1.
const named = (reasons, version) => reasons.some((r) => String(r).split(/[\s,;()]+/).some((w) => w.replace(/\.+$/, "") === version));

// How an opened version stands to the others: what it needs, what needs it, and what it can't run beside, each as
// version numbers, with the files both change in the tooltip. A clash already named in the reasons for Start is
// left out. Nothing to say gives no rows.
export function linesFor(folder, version, reasons = []) {
  const row = startableNow(folder).answer?.versions.find((x) => x.version === version);
  if (!row) return [];
  const needs = new Map();
  for (const n of row.needs) if (n.version) needs.set(n.version, [...(needs.get(n.version) ?? []), `${n.spec} comes after ${n.on}`]);
  const beside = row.clashes.filter((c) => c.version && !named(reasons, c.version));
  return [
    { label: "Needs", versions: [...needs].map(([version, why]) => ({ version, tip: why.join("\n") })) },
    { label: "Needed by", versions: row.needed_by.filter(Boolean).map((version) => ({ version, tip: "" })) },
    { label: "Can't run beside", versions: beside.map((c) => ({ version: c.version, tip: c.paths.length ? ["Both change", ...c.paths].join("\n") : "" })) },
  ].filter((x) => x.versions.length);
}

// Plan shows on a planned or proposed version that hasn't begun and isn't ready.
const ahead = (status) => status === "planned" || status === "proposed";
export const planShows = ({ status, ready, begun }) => ahead(status) && !begun && ready !== true;
// Start shows on a ready, planned or proposed version that hasn't begun, with nothing being sent for it.
export const startShows = ({ status, ready, begun, busy, continueOn }) => ahead(status) && ready === true && !begun && !busy && !continueOn;

// What a way may do for a version, from an answer: refused with the reasons, or ok.
function verdictFor(answer, version, way) {
  if (!answer) return { ok: false, reasons: [FAILED] };
  const row = answer.versions.find((x) => x.version === version);
  if (!row) return { ok: false, reasons: [`${version} isn't open on the roadmap any more`] };
  if (hasBegun(row)) return { ok: false, reasons: [`${version} has begun already`] };
  if (!row.start.ok) return { ok: false, reasons: reasonsOf(row.start) };
  if (way === "barrage" && row.barrage) return { ok: false, reasons: [row.barrage] };
  return { ok: true, reasons: [] };
}

// A way pressed in the start box. The helper is asked anew before the mode is set or anything is sent: the
// shown answer is never used, since the panel may not have asked since the roadmap changed. Then the mode is
// set, and `go` starts the version. Refused, it returns the reasons; a press under way returns busy.
export async function pickWay({ folder, text, version, way, cx, still = () => true, go }) {
  const lock = keyOf(folder) + " " + version;
  if (picking.has(lock)) return { sent: false, busy: true, reasons: [] };
  picking.add(lock);
  try {
    let answer = null, sig = sigOf(folder, text), latest = false;
    // Only the answer to the latest question counts: one that was overtaken is asked again, as the newer one was.
    for (let i = 0; i < 3 && !latest; i++) {
      const seq = open(folder, sig);
      answer = await settle(folder, seq, sig, still);
      if (!still()) return { sent: false, reasons: [] };
      const now = store()[keyOf(folder)];
      latest = now?.seq === seq;
      if (now?.sig) sig = now.sig;
    }
    if (!latest) return { sent: false, reasons: ["What runs kept changing while this was checked. Try again"] };
    const verdict = verdictFor(answer, version, way);
    if (!verdict.ok) return { sent: false, reasons: verdict.reasons };
    if (!still()) return { sent: false, reasons: [] };
    const r = await exec(helper(), ["mode", way]).catch((e) => ({ code: 1, stderr: String(e) }));
    if (r.code) return { sent: false, modeSet: false, reasons: [`Your mode couldn't be set: ${String(r.stderr || r.stdout || "").replace(/^arcadery: /, "").trim() || "no reason given"}`] };
    // The mode is set now, so the caller reads the runs again whatever happens next.
    if (!still()) return { sent: false, modeSet: true, reasons: [] };
    go?.(way, version, cx);
    return { sent: true, modeSet: true, reasons: [] };
  } finally {
    picking.delete(lock);
  }
}
