package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var namedImport = regexp.MustCompile(`(?m)^import \{([^}]*)\} from "([^"]+)";$`)

// TestWorkingJS runs working.js, stage.js and runner.js of mods/arcadery in Node: when the helper is asked for the
// subagents at work, and what a version's badge says then. What they import of the app is a stand-in.
func TestWorkingJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node is not installed, and CI must run this test rather than skip it")
		}
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	real := map[string]bool{"env": true, "stage": true, "working": true, "runner": true}
	stubs := map[string]map[string]bool{}
	for name := range real {
		src := namedImport.ReplaceAllStringFunc(readFile(t, filepath.Join("..", "mods", "arcadery", name+".js")), func(line string) string {
			m := namedImport.FindStringSubmatch(line)
			from := strings.TrimSuffix(strings.TrimPrefix(m[2], "./"), ".js")
			if from != "herdr" && !real[from] {
				if stubs[from] == nil {
					stubs[from] = map[string]bool{}
				}
				for _, x := range strings.Split(m[1], ",") {
					stubs[from][strings.TrimSpace(x)] = true
				}
			}
			return fmt.Sprintf("import {%s} from \"./%s.mjs\";", m[1], from)
		})
		writeFile(t, filepath.Join(dir, name+".mjs"), src)
	}
	for from, names := range stubs {
		src := ""
		for name := range names {
			if name == "pickWay" {
				src += "export const pickWay = (args) => (globalThis.onPickWay ? globalThis.onPickWay(args) : null);\n"
				continue
			}
			src += "export const " + name + " = () => null;\n"
		}
		writeFile(t, filepath.Join(dir, from+".mjs"), src)
	}
	writeFile(t, filepath.Join(dir, "herdr.mjs"), workingStub)
	writeFile(t, filepath.Join(dir, "test.mjs"), workingHarness)
	out, err := exec.Command(node, filepath.Join(dir, "test.mjs")).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "WORKING_OK") {
		t.Fatalf("%v\n%s", err, out)
	}
}

const workingStub = `
export const store = new Map(), calls = [], app = { visible: true, answer: null, status: "idle" };
export const exec = (cmd, args) => { calls.push(args); return new Promise((resolve, reject) => { app.answer = resolve; app.fail = reject; }); };
export const shared = (k) => store.get(k), setShared = (k, v) => store.set(k, v);
export const window = () => ({ visible: app.visible });
export const checking = () => false, appHome = () => "/app", home = () => "/home";
export const spaces = () => [{ id: "s", folder: "/p", tabs: [] }], panes = () => [], terminals = () => [], run = () => null;
export const agents = () => [{ space: "s", tab_name: "Shepherd", status: app.status }];
export const readTextFile = async () => null, watchFolder = async () => [];
`

const workingHarness = `
import assert from "node:assert/strict";
import { app, calls, store } from "./herdr.mjs";
import { publishStage } from "./stage.mjs";
import { readWorking, shownStage, workingOf } from "./working.mjs";
import { StartBox, driverOf, stageBadge } from "./runner.mjs";

const t = { working: "WORKING", accent: "ACCENT", blocked: "BLOCKED", muted: "MUTED" };
const stage = { at: "build", round: 1, way: "solo" };
const version = (version, way, at) => ({ version, way, status: "planned", ...(at ? { stage: { at } } : {}) });
const reply = (names, extra = {}) => ({ code: 0, stdout: JSON.stringify({ schema: 1, versions: [{ folder: "/p", version: "1.2.0", known: true, shared_with: [], working: names.map((name) => ({ name, workflow: true })), done: 0, ...extra }] }) });
const ask = async (answer, folders = ["/p", "/q"]) => { const p = readWorking(folders); app.answer(answer); await p; };
const badge = (s = stage) => stageBadge(t, "/p", "1.2.0", s);
const before = badge();
assert.equal(before.color, "ACCENT");

// Nothing is asked without a running Solo version, or while the window is hidden.
publishStage("/p", { versions: [version("1.1.0", "flock", "build"), version("1.2.0", "solo")] });
await readWorking(["/p"]);
publishStage("/p", { versions: [version("1.1.0", "flock", "build"), version("1.2.0", "solo", "build")] });
app.visible = false;
await readWorking(["/p"]);
assert.equal(calls.length, 0);
app.visible = true;

// A Solo version that isn't the first one is asked for; its project only.
await ask(reply(["a", ""], { done: 4, shared_with: ["1.3.0"] }));
assert.deepEqual(calls, [["roadmap", "working", "--json", "--folder", "/p"]]);
let b = badge();
assert.ok(b.text.endsWith(" · Build · 2 working, 4 done"), b.text);
assert.equal(b.color, "WORKING");
assert.match(b.tip, /^a\nA subagent\nShared with 1\.3\.0: /);
assert.equal(driverOf("/p", "1.2.0", stage).mode, "orchestrator");
assert.equal(workingOf("/p", "1.1.0"), null);
await ask(reply(["a"]));
assert.ok(badge().text.endsWith(" · 1 working"), badge().text);

// Waiting for the person wins.
b = badge({ ...stage, waiting: "a word" });
assert.equal(b.color, "BLOCKED");
assert.ok(!b.text.includes("1 working"), b.text);

// Never twice at once.
const slow = readWorking(["/p"]), n = calls.length;
await readWorking(["/p"]);
assert.equal(calls.length, n);
app.answer(reply(["a"]));
await slow;

// The number goes when the answer fails, is of another schema, isn't known, or has nobody at work.
for (const gone of [{ code: 1, stdout: "" }, { code: 0, stdout: "{" }, { code: 0, stdout: JSON.stringify({ ...JSON.parse(reply(["a"]).stdout), schema: 2 }) }, reply([], { known: false }), reply([], { done: 3 })]) {
  await ask(reply(["a"]));
  assert.ok(workingOf("/p", "1.2.0"));
  await ask(gone);
  assert.deepEqual(badge(), before);
}
await ask(reply(["a"]));
const broken = readWorking(["/p"]);
app.fail(new Error("gone"));
await broken;
assert.deepEqual(badge(), before);

// And when no Solo version runs any more.
await ask(reply(["a"]));
publishStage("/p", { versions: [version("1.2.0", "solo")] });
await readWorking(["/p"]);
assert.deepEqual(badge(), before);

// Line and Overview pick a Solo version with working agents behind a Flock one, and Waiting still wins.
publishStage("/p", { versions: [version("1.1.0", "flock", "build"), version("1.2.0", "solo", "build")] });
await ask(reply(["a", "b"]));
let shown = shownStage("/p", store.get("mine.stages")["/p"]);
assert.equal(shown.version, "1.2.0");
publishStage("/p", { versions: [{ version: "1.1.0", way: "flock", status: "planned", stage: { at: "build", waiting: "answer" } }, version("1.2.0", "solo", "build")] });
shown = shownStage("/p", store.get("mine.stages")["/p"]);
assert.equal(shown.version, "1.1.0");

// StartBox drops a late press answer after switching projects to another box of the same version.
{
  const box = new StartBox();
  let captured = null, started = false, resolvePick = null;
  globalThis.onPickWay = (args) => { captured = args; return new Promise((r) => { resolvePick = r; }); };
  const cx = { spawn(fn) { Promise.resolve().then(() => fn(cx)); }, notify() {} };
  box.project = "/proj-a";
  box.text = "r1";
  box.show("1.0.0", cx);
  box.pick("solo", () => { started = true; }, cx);
  for (let i = 0; i < 10; i++) await Promise.resolve();
  assert.equal(captured.folder, "/proj-a");
  assert.equal(captured.still(), true);
  // Switch panel to project B, which also has 1.0.0, and open its box before A's answer arrives.
  box.project = "/proj-b";
  box.show("1.0.0", cx);
  assert.equal(captured.still(), false);
  resolvePick({ sent: false, modeSet: false, reasons: ["stale clash"] });
  for (let i = 0; i < 10; i++) await Promise.resolve();
  assert.equal(started, false);
  assert.equal(box.wrong, null);
}
console.log("WORKING_OK");
`

// The app cuts a render off after about a quarter of a second, and each of these goes through every terminal with
// its whole start command: done for every row, the Roadmap panel stayed empty.
func TestRoadmapRowsLookNobodyUp(t *testing.T) {
	src := readFile(t, filepath.Join("..", "mods", "arcadery", "roadmap.js"))
	_, row, ok := strings.Cut(src, "\n  version(t, v, more, lead, cx) {")
	row, _, end := strings.Cut(row, "\n  }\n")
	if !ok || !end {
		t.Fatal("no version() in roadmap.js")
	}
	for _, slow := range []string{"decisions(", "shepherdOf(", "this.leadName(", "led(", "terminals("} {
		if strings.Contains(row, slow) {
			t.Errorf("version() calls %s) for every row: look it up once in render()", slow)
		}
	}
}

// Both panels draw through drawn(), so a cut-off draw is noticed, and ask for another from their start.
func TestPanelsDrawAgainAfterACut(t *testing.T) {
	for _, panel := range []string{"roadmap.js", "diagram.js"} {
		src := readFile(t, filepath.Join("..", "mods", "arcadery", panel))
		if n := strings.Count(src, "?.alive"); n == 0 {
			t.Errorf("%s: a version that Pipeline carries must count as begun before its first step", panel)
		}
		for _, line := range []string{"  render(cx) { return drawn(this, () => this.draw(cx)); }", "    drawAgain(this, cx);"} {
			if strings.Count(src, line) != 1 {
				t.Errorf("%s: want one %q", panel, line)
			}
		}
	}
}
