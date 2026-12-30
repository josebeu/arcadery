// Sends version orders (Plan, Start, Continue/Recover) through the detached `arcadery roadmap plan-send`
// worker so held orders survive mod/window reloads and can be genuinely cancelled before `hc send` fires.
import { checking, exec, setShared, shared } from "herdr";
import { helper, normPath } from "./env.js";

const AGAIN = 15_000, sent = new Map(); // terminal and command -> when
// hc keeps a message back while the person has unsent text in that chat, for a minute at least: the app must not
// give up on it first (it does after 30 seconds unless told), or a message still on its way reads as failed.
const HELD = 600_000, HOLD_HINT = 2_000;

const again = (address, command) => Date.now() - (sent.get(`${address} ${command}`) ?? 0) < AGAIN;

// Null when it was sent just now already; otherwise what went wrong, or "".
export async function sendOnce(address, command) {
  const key = `${address} ${command}`;
  if (again(address, command)) return null;
  sent.set(key, Infinity); // on its way, however long it waits for a draft
  const r = await exec("hc", ["send", address, command], { timeout: HELD }).catch((e) => ({ code: 1, stderr: String(e) }));
  if (r.code) sent.delete(key); else sent.set(key, Date.now());
  return r.code ? reason(r) : "";
}

// Why hc couldn't, in words: it says it as {"error": {"kind", "message"}}.
function reason(r) {
  const text = (r.stderr || r.stdout || "").trim();
  let e = null;
  try { e = JSON.parse(text).error; } catch {}
  if (["finished", "not_found"].includes(e?.kind)) return "Not sent: that session has ended.";
  return e?.message || text ? `Not sent: ${e?.message || text}` : "Not sent: the shepherd couldn't be reached.";
}

// Orders are stored in shared("mine.orders") keyed by "<folder> <version> <kind>" (kind: plan | start | recover).
// Each entry: { id, kind, going, plans, canCancel, err, waits, text, who, cmd, at, hydrated }.
const ORDERS = "mine.orders", LOAD = `${Date.now()}.${Math.random()}`, SAID = 600_000;
let seq = 0;
const cleanFolder = (folder) => String(folder ?? "").replace(/[/\\]+$/, "");
const orders = () => { const x = shared(ORDERS); return x?.load === LOAD ? x.by : {}; };
const writeOrders = (by) => setShared(ORDERS, { load: LOAD, by });
const keep = (key, x) => { const { [key]: _, ...by } = orders(); writeOrders(x ? { ...by, [key]: x } : by); };
const normKind = (kind) => (kind === "start" || kind === "recover" ? kind : "plan");
const keyOf = (folder, version, kind = "plan") => `${normPath(folder)} ${version} ${normKind(kind)}`;
const waitText = (kind, who) => kind === "plan"
  ? `Waiting behind unsent text in ${who}'s chat`
  : `Waiting for your unsent text in ${who}'s chat`;

function entriesOf(folder, version) {
  const prefix = `${normPath(folder)} ${version} `;
  return Object.entries(orders())
    .filter(([k]) => k.startsWith(prefix))
    .map(([, val]) => val);
}

// What the Plan button is now: "sending", "planning" (the version's mark in roadmap.json) or null.
export function planState(folder, v) {
  const x = orders()[keyOf(folder, v.version, "plan")];
  return x?.going ? "sending" : v.planning ? "planning" : null;
}

// What a held Start order is now: "waiting", "sending" or null.
export function startState(folder, v) {
  const x = orders()[keyOf(folder, v.version, "start")];
  return x?.going ? (x.waits ? "waiting" : "sending") : null;
}

// What a held Continue/Recover order is now: "waiting", "sending" or null.
export function recoverState(folder, v) {
  const x = orders()[keyOf(folder, v.version, "recover")];
  return x?.going ? (x.waits ? "waiting" : "sending") : null;
}

// What a view shows under a version, null for nothing. Prefers an active/held order, then an error, then the newest sent note.
export function noteOf(folder, v) {
  const list = entriesOf(folder, v.version).filter((x) => {
    if (!x?.text) return false;
    return x.going || x.err || (!v.stage?.at && Date.now() - x.at < SAID) || (x.kind === "recover" && Date.now() - x.at < SAID);
  });
  if (!list.length) return null;
  list.sort((a, b) => {
    const score = (x) => (x.going ? 3 : x.err ? 2 : 1);
    const diff = score(b) - score(a);
    return diff || (b.at ?? 0) - (a.at ?? 0);
  });
  return list[0];
}

// Start asks again: clear completed error notes for start/recover. In-flight or just-sent notes stay said.
export function forget(folder, version) {
  for (const kind of ["start", "recover"]) {
    const key = keyOf(folder, version, kind), x = orders()[key];
    if (x?.err && !x.going) keep(key, null);
  }
}

// Hydrates shared("mine.orders") from `roadmap plan-send --status --json` entries across mod/window reloads.
export function hydratePlanSends(items, now = Date.now()) {
  if (!Array.isArray(items)) return false;
  const prevBy = orders();
  const nextBy = { ...prevBy };
  const seen = new Set();
  for (const item of items) {
    if (!item?.folder || !item?.version) continue;
    const kind = normKind(item.kind);
    const key = keyOf(item.folder, item.version, kind);
    seen.add(key);
    const prev = prevBy[key];
    const who = item.name || "the shepherd";
    const cmd = item.command || `/${kind === "plan" ? "plan-version" : "deliver"} ${item.version}`;
    if (item.status === "sending") {
      const started = Number(item.startedAt) || prev?.at || now;
      const waits = now - started >= HOLD_HINT;
      nextBy[key] = {
        id: prev?.id ?? ++seq,
        kind,
        going: true,
        plans: kind === "plan",
        canCancel: true,
        hydrated: true,
        waits,
        who,
        cmd,
        text: waits ? waitText(kind, who) : (prev?.text ?? ""),
        at: started,
      };
    } else if (item.status === "sent") {
      const doneAt = Number(item.finishedAt) || now;
      const warn = kind === "plan" && item.warning ? `, but the roadmap doesn't show it: ${item.warning}` : "";
      nextBy[key] = {
        id: prev?.id ?? ++seq,
        kind,
        going: false,
        plans: kind === "plan",
        canCancel: false,
        hydrated: true,
        err: false,
        waits: false,
        who,
        cmd,
        text: `Sent ${cmd} to ${who}${warn}`,
        at: doneAt,
      };
    } else if (item.status === "failed") {
      const doneAt = Number(item.finishedAt) || now;
      nextBy[key] = {
        id: prev?.id ?? ++seq,
        kind,
        going: false,
        plans: kind === "plan",
        canCancel: false,
        hydrated: true,
        err: true,
        waits: false,
        who,
        cmd,
        text: item.error || "Not sent: the shepherd couldn't be reached.",
        at: doneAt,
      };
    }
  }
  for (const [key, val] of Object.entries(prevBy)) {
    if (val?.going && !seen.has(key) && (val.hydrated || now - val.at > 5_000)) {
      delete nextBy[key];
    }
  }
  const changed = JSON.stringify(prevBy) !== JSON.stringify(nextBy);
  if (changed) writeOrders(nextBy);
  return changed;
}

// Polls `roadmap plan-send --status --json` unconditionally from Bar.init(cx) so in-flight Plan/Start/Recover sends survive reloads.
export class SendWatch {
  busy = false;

  tick(cx) {
    if (this.busy || checking()) return;
    this.busy = true;
    cx.spawn(async (cx) => {
      try {
        const r = await exec(helper(), ["roadmap", "plan-send", "--status", "--json"]).catch(() => null);
        if (!r || r.code) return;
        let items = null;
        try { items = JSON.parse((r.stdout || "").trim() || "[]"); } catch { return; }
        if (hydratePlanSends(items, Date.now())) cx.notify?.();
      } finally {
        this.busy = false;
      }
    });
  }
}

// Stops a held detached `roadmap plan-send` worker cleanly for any kind (plan | start | recover).
export function cancelOrder(folder, version, kind, cx) {
  const k = normKind(kind);
  const key = keyOf(folder, version, k);
  keep(key, null);
  cx?.notify?.();
  const args = ["roadmap", "plan-send", version, "--cancel", "--folder", cleanFolder(folder)];
  if (k !== "plan") args.push("--kind", k);
  cx.spawn(async (cx) => {
    await exec(helper(), args).catch(() => null);
    cx.notify?.();
  });
}

export function cancelPlan(folder, version, cx) {
  return cancelOrder(folder, version, "plan", cx);
}

// An order about a version to its shepherd, from a button. No `term`: no shepherd runs. It never says Sent before hc has.
export function order({ folder, version, term, name, skill, kind, command: customCommand }, cx) {
  const k = normKind(kind ?? (skill === "plan-version" ? "plan" : "start"));
  const key = keyOf(folder, version, k);
  const who = name || "the shepherd";
  if (!term) {
    keep(key, { id: ++seq, kind: k, plans: k === "plan", err: true, canCancel: false, text: "No running shepherd for this project.", at: Date.now() });
    cx?.notify?.();
    return;
  }
  const existing = orders()[key];
  if (existing?.going) return;
  const cmd = customCommand || `${term.program?.key === "codex" ? "$" : "/"}${skill} ${version}`;
  const mine = { id: ++seq, kind: k, going: true, plans: k === "plan", canCancel: true, waits: false, who, cmd, at: Date.now() };
  const say = (x) => { if (orders()[key]?.id === mine.id) keep(key, { ...mine, ...x }); };
  keep(key, mine);
  cx?.notify?.();
  const args = [
    "roadmap", "plan-send", version,
    "--folder", cleanFolder(folder),
    "--terminal", term.address,
    "--command", cmd,
    "--name", who,
  ];
  if (k !== "plan") args.push("--kind", k);
  cx.spawn(async (cx) => {
    const r = await exec(helper(), args).catch((e) => ({ code: 1, stderr: String(e) }));
    if (r.code) {
      const msg = (r.stderr || r.stdout || "it couldn't be started").replace(/^arcadery: /, "").trim();
      say({ going: false, canCancel: false, err: true, text: `Not sent: ${msg}` });
      cx.notify?.();
    }
  });
  cx.spawn(async (cx) => {
    await cx.sleep(HOLD_HINT);
    const cur = orders()[key];
    if (cur?.id === mine.id && cur.going) {
      say({ waits: true, text: waitText(k, who) });
      cx.notify?.();
    }
  });
}
