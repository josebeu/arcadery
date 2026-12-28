package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestRoadmapWatchAndPlanningRecovery verifies mods/arcadery/stage.js and planning.js directly in Node:
// - atomic replaceFile temp files (.mine-*) never drop roadmap.json updates
// - unrelated folder events never drop a roadmap.json rename during debounce
// - watchFolder rejection backs off, reloads, and re-subscribes instead of dying permanently
// - StageWatch.tick(cx) unconditionally syncs roadmap.json even without watch events
// - PlanWatch.see() refreshes stage/planning state even when disk already cleared planning
// - watchRoadmap exposes and clears the active watch handle via setWatch on cancellation
func TestRoadmapWatchAndPlanningRecovery(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	stagePath, err := filepath.Abs(filepath.Join("..", "mods", "arcadery", "stage.js"))
	if err != nil {
		t.Fatal(err)
	}
	planPath, err := filepath.Abs(filepath.Join("..", "mods", "arcadery", "planning.js"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()

	herdrStub := `
export const store = new Map();
export const files = new Map();
export const execCalls = [];
export const watchWaiters = [];
export const watchHistory = [];
let rejectNextWatch = false;

export function appHome() { return "/fake-home"; }
export function checking() { return false; }
export function shared(k) { return store.get(k); }
export function setShared(k, v) { store.set(k, v); }
export async function readTextFile(path) {
  if (!files.has(path)) throw new Error("ENOENT: " + path);
  return files.get(path);
}
export async function exec(cmd, args, opts) {
  execCalls.push({ cmd, args, opts });
  return { code: 0, stdout: "", stderr: "" };
}
export function failNextWatch() { rejectNextWatch = true; }
export function watchFolder(folder) {
  let resolveFn, rejectFn;
  let cancelled = false;
  const p = new Promise((resolve, reject) => {
    resolveFn = resolve;
    rejectFn = reject;
  });
  const entry = {
    folder,
    cancelled: false,
    resolve: (paths) => resolveFn(paths),
    reject: (err) => rejectFn(err),
  };
  p.cancel = () => {
    cancelled = true;
    entry.cancelled = true;
    const idx = watchWaiters.indexOf(entry);
    if (idx !== -1) watchWaiters.splice(idx, 1);
    resolveFn([]);
  };
  watchHistory.push(entry);
  if (rejectNextWatch) {
    rejectNextWatch = false;
    Promise.resolve().then(() => {
      if (!cancelled) rejectFn(new Error("watch reclaimed"));
    });
  } else {
    watchWaiters.push(entry);
  }
  return p;
}
`
	asksStub := `
let list = [];
export function setDecisions(v) { list = v; }
export function decisions() { return list; }
`
	leadsStub := `
let byFolder = new Map();
export function setShepherd(folder, val) { byFolder.set(folder, val); }
export function shepherdOf(folder) { return byFolder.get(folder) ?? null; }
`
	if err := os.WriteFile(filepath.Join(dir, "herdr.mjs"), []byte(herdrStub), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "asks.mjs"), []byte(asksStub), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "leads.mjs"), []byte(leadsStub), 0o644); err != nil {
		t.Fatal(err)
	}

	envPath, err := filepath.Abs(filepath.Join("..", "mods", "arcadery", "env.js"))
	if err != nil {
		t.Fatal(err)
	}
	envSrc, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	envPatched := strings.Replace(string(envSrc), `from "herdr";`, `from "./herdr.mjs";`, 1)
	if err := os.WriteFile(filepath.Join(dir, "env.mjs"), []byte(envPatched), 0o644); err != nil {
		t.Fatal(err)
	}

	stageSrc, err := os.ReadFile(stagePath)
	if err != nil {
		t.Fatal(err)
	}
	stagePatched := strings.Replace(string(stageSrc), `from "herdr";`, `from "./herdr.mjs";`, 1)
	stagePatched = strings.Replace(stagePatched, `from "./env.js";`, `from "./env.mjs";`, 1)
	if err := os.WriteFile(filepath.Join(dir, "stage.mjs"), []byte(stagePatched), 0o644); err != nil {
		t.Fatal(err)
	}

	planSrc, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	planPatched := strings.Replace(string(planSrc), `from "herdr";`, `from "./herdr.mjs";`, 1)
	planPatched = strings.Replace(planPatched, `from "./env.js";`, `from "./env.mjs";`, 1)
	planPatched = strings.Replace(planPatched, `from "./asks.js";`, `from "./asks.mjs";`, 1)
	planPatched = strings.Replace(planPatched, `from "./leads.js";`, `from "./leads.mjs";`, 1)
	planPatched = strings.Replace(planPatched, `from "./stage.js";`, `from "./stage.mjs";`, 1)
	if err := os.WriteFile(filepath.Join(dir, "planning.mjs"), []byte(planPatched), 0o644); err != nil {
		t.Fatal(err)
	}

	harness := `
import assert from "node:assert/strict";
import { store, files, execCalls, watchWaiters, watchHistory, failNextWatch, setShared, shared } from "./herdr.mjs";
import { setShepherd } from "./leads.mjs";
import { StageWatch, refreshRoadmap, watchRoadmap } from "./stage.mjs";
import { PlanWatch } from "./planning.mjs";

const timers = [];
let notifies = 0;
const makeCx = () => ({
  spawn(fn) {
    const taskCx = {
      sleep(ms) { return new Promise((resolve) => timers.push({ ms, resolve })); },
      notify() { notifies++; },
    };
    Promise.resolve().then(() => fn(taskCx));
  },
  sleep(ms) { return new Promise((resolve) => timers.push({ ms, resolve })); },
  notify() { notifies++; },
});
const flush = async () => { for (let i = 0; i < 12; i++) await Promise.resolve(); };
const advance = async (ms) => {
  const ready = [];
  for (let i = timers.length - 1; i >= 0; i--) {
    if (timers[i].ms <= ms) ready.push(timers.splice(i, 1)[0]);
  }
  for (const t of ready.reverse()) t.resolve();
  await flush();
};

const planningMap = (ver) => JSON.stringify({
  project: "Arcadery",
  current: "0.8.0",
  versions: [
    { version: "0.8.0", name: "Base", status: "current", specs: [] },
    { version: ver, name: "Next", status: "planned", planning: "2026-12-27T18:55:00Z", specs: [] },
  ],
});
const readyMap = (ver) => JSON.stringify({
  project: "Arcadery",
  current: "0.8.0",
  versions: [
    { version: "0.8.0", name: "Base", status: "current", specs: [] },
    { version: ver, name: "Next", status: "planned", ready: true, specs: [] },
  ],
});

const cx = makeCx();

// (a) Atomic replaceFile (.mine-* temp file followed by rename to roadmap.json): must NOT drop update!
const folderA = "/proj-a";
files.set(folderA + "/roadmap.json", planningMap("0.9.0"));
let activeA = true;
let handleA = null;
let loadsA = 0;
let lastMapA = null;
const loadA = async () => {
  loadsA++;
  lastMapA = JSON.parse(files.get(folderA + "/roadmap.json"));
};
cx.spawn(async (tcx) => {
  await loadA();
  await watchRoadmap(folderA, tcx, loadA, {
    isActive: () => activeA,
    setWatch: (h) => { handleA = h; },
  });
});
await flush();
assert.equal(loadsA, 1);
assert.ok(handleA, "setWatch must receive active FolderWatch handle");
assert.equal(watchWaiters.length, 1);

// Emit .mine-XXXXXX while roadmap.json is atomically renamed to ready: true during the brief settle window.
const w1 = watchWaiters.shift();
files.set(folderA + "/roadmap.json", readyMap("0.9.0"));
w1.resolve([folderA + "/.mine-123456"]);
await flush();
await advance(50);
assert.equal(loadsA, 2, "atomic .mine-* event must reload roadmap.json after settle");
assert.equal(lastMapA.versions[1].ready, true, "reloaded map must reflect ready: true");
assert.equal(lastMapA.versions[1].planning, undefined, "reloaded map must clear planning");

// (b) Unrelated file event while roadmap.json changes during debounce: must still reload after debounce.
assert.equal(watchWaiters.length, 1);
const w2 = watchWaiters.shift();
w2.resolve([folderA + "/HANDOFF.md"]);
await flush();
files.set(folderA + "/roadmap.json", planningMap("0.9.1"));
await advance(250);
assert.equal(loadsA, 3, "unrelated event must still check roadmap.json after debounce");
assert.equal(lastMapA.versions[1].version, "0.9.1");

// (c) watchFolder rejects once (reclaimed idle watch): must back off, reload, and re-subscribe instead of dying.
failNextWatch();
const w3 = watchWaiters.shift();
files.set(folderA + "/roadmap.json", readyMap("0.9.1"));
w3.resolve([folderA + "/roadmap.json"]);
await flush();
assert.equal(loadsA, 4);
// Next watchFolder rejected immediately; advance past retry backoff.
files.set(folderA + "/roadmap.json", readyMap("0.9.2"));
await advance(2_000);
assert.equal(loadsA, 5, "watchRoadmap must reload after watchFolder rejection backoff");
assert.equal(lastMapA.versions[1].version, "0.9.2");
assert.equal(watchWaiters.length, 1, "watchRoadmap must re-subscribe after watchFolder rejection");

// (f) Cancelling via setWatch handle when isActive() turns false stops cleanly and does not call onChange.
activeA = false;
const prevLoadsA = loadsA;
handleA.cancel();
await flush();
assert.equal(loadsA, prevLoadsA, "cancelled watcher must not call onChange");

// (g) Rapid folder switch A -> B -> C while A is in settle sleep MUST NOT clobber B's handle (even with a plain setWatch).
const folderB = "/tmp/fake-project-b";
const folderC = "/tmp/fake-project-c";
files.set(folderB + "/roadmap.json", readyMap("1.0.0"));
files.set(folderC + "/roadmap.json", readyMap("2.0.0"));
let currentFolder = folderA;
let followGen = 0;
let currentWatch = null;
const cancelledHandles = [];
function startFollow(folder, guarded = false) {
  const gen = ++followGen;
  currentFolder = folder;
  if (currentWatch) {
    cancelledHandles.push(currentWatch);
    currentWatch.cancel();
    currentWatch = null;
  }
  const done = watchRoadmap(folder, cx, async () => {}, {
    isActive: () => followGen === gen && currentFolder === folder,
    setWatch: guarded
      ? (w) => {
          if (followGen === gen && currentFolder === folder) currentWatch = w;
          else w?.cancel?.();
        }
      : (w) => { currentWatch = w; },
    settleMs: 50,
    debounceMs: 250,
    retryMs: 2_000,
  });
  return done;
}

const doneA1 = startFollow(folderA);
await flush();
const wA1 = watchWaiters.shift();
// Trigger temp-file event on A so A enters 50ms settle sleep.
wA1.resolve([folderA + "/.mine-999999"]);
await flush();
// While A is sleeping, switch to B.
const doneB = startFollow(folderB);
await flush();
const handleB = currentWatch;
assert.ok(handleB, "B must install its FolderWatch handle");
// Let A wake from settle sleep and exit watchRoadmap.
await advance(50);
await doneA1;
assert.equal(currentWatch, handleB, "exiting A watcher must not clobber B's watch handle");
// Switching B -> C must cancel B's handle (zero leak).
const doneC = startFollow(folderC);
await flush();
await doneB;
assert.ok(cancelledHandles.includes(handleB), "switching B -> C must cancel B's FolderWatch handle");
const handleC = currentWatch;
assert.ok(handleC && handleC !== handleB, "C must hold its own watch handle");

// (h) Rapid A -> B -> A switch while first A is sleeping must not clobber second A's handle.
const doneA2 = startFollow(folderA);
await flush();
await doneC;
const wA2 = watchWaiters.shift();
wA2.resolve([folderA + "/.mine-888888"]);
await flush();
const doneB2 = startFollow(folderB);
await flush();
const doneA3 = startFollow(folderA);
await flush();
await doneB2;
const handleA3 = currentWatch;
assert.ok(handleA3, "second A must install its FolderWatch handle");
await advance(50);
await doneA2;
assert.equal(currentWatch, handleA3, "stale A watcher must not clobber newer A watcher's handle");
// Clean up A3.
followGen++;
currentFolder = null;
handleA3.cancel();
await flush();
await doneA3;

// (d) StageWatch.tick(cx) unconditionally syncs roadmap.json even without watch events.
const panFolder = "/fake-home/mine/pan";
files.set(panFolder + "/roadmap.json", planningMap("0.9.0"));
const sw = new StageWatch();
sw.tick(cx);
await flush();
assert.equal(shared("mine.planning")?.[panFolder]?.[0]?.version, "0.9.0", "StageWatch.tick must populate mine.planning");
assert.equal(shared("mine.stages")?.[panFolder]?.ready, undefined);

// Disk updates to ready: true with ZERO watchFolder events firing.
files.set(panFolder + "/roadmap.json", readyMap("0.9.0"));
sw.tick(cx);
await flush();
assert.equal(shared("mine.planning")?.[panFolder], undefined, "StageWatch.tick must clear mine.planning without watch events");
assert.equal(shared("mine.stages")?.[panFolder]?.ready, true, "StageWatch.tick must publish ready: true without watch events");

// (e) PlanWatch.see() forces refreshRoadmap after --over even when disk already matched cached text while mine.planning was stale.
await refreshRoadmap(panFolder, { force: true }); // cache now holds readyMap("0.9.0")
setShared("mine.planning", { [panFolder]: [{ version: "0.9.0", since: "2020-01-01T00:00:00Z" }] });
setShared("mine.stages", { [panFolder]: { version: "0.9.0", next: true, name: "Next" } });
setShepherd(panFolder, { status: "idle" });
const pw = new PlanWatch();
// Seed quiet map past 60s so PlanWatch.see runs --over immediately.
pw.quiet.set(panFolder + " 0.9.0", Date.now() - 120_000);
await pw.see({ folder: panFolder, version: "0.9.0", since: "2020-01-01T00:00:00Z" });
assert.ok(execCalls.some((c) => c.args.includes("planning") && c.args.includes("--over")), "PlanWatch.see must run planning --over");
assert.equal(shared("mine.planning")?.[panFolder], undefined, "PlanWatch.see must force-clear stale mine.planning");
assert.equal(shared("mine.stages")?.[panFolder]?.ready, true, "PlanWatch.see must force-converge mine.stages");

console.log("OK");
`
	if err := os.WriteFile(filepath.Join(dir, "run.mjs"), []byte(harness), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, filepath.Join(dir, "run.mjs")).CombinedOutput()
	if err != nil {
		t.Fatalf("node watch harness failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "OK") {
		t.Fatalf("unexpected output: %s", out)
	}
}
