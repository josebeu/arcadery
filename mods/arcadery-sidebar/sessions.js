// A project's sessions, listed under it once it has more than one. There are no tabs along the
// top: the sidebar is the only way around.
import { helper, normPath, samePath, veil } from "./veil.js";
import { div, svg, image } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { agents, appHome, home, layout, openOverlay, panes, run, shared, terminals } from "herdr";
import { leaderOf, openOutside } from "./elsewhere.js";
import { face, leadIn, leadOf } from "./leads.js";
import { startMenu } from "./projects.js";
import { findNode } from "./sidebar.js";
import { railRow } from "./rail.js";
import { mark } from "./agents.js";

// Whether the stage shows the sessions, not the overview or Pan.
export const onSessions = () => (findNode(layout(), "stage")?.active ?? "main") === "main";
export const showSessions = () => { if (!onSessions()) run("layout.select", { stack: "stage", child: "main" }); };

// Anything new opens in the project shown, so show that one first.
export function newSession(space) {
  showSessions();
  if (space && !space.active) run("space.select", { id: space.id });
  startMenu();
}

// Drops a status glyph, keeps a leading bracket or quote.
const clean = (s) => (s ?? "").replace(/^[^\p{L}\p{N}\p{Ps}\p{Pi}]+/u, "").trim();

// The name the person gave it, else what its agent says it is about, else its program.
function nameOf(tab, lead) {
  const program = lead?.program?.name;
  if (tab.named && tab.name !== program) return tab.name;
  const live = lead?.program?.agent ? clean(lead.title) : "";
  return live && live !== lead.terminal && !/^[~/]/.test(lead.title) ? live : program ?? "Terminal";
}

const picture = (program, size, ink) => !program?.icon ? svg("icons/shell.svg").size(size).flex_none().text_color(ink)
  : program.tint ? svg(program.icon).size(size).flex_none().text_color(ink) : image(program.icon).size(size).flex_none();

const STAGE_NAMES = { build: "Build", review: "Review", test: "Test", ship: "Ship", live: "Live", retro: "Retro" };
function stageLine(space) {
  const folder = normPath(space?.folder);
  const st = folder ? shared("mine.stages")?.[folder] : null;
  if (!st?.version) return null;
  if (st.waiting) return { text: `${st.version} · Waiting`, waiting: true };
  if (st.at) {
    const name = STAGE_NAMES[st.at] ?? st.at;
    return { text: `${st.version} · ${name}${st.round > 1 ? `, r${st.round}` : ""}`, waiting: false };
  }
  if (st.ready) return { text: `${st.version} · Ready`, waiting: false };
  return null;
}
const ORCHESTRATOR = "Shepherd", RECENT = 3;

// The Barrage's own tabs: "Runner <v>" (the program, shown by the Barrage and the Line, not here) and one per step
// ("Build <v>", "Review <v>"...). Under the shepherd they read as the step alone, in the workflow's order.
const STEPS = ["build", "review", "test", "ship", "live", "retro"];
const railgunTab = (tab) => tab.named ? /^(Runner|Build|Review|Test|Ship|Live|Retro) (\d+\.\d+\.\d+|[A-Z][A-Z0-9_]+-[0-9]+)\b/.exec(tab.name) : null;
const orchestrates = (tab, space) => tab.named && (tab.name === ORCHESTRATOR || tab.name === "Orchestrator" || tab.name === leadOf(space)?.name);
const hasFolder = (space) => !space.machine && Boolean(space.folder) && !samePath(space.folder, home());

// The sessions worth a row: every one when there are several, a single one if an agent is in it.
export function sessionsOf(space, all = panes()) {
  const tabs = (space.tabs ?? []).filter((tab) => !tab.settled || tab.active);
  const led = hasFolder(space);
  return tabs.length > 1 || led && tabs.some((tab) => orchestrates(tab, space) || all.some((p) => p.tab === tab.id && p.program?.agent)) ? tabs : [];
}

function appoint(space) {
  showSessions();
  if (!space.active) run("space.select", { id: space.id });
  const lead = leadOf(space);
  run("tab.new", { space: space.id, folder: space.folder, name: lead?.name ?? ORCHESTRATOR,
    argv: lead ? [helper(), "lead", lead.id] : ["claude", "--settings", `${appHome()}/mine/no-mods.json`, "--append-system-prompt-file", `${appHome()}/mine/orchestrator.md`, "--name", `${space.name} Shepherd`] });
}

// The tree: project, its shepherd, the sessions below that. By depth: where a row starts,
// its padding, the middle of what it hangs from (the project's mark, the shepherd's face),
// and how far up to reach that.
const ROW = 28, LEAD = 40, VERSION = 38, INDENT = [22, 46, 70], PAD = [10, 6, 6], TRUNK = [15, 39, 59], REACH = [9, 7, 7];

// Rows as [depth, row, height], each with the lines that tie it to its parent.
function tree(t, rows) {
  return rows.map(([depth, row, height = ROW], i) => {
    const more = rows.slice(i + 1).some(([d]) => d === depth), x = TRUNK[depth];
    const up = rows[i - 1]?.[0] === depth ? 0 : REACH[depth];
    return div().relative().w_full().flex_none()
      .child(div().absolute().left(x).top(-up).w(INDENT[depth] - x).h(height / 2 + up).border_l(1).border_b(1).border_color(t.input).rounded_bl(5))
      .when(more, (el) => el.child(div().absolute().left(x).top(-up).bottom(0).w(1).bg(t.input)))
      .child(row);
  });
}

export class Sessions {
  earlier = new Set();

  // The shepherd first, then the agent sessions below it. Subagents are never listed.
  rows(t, space, all, narrow) {
    const tabs = sessionsOf(space, all), own = tabs.find((tab) => orchestrates(tab, space)), bot = own ? null : leaderOf(space);
    // Barrage tabs: the runner is left out; step sessions come after the others, in the workflow's order.
    const step = (tab) => STEPS.indexOf(railgunTab(tab)?.[1].toLowerCase() ?? "");
    const rest = tabs.filter((tab) => tab !== own && railgunTab(tab)?.[1] !== "Runner")
      .sort((a, b) => (step(a) >= 0) - (step(b) >= 0) || step(a) - step(b));
    if (narrow) return [...(bot ? [this.outside(t, space, bot, 0, true)] : []), ...tabs.map((tab) => this.row(t, space, tab, all, true, 0))];
    const depth = own || bot ? 1 : 0;
    // The version under way is a child of the shepherd, with how far it has come; its step sessions are left out.
    const st = depth ? shared("mine.stages")?.[normPath(space.folder)] : null;
    const going = st?.version && st.at ? st : null;
    const others = going ? rest.filter((tab) => step(tab) < 0) : rest, steps = going ? rest.filter((tab) => step(tab) >= 0) : [];
    const chats = bot?.kids ?? [], live = chats.filter((c, i) => c.state !== "idle" || i < RECENT), more = this.earlier.has(space.id);
    return tree(t, [
      ...(own ? [[0, this.row(t, space, own, all, false, 0), leadIn(all.find((p) => p.tab === own.id && p.program?.agent)?.terminal ?? "")?.face ? LEAD : ROW]]
        : bot ? [[0, this.outside(t, space, bot, 0)]] : hasFolder(space) ? [[0, this.vacant(t, space), leadOf(space)?.face ? LEAD : ROW]] : []),
      ...others.map((tab) => [depth, this.row(t, space, tab, all, false, depth)]),
      // Its step sessions aren't listed: the version row and its Delivery say where it is.
      ...(going ? [[depth, this.versionRow(t, space, going, own, steps.some((tab) => tab.status === "working")), VERSION]] : []),
      ...(more ? chats : live).map((c) => [1, this.outside(t, space, c, 1)]),
      ...(chats.length > live.length ? [[1, this.line(t, `earlier-${space.id}`, 1).text_size(12).text_color(t.dim)
        .on_click((_e, cx) => { if (more) this.earlier.delete(space.id); else this.earlier.add(space.id); cx.notify(); })
        .child(more ? "Show fewer" : `${chats.length - live.length} earlier`)]] : []),
    ]);
  }

  line(t, id, depth) {
    return h_flex().id(id).h(ROW).ml(INDENT[depth]).pl(PAD[depth]).pr(8).gap(8).flex_none().items_center().rounded(6).cursor_pointer()
      .text_size(12.5).text_color(t.muted).hover((s) => s.bg(veil("0d")));
  }

  // A bot of Orca's that leads the project, or one of its chats.
  outside(t, space, o, depth, narrow) {
    const name = o.kids?.length || o.project ? `${o.title}, shepherd` : o.title, state = o.state !== "idle" ? mark(t, o.state, true) : null;
    if (narrow) return railRow(t, `lead-${o.id}`, picture(o.program, 18, t.muted), { badge: state }).h(36).tooltip(`${space.name} · ${name}`).on_click(() => openOutside(o));
    return this.line(t, `lead-${o.id}`, depth).tooltip(`${name}. Click to open in Orca`).accessibility_label(name).on_click(() => openOutside(o))
      .child(picture(o.program, 14, t.muted))
      .child(div().flex_1().min_w(0).truncate().when(!depth, (el) => el.text_color(t.foreground)).child(o.title))
      .when(!depth, (el) => el.child(div().flex_none().text_size(11.5).text_color(t.dim).child("Shepherd")))
      .when(Boolean(state), (el) => el.child(state));
  }

  vacant(t, space) {
    const lead = leadOf(space);
    if (lead?.face) return this.leadRow(t, `appoint-${space.id}`, lead, "off", "Waking up", false).on_click(() => appoint(space));
    if (lead) return this.line(t, `appoint-${space.id}`, 0).tooltip(`Start ${lead.name}`).accessibility_label(`Start ${lead.name}, shepherd`).on_click(() => appoint(space))
      .child(svg("icons/claude.svg").size(14).flex_none().text_color(t.dim))
      .child(div().flex_1().min_w(0).truncate().text_color(t.foreground).child(lead.name))
      .child(div().flex_none().text_size(11.5).text_color(t.dim).child("Start"));
    return this.line(t, `appoint-${space.id}`, 0).text_color(t.dim).tooltip("Starts Claude as this project's shepherd").on_click(() => appoint(space))
      .child(svg("mods/workspace-chrome/plus.svg").size(13).flex_none()).child("Add shepherd");
  }

  // A shepherd of our own: always there, so no close button and no menu to rename it.
  leadRow(t, id, lead, mood, says, on) {
    const dot = ["working", "blocked", "done"].includes(mood) ? mark(t, mood, true) : null;
    return h_flex().id(id).h(LEAD).ml(INDENT[0]).pl(6).pr(8).gap(10).flex_none().items_center().rounded(8).cursor_pointer()
      .tooltip(`${lead.name} runs ${lead.project}\n${says}`).accessibility_label(`${lead.name}, shepherd. ${says}`)
      .when(on, (el) => el.bg(veil("14"))).hover((s) => s.bg(veil("0d")))
      .child(face(lead, mood))
      .child(v_flex().flex_1().min_w(0)
        .child(div().font_family("Plus Jakarta Sans").font_weight(700).text_size(13).line_height("17px").text_color(t.foreground).child(lead.name))
        .child(div().w_full().truncate().text_size(11.5).line_height("15px").text_color(mood === "blocked" ? t.blocked : t.dim).child(says)))
      .when(Boolean(dot), (el) => el.child(dot));
  }

  row(t, space, tab, all, narrow, depth) {
    const rg = !narrow && depth > 0 ? railgunTab(tab) : null;
    if (rg) return this.stepRow(t, space, tab, rg, depth);
    const own = all.filter((p) => p.tab === tab.id), lead = own.find((p) => p.program?.agent) ?? own[0];
    const name = nameOf(tab, lead), on = space.active && tab.active && onSessions(), id = `session-${tab.id}`;
    const open = () => {
      showSessions();
      run("tab.select", { id: tab.id });
      run("layout.select", { stack: "lead-body", child: "lead-chat" }); // a click on a session shows its chat
    };
    const menu = (_e, cx) => { cx.stop_propagation(); openOverlay({ mod: "menu", kind: "popup", width: 200, props: { tab: "tab", target: { id: tab.id, space: space.id } } }); };
    const ink = on ? t.foreground : t.muted;
    const state = tab.status && tab.status !== "idle" ? mark(t, tab.status, true) : null;
    const boss = lead?.terminal ? leadIn(lead.terminal) : null;
    if (boss?.face) {
      const mood = tab.status ?? "idle", busy = mood === "working" || mood === "blocked";
      const report = busy ? String(terminals().find((x) => x.address === lead.terminal)?.report?.msg ?? "").replace(/\s+/g, " ").trim() : "";
      const st = stageLine(space);
      // A decision it put to the person (mods/arcadery/asks.js) comes before everything else.
      const asked = (shared("mine.asks") ?? []).some((x) => x.terminal === lead.terminal || x.lead === boss.id);
      const under = Boolean(shared("mine.stages")?.[normPath(space.folder)]?.at); // the version row below says where it is
      const says = asked ? "Needs your decision" : st?.waiting ? st.text : (st?.text && !under ? (report ? `${st.text} · ${report}` : st.text) : (report || (mood === "blocked" ? "Needs you" : mood === "working" ? "Working" : "Shepherd")));
      const effMood = asked || st?.waiting ? "blocked" : mood;
      if (narrow) return railRow(t, id, face(boss, effMood), { on, badge: state }).tooltip(`${space.name} · ${boss.name}\n${says}`).on_click(open);
      return this.leadRow(t, id, boss, effMood, says, on).on_click(open);
    }
    if (narrow) return railRow(t, id, picture(lead?.program, 18, ink), { on, badge: state }).h(36)
      .tooltip(`${space.name} · ${name}`).on_click(open).on_mouse_down("right", menu);
    return h_flex().id(id).h(ROW).ml(INDENT[depth]).pl(PAD[depth]).pr(6).gap(8).flex_none().items_center().rounded(6).cursor_pointer()
      .text_size(12.5).text_color(ink).tooltip(name).accessibility_label(name)
      .when(on, (el) => el.bg(veil("14"))).hover((s) => s.bg(veil("0d")))
      .on_hover((over, cx) => { if (over) this.over = tab.id; else if (this.over === tab.id) this.over = null; cx.notify(); })
      .on_click(open).on_mouse_down("right", menu)
      .child(picture(lead?.program, 14, ink))
      .child(div().flex_1().min_w(0).truncate().child(name))
      .when(orchestrates(tab, space) && tab.name !== ORCHESTRATOR && tab.name !== "Orchestrator" && this.over !== tab.id, (el) => el.child(div().flex_none().text_size(11.5).text_color(t.dim).child("Shepherd")))
      .when(Boolean(state) && this.over !== tab.id, (el) => el.child(state))
      .when(this.over === tab.id, (el) => el.child(small(t, `close-${tab.id}`, "x", "Close session", () => run("tab.close", { id: tab.id }))));
  }
}

// The version under way, under its shepherd: its number and name, the step it is at, and a bar of the workflow's
// steps (Plan to Retro) filled as far as it has come, amber when it waits for the person. A click opens its Delivery.
const FLOW = ["plan", ...STEPS];
const DEFAULT_WAYS = { barrage: "Pipeline", flock: "Multi-Harness", solo: "Single-Harness" };
const WAY_HELP = {
  barrage: "A deterministic flow written in Go. Compiled code decides when each harness is called, with which skills, prompts, models/efforts, isolation, and hard caps — not LLM prompts.",
  flock: "The shepherd opens a separate live session per step on each step's configured harness, then ships.",
  solo: "One harness runs every step inside the shepherd's session using its native subagents or swarms.",
};
const wayLabelOf = (way) => {
  if (!way || !DEFAULT_WAYS[way]) return "";
  const custom = shared("mine.modeLabels")?.[way];
  return typeof custom === "string" && custom.trim() ? custom.trim() : DEFAULT_WAYS[way];
};
Sessions.prototype.versionRow = function (t, space, st, own, busy) {
  const at = FLOW.indexOf(st.at), word = st.at === "live" ? "Live check" : st.at[0].toUpperCase() + st.at.slice(1);
  const folder = normPath(space.folder);
  const held = (shared("mine.runs") ?? []).find((r) => samePath(r.folder, folder) && r.version === st.version);
  // A permission wait is on the stage. Closing a tab that is in front is only on the run, while the runner lives.
  const waiting = st.waiting || held?.waiting || "";
  const lead = leadOf(space);
  const barName = wayLabelOf("barrage");
  const way = wayLabelOf(st.way), ownStep = st.way === "solo" || ["plan", "ship", "live", "retro"].includes(st.at);
  const orchBusy = Boolean(own && (own.status === "working" || own.status === "blocked") && ownStep);
  const escV = String(st.version).replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const wRe = new RegExp(`^(Build|Review|Test|Ship|Live|Retro)\\s+${escV}\\b`, "i");
  const workerLive = agents().some((a) => a.space === space.id && a.status === "working" && (space.tabs ?? []).some((tb) => tb.id === a.tab && tb.named && wRe.test(tb.name)));
  const mode = waiting ? "waiting" : held?.alive ? "railgun" : (busy || workerLive || orchBusy) ? "orchestrator" : held?.continue ? "stopped" : "idle";
  const round = Number(held?.round || st.round || 1);
  const stepText = round > 1 ? `${word} r${round}` : word;
  const labelText = mode === "waiting" ? "Needs you"
    : mode === "railgun" ? `${way || barName} · ${stepText}`
    : mode === "orchestrator" ? `${way || (lead?.name ?? "Shepherd")} · ${stepText}`
    : mode === "stopped" ? "Stopped"
    : way ? `${way} · ${stepText}` : stepText;
  const ink = mode === "waiting" ? t.blocked : mode === "railgun" ? t.accent : mode === "orchestrator" ? t.working : mode === "stopped" ? t.muted : t.accent;
  const icon = mode === "orchestrator"
    ? (lead?.face ? image(`${lead.face}/working-small.svg`).size(13).flex_none() : svg("mods/workspace-chrome/terminal.svg").size(13).flex_none().text_color(ink))
    : svg("mods/arcadery/roadmap.svg").size(13).flex_none().text_color(ink);
  const open = () => { showSessions(); if (own) run("tab.select", { id: own.id }); run("layout.select", { stack: "lead-body", child: "lead-diagram" }); };
  const renameWay = (_e, cx) => {
    if (!st.way || !DEFAULT_WAYS[st.way]) return;
    cx.stop_propagation();
    openOverlay({ mod: "arcadery-dialog", kind: "dialog", modal: true, frame: "none", width: 460, height: 290, props: { mode: "mode-labels", way: st.way } });
  };
  return v_flex().id(`version-${space.id}`).h(VERSION).ml(INDENT[1]).pl(PAD[1]).pr(8).gap(5).flex_none().justify_center().rounded(6).cursor_pointer()
    .tooltip(`${st.version}${st.name ? ` ${st.name}` : ""}: ${word.toLowerCase()}${round > 1 ? `, try ${round}` : ""}${mode === "railgun" ? ` (via ${barName})` : mode === "orchestrator" ? ` (via ${lead?.name ?? "Shepherd"})` : mode === "stopped" ? " (stopped)" : ""}${way ? `\nStarted as ${way}: ${WAY_HELP[st.way] ?? ""}` : ""}${waiting ? `\nWaiting: ${waiting}` : ""}${held?.harness ? `\nHarness: ${held.harness}${held.model ? ` (${held.model})` : ""}` : ""}\nStep ${at + 1} of ${FLOW.length}. Click for its Delivery · Right-click mode to rename`)
    .accessibility_label(`${st.version}, ${labelText}, step ${at + 1} of ${FLOW.length}`)
    .hover((s) => s.bg(veil("0d"))).on_click(open)
    .child(h_flex().gap(6).items_center()
      .child(icon)
      .child(div().flex_none().font_family("DM Mono").text_size(12).text_color(t.foreground).child(st.version))
      .child(div().flex_1().min_w(0).truncate().text_size(12).text_color(t.dim).child(st.name ?? ""))
      .child(h_flex().gap(4).items_center().flex_none()
        .on_mouse_down("right", renameWay)
        .child(div().flex_none().text_size(11).text_color(mode === "waiting" ? t.blocked : mode === "railgun" ? t.accent : mode === "orchestrator" ? t.working : t.dim).child(labelText))
        .when(Boolean(st.way && WAY_HELP[st.way]), (el) => el.child(h_flex().id(`ver-way-info-${space.id}`).size(14).flex_none().items_center().justify_center().rounded(7)
          .bg(veil("14")).border(1).border_color(veil("24")).tooltip(WAY_HELP[st.way])
          .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
          .child(div().font_family("DM Mono").text_size(9).text_color(t.muted).child("i"))))))
    // Barrage glides a glint along the bar; Shepherd gently pulses in working color; waiting pulses amber; stopped stays static.
    .child(div().relative().ml(21).h(4).overflow_hidden().rounded(2)
      .child(h_flex().absolute().size_full().gap(2)
        .children(FLOW.map((_, i) => div().flex_1().h_full().rounded(2).bg(i < at ? t.done : i === at ? ink : veil("1f"))
          .when(i === at && (mode === "railgun" || mode === "orchestrator" || mode === "waiting"), (el) => el.loop("opacity", { from: 1, to: 0.35, period: mode === "waiting" ? 900 : 1400, easing: "ease-in-out" })))))
      .when(mode === "railgun", (el) => el.child(div().absolute().top(0).h_full().w(26).rounded(2).bg("#ffffff").opacity(0.55)
        .loop("left", { from: -30, to: 230, period: 1700, easing: "ease-in-out" }))));
};

// A step session of the Barrage under its shepherd: the step's name, how it is, and done once the version
// moved past it. The version is on the shepherd's line above.
Sessions.prototype.stepRow = function (t, space, tab, rg, depth) {
  const word = rg[1], version = rg[2], on = space.active && tab.active && onSessions(), id = `session-${tab.id}`;
  const st = shared("mine.stages")?.[normPath(space.folder)];
  const past = st?.version === version && st.at ? STEPS.indexOf(st.at) > STEPS.indexOf(word.toLowerCase()) : st?.version !== version;
  const status = tab.status && tab.status !== "idle" && tab.status !== "done" ? tab.status : null;
  const said = status === "working" ? "at work" : status === "blocked" ? "needs you" : past ? "done" : "waiting";
  const open = () => { showSessions(); run("tab.select", { id: tab.id }); run("layout.select", { stack: "lead-body", child: "lead-chat" }); };
  const ink = on ? t.foreground : past && !status ? t.dim : t.muted;
  return h_flex().id(id).h(ROW).ml(INDENT[depth]).pl(PAD[depth]).pr(6).gap(8).flex_none().items_center().rounded(6).cursor_pointer()
    .text_size(12.5).text_color(ink).tooltip(`${word} of ${version}, ${said}. Click for its chat`).accessibility_label(`${word} ${version}, ${said}`)
    .when(on, (el) => el.bg(veil("14"))).hover((s) => s.bg(veil("0d")))
    .on_hover((over, cx) => { if (over) this.over = tab.id; else if (this.over === tab.id) this.over = null; cx.notify(); })
    .on_click(open)
    .child(h_flex().size(14).flex_none().items_center().justify_center()
      .child(past && !status ? svg("mods/workspace-chrome/check.svg").size(11).text_color(t.dim)
        : div().size(6).rounded(3).bg(status === "blocked" ? t.blocked : status === "working" ? t.working : t.dim)))
    .child(div().flex_1().min_w(0).truncate().child(word))
    .when(this.over !== tab.id && Boolean(status), (el) => el.child(mark(t, status, true)))
    .when(this.over !== tab.id && !status, (el) => el.child(div().flex_none().text_size(11.5).text_color(t.dim).child(said)))
    .when(this.over === tab.id, (el) => el.child(small(t, `close-${tab.id}`, "x", "Close session", () => run("tab.close", { id: tab.id }))));
};

// A small button inside a row: the press is its own, not the row's.
export const small = (t, id, icon, tip, act) => h_flex().id(id).size(20).flex_none().items_center().justify_center().rounded(4).cursor_pointer()
  .text_color(t.dim).hover((s) => s.bg(veil("1a")).text_color(t.foreground)).tooltip(tip).accessibility_label(tip)
  .on_mouse_down("left", (_e, cx) => cx.stop_propagation()).on_mouse_up("left", (_e, cx) => cx.stop_propagation())
  .on_click((_e, cx) => { cx.stop_propagation(); act(); })
  .child(svg(`mods/workspace-chrome/${icon}.svg`).size(13));
