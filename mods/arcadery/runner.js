// The runner of a version (`arcadery workflow`, mine/workflow.go) as the Roadmap shows it: what it is
// doing, Stop while its process lives, Continue when it is gone. Whether it lives is asked of the
// helper, never taken from the roadmap: a stage stays set when the runner's tab is closed.
import { div } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { agents, appHome, checking, exec, home, panes, readTextFile, run, setShared, shared, spaces, terminals, watchFolder, window } from "herdr";
import { STAGE_LABEL, WAYS, byShepherd, modeAct, modeHelp, modeLabel, shortStage, wayName } from "./stage.js";
import { node, shownView } from "./agents.js";
import { findPan } from "./pan.js";
import { crew } from "./crew.js";
import { GLASS, GLASS_STRONG, LINE, button, display, infoIcon, mono, openModeLabelDialog, when } from "./ui.js";
import { cancelOrder, order, recoverState } from "./send.js";
import { barrageLook, pickWay } from "./order.js";
import { helper, normPath, samePath } from "./env.js";
import { readWorking, workingCount, workingOf, workingTip } from "./working.js";

const plain = (folder) => normPath(folder);
const runs = () => shared("mine.runs") ?? [];
export const runOf = (folder, version) => runs().find((r) => samePath(r.folder, folder) && r.version === version) ?? null;

// Asked by the folders the spaces have: the answer then names each project the way the views do,
// also when that is a link to the folder the runner works in.
// Arcadery's own roadmap too, so the Line over Pan shows its run.
const projects = () => [...new Set([...spaces().filter((s) => !s.machine && s.folder).map((s) => plain(s.folder)), `${appHome()}/mine/pan`])].sort();
export async function readRuns() {
  const folders = projects();
  if (!folders.length) return;
  const r = await exec(helper(), ["workflow", "status", ...folders.flatMap((f) => ["--folder", f])]).catch(() => null);
  if (!r || r.code || folders.join("\n") !== projects().join("\n")) return; // others came meanwhile: they are asked for too
  try {
    const list = JSON.parse(r.stdout);
    if (JSON.stringify(list) !== JSON.stringify(shared("mine.runs") ?? null)) setShared("mine.runs", list);
  } catch {}
}

// Run by the bar, once for all views: the runs' folder, and while one lives, its process too.
export class RunWatch {
  look(cx) {
    if (checking()) return;
    // Its tab was closed: say so at once.
    const gone = runs().some((r) => r.alive && r.terminal && !terminals().some((x) => x.address === r.terminal && x.state === "live"));
    if (gone && !this.told) cx.spawn(readRuns);
    this.told = gone;
    // A project came or went.
    const asked = projects().join("\n"), other = this.asked !== asked;
    this.asked = asked;
    if (this.on) { if (other) cx.spawn(readRuns); return; }
    this.on = true;
    cx.spawn(async (cx) => {
      for (;;) {
        if (window()?.visible) await readRuns();
        await cx.sleep(runs().some((r) => r.alive) ? 5_000 : 30_000);
      }
    });
    cx.spawn(async (cx) => {
      for (;;) {
        await readWorking(projects());
        await cx.sleep(5_000);
      }
    });
    cx.spawn(async (cx) => {
      for (;;) {
        try { await watchFolder(`${home()}/.cache/mine/runs`); } catch { await cx.sleep(30_000); continue; }
        await readRuns();
        await cx.sleep(500);
      }
    });
  }
}

const escapeRe = (s) => String(s ?? "").replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

// Finds who is actually driving a version right now:
//   "railgun"      — live `arcadery workflow` runner
//   "orchestrator" — live matching step worker (e.g. "Review 1.12.15 R3 (Grok)"), shepherd working on a step of its own (every step in Solo),
//                    or its subagents at work while it waits for them (`working`, from working.js)
//   "stopped"      — stopped runner file with Continue available, and no live agent working it
//   "idle"         — neither
export function driverOf(folder, version, stage) {
  const f = plain(folder), r = runOf(f, version);
  const isPan = f === plain(`${appHome()}/mine/pan`);
  const space = spaces().find((s) => !s.machine && plain(s.folder) === f) ?? null;
  const lead = (shared("leads") ?? []).find((l) => plain(l.folder) === f) ?? null;
  const leadName = isPan ? "Pan" : (lead?.name ?? "Shepherd");
  const tabRe = new RegExp(`^(Build|Review|Test|Ship|Live|Retro)\\s+${escapeRe(version)}\\b`, "i");
  const allHere = space ? agents().filter((a) => a.space === space.id) : [];
  const tabs = space?.tabs ?? [];
  const workerAgents = isPan
    ? crew().filter(({ tab, space: cs, agent }) => {
      if (!agent || (agent.status !== "working" && agent.status !== "blocked")) return false;
      return (tab?.named && tabRe.test(tab.name)) || tabRe.test(cs?.name ?? "");
    }).map(({ tab, agent }) => ({ ...agent, _tabName: tab?.named ? tab.name : undefined }))
    : allHere.filter((a) => {
      const tab = tabs.find((x) => x.id === a.tab);
      return tab?.named && tabRe.test(tab.name) && (a.status === "working" || a.status === "blocked");
    });
  const chief = isPan
    ? findPan()
    : allHere.find((a) => a.tab_name === "Shepherd" || a.tab_name === "Orchestrator" || (lead && a.tab_name === lead.name)) ?? null;
  const chiefWorking = Boolean(stage?.at && byShepherd(stage.at, stage.way) && chief && (chief.status === "working" || chief.status === "blocked"));
  if (r?.alive && r.state !== "taken") return { mode: "railgun", label: modeLabel("barrage"), who: modeLabel("barrage"), run: r, agents: workerAgents, lead, space };
  const working = stage?.at && stage.way === "solo" ? workingOf(f, version) : null;
  if (workerAgents.length > 0 || chiefWorking || working) {
    const who = workerAgents.length
      ? workerAgents.map((a) => a._tabName ?? tabs.find((x) => x.id === a.tab)?.name ?? a.program?.name ?? "Worker").join(", ")
      : leadName;
    return { mode: "orchestrator", label: leadName, who, run: r, agents: workerAgents, lead, space, working };
  }
  if (r?.continue) return { mode: "stopped", label: "Stopped", who: "", run: r, agents: [], lead, space };
  return { mode: "idle", label: "", who: "", run: r, agents: [], lead, space };
}

// A stage's few words and its color. `stage.way` says which way it was started and only changes the words. Live runner ("railgun") uses accent; shepherd-driven
// work uses working; stopped only shows when neither is actively working.
export function stageBadge(t, folder, version, stage) {
  const way = wayName(stage), named = (text) => way ? `${way} · ${text}` : text;
  if (stage.waiting) return { text: way ? `${way} · ${shortStage({ ...stage, waiting: "" })}, waiting` : "Waiting", color: t.blocked, tip: `${shortStage({ ...stage, waiting: "" })}. ${shortStage(stage)}`, mode: "waiting" };
  const d = driverOf(folder, version, stage), step = shortStage(stage);
  if (d.mode === "railgun") return { text: `${way || modeLabel("barrage")} · ${step}`, color: t.accent, mode: "railgun" };
  if (d.working) return { text: `${way || d.label} · ${step} · ${workingCount(d.working)}`, color: t.working, tip: workingTip(d.working), mode: "orchestrator", working: d.working };
  if (d.mode === "orchestrator") return { text: `${way || d.label} · ${step}`, color: t.working, tip: `Via ${d.who}`, mode: "orchestrator" };
  if (d.mode === "stopped") return { text: named(`${step} · stopped`), color: t.muted, mode: "stopped" };
  return { text: named(step), color: t.accent, mode: "idle" };
}

const HARNESS_LABEL = { claude: "Claude Code", agy: "Antigravity", codex: "Codex", grok: "Grok Build", opencode: "OpenCode" };
const normHarness = (h) => ({ "claude-code": "claude", claude: "claude", antigravity: "agy", agy: "agy", codex: "codex", grok: "grok", opencode: "opencode" }[h] ?? h ?? null);

// Asked before a version starts, in the Roadmap panel and in Delivery: the three ways, one row each, and Cancel.
// The host says who the shepherd is and what a choice does. The way chosen is the person's mode from then on, for
// every project (`arcadery mode`, mine/on.go), and comes first the next time.
export class StartBox {
  version = null; // the one being asked about
  asking = null;  // the same, until the mode has been read
  mode = null;    // the way that is set, null when none is
  on = null;      // fallback harness from mine/on when no live shepherd is detected
  dynamic = false; // whether mine/dynamic-workflows is on
  setting = false;
  wrong = null;   // lines saying why the way wasn't started, or null
  project = null; // the folder and roadmap text the box is shown for: the answer is asked again with them
  text = null;
  opened = 0;     // counts what the box was opened or closed for: a late answer belongs to one of them
  hovered = false;

  ask(version, cx) {
    this.asking = version;
    cx.spawn(async (cx) => {
      const [rawWay, rawOn, rawDyn] = await Promise.all([
        readTextFile(`${appHome()}/mine/mode`).catch(() => null),
        readTextFile(`${appHome()}/mine/on`).catch(() => null),
        readTextFile(`${appHome()}/mine/dynamic-workflows`).catch(() => null),
      ]);
      const way = (rawWay ?? "").trim(); // null: no mode was ever set
      this.mode = WAYS[way] ? way : null;
      this.on = normHarness((rawOn ?? "").trim() || null);
      this.dynamic = (rawDyn ?? "").trim() === "on";
      if (this.asking === version) this.show(version, cx); // not when it was closed meanwhile
    });
  }
  close(cx) { this.show(null, cx); }
  // Not while the mode is being saved: it would be changed all the same, and nothing started.
  cancel(cx) { if (!this.setting) this.close(cx); }
  show(version, cx) { this.opened++; this.version = version; this.asking = this.wrong = null; this.hovered = false; cx?.notify(); }

  // The way is asked again before its mode is set or anything is sent (order.js). A refusal sends nothing,
  // leaves the mode alone and says why here.
  pick(way, start, cx) {
    if (this.setting) return;
    const version = this.version, project = this.project, opened = this.opened;
    const still = () => this.opened === opened && this.project === project;
    this.setting = true;
    this.wrong = null;
    cx.notify();
    cx.spawn(async (cx) => {
      const r = await pickWay({ folder: project, text: this.text, version, way, cx, still, go: (w, v, c) => start(w, v, c) });
      this.setting = false;
      if (r.modeSet) cx.spawn(readRuns); // the mode decides whether a run that began nothing offers Continue
      if (r.sent) { this.close(cx); return; }
      if (still() && r.reasons.length) this.wrong = ["Not started. Nothing was sent, and your mode is unchanged.", ...r.reasons];
      cx.notify();
    });
  }

  // `harness`: the shepherd's program key, or null when none runs (falls back to mine/on for capability checks).
  view(t, key, { leadName, harness, start, folder, text }) {
    this.project = folder ?? null;
    this.text = text ?? null;
    const who = leadName === "Shepherd" ? "The shepherd" : leadName, version = this.version;
    const active = normHarness(harness) ?? this.on;
    const harnessName = HARNESS_LABEL[active] ?? active;
    const noSolo = Boolean(active) && active !== "claude" && active !== "agy";
    const barName = modeLabel("barrage"), soloName = modeLabel("solo");
    // Barrage is off while the answer names why it can't run; the reason is shown in its row.
    const bar = barrageLook(this.project, version), barOff = !bar.enabled;
    const tips = {
      barrage: barOff ? bar.why : modeHelp("barrage"),
      flock: modeHelp("flock"),
      solo: noSolo
        ? `${soloName} requires Claude Code or Antigravity (currently on ${harnessName})`
        : modeHelp("solo"),
    };
    const mode = this.mode, ways = ["barrage", "flock", "solo"], pick = (way) => (cx) => this.pick(way, start, cx);
    const row = (way) => {
      const { what } = WAYS[way];
      const name = modeLabel(way);
      const act = modeAct(way);
      const unsupported = way === "solo" && noSolo;
      const off = this.setting || unsupported || (way === "barrage" && barOff);
      const filled = way === (mode ?? "barrage") && !unsupported;
      const detail = unsupported
        ? `${soloName} needs Claude Code or Antigravity (currently on ${harnessName})`
        : what;
      const extra = way === "barrage"
        ? (noSolo ? `No ${soloName} fallback while on ${harnessName}` : `Falls back to ${soloName} once if the runner breaks down`)
        : null;
      return h_flex().id(`${key}-${way}`).w_full().flex_wrap().gap(8).items_center().pt(8).border_t(1).border_color(LINE).tooltip(tips[way])
        .child(v_flex().flex_1().min_w(120).gap(2)
          .child(h_flex().flex_wrap().gap(6).items_center()
            .child(div().id(`${key}-${way}-name`).cursor_pointer().tooltip("Right-click to rename mode")
              .on_mouse_down("right", (_e, cx) => { cx.stop_propagation(); openModeLabelDialog(way); })
              .child(display(name, 12.5).text_color(unsupported ? t.dim : t.foreground)))
            .child(infoIcon(t, `${key}-${way}-info`, modeHelp(way)))
            .when(way === mode, (el) => el.child(mono("Your mode", 10.5).flex_none().px(5).py(1).rounded(4)
              .bg((unsupported ? t.muted : t.accent) + "26").text_color(unsupported ? t.muted : t.accent)))
            .when(way === "solo" && this.dynamic && active === "claude" && (mode === "solo" || mode === null), (el) => el.child(mono("Dynamic workflows", 10.5).flex_none().px(5).py(1).rounded(4)
              .bg(t.accent + "24").text_color(t.accent).tooltip("Started with dynamic workflows allowed, not that one ran.")))
            .when(unsupported, (el) => el.child(mono(`Unavailable on ${harnessName}`, 10.5).flex_none().px(5).py(1).rounded(4)
              .bg(t.blocked + "22").text_color(t.blocked))))
          .child(div().text_size(11.5).line_height("16px").text_color(unsupported ? t.dim : t.muted).whitespace_normal().child(detail))
          .when(way === "barrage" && barOff, (el) => el.child(div().text_size(11.5).line_height("16px").text_color(t.blocked).whitespace_normal().child(bar.why)))
          .when(Boolean(extra), (el) => el.child(div().text_size(11.5).line_height("16px").text_color(t.dim).whitespace_normal().child(extra)))
          .when(way === "barrage", (el) => el.child(h_flex().child(div().id(`${key}-how`).text_size(11.5).line_height("16px").text_color(t.accent).cursor_pointer()
            .hover((x) => x.opacity(0.8)).tooltip(`${barName}'s steps, limits and decisions`).accessibility_label(`How ${barName} works`)
            .on_click((_e, cx) => { cx.stop_propagation(); openFlow(); }).child("How it works")))))
        .child(way === "barrage" && filled
          ? this.fire(t, `${key}-barrage-go`, act, pick(way), off)
          : button(t, `${key}-${way}-go`, act, pick(way), { off, strong: filled, tip: unsupported ? tips.solo : undefined }));
    };
    return v_flex().id(`${key}-start-box`).w_full().p(10).gap(8).rounded(8).bg(GLASS_STRONG).border(1).border_color(t.accent)
      .on_click((_e, cx) => cx.stop_propagation())
      .child(div().text_size(12).line_height("17px").text_color(t.foreground).whitespace_normal()
        .child(`Start ${version}? This approves building, merging and deploying it.`))
      .children((mode ? [mode] : ways).map(row))
      .when(Boolean(mode), (el) => el
        .child(div().pt(8).border_t(1).border_color(LINE).text_size(11.5).line_height("16px").text_color(t.muted).whitespace_normal().child("Starting one of these makes it your mode for every project."))
        .children(ways.filter((way) => way !== mode).map(row)))
      .when(Boolean(this.wrong), (el) => el.children(this.wrong.map((line) => div().text_size(12).line_height("17px").text_color(t.blocked).whitespace_normal().child(line))))
      .child(h_flex().pt(8).border_t(1).border_color(LINE).child(button(t, `${key}-cancel`, "Cancel", (cx) => this.cancel(cx), { off: this.setting })));
  }

  // A light sweeps over it while the mouse is there; still at rest, and while it is off.
  fire(t, id, text, act, off) {
    const hovered = this.hovered && !off;
    return h_flex().id(id).h(30).px(12).flex_none().relative().overflow_hidden().items_center().rounded(6)
      .when(!off, (el) => el.cursor_pointer()).when(Boolean(off), (el) => el.opacity(0.45))
      .bg(t.solid).text_color(t.solid_foreground)
      .font_family("Plus Jakarta Sans").font_weight(700).text_size(12)
      .accessibility_label(text)
      .on_hover((h, cx) => { if (this.hovered !== h) { this.hovered = h; cx.notify(); } })
      .on_click((_e, cx) => { cx.stop_propagation(); if (!off) act(cx); })
      .child(div().absolute().top(0).bottom(0).left(-24).w(24).bg(t.solid_foreground + "33")
        .opacity(hovered ? 1 : 0)
        .transition("opacity", { duration: 140, easing: "ease-out" })
        .when(hovered, (el) => el.loop("left", { from: -24, to: 160, period: 900, easing: "ease-in-out" })))
      .child(div().relative().opacity(hovered ? 0.92 : 1).transition("opacity", { duration: 140, easing: "ease-out" }).child(text));
  }
}

// How Barrage works is a view over Pan, for every project: it remembers where the person came from.
const FLOW_FROM = "mine.flowFrom";
function openFlow() {
  setShared(FLOW_FROM, { view: shownView() ?? "main", body: node("pan-body")?.active ?? "pan-terminal" });
  run("layout.select", { stack: "stage", child: "pan-view" });
  run("layout.select", { stack: "pan-body", child: "pan-flow" });
}
export function closeFlow() {
  const from = shared(FLOW_FROM);
  run("layout.select", { stack: "pan-body", child: from?.body && from.body !== "pan-flow" ? from.body : "pan-diagram" });
  if (from?.view && from.view !== "pan-view") run("layout.select", { stack: "stage", child: from.view });
  setShared(FLOW_FROM, null);
}

// Left by any other way than Back: Pan shows again what he showed before, and Back's memory goes. Only what is
// behind the view the person is on now changes, never that view. Run by the bar on each redraw.
let leaving = false;
export function leaveFlow(cx) {
  if (node("pan-body")?.active !== "pan-flow" || shownView() === "pan-view") { leaving = false; return; }
  if (leaving) return;
  leaving = true;
  const body = shared(FLOW_FROM)?.body;
  cx.spawn(async () => {
    setShared(FLOW_FROM, null);
    run("layout.select", { stack: "pan-body", child: body && body !== "pan-flow" ? body : "pan-diagram" });
  });
}

// Each view has its own: what was clicked and not yet confirmed, and what came of it.
export class RunnerControls {
  stopping = null; // version waiting for the second click
  note = null;     // { version, text, err }

  start(folder, version, cx) {
    const f = plain(folder);
    const isPan = f === plain(`${appHome()}/mine/pan`);
    const space = spaces().find((s) => !s.machine && plain(s.folder) === f);
    if (!space && !isPan) { this.note = { version, err: true, text: "This project isn't open." }; cx.notify(); return; }
    const name = `Runner ${version}`, before = runOf(f, version);
    const argv = [helper(), "workflow", version, "--folder", f];
    const staleTabIds = !before?.alive && space
      ? (space.tabs ?? []).filter((tab) => tab.named && tab.name === name && panes().some((p) => p.tab === tab.id && p.terminal === before?.terminal)).map((tab) => tab.id)
      : [];
    // Open the new tab BEFORE closing any stale Runner tab so an Arcadery space never closes on Continue.
    if (space) {
      run("tab.new", { space: space.id, name, folder: f, argv, focus: false });
    } else {
      run("space.new", { name: "Arcadery", folder: f, tab: name, argv, focus: false });
    }
    for (const id of staleTabIds) run("tab.close", { id });
    this.note = { version, err: false, text: `Starting. It says what it does in its own tab, ${name}.` };
    cx.notify();
    cx.spawn(async (cx) => {
      for (let i = 0; i < 8 && !runOf(f, version)?.alive; i++) { await cx.sleep(1_000); await readRuns(); }
      this.note = runOf(f, version)?.alive ? null : { version, err: true, text: `It didn't start. Its tab, ${name}, says why.` };
      cx.notify();
    });
  }

  stop(folder, version, cx) {
    this.stopping = null;
    this.note = { version, err: false, text: "Stopping." };
    cx.notify();
    cx.spawn(async (cx) => {
      const r = await exec(helper(), ["workflow", "stop", version, "--folder", plain(folder)]).catch((e) => ({ code: 1, stderr: String(e) }));
      await readRuns();
      this.note = r.code ? { version, err: true, text: (r.stderr || "The runner didn't stop.").replace(/^arcadery: /, "").trim() } : null;
      cx.notify();
    });
  }

  dismiss(folder, version, cx) {
    this.stopping = null;
    this.note = { version, err: false, text: "Dismissing stopped runner." };
    cx.notify();
    cx.spawn(async (cx) => {
      const r = await exec(helper(), ["workflow", "dismiss", version, "--folder", plain(folder)]).catch((e) => ({ code: 1, stderr: String(e) }));
      await readRuns();
      this.note = r.code ? { version, err: true, text: (r.stderr || "Could not dismiss runner.").replace(/^arcadery: /, "").trim() } : null;
      cx.notify();
    });
  }

  // Single-Harness has it since Pipeline broke down: since when and why. Until it said so, only Tell again, and no Dismiss.
  taken(t, key, folder, version, told, o, r, said) {
    const at = when(o.when), waits = !o.confirmed, since = at && ` since ${at}`;
    const barName = modeLabel("barrage"), soloName = modeLabel("solo");
    const line = (text, color) => div().text_size(12).line_height("17px").text_color(color).whitespace_normal().child(text);
    return v_flex().id(`${key}-taken`).w_full().p(10).gap(8).rounded(8).bg(GLASS).border(1).border_color(LINE)
      .on_click((_e, cx) => cx.stop_propagation())
      .child(h_flex().w_full().gap(8).items_center()
        .child(div().size(7).flex_none().rounded(4).bg(waits && !r?.alive ? t.blocked : t.accent))
        .child(div().flex_1().min_w(0).text_size(12).text_color(t.muted).child(waits ? `${soloName} takes over from ${barName}${since}` : `${soloName}${since}`)))
      .child(line(`${barName} broke down in ${STAGE_LABEL[o.step] ?? o.step}: ${o.why}`, t.foreground))
      .when(Boolean(r?.waiting) && r.waiting !== told, (el) => el.child(line(`Waiting: ${r.waiting}`, t.blocked)))
      .when(waits && Boolean(r?.alive), (el) => el
        .child(line("Waiting for the shepherd to begin.", t.muted))
        .child(this.stopButtons(t, key, folder, version, r, `Stop waiting for the shepherd? Tell it again sends it the version once more. ${barName} doesn't go on.`)))
      .when(waits && !r?.alive, (el) => el.child(h_flex().w_full().child(button(t, `${key}-tell`, "Tell it again", (cx) => this.start(folder, version, cx),
        { strong: true, tip: `Sends /solo ${version} to the shepherd again. ${barName} doesn't go on` }))))
      .when(Boolean(said), (el) => el.child(said));
  }

  // Stop, which asks once more, and the runner's tab. `text` says what stopping leaves.
  stopButtons(t, key, folder, version, r, text) {
    const asking = this.stopping === version;
    return v_flex().w_full().gap(8)
      .when(asking, (el) => el.child(div().text_size(12).line_height("17px").text_color(t.foreground).whitespace_normal().child(text)))
      .child(h_flex().w_full().flex_wrap().gap(8)
        .when(!asking, (el) => el
          .child(button(t, `${key}-stop`, "Stop", (cx) => { this.stopping = version; this.note = null; cx.notify(); }, { tip: "Ends the runner. Asks once more" }))
          .when(Boolean(r.terminal), (x) => x.child(button(t, `${key}-tab`, "Show its tab", () => {
            run("layout.select", { stack: "stage", child: "main" });
            run("pane.focus", { terminal: r.terminal });
          }))))
        .when(asking, (el) => el
          .child(button(t, `${key}-stop-yes`, "Stop it", (cx) => this.stop(folder, version, cx), { strong: true }))
          .child(button(t, `${key}-stop-no`, "Keep it running", (cx) => { this.stopping = null; cx.notify(); }))));
  }

  // Recovery card for an idle in-progress Solo or Multi-Harness build (no live runner, no stage.waiting, no active worker).
  recoverView(t, key, folder, version, stage, way, { term, leadName, harness } = {}) {
    if (!stage?.at || stage.waiting || (way !== "solo" && way !== "flock")) return null;
    const driver = driverOf(folder, version, stage);
    if (driver.mode !== "idle") return null;
    const who = leadName === "Shepherd" ? "the shepherd" : (leadName || "the shepherd");
    const active = normHarness(harness) ?? normHarness(shared("mine.on"));
    const harnessName = HARNESS_LABEL[active] ?? active ?? "this harness";
    const unsupported = way === "solo" && Boolean(active) && active !== "claude" && active !== "agy";
    const step = STAGE_LABEL[stage.at] ?? stage.at;
    const round = stage.round ? ` · round ${stage.round}` : "";
    const rec = recoverState(folder, { version });
    const wayText = modeLabel(way);
    const resumeCmd = `Continue ${version} (${wayText}) from roadmap.json stage ${stage.at}${stage.round ? ` (round ${stage.round})` : ""}. Inspect the existing worktree and open state first; do not restart from scratch.`;
    const line = (text, color) => div().text_size(12).line_height("17px").text_color(color).whitespace_normal().child(text);
    return v_flex().id(`${key}-recover`).w_full().p(10).gap(8).rounded(8).bg(GLASS).border(1).border_color(unsupported ? t.blocked + "66" : LINE)
      .on_click((_e, cx) => cx.stop_propagation())
      .child(h_flex().w_full().gap(8).items_center()
        .child(div().size(7).flex_none().rounded(4).bg(unsupported ? t.blocked : t.idle))
        .child(div().flex_1().min_w(0).text_size(12).text_color(t.muted).child(`${wayText} paused · ${step}${round}`)))
      .when(unsupported, (el) => el.child(line(`${modeLabel("solo")} requires Claude Code or Antigravity (currently on ${harnessName}). Switch harness to continue.`, t.blocked)))
      .when(!unsupported && rec === "waiting", (el) => el.child(line(`Waiting for your unsent text in ${who}'s chat`, t.muted)))
      .when(!unsupported && rec === "sending", (el) => el.child(line(`Sending recovery order to ${who}…`, t.muted)))
      .when(!unsupported && !rec, (el) => el.child(line(`No active agent is running ${step}${round}. Continue asks ${who} to pick up from roadmap.json.`, t.foreground)))
      .child(h_flex().w_full().flex_wrap().gap(8)
        .when(Boolean(rec), (el) => el
          .child(button(t, `${key}-recover-cancel`, "Cancel", (cx) => cancelOrder(folder, version, "recover", cx),
            { tip: `Stop waiting to send Continue to ${who}` })))
        .when(!rec, (el) => el
          .child(button(t, `${key}-recover-continue`, "Continue", (cx) => order({
            folder,
            version,
            term,
            name: who,
            skill: way === "solo" ? "solo" : "deliver",
            kind: "recover",
            command: resumeCmd,
          }, cx), {
            strong: !unsupported,
            off: unsupported,
            tip: unsupported
              ? `${modeLabel("solo")} requires Claude Code or Antigravity`
              : `Ask ${who} to resume ${version} from ${step}${round}`,
          }))));
  }

  // Nothing at all for a version no runner has carried (unless an idle Solo/Flock build needs recovery). `told` is what the view already says it waits for.
  view(t, key, folder, version, told, stage, opts) {
    const r = runOf(folder, version), note = this.note?.version === version ? this.note : null;
    const said = note && h_flex().w_full().gap(8).items_start()
      .child(div().flex_1().min_w(0).text_size(12).text_color(note.err ? t.blocked : t.muted).whitespace_normal().child(note.text))
      .child(button(t, `${key}-note-clear`, "×", (cx) => { this.note = null; cx.notify(); }, { tip: "Dismiss message" }));
    if (stage?.takeover) return this.taken(t, key, folder, version, told, stage.takeover, r, said);
    if (!r || !r.alive && !r.continue && !r.waiting && !r.left) {
      const rec = opts?.way ? this.recoverView(t, key, folder, version, stage, opts.way, opts) : null;
      return rec || said || null;
    }
    const driver = driverOf(folder, version, stage);
    const orchLive = !r.alive && driver.mode === "orchestrator";
    const asking = this.stopping === version && r.alive;
    const line = (text, color) => div().text_size(12).line_height("17px").text_color(color).whitespace_normal().child(text);
    return v_flex().id(`${key}-runner`).w_full().p(10).gap(8).rounded(8).bg(GLASS).border(1).border_color(asking ? t.blocked : r.alive ? t.accent + "66" : LINE)
      .on_click((_e, cx) => cx.stop_propagation())
      .child(h_flex().w_full().gap(8).items_center()
        .child(div().size(7).flex_none().rounded(4).bg(r.waiting ? t.blocked : r.alive ? t.accent : orchLive ? t.working : t.idle))
        .child(div().flex_1().min_w(0).text_size(12).text_color(t.muted).child(!r.alive ? (orchLive ? `Old runner stopped — ${driver.label} is active` : "The runner is stopped") : r.waiting ? "The runner waits for you" : `${modeLabel("barrage")} is carrying it`)))
      .when(Boolean(r.waiting) && r.waiting !== told, (el) => el.child(line(`Waiting: ${r.waiting}`, t.blocked)))
      .when(r.alive && !r.waiting, (el) => el.child(line(r.say || "The runner is at work.", t.foreground)))
      .when(!r.alive && r.continue && orchLive, (el) => el.child(line(`Active via ${driver.who}. Dismiss clears the old runner file so Continue stays out of the way.`, t.muted)))
      .when(!r.alive && r.continue && !orchLive, (el) => el.child(line(`${r.begun ? "Its sessions and their work are still there." : "It had not started a session yet."} Continue resumes ${modeLabel("barrage")}, or Dismiss hands off to the shepherd.`, t.foreground)))
      .when(!r.alive && Boolean(r.left), (el) => el.child(line(r.left, t.foreground)))
      .when(r.alive, (el) => el.child(this.stopButtons(t, key, folder, version, r,
        `Stop the runner of ${version}? Its sessions and their work are left alone, and Continue carries on from the same step.`)))
      .when(!r.alive && Boolean(r.continue || r.waiting || r.left), (el) => el.child(h_flex().w_full().flex_wrap().gap(8)
        .when(r.continue, (el) => el
          .child(button(t, `${key}-continue`, "Continue", (cx) => this.start(folder, version, cx), { strong: !orchLive, tip: `Carries on at the same step with ${modeLabel("barrage")}` })))
        // Also without Continue (the mode is another now): the card must not stand there with no way to clear it.
        .child(button(t, `${key}-dismiss`, "Dismiss", (cx) => this.dismiss(folder, version, cx), { tip: "Removes the stopped runner file without touching sessions or worktrees" }))))
      .when(Boolean(said), (el) => el.child(said));
  }
}
