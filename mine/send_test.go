package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestSendOrderNotes verifies mods/arcadery/send.js directly in Node:
// Plan, Start, and Recover all delegate to the detached cancellable worker with per-kind state
// isolation, hold hints, duplicate-click suppression, custom recover command override, and reload hydration.
func TestSendOrderNotes(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	sendPath, err := filepath.Abs(filepath.Join("..", "mods", "arcadery", "send.js"))
	if err != nil {
		t.Fatal(err)
	}
	envPath, err := filepath.Abs(filepath.Join("..", "mods", "arcadery", "env.js"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	src, err := os.ReadFile(sendPath)
	if err != nil {
		t.Fatal(err)
	}
	envSrc, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	stub := `
export const store = new Map();
export const pending = [];
export const calls = [];
export function appHome() { return "/fake-home"; }
export function checking() { return false; }
export function shared(k) { return store.get(k); }
export function setShared(k, v) { store.set(k, v); }
export function exec(cmd, args, opts) {
  calls.push({ cmd, args, opts });
  return new Promise((resolve) => pending.push({ cmd, args, resolve }));
}
`
	if err := os.WriteFile(filepath.Join(dir, "herdr.mjs"), []byte(stub), 0o644); err != nil {
		t.Fatal(err)
	}
	envPatched := strings.Replace(string(envSrc), `from "herdr";`, `from "./herdr.mjs";`, 1)
	if err := os.WriteFile(filepath.Join(dir, "env.mjs"), []byte(envPatched), 0o644); err != nil {
		t.Fatal(err)
	}
	patched := string(src)
	const origImport = `from "herdr";`
	if !strings.Contains(patched, origImport) {
		t.Fatalf("unexpected import in %s", sendPath)
	}
	patched = strings.Replace(patched, origImport, `from "./herdr.mjs";`, 1)
	patched = strings.Replace(patched, `from "./env.js";`, `from "./env.mjs";`, 1)
	if err := os.WriteFile(filepath.Join(dir, "send.mjs"), []byte(patched), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "send_reloaded.mjs"), []byte(patched), 0o644); err != nil {
		t.Fatal(err)
	}
	harness := `
import assert from "node:assert/strict";
import { pending, calls } from "./herdr.mjs";
import { SendWatch, cancelOrder, cancelPlan, forget, noteOf, order, planState, recoverState, startState } from "./send.mjs";
import { SendWatch as ReloadedWatch, noteOf as reloadedNoteOf, planState as reloadedPlanState, recoverState as reloadedRecoverState, startState as reloadedStartState } from "./send_reloaded.mjs";

const timers = [];
const cx = {
  spawn(fn) {
    const taskCx = {
      sleep(ms) { return new Promise((resolve) => timers.push({ ms, resolve })); },
      notify() {},
    };
    Promise.resolve().then(() => fn(taskCx));
  },
};
const flush = async () => { for (let i = 0; i < 6; i++) await Promise.resolve(); };
const advance = async (ms) => {
  const run = timers.splice(0).filter((t) => t.ms <= ms);
  for (const t of run) t.resolve();
  await flush();
};

const termA = { address: "t1", program: { key: "agy" } };
const v1 = { version: "1.1.0" };

// 1) Held Start delegates to roadmap plan-send --kind start, suppresses duplicate clicks, and never flips planState().
order({ folder: "/proj-a", version: "1.1.0", term: termA, name: "Alpha", skill: "solo" }, cx);
order({ folder: "/proj-a", version: "1.1.0", term: termA, name: "Alpha", skill: "solo" }, cx);
await flush();
assert.equal(calls.length, 1, "same-tick duplicate Start must not run twice");
assert.equal(startState("/proj-a", v1), "sending");
assert.equal(planState("/proj-a", v1), null, "held Start must never flip planState");
const startCall = pending.shift();
assert.ok(startCall.args.includes("plan-send") && startCall.args.includes("--kind") && startCall.args.includes("start"), "Start must use plan-send --kind start: " + JSON.stringify(startCall.args));
startCall.resolve({ code: 0, stdout: "" });
await flush();

await advance(2_000);
assert.equal(startState("/proj-a", v1), "waiting");
let note = noteOf("/proj-a", v1);
assert.ok(note && note.waits && note.canCancel && note.kind === "start" && note.text.includes("Waiting for your unsent text in Alpha's chat"), "expected Start waiting note: " + JSON.stringify(note));

// Repeating forget + Start while held leaves waiting state intact.
forget("/proj-a", "1.1.0");
order({ folder: "/proj-a", version: "1.1.0", term: termA, name: "Alpha", skill: "solo" }, cx);
await flush();
assert.equal(calls.length, 1, "repeat Start while held must be suppressed");
assert.equal(startState("/proj-a", v1), "waiting");
assert.equal(noteOf("/proj-b", v1), null, "project B must not see project A note");

// Cancel Start invokes --cancel --kind start and restores state immediately.
cancelOrder("/proj-a", "1.1.0", "start", cx);
await flush();
assert.equal(startState("/proj-a", v1), null);
const cancelStartCall = pending.shift();
assert.deepEqual(cancelStartCall.args, ["roadmap", "plan-send", "1.1.0", "--cancel", "--folder", "/proj-a", "--kind", "start"]);
cancelStartCall.resolve({ code: 0, stdout: "cancelled\n" });
await flush();

// 2) Recover uses --kind recover and custom command override.
order({ folder: "/proj-a", version: "1.1.0", term: termA, name: "Alpha", skill: "solo", kind: "recover", command: "Continue 1.1.0 from build round 2" }, cx);
await flush();
assert.equal(recoverState("/proj-a", v1), "sending");
assert.equal(planState("/proj-a", v1), null);
assert.equal(startState("/proj-a", v1), null);
const recCall = pending.shift();
assert.ok(recCall.args.includes("--kind") && recCall.args.includes("recover") && recCall.args.includes("Continue 1.1.0 from build round 2"), "Recover must pass --kind recover and custom command: " + JSON.stringify(recCall.args));
recCall.resolve({ code: 0, stdout: "" });
await flush();

// 3) Plan delegates to roadmap plan-send (legacy, no --kind), survives reload, and isolates from Start/Recover.
order({ folder: "/proj-a", version: "1.1.0", term: termA, name: "Alpha", skill: "plan-version" }, cx);
await flush();
assert.equal(planState("/proj-a", v1), "sending");
const planCall = pending.shift();
assert.ok(planCall.args.includes("plan-send") && !planCall.args.includes("--kind"), "Plan must remain backwards-compatible: " + JSON.stringify(planCall.args));
planCall.resolve({ code: 0, stdout: "" });
await flush();

const watcher = new ReloadedWatch();
const startedAt = Date.now() - 3_000;
watcher.tick(cx);
await flush();
const statusCall = pending.shift();
assert.deepEqual(statusCall.args, ["roadmap", "plan-send", "--status", "--json"]);
statusCall.resolve({ code: 0, stdout: JSON.stringify([
  { folder: "/proj-a", version: "1.1.0", kind: "start", status: "sending", name: "Alpha", command: "/solo 1.1.0", startedAt },
  { folder: "/proj-a", version: "1.1.0", kind: "recover", status: "sending", name: "Alpha", command: "Continue 1.1.0", startedAt },
]) });
await flush();
assert.equal(reloadedPlanState("/proj-a", v1), null, "start/recover hydration must not flip planState");
assert.equal(reloadedStartState("/proj-a", v1), "waiting");
assert.equal(reloadedRecoverState("/proj-a", v1), "waiting");

// Hydrate plan sent & failed + cancelPlan.
watcher.tick(cx);
await flush();
pending.shift().resolve({ code: 0, stdout: JSON.stringify([
  { folder: "/proj-a", version: "1.1.0", status: "sent", name: "Alpha", command: "/plan-version 1.1.0", startedAt, finishedAt: Date.now() },
]) });
await flush();
assert.equal(reloadedPlanState("/proj-a", v1), null);
note = reloadedNoteOf("/proj-a", v1);
assert.ok(note && !note.err && !note.waits && note.text.includes("Sent /plan-version 1.1.0 to Alpha"), "expected Sent note: " + JSON.stringify(note));

cancelPlan("/proj-a", "1.1.0", cx);
await flush();
const cancelCall = pending.shift();
assert.deepEqual(cancelCall.args, ["roadmap", "plan-send", "1.1.0", "--cancel", "--folder", "/proj-a"]);
cancelCall.resolve({ code: 0, stdout: "cancelled\n" });
await flush();

// Missing shepherd shows clear error cleanly.
order({ folder: "/proj-c", version: "1.1.0", term: null, name: "Gamma", skill: "solo", kind: "recover" }, cx);
await flush();
note = noteOf("/proj-c", v1);
assert.ok(note && note.err && note.text.includes("No running shepherd for this project."), "expected missing shepherd note: " + JSON.stringify(note));

console.log("OK");
`
	if err := os.WriteFile(filepath.Join(dir, "test.mjs"), []byte(harness), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, filepath.Join(dir, "test.mjs"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node send.js test failed: %v\n%s", err, out)
	}

	// Regression test for R1 blocking finding: Roadmap and Delivery MUST NOT hide recover error/sent
	// notes when recoverState() is null (e.g., "No running shepherd for this project.").
	for _, rel := range []string{"roadmap.js", "diagram.js"} {
		viewPath := filepath.Join("..", "mods", "arcadery", rel)
		viewSrc, err := os.ReadFile(viewPath)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(viewSrc), `!(st && note.kind === "recover")`) {
			t.Fatalf("%s still hides recover error notes whenever stage is set", rel)
		}
		if !strings.Contains(string(viewSrc), `!(Boolean(recoverOrder) && note.kind === "recover")`) {
			t.Fatalf("%s must suppress recover notes only while recoverOrder is active", rel)
		}
	}
}
