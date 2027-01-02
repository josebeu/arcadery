package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestOrderJS runs mods/arcadery/order.js in Node with a made-up exec and the herdr stand-ins. It covers
// which answer Start and Barrage read, when the question is asked again, which answer counts when answers
// come back out of order, and what a way press sends. CI must not skip it: without node it fails.
func TestOrderJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node is not installed, and CI must run this test rather than skip it")
		}
		t.Skip("node not installed")
	}
	orderPath, err := filepath.Abs(filepath.Join("..", "mods", "arcadery", "order.js"))
	if err != nil {
		t.Fatal(err)
	}
	envPath, err := filepath.Abs(filepath.Join("..", "mods", "arcadery", "env.js"))
	if err != nil {
		t.Fatal(err)
	}
	orderSrc, err := os.ReadFile(orderPath)
	if err != nil {
		t.Fatal(err)
	}
	envSrc, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	const herdrImport = "from \"herdr\";"
	const envImport = "from \"./env.js\";"
	files := map[string]string{
		"herdr.mjs":   orderStub,
		"env.mjs":     replaceOnce(t, string(envSrc), herdrImport, "from \"./herdr.mjs\";"),
		"drawing.mjs": replaceOnce(t, readFile(t, filepath.Join("..", "mods", "arcadery", "drawing.js")), herdrImport, "from \"./herdr.mjs\";"),
		"order.mjs":   replaceOnce(t, replaceOnce(t, string(orderSrc), herdrImport, "from \"./herdr.mjs\";"), envImport, "from \"./env.mjs\";"),
		"test.mjs":    orderHarness,
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := exec.Command(node, filepath.Join(dir, "test.mjs")).CombinedOutput()
	if err != nil {
		t.Fatalf("node order.js test failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "ORDER_OK") {
		t.Fatalf("node order.js test did not finish:\n%s", out)
	}
	t.Logf("%s", out)
}

// replaceOnce patches one import so the copy of a mod loads the stand-in beside it.
func replaceOnce(t *testing.T, src, old, next string) string {
	t.Helper()
	if strings.Count(src, old) != 1 {
		t.Fatalf("expected exactly one %q to patch for node", old)
	}
	return strings.Replace(src, old, next, 1)
}

// The herdr module as order.js sees it: exec is the made-up one, and each call waits until the test answers it.
const orderStub = `
export const store = new Map();
export const calls = [];
export const pending = [];
export const files = new Map();
export function exec(cmd, args) {
  calls.push({ cmd, args });
  return new Promise((resolve) => pending.push({ cmd, args, resolve }));
}
export function shared(k) { return store.get(k); }
export function setShared(k, v) { store.set(k, v); }
export function checking() { return false; }
export const app = { visible: true };
export const window = () => ({ visible: app.visible });
export function appHome() { return "/fake-home"; }
export async function readTextFile(p) { return files.has(p) ? files.get(p) : null; }
`

const orderHarness = `
import assert from "node:assert/strict";
import { app, calls, files, pending, store, setShared } from "./herdr.mjs";
import { drawAgain, drawn } from "./drawing.mjs";
import * as O from "./order.mjs";

const A = "/proj-a", B = "/proj-b", HOME = "/fake-home";
const flush = async () => { for (let i = 0; i < 30; i++) await Promise.resolve(); };
const cx = { spawn(fn) { Promise.resolve().then(() => fn(cx)); }, notify() {} };
const orderCall = (c) => c.args[0] === "roadmap" && c.args[1] === "order";
const modeCall = (c) => c.args[0] === "mode";
const take = (pred) => {
  const i = pending.findIndex((c) => pred(c));
  assert.notEqual(i, -1, "expected a call waiting on the helper");
  return pending.splice(i, 1)[0];
};
const reply = (obj) => ({ code: 0, stdout: JSON.stringify(obj), stderr: "" });
const failed = (stderr = "arcadery: the roadmap can't be read") => ({ code: 1, stdout: "", stderr });
const okMode = { code: 0, stdout: "", stderr: "" };
const row = (version, extra = {}) => ({ version, needs: [], needed_by: [], clashes: [], unknown: [], start: { ok: true, reasons: [] }, plan: { ok: true, reasons: [] }, barrage: "", ...extra });
const refusedRow = (version, reasons, extra = {}) => row(version, { start: { ok: false, reasons }, ...extra });
const clash = (text) => ({ kind: "clash", text });
const answer = (versions, running = []) => ({ schema: 1, most: 2, running, versions });
const orderCount = () => calls.filter(orderCall).length;

const cases = [];
const test = (name, fn) => cases.push({ name, fn });
const reset = () => { store.clear(); calls.length = 0; pending.length = 0; files.clear(); };
const always = () => true;
const said = (lines) => lines.map((l) => l.label + " " + l.versions.map((v) => v.version).join(" "));

test("asks once on first look, shows checking, then the answer; the same inputs ask nothing", async () => {
  O.refreshStartable(A, "r1", cx, always);
  await flush();
  assert.equal(orderCount(), 1);
  assert.deepEqual(calls.find(orderCall).args, ["roadmap", "order", "--json", "--folder", A]);
  assert.equal(O.startableNow(A).state, "checking");
  const waiting = O.startLook(A, "1.3.2", { show: true });
  assert.equal(waiting.enabled, false);
  assert.equal(waiting.text, "Checking what runs");
  take(orderCall).resolve(reply(answer([row("1.3.2")])));
  await flush();
  assert.equal(O.startableNow(A).state, "ok");
  assert.equal(O.startLook(A, "1.3.2", { show: true }).enabled, true);
  O.refreshStartable(A, "r1", cx, always);
  await flush();
  assert.equal(orderCount(), 1, "same roadmap, runners and mode: no new question");
});

test("asks again when roadmap.json, a runner or the mode changes, and not for another project's runner", async () => {
  const ask = async (text) => {
    O.refreshStartable(A, text, cx, always);
    await flush();
    take(orderCall).resolve(reply(answer([row("1.3.2")])));
    await flush();
  };
  await ask("r1");
  assert.equal(orderCount(), 1);
  await ask("r2");
  assert.equal(orderCount(), 2, "roadmap.json changed");
  setShared("mine.runs", [{ folder: A, version: "1.3.1", alive: true, state: "railgun" }]);
  await ask("r2");
  assert.equal(orderCount(), 3, "a runner appeared");
  setShared("mine.runs", [{ folder: A, version: "1.3.1", alive: false, state: "" }]);
  await ask("r2");
  assert.equal(orderCount(), 4, "the runner ended");
  setShared("mine.runs", [
    { folder: A, version: "1.3.1", alive: false, state: "" },
    { folder: B, version: "9.9.9", alive: true, state: "railgun" },
  ]);
  O.refreshStartable(A, "r2", cx, always);
  await flush();
  assert.equal(orderCount(), 4, "a runner in another project changes nothing here");
  setShared("mine.startMode", "flock");
  await ask("r2");
  assert.equal(orderCount(), 5, "the mode changed");
  files.set(HOME + "/mine/mode", "solo\n");
  await O.readStartMode(cx);
  await ask("r2");
  assert.equal(orderCount(), 6, "the mode file changed");
});

test("a question that never came back is asked again, not left checking", async () => {
  O.refreshStartable(A, "r1", cx, always);
  await flush();
  take(orderCall);
  const stuck = store.get("mine.startable")["/proj-a"];
  setShared("mine.startable", { "/proj-a": { ...stuck, at: 0 } });
  O.refreshStartable(A, "r1", cx, always);
  await flush();
  assert.equal(orderCount(), 2, "the stale question is asked again");
});

test("the roadmap's text stays out of shared state, and one changed character still asks again", async () => {
  const long = "roadmap ".repeat(20000);
  O.refreshStartable(A, long, cx, always);
  await flush();
  take(orderCall).resolve(reply(answer([row("1.3.2")])));
  await flush();
  assert.ok(JSON.stringify([...store]).length < 2000, "shared state holds the roadmap");
  const at = orderCount();
  O.refreshStartable(A, long, cx, always);
  await flush();
  assert.equal(orderCount(), at);
  O.refreshStartable(A, long.slice(0, 9) + "X" + long.slice(10), cx, always);
  await flush();
  assert.equal(orderCount(), at + 1);
});

test("the text is never gone through character by character: a render that long is cut off by the app", async () => {
  let steps = 0;
  const was = String.prototype.charCodeAt;
  String.prototype.charCodeAt = function (i) { steps++; return was.call(this, i); };
  try {
    O.refreshStartable(A, "roadmap ".repeat(100000), cx, always);
    await flush();
  } finally {
    String.prototype.charCodeAt = was;
  }
  assert.equal(orderCount(), 1);
  assert.ok(steps < 1000, steps + " steps");
});

test("the answer stays out of shared state, however many versions it has", async () => {
  O.refreshStartable(A, "r1", cx, always);
  await flush();
  const many = Array.from({ length: 200 }, (_, i) => row("1.3." + i, { clashes: [{ version: "1.4.0", paths: ["a/long/path/to/some/file.go"] }] }));
  take(orderCall).resolve(reply(answer(many)));
  await flush();
  assert.equal(O.startLook(A, "1.3.199", { show: true }).enabled, true);
  assert.ok(JSON.stringify([...store]).length < 2000, "shared state holds the answer");
});

test("two panels with an older and a newer text keep one mark for each", async () => {
  const sigs = [];
  for (const text of ["old", "new", "old", "new"]) {
    O.refreshStartable(A, text, cx, always);
    await flush();
    take(orderCall).resolve(reply(answer([row("1.3.2")])));
    await flush();
    sigs.push(store.get("mine.startable")[Object.keys(store.get("mine.startable"))[0]].sig);
  }
  assert.equal(new Set(sigs).size, 2);
});

test("Plan is off while a version it can't run beside runs or what it needs hasn't shipped, and says why", async () => {
  O.refreshStartable(A, "r1", cx, always);
  await flush();
  assert.deepEqual(O.planLook(A, "1.3.2"), { show: true, enabled: false, tip: "Checking what runs" });
  const why = [clash("1.3.1 is being built and changes a.go too"), { kind: "needs", text: "it needs 1.3.1 (A-2 comes after A-1)" }];
  take(orderCall).resolve(reply(answer([row("1.3.2", { plan: { ok: false, reasons: why } }), row("1.3.3")])));
  await flush();
  assert.deepEqual(O.planLook(A, "1.3.2"), { show: true, enabled: false, tip: "1.3.1 is being built and changes a.go too\nIt needs 1.3.1 (A-2 comes after A-1)" });
  assert.deepEqual(O.planLook(A, "1.3.3"), { show: true, enabled: true, tip: "" });
  O.refreshStartable(A, "r2", cx, always);
  await flush();
  assert.equal(O.planLook(A, "1.3.3").enabled, true, "asking again doesn't make the button blink");
  take(orderCall).resolve(failed());
  await flush();
  assert.equal(O.planLook(A, "1.3.2").enabled, true, "nobody knows: the helper decides when it is sent");
});

test("a version that Barrage carries, without a step yet, offers neither Start nor Plan and blames no check", async () => {
  O.refreshStartable(A, "r1", cx, always);
  await flush();
  const begun = { ok: false, reasons: [] };
  take(orderCall).resolve(reply(answer([row("1.3.2", { start: begun, plan: begun })], ["1.3.2"])));
  await flush();
  assert.equal(O.startLook(A, "1.3.2", { show: true }).show, false);
  assert.equal(O.planLook(A, "1.3.2").show, false);
  O.refreshStartable(A, "r2", cx, always);
  await flush();
  assert.equal(O.startLook(A, "1.3.2", { show: true }).show, false, "nor while it is asked again");
  take(orderCall).resolve(reply(answer([row("1.3.2", { start: begun, plan: begun })], ["1.3.2"])));
  await flush();
  const press = O.pickWay({ folder: A, text: "r2", version: "1.3.2", way: "solo", cx, go: () => assert.fail("it started") });
  await flush();
  take(orderCall).resolve(reply(answer([row("1.3.2", { start: begun, plan: begun })], ["1.3.2"])));
  assert.deepEqual((await press).reasons, ["1.3.2 has begun already"]);
});

test("a draw the app cut off is asked for again until one gets to its end, and only while the window is seen", () => {
  let tick = null, asked = 0;
  const part = {}, on = { timer: { every: (_ms, fn) => { tick = () => fn({ notify() { asked++; } }); } } };
  drawAgain(part, on);
  tick();
  assert.equal(asked, 0, "nothing was drawn yet");
  assert.throws(() => drawn(part, () => { throw new Error("interrupted"); }));
  app.visible = false;
  tick();
  assert.equal(asked, 0);
  app.visible = true;
  tick();
  tick();
  assert.equal(asked, 2);
  assert.equal(drawn(part, () => "drawn"), "drawn");
  tick();
  assert.equal(asked, 2, "a whole draw ends it");
});

test("nothing is asked without a folder", () => {
  O.refreshStartable("", "r1", cx, always);
  O.retryStartable(null, "r1", cx, always);
  assert.equal(orderCount(), 0);
});

test("a failed question disables Start with its sentence, asks nothing by itself, and Try again asks anew", async () => {
  O.refreshStartable(A, "r1", cx, always);
  await flush();
  take(orderCall).resolve(failed());
  await flush();
  assert.equal(O.startableNow(A).state, "failed");
  const look = O.startLook(A, "1.3.2", { show: true });
  assert.deepEqual([look.enabled, look.text, look.retry], [false, "Couldn't check whether it can start", true]);
  O.refreshStartable(A, "r1", cx, always);
  await flush();
  assert.equal(orderCount(), 1, "a failed answer is not asked again by itself");
  O.retryStartable(A, "r1", cx, always);
  await flush();
  take(orderCall).resolve(reply(answer([row("1.3.2")])));
  await flush();
  assert.equal(O.startLook(A, "1.3.2", { show: true }).enabled, true);
});

test("a good answer is not kept after a failing command", async () => {
  O.refreshStartable(A, "r1", cx, always);
  await flush();
  take(orderCall).resolve(reply(answer([row("1.3.2", { clashes: [{ version: "1.3.5", paths: ["a.go"] }] })])));
  await flush();
  assert.deepEqual(said(O.linesFor(A, "1.3.2", [])), ["Can't run beside 1.3.5"]);
  O.refreshStartable(A, "r2", cx, always);
  await flush();
  take(orderCall).resolve(failed());
  await flush();
  assert.deepEqual(O.linesFor(A, "1.3.2", []), []);
  assert.equal(O.startableNow(A).answer, null);
  assert.equal(O.startLook(A, "1.3.2", { show: true }).enabled, false);
});

test("no JSON, schema 2 and a missing list are all failed answers", async () => {
  const bad = [
    { code: 0, stdout: "done\n", stderr: "" },
    reply({ schema: 2, versions: [row("1.3.2")] }),
    reply({ schema: 1 }),
  ];
  for (const b of bad) {
    O.retryStartable(A, "r1", cx, always);
    await flush();
    take(orderCall).resolve(b);
    await flush();
    assert.equal(O.startableNow(A).state, "failed", JSON.stringify(b));
    assert.equal(O.startLook(A, "1.3.2", { show: true }).enabled, false);
  }
});

test("answers that arrive in the wrong order: only the latest question's answer stays", async () => {
  for (const newerFirst of [true, false]) {
    reset();
    O.refreshStartable(A, "r1", cx, always);
    await flush();
    O.refreshStartable(A, "r2", cx, always);
    await flush();
    const older = take(orderCall), newer = take(orderCall);
    const olderAnswer = reply(answer([refusedRow("1.3.2", [clash("1.3.1 is being built and changes a.go too")])]));
    const newerAnswer = reply(answer([row("1.3.2")]));
    if (newerFirst) {
      newer.resolve(newerAnswer);
      await flush();
      older.resolve(olderAnswer);
    } else {
      older.resolve(olderAnswer);
      await flush();
      assert.equal(O.startableNow(A).state, "checking", "the older answer is dropped when it arrives");
      newer.resolve(newerAnswer);
    }
    await flush();
    assert.equal(O.startLook(A, "1.3.2", { show: true }).enabled, true, "newerFirst=" + newerFirst);
  }
});

test("an answer that arrives after the panel moved to another project is dropped, and A is asked again on return", async () => {
  let shown = A;
  O.refreshStartable(A, "rA", cx, () => shown === A);
  await flush();
  shown = B;
  O.refreshStartable(B, "rB", cx, () => shown === B);
  await flush();
  const toA = take((c) => orderCall(c) && c.args[4] === A);
  const toB = take((c) => orderCall(c) && c.args[4] === B);
  toB.resolve(reply(answer([row("2.0.0")])));
  toA.resolve(reply(answer([row("1.3.2")])));
  await flush();
  assert.equal(O.startableNow(A).answer, null, "the first project's answer is not kept");
  assert.equal(O.startLook(B, "1.3.2", { show: true }).enabled, false, "B has no answer of A's");
  assert.equal(O.startLook(B, "2.0.0", { show: true }).enabled, true);
  shown = A;
  O.refreshStartable(A, "rA", cx, () => shown === A);
  await flush();
  assert.equal(calls.filter((c) => orderCall(c) && c.args[4] === A).length, 2, "A is asked again");
});

test("a way press asks anew and refuses Barrage when the answer now names a reason, with the panel not asking by itself", async () => {
  O.refreshStartable(A, "r1", cx, always);
  await flush();
  take(orderCall).resolve(reply(answer([row("1.3.2")])));
  await flush();
  assert.equal(O.startLook(A, "1.3.2", { show: true }).enabled, true);
  assert.equal(O.barrageLook(A, "1.3.2").enabled, true);
  const sent = [];
  const press = O.pickWay({ folder: A, text: "r1", version: "1.3.2", way: "barrage", cx, still: always, go: (w, v) => sent.push([w, v]) });
  await flush();
  take(orderCall).resolve(reply(answer([row("1.3.2", { barrage: "Pipeline is running 1.3.1" })], ["1.3.1"])));
  const r = await press;
  assert.equal(r.sent, false);
  assert.deepEqual(r.reasons, ["Pipeline is running 1.3.1"]);
  assert.deepEqual(sent, []);
  assert.equal(calls.filter(modeCall).length, 0, "the mode is unchanged");
  assert.equal(orderCount(), 2, "one question by the panel, one by the press");
});

test("a press asks, then sets the mode, then starts: nothing starts before the mode is set", async () => {
  const sent = [];
  const press = O.pickWay({ folder: A, text: "r1", version: "1.3.2", way: "solo", cx, still: always, go: (w, v) => sent.push([w, v]) });
  await flush();
  take(orderCall).resolve(reply(answer([row("1.3.2")])));
  await flush();
  assert.deepEqual(sent, [], "nothing is started before the mode is set");
  take(modeCall).resolve(okMode);
  const r = await press;
  assert.equal(r.sent, true);
  assert.deepEqual(sent, [["solo", "1.3.2"]]);
  assert.deepEqual(calls.map((c) => c.args[0]), ["roadmap", "mode"]);
  assert.deepEqual(calls.find(modeCall).args, ["mode", "solo"]);
});

test("Barrage is refused while the answer names its reason; Solo and Flock go with the same answer", async () => {
  const withBarrage = reply(answer([row("1.3.2", { barrage: "Pipeline is running 1.3.1" })], ["1.3.1"]));
  for (const way of ["solo", "flock"]) {
    const sent = [];
    const press = O.pickWay({ folder: A, text: "r1", version: "1.3.2", way, cx, still: always, go: (w, v) => sent.push([w, v]) });
    await flush();
    take(orderCall).resolve(withBarrage);
    await flush();
    take(modeCall).resolve(okMode);
    assert.equal((await press).sent, true, way);
    assert.deepEqual(sent, [[way, "1.3.2"]]);
  }
  const sent = [];
  const press = O.pickWay({ folder: A, text: "r1", version: "1.3.2", way: "barrage", cx, still: always, go: (w, v) => sent.push([w, v]) });
  await flush();
  take(orderCall).resolve(withBarrage);
  const r = await press;
  assert.equal(r.sent, false);
  assert.deepEqual(r.reasons, ["Pipeline is running 1.3.1"]);
  assert.deepEqual(sent, []);
  assert.equal(calls.filter(modeCall).length, 2, "only the two that went set a mode");
});

test("a version that may not start, a failing question, and a version no longer open all send nothing and say why", async () => {
  const sent = [];
  const go = (w, v) => sent.push(v);
  const clashed = reply(answer([refusedRow("1.3.2", [clash("1.3.1 is being built and changes mine/roadmap.go too")])], ["1.3.1"]));
  let press = O.pickWay({ folder: A, text: "r1", version: "1.3.2", way: "solo", cx, still: always, go });
  await flush();
  take(orderCall).resolve(clashed);
  let r = await press;
  assert.deepEqual([r.sent, r.reasons], [false, ["1.3.1 is being built and changes mine/roadmap.go too"]]);
  press = O.pickWay({ folder: A, text: "r1", version: "1.3.2", way: "solo", cx, still: always, go });
  await flush();
  take(orderCall).resolve(failed());
  r = await press;
  assert.deepEqual([r.sent, r.reasons], [false, ["Couldn't check whether it can start"]]);
  press = O.pickWay({ folder: A, text: "r1", version: "1.3.2", way: "solo", cx, still: always, go });
  await flush();
  take(orderCall).resolve(reply(answer([row("1.3.9")])));
  r = await press;
  assert.deepEqual([r.sent, r.reasons], [false, ["1.3.2 isn't open on the roadmap any more"]]);
  assert.deepEqual(sent, []);
  assert.equal(calls.filter(modeCall).length, 0);
});

test("a second press while the first is under way sends nothing more", async () => {
  const sent = [];
  const go = (w, v) => sent.push([w, v]);
  const first = O.pickWay({ folder: A, text: "r1", version: "1.3.2", way: "solo", cx, still: always, go });
  const second = await O.pickWay({ folder: A, text: "r1", version: "1.3.2", way: "solo", cx, still: always, go });
  assert.equal(second.busy, true);
  assert.equal(orderCount(), 1);
  await flush();
  take(orderCall).resolve(reply(answer([row("1.3.2")])));
  await flush();
  take(modeCall).resolve(okMode);
  assert.equal((await first).sent, true);
  assert.deepEqual(sent, [["solo", "1.3.2"]]);
  assert.equal(calls.filter(modeCall).length, 1);
});

test("a mode that can't be set sends nothing and says so", async () => {
  const sent = [];
  const press = O.pickWay({ folder: A, text: "r1", version: "1.3.2", way: "solo", cx, still: always, go: (w, v) => sent.push(v) });
  await flush();
  take(orderCall).resolve(reply(answer([row("1.3.2")])));
  await flush();
  take(modeCall).resolve({ code: 1, stdout: "", stderr: "arcadery: the roadmap is being written" });
  const r = await press;
  assert.deepEqual([r.sent, r.reasons], [false, ["Your mode couldn't be set: the roadmap is being written"]]);
  assert.equal(r.modeSet, false);
  assert.deepEqual(sent, []);
});

test("a panel that moved away while the press was checked sets no mode and sends nothing", async () => {
  let shown = A;
  const sent = [];
  const press = O.pickWay({ folder: A, text: "r1", version: "1.3.2", way: "solo", cx, still: () => shown === A, go: (w, v) => sent.push(v) });
  await flush();
  shown = B;
  take(orderCall).resolve(reply(answer([row("1.3.2")])));
  const r = await press;
  assert.equal(r.sent, false);
  assert.deepEqual(sent, []);
  assert.equal(calls.filter(modeCall).length, 0);
});

test("Start is disabled with every reason in its tooltip, one line each, and hidden when the panel says so", async () => {
  O.refreshStartable(A, "r1", cx, always);
  await flush();
  take(orderCall).resolve(reply(answer([refusedRow("1.3.2", [
    clash("1.3.1 is being built and changes mine/roadmap.go too"),
    { kind: "needs", text: "1.3.2 needs\nARC-198 first" },
  ])], ["1.3.1"])));
  await flush();
  const look = O.startLook(A, "1.3.2", { show: true });
  assert.equal(look.enabled, false);
  assert.deepEqual(look.reasons, ["1.3.1 is being built and changes mine/roadmap.go too", "1.3.2 needs ARC-198 first"]);
  assert.equal(look.tip, look.reasons.join("; "));
  assert.equal(O.startLook(A, "1.3.2", { show: false }).show, false);
});

test("an opened version shows Needs, Needed by and one Can't run beside, leaving out the version named under Start", async () => {
  const seven = ["a.go", "b.go", "c.go", "d.go", "e.go", "f.go", "g.go"];
  O.refreshStartable(A, "r1", cx, always);
  await flush();
  take(orderCall).resolve(reply(answer([
    refusedRow("1.3.2", [clash("1.3.1 is being built and changes mine/roadmap.go too")], {
      needs: [{ spec: "ARC-166", on: "ARC-198", version: "1.3.0" }],
      needed_by: ["1.3.4"],
      clashes: [{ version: "1.3.1", paths: ["mine/roadmap.go"] }, { version: "1.3.4", paths: seven }],
    }),
  ], ["1.3.1"])));
  await flush();
  const look = O.startLook(A, "1.3.2", { show: true });
  const lines = O.linesFor(A, "1.3.2", look.reasons);
  assert.deepEqual(said(lines), ["Needs 1.3.0", "Needed by 1.3.4", "Can't run beside 1.3.4"]);
  assert.equal(lines[0].versions[0].tip, "ARC-166 comes after ARC-198");
  assert.equal(lines[2].versions[0].tip, ["Both change", ...seven].join("\n"), "the tooltip has every path");
  O.refreshStartable(A, "r2", cx, always);
  await flush();
  take(orderCall).resolve(reply(answer([row("1.3.2")])));
  await flush();
  assert.deepEqual(O.linesFor(A, "1.3.2", []), [], "nothing to say: no lines");
});

test("a version is named in a reason by its whole name: 1.3.10 does not name 1.3.1", async () => {
  O.refreshStartable(A, "r1", cx, always);
  await flush();
  take(orderCall).resolve(reply(answer([refusedRow("1.3.2", [{ kind: "clash", text: "1.3.10 is being built and changes a.go too" }], {
    clashes: [{ version: "1.3.1", paths: ["a.go"] }],
  })], ["1.3.10"])));
  await flush();
  const lines = O.linesFor(A, "1.3.2", O.startLook(A, "1.3.2", { show: true }).reasons);
  assert.deepEqual(said(lines), ["Can't run beside 1.3.1"]);
});

test("Plan shows on a version that isn't ready or begun; Start only when ready, free and not busy", () => {
  assert.equal(O.planShows({ status: "planned", ready: false, begun: false }), true);
  assert.equal(O.planShows({ status: "proposed", ready: false, begun: false }), true);
  assert.equal(O.planShows({ status: "planned", ready: true, begun: false }), false);
  assert.equal(O.planShows({ status: "planned", ready: false, begun: true }), false);
  assert.equal(O.planShows({ status: "released", ready: false, begun: false }), false);
  const go = { status: "planned", ready: true, begun: false, busy: false, continueOn: false };
  assert.equal(O.startShows(go), true);
  assert.equal(O.startShows({ ...go, busy: true }), false);
  assert.equal(O.startShows({ ...go, continueOn: true }), false);
  assert.equal(O.startShows({ ...go, begun: true }), false);
  assert.equal(O.startShows({ ...go, ready: false }), false);
  assert.equal(O.startShows({ ...go, status: "current" }), false);
});

test("Barrage is disabled with its reason while the answer names one", async () => {
  O.refreshStartable(A, "r1", cx, always);
  await flush();
  take(orderCall).resolve(reply(answer([row("1.3.2", { barrage: "Pipeline is running 1.3.1" })], ["1.3.1"])));
  await flush();
  assert.deepEqual(O.barrageLook(A, "1.3.2"), { enabled: false, why: "Pipeline is running 1.3.1" });
  O.refreshStartable(A, "r2", cx, always);
  await flush();
  take(orderCall).resolve(reply(answer([row("1.3.2")])));
  await flush();
  assert.deepEqual(O.barrageLook(A, "1.3.2"), { enabled: true, why: "" });
});

test("press overtaken by a newer refusal re-asks and sends nothing", async () => {
  let sent = false;
  const press = O.pickWay({ folder: A, text: "r1", version: "1.3.2", way: "solo", cx, still: always, go: () => { sent = true; } });
  await flush();
  const first = take(orderCall);
  // Roadmap changes while the press's check is in flight, and the newer question refuses.
  O.refreshStartable(A, "r2", cx, always);
  await flush();
  take(orderCall).resolve(reply(answer([refusedRow("1.3.2", [clash("1.3.1 changes a.go")])], ["1.3.1"])));
  await flush();
  // Now the press's older check answers ok: it must NOT obey the overtaken answer.
  first.resolve(reply(answer([row("1.3.2")])));
  await flush();
  take(orderCall).resolve(reply(answer([refusedRow("1.3.2", [clash("1.3.1 changes a.go")])], ["1.3.1"])));
  const r = await press;
  assert.equal(r.sent, false);
  assert.ok(!r.modeSet);
  assert.equal(sent, false);
  assert.equal(calls.filter(modeCall).length, 0);
  assert.ok(r.reasons.length > 0);
});

// A press or a panel waiting on a helper call the test never answered would end the process with no word.
const watchdog = setTimeout(() => { console.log("FAIL the harness waited on a helper call that was never answered"); process.exit(1); }, 10000);
(async () => {
  const failures = [];
  for (const c of cases) {
    reset();
    try {
      await c.fn();
    } catch (e) {
      failures.push(c.name + ": " + (e && e.message));
    }
  }
  clearTimeout(watchdog);
  if (failures.length) {
    for (const f of failures) console.log("FAIL " + f);
    process.exitCode = 1;
  } else {
    console.log("ORDER_OK " + cases.length + " cases");
  }
})();
`
