// The Chat / Delivery switch over a shepherd's session (LeadHead), and the
// architectural workflow diagram view (Diagram) showing a version's stages, geometric
// feedback loops, specs, live workers, and token/timing telemetry in Umbra 2.1.
import { div, image, svg } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { agents, appHome, checking, exec, panes, props, readTextFile, run, shared, spaces, terminals, theme, window } from "herdr";
import { mark, node, roadmaps, shownView } from "./agents.js";
import { crew } from "./crew.js";
import { findPan } from "./pan.js";
import { viewSwitch } from "./panels.js";
import { cancelOrder, forget, noteOf, order, planState, recoverState, startState } from "./send.js";
import { askOf, askPill } from "./asks.js";
import { RunnerControls, StartBox, driverOf, runOf, stageBadge } from "./runner.js";
import { linesFor, planLook, readStartMode, refreshStartable, retryStartable, startLook, startShows } from "./order.js";
import { FLOW, STAGE_INDEX, WAYS, byShepherd, fmtDuration, fmtTokens, modeHelp, modeLabel, publishStage, stageSignature, stageOf, watchRoadmap } from "./stage.js";
import { drawAgain, drawn } from "./drawing.js";
import { helper, samePath } from "./env.js";
import { GLASS, GLASS_STRONG, LINE, button, display, infoIcon, label, mono, openAutomapDialog, openModeLabelDialog, openRiskWarningDialog, openSetupWizardDialog, openStepConfigDialog, veil, relations } from "./ui.js";

const FILE = "roadmap.json";
const list = (x) => Array.isArray(x) ? x : [];
const isHttpUrl = (u) => typeof u === "string" && /^https?:\/\/\S+$/.test(u);
const activeMode = () => node("lead-body")?.active ?? "lead-chat";
// Whose roadmap fills the middle now: "pan", "lead" or null.
export const roadmapShown = () => shownView() === "pan-view" ? (node("pan-body")?.active === "pan-diagram" ? "pan" : null)
  : shownView() === "main" && activeMode() === "lead-diagram" ? "lead" : null;

// Full 7-stage visual pipeline: Plan gate + the 6 execution stages from FLOW.
const STAGES = [
  { key: "plan", label: "Plan", skill: "plan-version" },
  ...FLOW,
];

// Returns { space, folder, lead, tab, terminal } when the active tab in `main` is a shepherd.
export function activeOrchestrator() {
  const space = spaces().find((s) => s.active);
  if (!space || space.machine || !space.folder) return null;
  const tab = (space.tabs ?? []).find((t) => t.active);
  if (!tab) return null;
  const folder = space.folder.replace(/\/+$/, "");
  const leads = shared("leads") ?? [];
  const lead = leads.find((l) => l.folder?.replace(/\/+$/, "") === folder) ?? null;
  const tabPanes = panes().filter((p) => p.tab === tab.id);
  const agentPane = tabPanes.find((p) => p.program?.agent) ?? tabPanes[0];
  const term = agentPane ? terminals().find((x) => x.address === agentPane.terminal && x.state === "live") : null;
  const isLeadTerm = term && lead && (term.argv ?? []).slice(-2).join(" ") === `lead ${lead.id}`;
  const isNamedOrch = tab.named && (tab.name === "Shepherd" || tab.name === "Orchestrator" || (lead && tab.name === lead.name));
  if (!isLeadTerm && !isNamedOrch) return null;
  return { space, folder, lead, tab, terminal: term };
}

const MOODS = ["working", "blocked", "off"];
const leadFace = (lead, mood) => lead?.face
  ? image(`${lead.face}/${MOODS.includes(mood) ? mood : "idle"}.svg`).size(24).flex_none()
  : svg("icons/claude.svg").size(16).flex_none();

// The 44px header strip shown over a shepherd's session with the Chat / Delivery switch.
export class LeadHead {
  init() {}

  render() {
    const t = theme(), orch = activeOrchestrator();
    if (!orch) return div().size_full();
    const { space, folder, lead, tab } = orch;
    const st = shared("mine.stages")?.[folder] ?? null;
    const badge = st?.at ? stageBadge(t, folder, st.version, st) : null;
    const ask = orch.terminal ? askOf(orch.terminal.address) : null;
    const mood = ask || st?.waiting ? "blocked" : (tab.status ?? "idle");
    const name = lead?.name ?? tab.name ?? "Shepherd";

    return h_flex().size_full().pl(14).pr(12).gap(10).items_center().border_b(1).border_color(LINE)
      .child(leadFace(lead, mood))
      .child(display(name, 13.5).text_color(t.foreground))
      .child(div().text_size(12).text_color(t.dim).child(space.name))
      .when(Boolean(st?.at), (el) => el.child(mono(`${st.version} · ${badge.text}`, 11).px(6).py(2).rounded(4)
        .bg(badge.color + "26").text_color(badge.color).id("lead-stage").when(Boolean(badge.tip), (x) => x.tooltip(badge.tip))))
      .when(!st?.at && Boolean(st?.ready), (el) => el.child(mono(`${st.version} · ready`, 11).px(6).py(2).rounded(4).bg(t.accent + "26").text_color(t.accent)))
      .child(div().flex_1())
      .when(Boolean(ask), (el) => el.child(askPill(t, "lead-ask", ask)))
      .child(viewSwitch(t, "lead-mode", { stack: "lead-body", chat: "lead-chat", roadmap: "lead-diagram",
        back: () => { if (orch.terminal) run("agent.focus", { terminal: orch.terminal.address }); } }));
  }
}

// Summarises recorded history entries for one version.
function metricsOf(v) {
  const hist = list(v.history);
  let maxRound = v.stage?.round ? Number(v.stage.round) : 0;
  let rollbacks = 0, sentBack = 0;
  const backFrom = [];
  let inTok = 0, cachedTok = 0, outTok = 0;
  const byStep = {};
  let firstBuild = null, lastLive = null;

  for (const h of hist) {
    const r = Number(h.round ?? 1);
    if (r > maxRound) maxRound = r;
    const step = h.step ?? "";
    const cur = byStep[step] ?? { count: 0, seconds: 0, input: 0, cached: 0, output: 0 };
    cur.count += 1;
    cur.seconds += Number(h.seconds ?? 0);
    if (h.tokens) {
      const i = Number(h.tokens.input ?? 0), c = Number(h.tokens.cached ?? 0), o = Number(h.tokens.output ?? 0);
      cur.input += i; cur.cached += c; cur.output += o;
      inTok += i; cachedTok += c; outTok += o;
    }
    byStep[step] = cur;
    if (step === "build" && !firstBuild && h.started) firstBuild = new Date(h.started);
    if (step === "live" && h.next === "retro" && h.ended) lastLive = new Date(h.ended);
    if (h.next === "build") {
      sentBack += 1;
      if (step === "live") rollbacks += 1;
      backFrom.push({ from: step, round: r, why: h.why ?? "" });
    }
  }
  const leadSeconds = firstBuild && lastLive ? Math.max(0, (lastLive - firstBuild) / 1000) : null;
  return { hist, maxRound, rollbacks, sentBack, backFrom, inTok, cachedTok, outTok, byStep, leadSeconds };
}

function specSign(t, status) {
  if (status === "complete") return svg("mods/workspace-chrome/check.svg").size(12).flex_none().text_color(t.done);
  if (status === "in_progress") return div().size(7).flex_none().rounded(4).bg(t.working);
  if (status === "blocked") return div().size(7).flex_none().rounded(4).bg(t.blocked);
  if (status === "draft") return div().size(7).flex_none().rounded(4).border(1).border_color(veil("35"));
  return div().size(7).flex_none().rounded(4).border(1).border_color(t.idle);
}

// The harness each step runs on: roadmap.json's top-level "harness" choice, else `arcadery on`
// (mine/on). Test never runs on Grok or OpenCode (it needs Chrome) and Codex only reviews, so those show Claude.
// Clicking a step's icon cycles its choice, through `arcadery roadmap harness`.
const HARNESS = { claude: ["Claude Code", "icons/claude.svg"], agy: ["Antigravity", "icons/antigravity.svg"], codex: ["Codex", "icons/codex.svg"], grok: ["Grok Build", "icons/grok.svg"], opencode: ["OpenCode", "icons/opencode.svg"] };
const STEP_HARNESSES = { build: ["default", "claude", "agy", "grok", "opencode"], review: ["default", "claude", "agy", "codex", "grok", "opencode"], test: ["default", "claude", "agy"] };
let runsOn = "claude";
let savedMode = null;
let savedDynamic = false;
const readOn = (cx) => readTextFile(`${appHome()}/mine/on`).then((x) => {
  const next = x.trim() || "claude";
  if (next !== runsOn) { runsOn = next; cx?.notify(); }
}).catch(() => {});
const readMode = (cx) => readTextFile(`${appHome()}/mine/mode`).then((x) => {
  const raw = x.trim();
  const next = WAYS[raw] ? raw : null;
  if (next !== savedMode) { savedMode = next; cx?.notify(); }
}).catch(() => {
  if (savedMode !== null) { savedMode = null; cx?.notify(); }
});
const readDynamic = (cx) => readTextFile(`${appHome()}/mine/dynamic-workflows`).then((x) => {
  const next = x.trim() === "on";
  if (next !== savedDynamic) { savedDynamic = next; cx?.notify(); }
}).catch(() => {
  if (savedDynamic !== false) { savedDynamic = false; cx?.notify(); }
});
const normHarness = (h) => ({ "claude-code": "claude", claude: "claude", antigravity: "agy", agy: "agy", codex: "codex", grok: "grok", opencode: "opencode" }[h] ?? h ?? null);
const harnessFor = (step, map) => {
  if (!["build", "review", "test"].includes(step)) return null;
  const pick = map?.harness?.[step];
  const key = pick && HARNESS[pick] ? pick : runsOn;
  const effective = key === "vibe" || (step === "test" && (key === "grok" || key === "opencode")) || (step !== "review" && key === "codex") ? "claude" : key;
  const h = HARNESS[effective];
  return h ? [h[0], h[1], effective, pick && HARNESS[pick] ? pick : null] : null;
};

// One line under the Start button or the version: plain text that wraps, with its full text as the tooltip.
const infoLine = (key, text, color, tip) => div().id(key).text_size(11.5).line_height("16px").text_color(color).whitespace_normal().child(text)
  .when(Boolean(tip), (el) => el.tooltip(tip));

const RISK_TONE = (t, r) => r === "high" ? t.blocked : r === "normal" ? t.working : t.dim;

export default class Diagram {
  init(cx) {
    this.forPan = props()?.for === "pan";
    this.handle = cx.focus_handle();
    drawAgain(this, cx);
    this.folder = undefined;
    this.picked = new Map(); // folder -> selected version string
    this.map = null;
    this.text = null;
    this.wasVisible = Boolean(window()?.visible);
    this.stageSig = "";
    this.followGen = 0;
    this.stepViews = {}; // step -> stepView from `arcadery steps get --json`
    this.lastDlgAt = 0;
    this.starting = new StartBox();
    this.runner = new RunnerControls();
    this.togglingDynamic = false;
    if (!checking()) {
      readOn(cx);
      readMode(cx);
      readDynamic(cx);
      cx.timer.every(5_000, (cx) => {
        if (window()?.visible && roadmapShown() === (this.forPan ? "pan" : "lead")) { readOn(cx); readMode(cx); readDynamic(cx); this.read(cx); }
      });
    }
  }

  follow(cx, folder) {
    if (folder === this.folder) return;
    const gen = ++this.followGen;
    this.folder = folder;
    this.map = this.text = null;
    this.stepViews = {};
    this.stageSig = "";
    this.starting.close(); // a choice being saved was made for the other project
    this.watch?.cancel();
    this.watch = null;
    if (!folder || checking()) return;
    this.loadSteps(folder, cx);
    cx.spawn(async (cx) => {
      await this.load(folder, cx);
      await watchRoadmap(folder, cx, () => this.load(folder, cx), {
        isActive: () => this.followGen === gen && this.folder === folder,
        setWatch: (w) => {
          if (this.followGen === gen && this.folder === folder) this.watch = w;
          else w?.cancel?.();
        },
      });
    });
  }

  read(cx) { const folder = this.folder; if (folder) cx.spawn((cx) => this.load(folder, cx)); }

  async load(folder, cx) {
    const text = await readTextFile(`${folder}/${FILE}`).catch(() => null);
    if (this.folder !== folder || text === this.text) return;
    this.text = text;
    if (!text) { this.map = null; }
    else {
      try {
        const map = JSON.parse(text);
        if (Array.isArray(map?.versions)) { this.map = map; publishStage(folder, map); this.stageSig = stageSignature(folder); }
      } catch {}
    }
    cx.notify();
  }

  // Default version: running first, else next planned, else current, else newest.
  chooseVersion(versions) {
    const saved = this.picked.get(this.folder);
    if (saved) {
      const hit = versions.find((v) => v.version === saved);
      if (hit) return hit;
    }
    return versions.find((v) => v.stage?.at)
      ?? versions.find((v) => v.status === "planned" || v.status === "proposed")
      ?? versions.find((v) => v.status === "current")
      ?? versions[versions.length - 1]
      ?? null;
  }

  // The runner carries a Barrage through build, review and test; in Flock and Solo the shepherd is told to deliver it.
  launch(way, version, cx) {
    if (way !== "barrage" || !this.orch?.terminal) { this.tell(way === "solo" ? "solo" : "deliver", version, cx); return; }
    this.runner.start(this.folder, version, cx);
  }

  loadSteps(folder, cx) {
    if (!folder || checking()) return;
    cx.spawn(async (cx) => {
      const r = await exec(helper(), ["steps", "get", "--folder", folder, "--json"]).catch(() => null);
      if (!r || r.code || !r.stdout || this.folder !== folder) return;
      try {
        const data = JSON.parse(r.stdout);
        const byKey = {};
        for (const s of list(data?.steps)) if (s?.step) byKey[s.step] = s;
        this.stepViews = byKey;
        cx.notify();
      } catch {}
    });
  }

  projectTitle() {
    return this.forPan ? "Arcadery" : (this.orch?.space?.name || this.map?.project || "this project");
  }

  openStep(step, _cx, startConfirm = false) {
    if (!this.folder) return;
    openStepConfigDialog({ folder: this.folder, project: this.projectTitle(), step: step || "review", startConfirm });
  }

  openStepConfirm(step, cx) { this.openStep(step || "review", cx, true); }

  openRisk(version, cx) {
    const folder = this.folder, project = this.projectTitle();
    if (!folder) return;
    cx.spawn(async () => {
      const r = await exec(helper(), ["steps", "risks", "--folder", folder, "--json"]).catch(() => null);
      let risks = [];
      if (r && !r.code && r.stdout) { try { risks = list(JSON.parse(r.stdout)?.risks); } catch {} }
      if (!risks.length) risks = [{ id: "preview-risk", step: "review", severity: "high", title: "Fresh reviewer disabled on Review", detail: "Review may accept verdicts without a fresh independent subagent.", configHash: "preview" }];
      openRiskWarningDialog({ folder, project, version: version || this.map?.versions?.[0]?.version || "", risks, source: "delivery" });
    });
  }

  openModes() { openModeLabelDialog(null); }
  openWizard() { openSetupWizardDialog({ folder: this.folder || `${appHome()}/mine/pan`, project: this.projectTitle() }); }
  openAutomap() { openAutomapDialog({ folder: this.folder || `${appHome()}/mine/pan`, project: this.projectTitle() }); }

  ask(version, cx) {
    forget(this.folder, version);
    const folder = this.folder, project = this.projectTitle();
    if (!folder || checking()) { this.starting.ask(version, cx); return; }
    cx.spawn(async (cx) => {
      const r = await exec(helper(), ["steps", "risks", "--folder", folder, "--json"]).catch(() => null);
      let risks = [];
      if (r && !r.code && r.stdout) {
        try { risks = list(JSON.parse(r.stdout)?.risks); } catch {}
      }
      if (this.folder !== folder) return;
      if (risks.length > 0) {
        openRiskWarningDialog({ folder, project, version, risks, source: "delivery" });
        return;
      }
      this.starting.ask(version, cx);
    });
  }

  plan(version, cx) { this.tell("plan-version", version, cx); }

  // Sends a skill command (/skill or $skill on Codex) to the shepherd of the project shown.
  tell(skill, version, cx) {
    this.starting.close();
    order({ folder: this.folder, version, term: this.orch?.terminal, name: this.orch?.lead?.name ?? "the shepherd", skill }, cx);
  }

  // Computes visual status ("active" | "orchestrator" | "stopped" | "waiting" | "done" | "ready" | "idle") for each of the 7 stages.
  stageState(step, idx, v, st, m, isShipped, activeExecIdx, driver) {
    if (step.key === "plan") {
      if (isShipped || st) return "done";
      if (v.flagged) return "waiting";
      if (v.ready === true) return "ready";
      return "active";
    }
    const execIdx = idx - 1; // 0..5 matching FLOW
    if (st) {
      if (execIdx === activeExecIdx) {
        if (st.waiting) return "waiting";
        if (driver?.mode === "orchestrator") return "orchestrator";
        if (driver?.mode === "stopped") return "stopped";
        return "active";
      }
      if (execIdx < activeExecIdx || Boolean(m.byStep[step.key])) return "done";
      return "idle";
    }
    if (isShipped) return "done";
    return "idle";
  }

  // The names of the agents working on the step now. Build, review and test are done by sessions the
  // shepherd starts, so its own work (it may only be waiting for them) doesn't count there, but in Solo it does them.
  atWork(orch, step, way) {
    const tabs = spaces().flatMap((s) => s.tabs ?? []);
    const nameOf = (a) => { const tab = tabs.find((x) => x.id === a.tab); return tab?.named ? tab.name : a.pane_name || a.program?.name; };
    const busy = (a) => a?.status === "working";
    const team = this.forPan ? crew().map((x) => x.agent).filter(Boolean)
      : orch.space.id ? agents().filter((a) => a.space === orch.space.id && a.address !== orch.terminal?.address) : [];
    const names = team.filter(busy).map(nameOf);
    const lead = agents().find((a) => a.address === orch.terminal?.address);
    if (byShepherd(step, way) && busy(lead)) names.push(orch.lead?.name ?? "Shepherd");
    return names;
  }

  // Renders the 7-stage horizontal pipeline with continuous node spine + geometric loopback tracks.
  pipeline(t, v, st, m, isShipped, activeExecIdx, atWork, activeRun, driver, solo) {
    readOn();
    const stateColor = (s) => ({
      active: t.accent,
      orchestrator: t.working,
      stopped: t.muted,
      ready: t.accent,
      waiting: t.blocked,
      done: t.done,
      idle: veil("24"),
    })[s] ?? LINE;

    const states = STAGES.map((step, i) => this.stageState(step, i, v, st, m, isShipped, activeExecIdx, driver));

    // Top spine: 7 equal columns with continuous hairline connectors and status nodes.
    const spine = h_flex().w_full().items_center().pb(10)
      .children(STAGES.map((step, i) => {
        const s = states[i];
        const leftLit = i > 0 && (states[i - 1] === "done" || states[i - 1] === "ready");
        const rightLit = i < STAGES.length - 1 && (s === "done" || s === "ready");
        const nodeEl = s === "done"
          ? h_flex().size(22).flex_none().items_center().justify_center().rounded(11).bg(t.done + "26").border(1).border_color(t.done)
            .child(svg("mods/workspace-chrome/check.svg").size(12).text_color(t.done))
          : s === "active" || s === "orchestrator"
            ? h_flex().relative().size(22).flex_none().items_center().justify_center().rounded(11).bg(stateColor(s) + "26").border(1).border_color(atWork.length || s === "orchestrator" ? stateColor(s) + "40" : stateColor(s))
              .child(div().size(8).rounded(4).bg(stateColor(s)))
              // Turns only while an agent is at work on it.
              .when(atWork.length > 0 || s === "orchestrator", (el) => el.child(svg("mods/arcadery/turning.svg").absolute().left(-6).top(-6).size(32).text_color(stateColor(s)).spin(s === "orchestrator" ? 2000 : 1400)))
            : s === "ready"
              ? h_flex().size(22).flex_none().items_center().justify_center().rounded(11).bg(t.accent + "26").border(1).border_color(t.accent)
                .child(svg("mods/workspace-chrome/check.svg").size(12).text_color(t.accent))
            : s === "waiting"
              ? h_flex().size(22).flex_none().items_center().justify_center().rounded(11).bg(t.blocked + "26").border(1).border_color(t.blocked)
                .child(div().size(8).rounded(4).bg(t.blocked))
              : s === "stopped"
                ? h_flex().size(22).flex_none().items_center().justify_center().rounded(11).bg(veil("10")).border(1).border_color(t.muted)
                  .child(div().size(7).rounded(1).bg(t.muted))
                : h_flex().size(22).flex_none().items_center().justify_center().rounded(11).bg(veil("08")).border(1).border_color(veil("28"))
                  .child(mono(String(i + 1), 10).text_color(t.dim));

        return h_flex().flex_1().min_w(0).items_center()
          .child(div().flex_1().h(i === 0 ? 0 : 1).bg(i === 0 ? "#00000000" : leftLit ? t.done + "88" : veil("1f")))
          .child(nodeEl)
          .child(div().flex_1().h(i === STAGES.length - 1 ? 0 : 1).bg(i === STAGES.length - 1 ? "#00000000" : rightLit ? t.done + "88" : veil("1f")));
      }));

    // Stage cards: 7 equal columns directly aligned under each spine node.
    const cards = h_flex().w_full().gap(8).items_stretch()
      .children(STAGES.map((step, i) => {
        const s = states[i];
        const info = m.byStep[step.key];
        const tok = info ? (info.input + info.output) : 0;
        const here = s === "active" || s === "orchestrator" || s === "waiting" || s === "ready";
        const isExecActive = st && (i - 1) === activeExecIdx;
        const who = isExecActive
          ? s === "orchestrator" && driver.working ? driver.working.names.join(", ")
            : s === "orchestrator" ? `Via ${driver.label}${driver.who && driver.who !== driver.label ? ` (${driver.who})` : ""}`
            : atWork.length ? atWork.join(", ") : st.waiting ? null : s === "stopped" ? "Runner stopped" : activeRun?.alive ? (activeRun.say || `${modeLabel("barrage")} working`) : "Nobody at work now"
          : null;
        const topBar = here || s === "stopped" ? stateColor(s) : s === "done" ? t.done + "80" : "#00000000";
        const border = here || s === "stopped" ? stateColor(s) : s === "done" ? t.done + "38" : LINE;
        const bg = s === "active" || s === "ready" ? t.accent + "14" : s === "orchestrator" ? t.working + "16" : s === "waiting" ? t.blocked + "16" : s === "stopped" ? veil("0c") : s === "done" ? veil("08") : veil("05");
        const stepView = this.stepViews?.[step.key] ?? null;
        const nextSkill = stepView?.effective?.skill || step.skill;
        const runSkill = (list(st?.by).find((b) => b?.skill)?.skill) ?? null;
        const sub = step.key === "plan" && !stepView?.override?.skill
          ? (v.flagged ? "Flagged" : v.ready ? "Ready" : isShipped || st ? "Groomed" : nextSkill)
          : nextSkill;
        const audit = stepView?.audit ?? null;
        const auditStatus = audit?.status ?? "Static check: OK";
        const auditDot = auditStatus === "Static warning" ? t.blocked : auditStatus === "Needs wrapper" ? t.working : t.done;
        const skillTip = [
          `${step.label} · Click to configure step`,
          isExecActive && runSkill && runSkill !== nextSkill
            ? `Active run skill: ${runSkill} · Next run: ${nextSkill}`
            : `Skill: ${nextSkill}`,
          `Skill Audit (experimental): ${auditStatus}`,
          "Experimental static check until Skill Quality & Evals (1.3.0) ships properly tested and hardened.",
        ].join("\n");
        // Single-Harness runs on the shepherd's own harness, so there is nothing to choose.
        const configured = !solo ? harnessFor(step.key, this.map) : harnessFor(step.key, null) && [...HARNESS[solo], solo, null];
        const liveKey = isExecActive && activeRun?.harness && HARNESS[activeRun.harness] ? activeRun.harness : null;
        const harness = liveKey ? [HARNESS[liveKey][0], HARNESS[liveKey][1], liveKey, configured?.[3] ?? null, configured && configured[2] !== liveKey ? configured[0] : null] : configured;

        return v_flex().id(`diag-step-${step.key}`).flex_1().min_w(0).rounded(8).overflow_hidden().bg(bg).border(1).border_color(border)
          .cursor_pointer().hover((x) => x.border_color(t.accent)).tooltip(skillTip)
          .on_click((_e, cx) => { cx.stop_propagation(); this.openStep(step.key, cx); })
          .child(div().w_full().h(2).bg(topBar))
          .child(v_flex().flex_1().p(10).gap(4)
            .child(h_flex().gap(4).items_center()
              .child(div().flex_1().min_w(0).truncate().child(display(step.short ?? step.label, 12.5).text_color(here ? stateColor(s) : s === "done" ? t.foreground : t.muted)))
              .when(isExecActive && Number(st.round ?? 1) > 1, (el) => el.child(mono(`r${st.round}`, 10).px(4).py(1).rounded(3).bg(veil("14")).text_color(stateColor(s))))
              .child(div().id(`diag-audit-dot-${step.key}`).size(6).flex_none().rounded(3).bg(auditDot)
                .tooltip(`Skill Audit (experimental): ${auditStatus}`))
              .when(Boolean(harness), (el) => el.child(solo ? div().id(`diag-harness-${step.key}`).flex_none().tooltip(step.key === "review" ? `${modeLabel("solo")}: a fresh subagent of the shepherd reviews, on ${harness[0]}` : `${modeLabel("solo")}: the shepherd does this step itself, on ${harness[0]}`)
                .child(svg(harness[1]).size(13).text_color(here ? stateColor(s) : t.muted))
                : div().id(`diag-harness-${step.key}`).flex_none().cursor_pointer()
                .tooltip(harness[4]
                  ? `Running on ${harness[0]}${activeRun?.model ? ` (${activeRun.model})` : ""}. Next run configured for ${harness[4]}. Click to change ${step.key} harness`
                  : `Runs on ${harness[0]}${harness[3] ? "" : " (the switch)"}. Click to set ${step.key} to ${(() => { const cycle = STEP_HARNESSES[step.key]; const next = cycle[(cycle.indexOf(harness[3] ?? "default") + 1) % cycle.length]; return next === "default" ? "the switch" : HARNESS[next][0]; })()}`)
                .on_click((_e, cx) => { cx.stop_propagation(); const folder = this.folder; if (!folder) return; const cycle = STEP_HARNESSES[step.key]; const next = cycle[(cycle.indexOf(harness[3] ?? "default") + 1) % cycle.length]; cx.spawn(async (cx) => { await exec(helper(), ["roadmap", "harness", step.key, next, "--folder", folder]).catch(() => null); this.read(cx); }); })
                .child(svg(harness[1]).size(13).text_color(here ? stateColor(s) : t.muted)))))
            .child(div().w_full().truncate().child(mono(sub, 10).text_color(step.key === "plan" && v.ready ? t.accent : t.dim)))
            .when(Boolean(who), (el) => el.child(h_flex().pt(3).gap(5).items_center()
              .child(atWork.length ? mark(t, "working", 7) : div().size(5).flex_none().rounded(3).bg(t.idle))
              .child(div().flex_1().min_w(0).truncate().text_size(11).text_color(atWork.length ? t.foreground : t.dim).child(who))))
            .when(Boolean(info), (el) => el.child(h_flex().pt(3).gap(6).items_center()
              .when(info.seconds > 0, (x) => x.child(mono(fmtDuration(info.seconds), 10).text_color(t.muted)))
              .when(tok > 0, (x) => x.child(mono(`${fmtTokens(tok)}`, 10).text_color(t.dim)))))
            .when(isExecActive && Boolean(st?.waiting), (el) => el.child(div().pt(2).text_size(11).text_color(t.blocked).whitespace_normal().child(st.waiting))));
      }));

    // Geometric nested loopback tracks aligned to the 7-column grid:
    // Col 0 = Plan, Col 1 = Build, Col 2 = Review, Col 3 = Test, Col 4 = Ship, Col 5 = Live, Col 6 = Retro.
    // Each loop row uses proportional flex spacers so its vertical drop starts under its source column
    // and sweeps cleanly back to Build (col 1) with rounded hairline borders!
    const loopTrack = (fromStep, spanCols, tailCols, tag) => {
      const hits = m.backFrom.filter((b) => b.from === fromStep);
      const taken = hits.length > 0;
      const reasons = hits.map((h) => h.why).filter(Boolean).join(" · ");
      const ink = taken ? t.blocked : veil("24");
      const textInk = taken ? t.blocked : t.dim;
      return h_flex().w_full().min_w(0).items_start()
        // Left spacer: Plan (1 col) + half of Build (0.5 col) = 15 units (out of 70 total)
        .child(div().flex_basis(0).flex_grow(15).h(1))
        // The U-shaped return bracket spanning from center of Build to center of source stage
        .child(v_flex().flex_basis(0).flex_grow(spanCols * 10).min_w(0)
          .child(h_flex().w_full().min_w(0).h(18).items_end()
            .child(div().w_full().min_w(0).h_full().border_l(taken ? 2 : 1).border_b(taken ? 2 : 1).border_r(taken ? 2 : 1)
              .border_color(ink).rounded_bl(8).rounded_br(8).relative()
              .child(div().absolute().left(-5).top(-5).text_size(9).text_color(taken ? t.blocked : veil("44")).child("▲"))
              .child(h_flex().size_full().min_w(0).overflow_hidden().px(10).pb(3).gap(6).items_end().justify_center()
                .child(mono(taken ? `${tag} · ${hits.length}×` : tag, 10).flex_none().text_color(textInk))
                .when(Boolean(reasons), (el) => el.child(div().id(`loop-why-${fromStep}`).flex_1().min_w(0).truncate().tooltip(reasons).text_size(10.5).text_color(t.muted).child(reasons)))))))
        // Right spacer: remaining columns
        .child(div().flex_basis(0).flex_grow(tailCols * 10 + 5).h(1));
    };

    return v_flex().w_full().p(16).gap(0).rounded(12).bg(GLASS).border(1).border_color(LINE)
      .child(spine)
      .child(cards)
      .child(v_flex().w_full().pt(4).gap(4)
        .child(loopTrack("review", 1, 4, "bugs"))
        .child(loopTrack("test", 2, 3, "broken"))
        .child(loopTrack("live", 4, 1, "roll back, then fix")));
  }

  // Left detail card: specs in the selected version.
  specsCard(t, v) {
    const specs = list(v.specs);
    const done = specs.filter((s) => s.status === "complete").length;
    return v_flex().flex_basis(0).flex_grow(3).min_w(260).p(14).gap(8).rounded(10).bg(GLASS).border(1).border_color(LINE)
      .child(h_flex().w_full().items_center().gap(8)
        .child(display("Specs", 13).text_color(t.foreground))
        .child(mono(`${done}/${specs.length}`, 11).text_color(done === specs.length && specs.length ? t.done : t.dim)))
      .when(!specs.length, (el) => el.child(div().text_size(12).text_color(t.dim).child("No specs in this version yet.")))
      .children(specs.map((s, i) => {
        const draft = s.status === "draft", stuck = s.status === "blocked";
        return v_flex().id(`diag-spec-${s.id ?? i}`).py(6).gap(3).when(i > 0, (x) => x.border_t(1).border_color(veil("12")))
          .child(h_flex().w_full().gap(8).items_center()
            .child(specSign(t, s.status))
            .child(mono(s.id ?? "", 10.5).flex_none().text_color(t.dim))
            .child(div().flex_1().min_w(0).whitespace_normal().text_size(12.5).line_height("17px")
              .text_color(s.status === "complete" ? t.muted : draft ? t.dim : t.foreground)
              .child(String(s.title ?? s.id ?? "")))
            .when(Boolean(s.risk), (x) => x.child(mono(s.risk, 10).flex_none().px(5).py(1).rounded(4).bg(veil("0c")).text_color(RISK_TONE(t, s.risk))))
            .when(draft && !s.risk, (x) => x.child(mono("draft", 10).flex_none().text_color(t.dim))))
          .when(stuck && Boolean(s.blocker), (x) => x.child(div().pl(20).text_size(11.5).text_color(t.blocked).whitespace_normal().child(String(s.blocker))));
      }));
  }

  // Right detail card: telemetry numbers, token-split bar, and step history.
  telemetryCard(t, m) {
    const totalTok = m.inTok + m.cachedTok + m.outTok;
    const cachePct = (m.inTok + m.cachedTok) > 0 ? Math.round((m.cachedTok / (m.inTok + m.cachedTok)) * 100) : null;
    const stat = (k, val, color = t.foreground) => v_flex().flex_1().min_w(72).px(10).py(8).gap(2).rounded(8).bg(veil("06")).border(1).border_color(veil("14"))
      .child(div().text_size(11).text_color(t.dim).child(k))
      .child(mono(val, 14).text_color(color));

    return v_flex().flex_basis(0).flex_grow(2).min_w(240).gap(12)
      .child(v_flex().w_full().p(14).gap(10).rounded(10).bg(GLASS).border(1).border_color(LINE)
        .child(display("Numbers", 13).text_color(t.foreground))
        .child(h_flex().w_full().gap(8)
          .child(stat("Rounds", m.maxRound ? String(m.maxRound) : "—"))
          .child(stat("Sent back", String(m.sentBack), m.sentBack ? t.blocked : t.foreground)))
        .child(h_flex().w_full().gap(8)
          .child(stat("Rollbacks", String(m.rollbacks), m.rollbacks ? t.blocked : t.foreground))
          .child(stat("Start → Live", m.leadSeconds != null ? fmtDuration(m.leadSeconds) : "—")))
        .child(v_flex().w_full().pt(4).gap(6).border_t(1).border_color(veil("14"))
          .child(h_flex().w_full().items_center()
            .child(div().text_size(11.5).text_color(t.dim).child("Tokens"))
            .child(div().flex_1())
            .child(mono(totalTok ? `${fmtTokens(totalTok)}${cachePct != null ? ` · ${cachePct}% cached` : ""}` : "No token data yet", 11).text_color(totalTok ? t.foreground : t.dim)))
          .when(totalTok > 0, (el) => el
            .child(h_flex().w_full().h(6).gap(2)
              .when(m.inTok > 0, (x) => x.child(div().h(6).min_w(3).flex_basis(0).flex_grow(m.inTok).rounded(2).bg(t.working)))
              .when(m.cachedTok > 0, (x) => x.child(div().h(6).min_w(3).flex_basis(0).flex_grow(m.cachedTok).rounded(2).bg(t.accent + "80")))
              .when(m.outTok > 0, (x) => x.child(div().h(6).min_w(3).flex_basis(0).flex_grow(m.outTok).rounded(2).bg(t.blocked))))
            .child(h_flex().w_full().flex_wrap().gap(10).text_size(11).text_color(t.muted)
              .child(h_flex().gap(5).items_center().child(div().size(6).rounded(2).bg(t.working)).child(mono(`${fmtTokens(m.inTok)} in`, 10.5)))
              .child(h_flex().gap(5).items_center().child(div().size(6).rounded(2).bg(t.accent + "80")).child(mono(`${fmtTokens(m.cachedTok)} cached`, 10.5)))
              .child(h_flex().gap(5).items_center().child(div().size(6).rounded(2).bg(t.blocked)).child(mono(`${fmtTokens(m.outTok)} out`, 10.5)))))))
      .when(m.hist.length > 0, (el) => el.child(v_flex().w_full().p(14).gap(6).rounded(10).bg(GLASS).border(1).border_color(LINE)
        .child(display("History", 13).text_color(t.foreground))
        .children(m.hist.map((h, i) => {
          const back = h.next === "build";
          const tok = h.tokens ? fmtTokens((h.tokens.input ?? 0) + (h.tokens.output ?? 0)) : "";
          return v_flex().id(`diag-hist-${i}`).py(5).gap(2).when(i > 0, (x) => x.border_t(1).border_color(veil("12")))
            .child(h_flex().w_full().gap(8).items_center()
              .child(mono(`r${h.round ?? 1}`, 10.5).w(20).flex_none().text_color(t.dim))
              .child(mono(`${h.step} → ${h.next ?? ""}`, 11).flex_1().min_w(0).truncate().text_color(back ? t.blocked : t.foreground))
              .child(mono(h.seconds != null ? fmtDuration(h.seconds) : "—", 10.5).flex_none().text_color(t.muted))
              .when(Boolean(tok), (x) => x.child(mono(tok, 10.5).flex_none().text_color(t.dim))))
            .when(Boolean(h.why), (x) => x.child(div().pl(28).text_size(11).text_color(back ? t.blocked : t.dim).whitespace_normal().child(h.why)));
        }))));
  }

  // Takes the keyboard when it comes into view: the terminal behind it is out of sight, and what is
  // typed must not land in it, or in another agent.
  render(cx) { return drawn(this, () => this.draw(cx)); }

  draw(cx) {
    const me = this.forPan ? "pan" : "lead";
    if (roadmaps.shown !== me && roadmapShown() === me) {
      roadmaps.shown = me;
      cx.spawn(async (cx) => { await cx.sleep(60); if (roadmapShown() === me) this.handle.focus(); });
    }
    return div().id(`roadmap-${me}`).track_focus(this.handle).size_full().child(this.view(cx));
  }

  // What keeps Start from being pressed, under the header: the reasons, or what the answer is doing, and Try again
  // when the answer failed. Full width, so long reasons wrap.
  startNotes(t, v, look) {
    const folder = this.folder, msgs = look.reasons.length ? look.reasons : look.text ? [look.text] : [];
    return v_flex().w_full().gap(4)
      .children(msgs.map((m, i) => infoLine(`diag-startable-${v.version}-${i}`, m, look.retry ? t.blocked : t.muted)))
      .when(look.retry, (el) => el.child(button(t, `diag-startable-retry-${v.version}`, "Try again", (cx) => retryStartable(this.folder, this.text, cx, () => this.folder === folder), { tip: "Asks again whether it can start" })));
  }

  startButton(t, v, look) {
    const label = `Start ${v.version}`;
    if (!look.enabled) return button(t, `diag-start-${v.version}`, label, () => {}, { off: true, tip: look.tip || label });
    return button(t, `diag-start-${v.version}`, label, (cx) => this.ask(v.version, cx), { strong: true, tip: "Builds, reviews, tests, merges and deploys this version, then checks it live and runs a retro. Asks once more to confirm" });
  }

  view(cx) {
    const t = theme();
    const orch = this.forPan
      ? { folder: `${appHome()}/mine/pan`, lead: { name: "Pan" }, space: { name: "Arcadery", id: null }, terminal: findPan() }
      : activeOrchestrator();
    this.orch = orch;
    this.follow(cx, orch?.folder ?? null);
    const vis = Boolean(window()?.visible);
    const sig = this.folder ? stageSignature(this.folder) : "";
    if (!checking() && this.folder && ((vis && !this.wasVisible) || (this.stageSig && sig !== this.stageSig))) this.read(cx);
    this.wasVisible = vis;
    this.stageSig = sig;
    const dlg = shared("mine.dialogResult");
    if (dlg?.at && dlg.at !== this.lastDlgAt) {
      if (dlg.kind === "step-saved" && (!dlg.folder || samePath(dlg.folder, this.folder))) {
        this.lastDlgAt = dlg.at;
        this.loadSteps(this.folder, cx);
      } else if (dlg.kind === "risk-continue" && dlg.source === "delivery" && dlg.folder && samePath(dlg.folder, this.folder) && dlg.version) {
        this.lastDlgAt = dlg.at;
        this.starting.ask(dlg.version, cx);
      }
    }
    if (!orch) return v_flex().size_full().p(24).child(div().text_size(13).text_color(t.dim).child("Select a shepherd to view its roadmap."));
    if (!this.map) return v_flex().size_full().p(24).child(div().text_size(13).text_color(t.dim).child("No roadmap.json found for this project."));
    // The answer Start reads is asked again when roadmap.json, a runner or the mode changed (order.js).
    readStartMode();
    const folderNow = this.folder;
    refreshStartable(folderNow, this.text, cx, () => this.folder === folderNow);

    const versions = list(this.map.versions);
    const running = versions.filter((v) => v.stage?.at && v.status !== "current");
    const current = versions.filter((v) => v.status === "current"); // live: always the first
    // Ahead in version order, whatever their old planned/proposed label.
    const planned = versions.filter((v) => !v.stage?.at && (v.status === "planned" || v.status === "proposed"));
    const proposed = [];
    const shipped = versions.filter((v) => !v.stage?.at && v.status === "released").reverse();
    const ordered = [...current, ...running, ...planned, ...proposed, ...shipped];

    const v = this.chooseVersion(ordered);
    if (!v) return v_flex().size_full().p(24).child(div().text_size(13).text_color(t.dim).child("No versions on this roadmap yet."));

    const m = metricsOf(v);
    const specs = list(v.specs), doneSpecs = specs.filter((s) => s.status === "complete").length;
    const st = stageOf(v);
    const isShipped = v.status === "current" || v.status === "released";
    const isFuture = v.status === "planned" || v.status === "proposed";
    const activeRun = runOf(this.folder, v.version);
    const driver = st ? driverOf(this.folder, v.version, st) : null;
    const badge = st ? stageBadge(t, this.folder, v.version, st) : null;
    const leadName = this.forPan ? "Pan" : (orch?.lead?.name ?? "Shepherd");
    const harness = orch?.terminal?.program?.key ?? null;
    const runner = this.runner.view(t, "diag", this.folder, v.version, st?.waiting, st, { way: v.way || st?.way, term: orch?.terminal ?? null, leadName, harness });
    const planning = !st && isFuture ? planState(this.folder, v) : null;
    const startingOrder = !st && isFuture ? startState(this.folder, v) : null;
    const mayPlan = !st && !activeRun?.alive && !isShipped && isFuture ? planLook(this.folder, v.version) : null, canPlan = Boolean(mayPlan?.show);
    const canStart = startShows({ status: v.status, ready: v.ready === true, begun: Boolean(st || activeRun?.alive), busy: Boolean(planning || startingOrder), continueOn: Boolean(activeRun?.continue) });
    // What Start says, and the lines under the version: the answer decides both (order.js).
    const look = startLook(this.folder, v.version, { show: canStart }), lines = linesFor(this.folder, v.version, look.reasons);
    const confirming = this.starting.version === v.version && !planning && !startingOrder;
    const note = noteOf(this.folder, v);
    const recoverOrder = st ? recoverState(this.folder, v) : null;
    const showNote = Boolean(note) && !(startingOrder && note.kind === "start") && !(Boolean(recoverOrder) && note.kind === "recover");
    const activeExecIdx = st ? (STAGE_INDEX[st.at] ?? -1) : -1;
    const atWork = driver?.working ? driver.working.names : st ? this.atWork(orch, st.at, st.way) : [];
    const activeHarness = normHarness(harness) ?? normHarness(runsOn);
    const activeHarnessInfo = HARNESS[activeHarness] ?? null;
    const noSolo = Boolean(activeHarness) && activeHarness !== "claude" && activeHarness !== "agy";
    const isClaude = activeHarness === "claude";
    if (!checking()) { readOn(cx); readMode(cx); readDynamic(cx); }

    const pillDot = (item) => item.stage?.at ? (item.stage.waiting ? t.blocked : t.working)
      : item.status === "current" ? t.accent
      : item.ready === true ? t.done
      : item.flagged ? t.blocked : null;

    // Prominent mode banner at the top of Delivery so the active / default mode is unmistakable at a glance.
    const modeBanner = () => {
      const recorded = v.way && WAYS[v.way] ? v.way : null;
      const way = recorded ?? (isFuture ? savedMode : null);
      const info = way ? WAYS[way] : null;
      const barName = modeLabel("barrage"), flockName = modeLabel("flock"), soloName = modeLabel("solo");
      const runningNow = Boolean(st && recorded);
      const unsupported = !runningNow && !isShipped && way === "solo" && noSolo;
      const tone = unsupported ? t.blocked
        : runningNow ? (way === "barrage" ? t.accent : t.working)
        : isShipped && recorded ? t.done
        : way ? t.accent
        : t.muted;
      const title = way ? modeLabel(way) : isShipped ? "Before modes" : "No mode set";
      const sub = unsupported
        ? `${soloName} needs Claude Code or Antigravity (currently on ${activeHarnessInfo?.[0] ?? activeHarness})`
        : info ? info.what
        : isShipped ? `Shipped before ${barName}, ${flockName} and ${soloName} were recorded`
        : `Click Start on a ready version to pick ${barName}, ${flockName} or ${soloName}`;
      const tag = runningNow ? `Running · ${v.version}`
        : isShipped && recorded ? `Shipped · ${v.version}`
        : isShipped ? `Shipped · ${v.version}`
        : way ? "Your mode · next start"
        : "Unset";
      const showDynamicBadge = (Boolean(st) || isShipped)
        ? v.dynamicWorkflows === true
        : (isFuture && savedDynamic && isClaude && (savedMode === "solo" || savedMode === null));
      const dynamicTip = "Started with dynamic workflows allowed, not that one ran.";
      const toggleDynamic = (cx) => {
        if (this.togglingDynamic) return;
        const next = savedDynamic ? "off" : "on";
        this.togglingDynamic = true;
        cx.notify();
        cx.spawn(async (cx) => {
          const r = await exec(helper(), ["dynamic", next]).catch((e) => ({ code: 1, stderr: String(e) }));
          this.togglingDynamic = false;
          if (!r.code) savedDynamic = next === "on";
          cx.notify();
        });
      };

      return h_flex().id("diag-mode-banner").w_full().rounded(10).overflow_hidden().bg(GLASS_STRONG).border(1).border_color(tone + "66")
        .child(div().w(4).self_stretch().flex_none().bg(tone))
        .child(v_flex().flex_1().min_w(0).px(14).py(10).gap(4)
          .child(h_flex().w_full().gap(10).items_center()
            .child(h_flex().flex_1().min_w(0).flex_wrap().gap(8).items_center()
              .child(div().id("diag-mode-title")
                .when(Boolean(way), (x) => x.cursor_pointer().tooltip("Right-click to rename mode").on_mouse_down("right", (_e, cx) => { cx.stop_propagation(); openModeLabelDialog(way); }))
                .child(display(title, 22).flex_none().text_color(unsupported ? t.blocked : t.foreground)))
              .when(Boolean(way), (el) => el.child(infoIcon(t, "diag-mode-info", modeHelp(way))))
              .child(mono(tag, 11).flex_none().px(7).py(2).rounded(5).bg(tone + "24").text_color(tone))
              .when(showDynamicBadge, (el) => el.child(mono("Dynamic workflows", 11).id("diag-dynamic-badge").flex_none().px(7).py(2).rounded(5)
                .bg(t.accent + "24").text_color(t.accent).tooltip(dynamicTip)))
              .when(Boolean(st?.takeover), (el) => el.child(mono(`Took over from ${barName}`, 11).flex_none().px(7).py(2).rounded(5).bg(t.accent + "24").text_color(t.accent)))
              .when(unsupported, (el) => el.child(mono(`Unavailable on ${activeHarnessInfo?.[0] ?? activeHarness}`, 11).flex_none().px(7).py(2).rounded(5).bg(t.blocked + "24").text_color(t.blocked))))
            .when(isClaude, (el) => el.child(button(t, "diag-dynamic-toggle", savedDynamic ? "Dynamic workflows: On" : "Dynamic workflows: Off", toggleDynamic, {
              off: this.togglingDynamic,
              tip: "Single-Harness only. Applies to Claude Code sessions started or resumed from then on.",
            })))
            .child(button(t, "diag-rename-modes", "Mode names", () => this.openModes(), { tip: "Rename Pipeline, Multi-Harness, and Single-Harness display labels" }))
            .when(way === "solo" && Boolean(activeHarnessInfo), (el) => el.child(h_flex().gap(6).items_center().flex_none().px(8).py(3).rounded(6).bg(GLASS).border(1).border_color(LINE)
              .child(svg(activeHarnessInfo[1]).size(14).flex_none().text_color(unsupported ? t.blocked : t.foreground))
              .child(mono(activeHarnessInfo[0], 11).text_color(unsupported ? t.blocked : t.muted)))))
          .child(div().text_size(12.5).line_height("18px").text_color(unsupported ? t.blocked : t.muted).whitespace_normal().child(sub)));
    };

    return v_flex().id("diagram-scroll").size_full().min_h(0).overflow_y_scrollbar().mode("hover").p(20).gap(16)
      // 0. Prominent mode banner (Solo / Flock / Barrage)
      .child(modeBanner())
      // 1. Version picker rail
      .child(h_flex().w_full().flex_wrap().gap(6).items_center()
        .children(ordered.slice(0, 10).map((item) => {
          const on = item.version === v.version, dot = pillDot(item);
          return h_flex().id(`diag-pick-${item.version}`).h(27).px(10).gap(6).items_center().rounded(7).cursor_pointer()
            .bg(on ? t.accent + "24" : GLASS).border(1).border_color(on ? t.accent : LINE)
            .hover((x) => x.bg(GLASS_STRONG))
            .on_click((_e, cx) => { this.picked.set(this.folder, item.version); this.starting.cancel(cx); cx.notify(); })
            .when(Boolean(dot), (el) => el.child(div().size(6).rounded(3).bg(dot)))
            .child(mono(item.version, 11.5).text_color(on ? t.accent : t.foreground))
            .when(item.status === "current", (el) => el.child(div().text_size(10.5).text_color(on ? t.accent : t.dim).child("live")));
        })))

      // 2. Hero version header + Plan / Start actions
      .child(v_flex().w_full().gap(8)
        .when(Boolean(v.epic), (el) => {
          const epic = list(this.map?.epics).find((e) => e.key === v.epic);
          const crumb = epic?.name ? `${v.epic} · ${epic.name}` : v.epic;
          return el.child(h_flex().gap(6).items_center()
            .child(mono(crumb, 11).px(6).py(2).rounded(4).bg(GLASS).border(1).border_color(LINE).text_color(t.muted))
            .when(isHttpUrl(epic?.url), (x) => x.child(h_flex().id(`diag-epic-link-${v.epic}`).h(20).px(5).items_center().rounded(4).cursor_pointer()
              .hover((s) => s.bg(GLASS_STRONG)).tooltip("Open in Jira")
              .on_click(() => exec(helper(), ["open", epic.url]).catch(() => null))
              .child(mono("↗", 11).text_color(t.dim)))));
        })
        .child(h_flex().w_full().flex_wrap().gap(10).items_center()
          .child(mono(v.version, 12.5).px(8).py(3).rounded(6).bg(st ? t.working + "26" : isShipped ? t.done + "26" : t.accent + "22")
            .text_color(st ? t.working : isShipped ? t.done : t.accent))
          .child(display(String(v.name ?? ""), 20).text_color(t.foreground))
          .when(isHttpUrl(v.url), (el) => el.child(h_flex().id(`diag-story-link-${v.version}`).h(22).px(6).items_center().rounded(4).cursor_pointer()
            .bg(GLASS).border(1).border_color(LINE).hover((s) => s.bg(GLASS_STRONG)).tooltip("Open in Jira")
            .on_click(() => exec(helper(), ["open", v.url]).catch(() => null))
            .child(mono("Jira ↗", 10.5).text_color(t.muted))))
          .when(Boolean(st), (el) => el.child(mono(badge.text, 11).id(`diag-stage-${v.version}`).px(7).py(2).rounded(5)
            .bg(badge.color + "26").text_color(badge.color).when(Boolean(badge.tip), (x) => x.tooltip(badge.tip))))
          .when(!st && v.ready === true && look.enabled, (el) => el.child(mono("Ready to start", 11).px(7).py(2).rounded(5).bg(t.accent + "26").text_color(t.accent)))
          .when(!st && Boolean(v.flagged), (el) => el.child(mono(`Flagged: ${v.flagged}`, 11).px(7).py(2).rounded(5).bg(t.blocked + "26").text_color(t.blocked)))
          .when(!st && isShipped, (el) => el.child(mono(v.date ? `Shipped ${v.date}` : "Shipped", 11).px(7).py(2).rounded(5).bg(t.done + "26").text_color(t.done)))
          .child(div().flex_1())
          .when(canPlan, (el) => el.child(button(t, `diag-plan-${v.version}`, planning ? (planning === "sending" ? "Sending" : "Planning") : v.flagged || v.ready ? "Re-plan" : "Plan",
            (cx) => this.plan(v.version, cx),
            { strong: !v.ready && !planning, off: Boolean(planning) || !mayPlan.enabled, tip: planning ? `${leadName} is at it` : mayPlan.tip || "Grooms the version's specs, challenges them with a fresh agent, and marks it ready to start (never builds yet)" })))
          .when(!st && Boolean(startingOrder), (el) => el.child(h_flex().gap(8).items_center()
            .child(button(t, `diag-starting-${v.version}`,
              startingOrder === "waiting" ? `Waiting for your unsent text in ${leadName}'s chat` : "Sending…",
              () => {},
              { off: true, tip: startingOrder === "waiting" ? `Waiting for your unsent text in ${leadName}'s chat` : `Sending start order to ${leadName}` }))
            .child(button(t, `diag-cancel-start-${v.version}`, "Cancel",
              (cx) => cancelOrder(this.folder, v.version, "start", cx),
              { tip: "Stop waiting to send Start to the shepherd" }))))
          .when(look.show && !confirming, (el) => el.child(this.startButton(t, v, look))))
        .when(look.show && !confirming && (look.reasons.length > 0 || Boolean(look.text)), (el) => el.child(this.startNotes(t, v, look)))
        .when(Boolean(v.goal), (el) => el.child(div().text_size(13).line_height("19px").text_color(t.muted).whitespace_normal().child(String(v.goal))))
        .when(lines.length > 0, (el) => el.child(relations(t, `diag-rel-${v.version}`, lines)))
        .when(specs.length > 0, (el) => el.child(h_flex().w_full().h(3).gap(2).pt(2)
          .children(specs.map((s) => div().h(3).flex_1().rounded(1)
            .bg(s.status === "complete" ? t.done : s.status === "in_progress" ? t.working : s.status === "blocked" ? t.blocked : veil("20"))))))
        .when(Boolean(runner), (el) => el.child(runner))
        .when(confirming, (el) => el.child(this.starting.view(t, `diag-${v.version}`,
          { leadName, harness, folder: this.folder, text: this.text, start: (way, version, cx) => this.launch(way, version, cx) })))
        .when(showNote, (el) => el.child(h_flex().w_full().gap(8).items_center()
          .child(div().flex_1().min_w(0).whitespace_normal().text_size(12).text_color(note.err ? t.blocked : note.waits ? t.muted : t.done).child(note.text))
          .when(Boolean(note.canCancel), (x) => x.child(button(t, `diag-cancel-plan-${v.version}`, "Cancel",
            (cx) => cancelOrder(this.folder, v.version, note.kind ?? "plan", cx),
            { tip: "Stop waiting to send this order to the shepherd" }))))))

      // 3. Architectural 7-stage pipeline + geometric loopback tracks
      .child(this.pipeline(t, v, st, m, isShipped, activeExecIdx, atWork, activeRun, driver, v.way === "solo" ? (HARNESS[harness === "antigravity" ? "agy" : harness] ? (harness === "antigravity" ? "agy" : harness) : "claude") : null))

      // 4. Two-column bottom detail grid: Specs (left) + Numbers & History (right)
      .child(h_flex().w_full().flex_wrap().gap(14).items_start()
        .child(this.specsCard(t, v))
        .child(this.telemetryCard(t, m)));
  }
}
