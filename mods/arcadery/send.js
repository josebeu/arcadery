// Types a command into an agent's session. A second click, here or on the same thing elsewhere, is
// the same order: two sends at once would even run into one line ("/deliver 1.0.0/deliver 1.0.0").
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

// What became of the last order about a version, for every view and whichever project they show meanwhile, by
// "<folder> <version>": { going, plans, canCancel, err, waits, text, at, hydrated }.
// Non-Plan orders live only for this load; Plan orders are backed by `roadmap plan-send` and hydrated across reloads by SendWatch.
const ORDERS = "mine.orders", LOAD = `${Date.now()}.${Math.random()}`, SAID = 600_000;
let seq = 0;
const cleanFolder = (folder) => String(folder ?? "").replace(/[/\\]+$/, "");
const orders = () => { const x = shared(ORDERS); return x?.load === LOAD ? x.by : {}; };
const writeOrders = (by) => setShared(ORDERS, { load: LOAD, by });
const keep = (key, x) => { const { [key]: _, ...by } = orders(); writeOrders(x ? { ...by, [key]: x } : by); };
const keyOf = (folder, version) => `${normPath(folder)} ${version}`;

// What the Plan button is now: "sending", "planning" (the version's mark in roadmap.json) or null.
export function planState(folder, v) {
  const x = orders()[keyOf(folder, v.version)];
  return x?.going && x.plans ? "sending" : v.planning ? "planning" : null;
}

// What a view shows under a version, null for nothing. That something was sent is old news after a while, and once the version is under way.
export function noteOf(folder, v) {
  const x = orders()[keyOf(folder, v.version)];
  return x?.text && (x.going || x.err || !v.stage?.at && Date.now() - x.at < SAID) ? x : null;
}

// Start asks again: what went wrong last time is over. An order on its way, or just sent, stays said.
export function forget(folder, version) {
  const key = keyOf(folder, version), x = orders()[key];
  if (x?.err && !x.going) keep(key, null);
}

// Hydrates shared("mine.orders") from `roadmap plan-send --status --json` entries across mod/window reloads.
export function hydratePlanSends(items, now = Date.now()) {
  if (!Array.isArray(items)) return false;
  const prevBy = orders();
  const nextBy = { ...prevBy };
  const seen = new Set();
  for (const item of items) {
    if (!item?.folder || !item?.version) continue;
    const key = keyOf(item.folder, item.version);
    seen.add(key);
    const prev = prevBy[key];
    const who = item.name || "the shepherd";
    const cmd = item.command || `/plan-version ${item.version}`;
    if (item.status === "sending") {
      const started = Number(item.startedAt) || prev?.at || now;
      const waits = now - started >= HOLD_HINT;
      nextBy[key] = {
        id: prev?.id ?? ++seq,
        going: true,
        plans: true,
        canCancel: true,
        hydrated: true,
        waits,
        text: waits ? `Waiting behind unsent text in ${who}'s chat` : (prev?.text ?? ""),
        at: started,
      };
    } else if (item.status === "sent") {
      const doneAt = Number(item.finishedAt) || now;
      const warn = item.warning ? `, but the roadmap doesn't show it: ${item.warning}` : "";
      nextBy[key] = {
        id: prev?.id ?? ++seq,
        going: false,
        plans: true,
        canCancel: false,
        hydrated: true,
        err: false,
        waits: false,
        text: `Sent ${cmd} to ${who}${warn}`,
        at: doneAt,
      };
    } else if (item.status === "failed") {
      const doneAt = Number(item.finishedAt) || now;
      nextBy[key] = {
        id: prev?.id ?? ++seq,
        going: false,
        plans: true,
        canCancel: false,
        hydrated: true,
        err: true,
        waits: false,
        text: item.error || "Not sent: the shepherd couldn't be reached.",
        at: doneAt,
      };
    }
  }
  for (const [key, val] of Object.entries(prevBy)) {
    if (val?.plans && val.going && !seen.has(key) && (val.hydrated || now - val.at > 5_000)) {
      delete nextBy[key];
    }
  }
  const changed = JSON.stringify(prevBy) !== JSON.stringify(nextBy);
  if (changed) writeOrders(nextBy);
  return changed;
}

// Polls `roadmap plan-send --status --json` unconditionally from Bar.init(cx) so in-flight Plan sends survive reloads.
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

// Stops a held detached `roadmap plan-send` worker cleanly.
export function cancelPlan(folder, version, cx) {
  const key = keyOf(folder, version);
  keep(key, null);
  cx?.notify?.();
  cx.spawn(async (cx) => {
    await exec(helper(), ["roadmap", "plan-send", version, "--cancel", "--folder", cleanFolder(folder)]).catch(() => null);
    cx.notify?.();
  });
}

// An order about a version to its shepherd, from a button. No `term`: no shepherd runs. It never says Sent before hc has.
export function order({ folder, version, term, name, skill }, cx) {
  const key = keyOf(folder, version), plans = skill === "plan-version";
  if (!term) { keep(key, { id: ++seq, err: true, text: "No running shepherd for this project.", at: Date.now() }); return; }
  const command = `${term.program?.key === "codex" ? "$" : "/"}${skill} ${version}`;
  if (plans) {
    const existing = orders()[key];
    if (existing?.going && existing.plans) return;
    const mine = { id: ++seq, going: true, plans: true, canCancel: true, at: Date.now() };
    const say = (x) => { if (orders()[key]?.id === mine.id) keep(key, { ...mine, ...x }); };
    keep(key, mine);
    cx.spawn(async (cx) => {
      const r = await exec(helper(), [
        "roadmap", "plan-send", version,
        "--folder", cleanFolder(folder),
        "--terminal", term.address,
        "--command", command,
        "--name", name || "the shepherd",
      ]).catch((e) => ({ code: 1, stderr: String(e) }));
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
        say({ waits: true, text: `Waiting behind unsent text in ${name || "the shepherd"}'s chat` });
        cx.notify?.();
      }
    });
    return;
  }
  if (again(term.address, command)) return; // the same order: what is said about it stands
  const mine = { id: ++seq, going: true, plans: false, at: Date.now() };
  // Another order about the same version may have come since: then that one is what is said.
  const say = (x) => { if (orders()[key]?.id === mine.id) keep(key, { ...mine, ...x }); };
  keep(key, mine);
  // Start sendOnce synchronously so its in-flight guard is set before order() returns.
  const sending = sendOnce(term.address, command);
  let back = false;
  cx.spawn(async (cx) => {
    await cx.sleep(HOLD_HINT);
    if (!back) say({ waits: true, text: `Not sent yet. It waits while there is unsent text in ${name}'s chat.` });
  });
  cx.spawn(async (cx) => {
    let end = { going: false, err: true, text: "Not sent: something went wrong." };
    try {
      const wrong = await sending;
      back = true;
      if (wrong === null) { end = null; return; }
      if (wrong) { end = { going: false, err: true, text: wrong }; return; }
      end = { going: false, text: `Sent ${command} to ${name}` };
    } finally { back = true; if (end) say(end); } // whatever went wrong, the button is back
  });
}
