package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestSendOrderNotes verifies mods/arcadery/send.js directly in Node against the two round-3 review
// findings: a repeated Go Solo / Send the Flock order preserves the held "Not sent yet" note,
// and an order's result stays keyed per (folder, version) across project switches.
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
	// Stub the "herdr" module that mods/arcadery/send.js & env.js import, rewriting only the import specifiers.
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
	// Second copy simulates a mod reload (fresh module instance with a new LOAD token, sharing herdr store).
	if err := os.WriteFile(filepath.Join(dir, "send_reloaded.mjs"), []byte(patched), 0o644); err != nil {
		t.Fatal(err)
	}
	harness := `
import assert from "node:assert/strict";
import { pending, calls } from "./herdr.mjs";
import { SendWatch, cancelPlan, forget, noteOf, order, planState } from "./send.mjs";
import { SendWatch as ReloadedWatch, noteOf as reloadedNoteOf, planState as reloadedPlanState } from "./send_reloaded.mjs";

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

// 1) Repeated Go Solo while held keeps "Not sent yet", and double-click in same tick doesn't fake Sent.
order({ folder: "/proj-a", version: "1.1.0", term: termA, name: "Alpha", skill: "solo" }, cx);
order({ folder: "/proj-a", version: "1.1.0", term: termA, name: "Alpha", skill: "solo" }, cx);
await flush();
assert.equal(calls.length, 1, "same-tick duplicate must not run hc twice");
assert.equal(noteOf("/proj-a", v1), null, "must not show Sent before hc returns");

await advance(2_000);
let note = noteOf("/proj-a", v1);
assert.ok(note && note.waits && note.text.includes("Not sent yet"), "expected Not sent yet after 2s: " + JSON.stringify(note));

// Pressing Start (forget) and Go Solo again while held must leave the note intact.
forget("/proj-a", "1.1.0");
order({ folder: "/proj-a", version: "1.1.0", term: termA, name: "Alpha", skill: "solo" }, cx);
await flush();
note = noteOf("/proj-a", v1);
assert.ok(note && note.waits && note.text.includes("Not sent yet"), "repeat Go Solo erased Not sent yet: " + JSON.stringify(note));
assert.equal(calls.length, 1, "repeat Go Solo must not re-send while held");

// Switching to project B with the same version number must not show project A's note.
assert.equal(noteOf("/proj-b", v1), null, "project B leaked project A's note");

// Send fails while project B is shown; returning to project A shows the failure reason.
pending.shift().resolve({ code: 1, stderr: '{"error":{"kind":"timeout","message":"draft held too long"}}' });
await flush();
note = noteOf("/proj-a", v1);
assert.ok(note && note.err && note.text.includes("draft held too long"), "expected failure reason on return to A: " + JSON.stringify(note));
assert.equal(noteOf("/proj-b", v1), null, "project B still has no note");

// Pressing Start after an error clears the old error note.
forget("/proj-a", "1.1.0");
assert.equal(noteOf("/proj-a", v1), null, "forget should clear completed error note");

// 2) Plan delegates to roadmap plan-send, survives simulated mod reload via SendWatch, shows hold hint after 2s, and updates on sent/failed/cancel.
order({ folder: "/proj-a", version: "1.1.0", term: termA, name: "Alpha", skill: "plan-version" }, cx);
await flush();
assert.equal(planState("/proj-a", v1), "sending");
const planCall = pending.shift();
assert.ok(planCall.args.includes("plan-send"), "Plan must delegate to roadmap plan-send: " + JSON.stringify(planCall.args));
planCall.resolve({ code: 0, stdout: "" });
await flush();

// Simulate reload: fresh module has new LOAD token; before SendWatch hydrates it has no orders.
assert.equal(reloadedPlanState("/proj-a", v1), null);
const watcher = new ReloadedWatch();
const startedAt = Date.now() - 3_000;
watcher.tick(cx);
await flush();
const statusCall = pending.shift();
assert.deepEqual(statusCall.args, ["roadmap", "plan-send", "--status", "--json"]);
statusCall.resolve({ code: 0, stdout: JSON.stringify([{
  folder: "/proj-a", version: "1.1.0", status: "sending", name: "Alpha", command: "/plan-version 1.1.0", startedAt,
}]) });
await flush();
assert.equal(reloadedPlanState("/proj-a", v1), "sending", "reloaded SendWatch must hydrate sending state");
note = reloadedNoteOf("/proj-a", v1);
assert.ok(note && note.waits && note.canCancel && note.text.includes("Waiting behind unsent text in Alpha's chat"), "expected hold hint after 2s: " + JSON.stringify(note));

// Status reports sent: note updates to Sent and planState clears.
watcher.tick(cx);
await flush();
pending.shift().resolve({ code: 0, stdout: JSON.stringify([{
  folder: "/proj-a", version: "1.1.0", status: "sent", name: "Alpha", command: "/plan-version 1.1.0", startedAt, finishedAt: Date.now(),
}]) });
await flush();
assert.equal(reloadedPlanState("/proj-a", v1), null);
note = reloadedNoteOf("/proj-a", v1);
assert.ok(note && !note.err && !note.waits && note.text.includes("Sent /plan-version 1.1.0 to Alpha"), "expected Sent note: " + JSON.stringify(note));

// Status reports failed: note updates with failure reason.
watcher.tick(cx);
await flush();
pending.shift().resolve({ code: 0, stdout: JSON.stringify([{
  folder: "/proj-a", version: "1.1.0", status: "failed", name: "Alpha", command: "/plan-version 1.1.0", startedAt, finishedAt: Date.now(), error: "Not sent: draft held too long",
}]) });
await flush();
note = reloadedNoteOf("/proj-a", v1);
assert.ok(note && note.err && note.text.includes("draft held too long"), "expected failed note: " + JSON.stringify(note));

// cancelPlan invokes roadmap plan-send <v> --cancel --folder <f>.
cancelPlan("/proj-a", "1.1.0", cx);
await flush();
const cancelCall = pending.shift();
assert.deepEqual(cancelCall.args, ["roadmap", "plan-send", "1.1.0", "--cancel", "--folder", "/proj-a"]);
cancelCall.resolve({ code: 0, stdout: "cancelled\n" });
await flush();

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
}
