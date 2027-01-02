// The Line, at the right of the top rail: the live state of the Barrage for what is in front, drawn as Umbra's
// LifecycleRail. A lead cell (the shepherd, the project, the version), then the workflow's steps (Plan, then
// FLOW from stage.js, the steps `arcadery roadmap` records) split by hairlines, each in the state the Barrage gives
// it: done, at work, waiting for the person, ready, or ahead. The runner's own state (mine.runs, from
// `arcadery workflow status`) says whether it runs, stopped or waits. Sonar rings on the face while someone works on
// the step; amber when it needs the person. A click opens the project's Delivery, or its chat when it needs the person.
import { div, image, svg } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { agents, appHome, run, shared, spaces } from "herdr";
import { normPath } from "./env.js";
import { crew } from "./crew.js";
import { findPan } from "./pan.js";
import { show, shownView } from "./agents.js";
import { driverOf, runOf } from "./runner.js";
import { shownStage, workingText, workingTip } from "./working.js";
import { FLOW, byShepherd, modeHelp, modeLabel, wayName } from "./stage.js";
import { GLASS, GLASS_STRONG, LINE, infoIcon, mono, openModeLabelDialog, veil } from "./ui.js";

export const STEPS = [{ key: "plan", label: "Plan" }, ...FLOW.map((s) => ({ key: s.key, label: s.short ?? s.label }))];
const MOODS = ["working", "blocked", "off"];
const plain = (f) => normPath(f);

// The state of each step, as the Barrage (diagram.js stageState) gives it.
function states(st) {
  const at = st.at ? STEPS.findIndex((s) => s.key === st.at) : -1;
  return STEPS.map((s, i) => {
    if (at >= 0) return i < at ? "done" : i === at ? (st.waiting ? "waiting" : "active") : "idle";
    if (s.key !== "plan") return "idle";
    return st.flagged ? "waiting" : st.ready ? "ready" : "active";
  });
}

function panEntry(asks, stages) {
  const folder = plain(`${appHome()}/mine/pan`), st = shownStage(folder, stages[folder]);
  if (!st?.version) return null;
  const term = findPan(), chief = term ? agents().find((a) => a.address === term.address) ?? null : null;
  const team = crew().map((x) => x.agent).filter(Boolean);
  const asked = asks.some((x) => chief && x.terminal === chief.address);
  return finish({ key: "arcadery", pan: true, folder, st, chief, team, asked, name: "Pan", space: { id: "arcadery", name: "Arcadery" } });
}

function spaceEntry(space, asks, stages) {
  if (!space || space.machine || !space.folder) return null;
  const folder = plain(space.folder), st = shownStage(folder, stages[folder]);
  if (!st?.version) return null;
  const lead = (shared("leads") ?? []).find((l) => plain(l.folder) === folder) ?? null;
  const here = agents().filter((a) => a.space === space.id);
  const chief = here.find((a) => a.tab_name === "Shepherd" || a.tab_name === "Orchestrator" || (lead && a.tab_name === lead.name)) ?? null;
  const team = here.filter((a) => a !== chief);
  const asked = asks.some((x) => (chief && x.terminal === chief.address) || (lead && x.lead === lead.id));
  return finish({ key: lead?.id ?? space.id, folder, st, lead, chief, team, asked, space, name: lead?.name ?? space.name });
}

// What is in front, with its Barrage's live state: the active project with its tab shown, or Arcadery over Pan.
function current() {
  const view = shownView();
  const asks = shared("mine.asks") ?? [], stages = shared("mine.stages") ?? {};
  if (view === "pan-view") return panEntry(asks, stages);
  const space = view === "main" ? spaces().find((x) => x.active) : null;
  return spaceEntry(space, asks, stages);
}

// Every project with a roadmap stage (led projects in sidebar order, plus Arcadery).
export function barrageProjects() {
  const asks = shared("mine.asks") ?? [], stages = shared("mine.stages") ?? {};
  const leads = shared("leads") ?? [];
  const out = [];
  for (const space of spaces()) {
    if (space.machine || !space.folder) continue;
    const folder = plain(space.folder);
    if (!leads.some((l) => plain(l.folder) === folder)) continue;
    const entry = spaceEntry(space, asks, stages);
    if (entry) out.push(entry);
  }
  const pan = panEntry(asks, stages);
  if (pan) out.push(pan);
  return out;
}

function finish(w) {
  const { st, chief, team } = w;
  const runner = runOf(w.folder, st.version);
  const driver = st.at ? driverOf(w.folder, st.version, st) : null;
  // Who works on the step now, as the Barrage counts it: the sessions on build, review and test, the
  // shepherd on the rest (in Solo on every step); and the runner itself while it lives.
  const own = byShepherd(st.at ?? "plan", st.way);
  const busy = [...team, ...(own && chief ? [chief] : [])].filter((a) => a?.status === "working");
  const stuck = runner?.state === "waiting" || runner?.state === "flagged" || Boolean(runner?.waiting);
  const needs = w.asked || Boolean(st.waiting) || stuck || [...team, chief].some((a) => a?.status === "blocked");
  const mood = needs ? "blocked" : driver?.mode === "railgun" || driver?.mode === "orchestrator" || busy.length ? "working" : "idle";
  return { ...w, runner, driver, mood, busy: busy.length, steps: states(st) };
}

function openProject(w) {
  if (w.pan) {
    show("pan-view");
    return run("layout.select", { stack: "pan-body", child: w.mood === "blocked" ? "pan-terminal" : "pan-diagram" });
  }
  const tab = w.chief?.tab ?? w.space.tabs?.[0]?.id;
  show("main");
  if (tab) run("tab.select", { id: tab });
  run("layout.select", { stack: "lead-body", child: w.mood === "blocked" ? "lead-chat" : "lead-diagram" });
}

// Rings that grow from the face as they fade, two out of step, faster when it waits for the person.
const sonar = (ink, period) => [period, period * 1.43].map((p) => h_flex().absolute().size_full().items_center().justify_center()
  .child(div().flex_none().rounded_full().border(1.5).border_color(ink)
    .loop("width", { from: 24, to: 40, period: p, easing: "ease-out" })
    .loop("height", { from: 24, to: 40, period: p, easing: "ease-out" })
    .loop("opacity", { from: 0.6, to: 0, period: p, easing: "ease-out" })));

const faceOf = (t, w, ink, size) => w.pan ? image(`mods/arcadery/pan/${MOODS.includes(w.mood) ? w.mood : "idle"}.svg`).size(size - 6).flex_none()
  : w.lead?.face ? image(`${w.lead.face}/${MOODS.includes(w.mood) ? w.mood : "idle"}-small.svg`).size(size - 8).flex_none()
  : svg("mods/arcadery/roadmap.svg").size(size / 2).flex_none().text_color(ink);

// What the run is doing, in a few words, for the lead cell and the tooltip.
function saying(w) {
  const { st, driver } = w;
  if (w.mood === "blocked") return "Needs you";
  if (st.at) {
    const way = wayName(st);
    if (driver?.mode === "railgun") return way || modeLabel("barrage");
    if (driver?.working) return `${way || driver.label} · ${workingText(driver.working)}`;
    if (driver?.mode === "orchestrator") return way ? `${way} · ${driver.label}` : driver.label;
    if (driver?.mode === "stopped") return "Stopped";
    return w.busy ? "At work" : "Nobody at work";
  }
  return st.ready ? "Ready to start" : st.flagged ? "Plan needs work" : w.busy ? "Planning" : "Next";
}

function railParts(t, w, { prefix = "line", leadWidth = 184, onOpen = null } = {}) {
  const { st, driver } = w, needs = w.mood === "blocked";
  const driverColor = driver?.mode === "railgun" ? t.accent : driver?.mode === "orchestrator" ? t.working : driver?.mode === "stopped" ? t.muted : t.accent;
  const ink = needs ? t.blocked : w.mood === "working" ? driverColor : t.muted;
  const says = saying(w), round = st.round > 1 ? `, try ${st.round}` : "";
  const epicCrumb = st.epic ? (st.epicName ? `${st.epic} · ${st.epicName}` : st.epic) : "";
  const verLabel = st.epic ? `${st.epic} › ${st.version}` : st.version;
  const tip = `${w.name} on ${w.space.name}\n${epicCrumb ? `Epic ${epicCrumb}\n` : ""}${st.kind === "jira" ? "Story" : "Version"} ${st.version}${st.name ? ` ${st.name}` : ""}${round}: ${says.toLowerCase()}${wayName(st) ? `\nStarted as ${wayName(st)}` : ""}`
    + `${st.waiting || w.runner?.waiting ? `\nWaiting: ${st.waiting || w.runner.waiting}` : ""}${w.runner?.say ? `\nRunner: ${w.runner.say}` : ""}${driver?.working ? `\nAt work: ${workingTip(driver.working)}` : ""}\nClick to open its Delivery`;
  const click = () => { if (onOpen) onOpen(w); openProject(w); };

  const lead = h_flex().id(`${prefix}-lead`).w(leadWidth).flex_none().h_full().px(14).gap(10).items_center().border_r(1).border_color(LINE)
    .cursor_pointer().hover((x) => x.bg(GLASS)).tooltip(tip).on_click(click)
    .accessibility_label(`${w.space.name} ${verLabel}: ${says}`)
    .child(div().relative().size(28).flex_none()
      .when(w.mood !== "idle", (el) => el.children(sonar(ink, needs ? 1500 : 2600)))
      .child(h_flex().absolute().size_full().items_center().justify_center()
        .child(h_flex().size(28).flex_none().items_center().justify_center().rounded_full().bg(t.background).border(1.5).border_color(ink).child(faceOf(t, w, ink, 28)))))
    .child(v_flex().flex_1().min_w(0).gap(2)
      .child(h_flex().gap(6).items_center()
        .child(mono(w.space.name, 10).truncate().text_color(t.muted))
        .child(mono(verLabel, 10).flex_none().text_color(t.accent)))
      .child(h_flex().gap(4).items_center()
        .child(div().id(`${prefix}-says`).flex_1().min_w(0).truncate()
          .when(Boolean(st.way), (x) => x.on_mouse_down("right", (_e, cx) => { cx.stop_propagation(); openModeLabelDialog(st.way); }))
          // The number stays when there is no room for both: the name of the way is cut first.
          .child(driver?.working && !needs
            ? h_flex().w_full().items_center().child(mono(wayName(st) || driver.label, 11).min_w(0).truncate().text_color(t.foreground))
              .child(mono(` · ${workingText(driver.working)}`, 11).flex_none().text_color(t.foreground))
            : mono(says, 11).truncate().text_color(needs ? t.blocked : w.mood === "working" ? t.foreground : t.muted)))
        .when(Boolean(st.way), (el) => el.child(infoIcon(t, `${prefix}-way-info`, modeHelp(st.way))))));

  const cells = STEPS.map((step, i) => {
    const s = w.steps[i], lit = s === "active" || s === "waiting" || s === "ready";
    const bar = s === "waiting" ? t.blocked : s === "ready" ? t.done : driverColor;
    return v_flex().id(`${prefix}-step-${step.key}`).flex_1().min_w(0).h_full().px(9).justify_center().gap(4)
      .when(i < STEPS.length - 1, (el) => el.border_r(1).border_color(LINE))
      .when(lit, (el) => el.relative().bg(GLASS_STRONG).cursor_pointer().tooltip(tip).on_click(click)
        .child(div().absolute().top(0).left(0).w_full().h(2).bg(bar)))
      .child(mono(s === "done" ? "✓" : String(i + 1).padStart(2, "0"), 10).text_color(lit ? bar : s === "done" ? t.muted : t.dim))
      .child(mono(step.label, 10.5).truncate().text_color(lit ? t.foreground : s === "done" ? t.muted : t.dim));
  });
  return { lead, cells, tip, click, needs, says };
}

export function barrageRow(t, w, { prefix = `ov-barrage-${w.key}`, onOpen = null } = {}) {
  const { lead, cells, tip, click, needs } = railParts(t, w, { prefix, leadWidth: 204, onOpen });
  const { st, runner } = w;
  const note = runner?.waiting || st.waiting || (runner?.alive ? runner.say : "") || "";
  const meta = runner?.alive && (runner.harness || runner.model)
    ? [runner.harness, runner.model].filter(Boolean).join(" · ")
    : st.round > 1 ? `round ${st.round}` : "";
  const showDetail = Boolean(st.name || note || meta);

  return v_flex().id(prefix).w_full().items_stretch()
    .child(h_flex().w_full().h(52).items_stretch().child(lead).children(cells))
    .when(showDetail, (el) => el.child(h_flex().id(`${prefix}-detail`).w_full().px(14).py(7).gap(10).items_center()
      .border_t(1).border_color(veil("12")).bg(needs ? t.blocked + "12" : veil("06"))
      .cursor_pointer().hover((x) => x.bg(GLASS)).tooltip(tip).on_click(click)
      .when(Boolean(st.name), (x) => x.child(mono(st.name, 10.5).flex_none().text_color(t.muted)))
      .when(Boolean(st.name && note), (x) => x.child(mono("·", 10.5).flex_none().text_color(t.dim)))
      .when(Boolean(note), (x) => x.child(div().flex_1().min_w(0).truncate().text_size(11.5).text_color(needs ? t.blocked : t.dim).child(note)))
      .when(!note, (x) => x.child(div().flex_1()))
      .when(Boolean(meta), (x) => x.child(mono(meta, 10).flex_none().px(6).py(1).rounded(4).bg(veil("0c")).text_color(t.dim)))));
}

export function theLine(t) {
  const w = current();
  if (!w) return div();
  const { lead, cells } = railParts(t, w, { prefix: "line", leadWidth: 184 });
  return h_flex().h_full().w(700).flex_none().items_stretch().border_l(1).border_color(LINE)
    .accessibility_label("The version under way").child(lead).children(cells);
}
