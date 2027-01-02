// The right panel's roadmap: the shown project's roadmap.json, which its shepherd keeps, or
// Arcadery's own (mine/pan/roadmap.json, kept by Pan) while Pan is in view
// (format in mine/orchestrator.md). What is happening now on top, then what comes next, what is
// only proposed, and what has shipped. Follows the file as it changes, and lets the person drop
// in a new idea or start a ready version.
import { div, svg } from "gpui-kit";
import { h_flex, v_flex, Input, InputState } from "gpui-base";
import { appHome, checking, exec, readTextFile, run, shared, spaces, theme, window } from "herdr";
import { node, shownView } from "./agents.js";
import { led, shepherdOf } from "./leads.js";
import { cancelOrder, forget, noteOf, order, planState, recoverState, startState } from "./send.js";
import { askPill, decisions } from "./asks.js";
import { RunnerControls, StartBox, runOf, stageBadge } from "./runner.js";
import { linesFor, planLook, planShows, readStartMode, refreshStartable, retryStartable, startLook, startShows } from "./order.js";
import { FLOW, STAGE_INDEX, publishStage, stageSignature, stageOf, watchRoadmap } from "./stage.js";
import { drawAgain, drawn } from "./drawing.js";
import { helper, samePath } from "./env.js";
import { EDGE, GLASS, GLASS_STRONG, LINE, button, display, label, mono, openModeLabelDialog, openRiskWarningDialog, openStepConfigDialog, veil, well, relations } from "./ui.js";

const FILE = "roadmap.json", RAIL = 21, INSET = 40;
const SPEC = { complete: "Done", in_progress: "In progress", blocked: "Blocked", pending: "To do", draft: "Draft" };
const ORDER = ["complete", "in_progress", "blocked", "pending", "draft"];
const list = (x) => Array.isArray(x) ? x : [];
const isHttpUrl = (u) => typeof u === "string" && /^https?:\/\/\S+$/.test(u);
const shown = () => { const panel = node("panel"); return Boolean(panel) && !panel.hidden && node("panel-body")?.active === "roadmap"; };
// One line under a version: plain text that wraps, with its full text as the tooltip.
const infoLine = (key, text, color, tip) => div().id(key).text_size(11.5).line_height("16px").text_color(color).whitespace_normal().child(text)
  .when(Boolean(tip), (el) => el.tooltip(tip));
const tone = (t, status) => ({ complete: t.done, in_progress: t.working, blocked: t.blocked, draft: veil("18") })[status] ?? veil("2e");

export default class Roadmap {
  init(cx) {
    this.folder = undefined;
    this.turned = new Map(); // what the person opened or closed, by project and version or spec
    this.adding = false;
    this.saving = false;
    this.ideaErr = "";
    this.ideaVersion = "";
    this.wasVisible = Boolean(window()?.visible);
    this.stageSig = "";
    this.followGen = 0;
    this.lastDlgAt = 0;
    this.starting = new StartBox();
    this.runner = new RunnerControls();
    this.titleInput = InputState.new({ placeholder: "What should be true?" });
    this.whyInput = InputState.new({ placeholder: "Why? (optional)" });
    this.titleInput.on("submit", (_e, cx) => this.submitIdea(cx));
    this.whyInput.on("submit", (_e, cx) => this.submitIdea(cx));
    drawAgain(this, cx);
    // Besides the watch, in case it misses one.
    if (!checking()) cx.timer.every(5_000, (cx) => { if (window()?.visible && shown()) this.read(cx); });
  }

  // Another project came into view: read its file and watch its folder, letting go of the last.
  follow(cx, folder) {
    if (folder === this.folder) return;
    const gen = ++this.followGen;
    this.folder = folder;
    this.map = this.text = null;
    this.state = folder ? "loading" : "none";
    this.adding = false;
    this.ideaErr = "";
    this.ideaVersion = "";
    this.stageSig = "";
    this.starting.close();
    this.watch?.cancel();
    this.watch = null;
    if (!folder || checking()) return;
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
    if (this.folder !== folder || (text === this.text && this.state !== "loading")) return;
    this.text = text;
    if (text == null) { this.map = null; this.state = "none"; }
    else {
      // Half written or wrong: keep showing the last good one, and say so.
      try {
        const map = JSON.parse(text);
        if (!Array.isArray(map?.versions)) throw new Error("no versions");
        this.map = map;
        this.state = "ready";
        publishStage(folder, map);
        this.stageSig = stageSignature(folder);
      } catch { this.state = "broken"; }
    }
    cx.notify();
  }

  open(id, start) { return this.turned.get(`${this.folder} ${id}`) ?? start; }
  turn(id, start, cx) { this.turned.set(`${this.folder} ${id}`, !this.open(id, start)); cx.notify(); }

  openIdea(cx) {
    this.adding = !this.adding;
    this.ideaErr = "";
    if (this.adding) {
      this.titleInput.set_value("");
      this.whyInput.set_value("");
      this.titleInput.focus();
    }
    cx.notify();
  }

  submitIdea(cx) {
    if (this.saving || !this.folder) return;
    const title = this.titleInput.value().trim();
    const why = this.whyInput.value().trim();
    if (!title) { this.ideaErr = "Write a short title first."; cx.notify(); return; }
    this.saving = true;
    this.ideaErr = "";
    cx.notify();
    const folder = this.folder;
    const isJira = this.map?.kind === "jira";
    const openStories = isJira ? list(this.map?.versions).filter((v) => (v.status === "planned" || v.status === "proposed") && !v.stage?.at) : [];
    const targetStory = isJira ? (openStories.some((v) => v.version === this.ideaVersion) ? this.ideaVersion : openStories[0]?.version ?? "") : "";
    if (isJira && !targetStory) { this.ideaErr = "No open Jira story to add a draft to."; cx.notify(); return; }
    const args = ["roadmap", "draft", title, ...(why ? ["--why", why] : []), ...(targetStory ? ["--version", targetStory] : []), "--folder", folder];
    cx.spawn(async (cx) => {
      const r = await exec(helper(), args).catch((e) => ({ code: 1, stderr: String(e) }));
      this.saving = false;
      if (r.code) {
        this.ideaErr = (r.stderr || r.stdout || "Could not add idea.").trim();
      } else {
        this.adding = false;
        this.titleInput.set_value("");
        this.whyInput.set_value("");
        await this.load(folder, cx);
      }
      cx.notify();
    });
  }

  // The runner carries it through build, review and test; the shepherd ships it.
  // In Flock and Solo the shepherd is told to deliver it (/deliver, or $deliver on Codex, and /solo).
  launch(way, version, cx) {
    if (way === "barrage" && shepherdOf(this.folder)) { this.runner.start(this.folder, version, cx); return; }
    this.tell(way === "solo" ? "solo" : "deliver", version, cx);
  }

  ask(version, cx) {
    forget(this.folder, version);
    const folder = this.folder, project = this.map?.project || this.leadName();
    if (!folder || checking()) { this.starting.ask(version, cx); return; }
    cx.spawn(async (cx) => {
      const r = await exec(helper(), ["steps", "risks", "--folder", folder, "--json"]).catch(() => null);
      let risks = [];
      if (r && !r.code && r.stdout) {
        try { risks = list(JSON.parse(r.stdout)?.risks); } catch {}
      }
      if (this.folder !== folder) return;
      if (risks.length > 0) {
        openRiskWarningDialog({ folder, project, version, risks, source: "roadmap" });
        return;
      }
      this.starting.ask(version, cx);
    });
  }

  openRisk(version, cx) {
    const folder = this.folder, project = this.map?.project || this.leadName();
    if (!folder) return;
    cx.spawn(async () => {
      const r = await exec(helper(), ["steps", "risks", "--folder", folder, "--json"]).catch(() => null);
      let risks = [];
      if (r && !r.code && r.stdout) { try { risks = list(JSON.parse(r.stdout)?.risks); } catch {} }
      if (!risks.length) risks = [{ id: "preview-risk", step: "review", severity: "high", title: "Fresh reviewer disabled on Review", detail: "Review may accept verdicts without a fresh independent subagent.", configHash: "preview" }];
      openRiskWarningDialog({ folder, project, version: version || this.map?.versions?.[0]?.version || "", risks, source: "roadmap" });
    });
  }

  openModes() { openModeLabelDialog(null); }

  // Asks the shepherd to get a draft version ready. It builds nothing: Start shows up once it is ready.
  plan(version, cx) { this.tell("plan-version", version, cx); }

  // Whose project it is, as the person knows them.
  leadName() {
    if (shownView() === "pan-view") return "Pan";
    return led().find((x) => x.lead?.folder?.replace(/\/+$/, "") === this.folder)?.lead?.name ?? "Shepherd";
  }

  tell(skill, version, cx) {
    const name = this.leadName();
    order({ folder: this.folder, version, term: shepherdOf(this.folder), name: name === "Shepherd" ? "the shepherd" : name, skill }, cx);
  }

  render(cx) { return drawn(this, () => this.draw(cx)); }

  draw(cx) {
    const t = theme(), space = spaces().find((s) => s.active);
    this.follow(cx, shownView() === "pan-view" ? `${appHome()}/mine/pan` : space && !space.machine && space.folder ? space.folder.replace(/\/+$/, "") : null);
    const vis = Boolean(window()?.visible);
    const sig = this.folder ? stageSignature(this.folder) : "";
    if (!checking() && this.folder && ((vis && !this.wasVisible) || (this.stageSig && sig !== this.stageSig))) this.read(cx);
    this.wasVisible = vis;
    this.stageSig = sig;
    const dlg = shared("mine.dialogResult");
    if (dlg?.at && dlg.at !== this.lastDlgAt && dlg.kind === "risk-continue" && dlg.source === "roadmap" && this.folder && samePath(dlg.folder, this.folder) && dlg.version) {
      this.lastDlgAt = dlg.at;
      this.starting.ask(dlg.version, cx);
    }
    const note = (title, text) => v_flex().px(16).py(16).gap(4)
      .child(div().text_size(13).text_color(t.foreground).child(title)).child(div().text_size(12.5).line_height("18px").text_color(t.dim).child(text));
    const map = this.map;
    if (!map) return v_flex().size_full().child(this.state === "loading" ? div()
      : this.state === "broken" ? note("The roadmap can't be read", "roadmap.json isn't valid. The project's shepherd can fix it.")
        : note("No roadmap yet", "Ask the project's shepherd to build one. It shows up here by itself."));

    // The answer Start reads is asked again when roadmap.json, a runner or the mode changed (order.js).
    readStartMode();
    const folderNow = this.folder;
    refreshStartable(folderNow, this.text, cx, () => this.folder === folderNow);
    // Looked up once for all rows: each look goes through every terminal, with its whole start command, and the
    // app cuts a render off after about a quarter of a second.
    this.lead = { name: this.leadName(), term: shepherdOf(this.folder) };
    this.asks = decisions().filter((x) => x.folder?.replace(/\/+$/, "") === this.folder);
    const versions = list(map.versions), by = (status) => versions.filter((v) => v.status === status);
    const isJira = map.kind === "jira";
    // Ahead, in version order: "planned" and "proposed" are old labels, not an order. The first one is next.
    const ahead = versions.filter((v) => v.status === "planned" || v.status === "proposed");
    const next = ahead.slice(0, 1), proposed = ahead.slice(1), past = by("released").reverse();
    const first = next[0] ?? proposed[0];
    const all = this.open("shipped", false);
    const section = (name, items) => items.length ? [v_flex().w_full().flex_none().pt(14)
      .child(h_flex().px(16).pb(4).gap(8).items_center().text_color(t.dim).child(label(name)).child(mono(items.length)))
      .children(items.map((v, i) => this.version(t, v, i < items.length - 1, v === first, cx)))] : [];

    const jiraGroups = () => {
      const epicsByKey = new Map(list(map.epics).map((e) => [e.key, e]));
      const buckets = new Map();
      for (const e of list(map.epics)) buckets.set(e.key, { key: e.key, name: e.name ?? e.key, goal: e.goal ?? "", url: e.url ?? "", items: [] });
      const ungrouped = [];
      for (const v of ahead) {
        if (v.epic) {
          if (!buckets.has(v.epic)) {
            const e = epicsByKey.get(v.epic);
            buckets.set(v.epic, { key: v.epic, name: e?.name ?? v.epic, goal: e?.goal ?? "", url: e?.url ?? "", items: [] });
          }
          buckets.get(v.epic).items.push(v);
        } else {
          ungrouped.push(v);
        }
      }
      const groups = [...buckets.values()].filter((g) => g.items.length > 0);
      if (ungrouped.length) groups.push({ key: "__ungrouped__", name: "Ungrouped", goal: "", url: "", items: ungrouped, ungrouped: true });
      return groups.map((g) => {
        const epicId = `epic:${g.key}`, expanded = this.open(epicId, true);
        return v_flex().id(`roadmap-epic-${g.key}`).w_full().flex_none().pt(12)
          .child(h_flex().id(`roadmap-epic-head-${g.key}`).mx(8).px(8).h(28).gap(7).items_center().rounded(6).cursor_pointer()
            .hover((x) => x.bg(GLASS)).on_click((_e, cx) => this.turn(epicId, true, cx))
            .when(!g.ungrouped, (el) => el.child(mono(g.key, 11).flex_none().px(5).py(1).rounded(4).bg(t.accent + "22").text_color(t.accent)))
            .child(div().flex_1().min_w(0).truncate().text_size(12.5).font_weight(600).text_color(g.ungrouped ? t.dim : t.foreground).child(g.name))
            .when(isHttpUrl(g.url), (el) => el.child(h_flex().id(`roadmap-epic-link-${g.key}`).h(20).px(5).flex_none().items_center().rounded(4).cursor_pointer()
              .hover((x) => x.bg(GLASS_STRONG)).tooltip("Open in Jira")
              .on_click((_e, cx) => { cx.stop_propagation(); exec(helper(), ["open", g.url]).catch(() => null); })
              .child(mono("↗", 11).text_color(t.dim))))
            .child(mono(g.items.length, 11).flex_none().text_color(t.dim))
            .child(chevron(t, expanded)))
          .when(expanded, (el) => el.children(g.items.map((v, i) => this.version(t, v, i < g.items.length - 1, v === first, cx))));
      });
    };

    return v_flex().size_full().min_h(0)
      .child(this.head(t, map, versions, cx))
      .when(this.adding, (el) => el.child(this.ideaBox(t, cx)))
      .child(v_flex().id("roadmap-scroll").flex_1().min_h(0).w_full().overflow_y_scrollbar().mode("hover").pb(16)
        .children([
          ...(isJira ? jiraGroups() : [...section("Now", by("current")), ...section("Next", next), ...section("Later", proposed)]),
          ...(past.length ? [h_flex().id("roadmap-shipped").mx(8).mt(14).px(8).h(28).gap(8).flex_none().items_center().rounded(6).cursor_pointer()
            .text_color(t.dim).hover((x) => x.bg(GLASS)).on_click((_e, cx) => this.turn("shipped", false, cx))
            .child(label("Shipped")).child(mono(past.length)).child(div().flex_1()).child(chevron(t, all))] : []),
          ...(all ? past.map((v, i) => this.version(t, v, i < past.length - 1, false, cx)) : []),
        ]));
  }

  // The whole of it in one bar, with the New idea button.
  head(t, map, versions, cx) {
    const specs = versions.flatMap((v) => list(v.specs)), count = (status) => specs.filter((s) => (SPEC[s.status] ? s.status : "pending") === status).length;
    const parts = ORDER.map((status) => [status, count(status)]).filter(([, n]) => n);
    return v_flex().w_full().flex_none().px(16).pt(14).pb(14).gap(10).border_b(1).border_color(LINE)
      .child(h_flex().w_full().gap(8).items_center()
        .child(div().flex_1().min_w(0).truncate().child(display(String(map.project ?? "Roadmap"), 16).text_color(t.foreground)))
        .when(Boolean(map.current), (el) => el.child(mono(map.current, 12).text_color(t.accent)))
        .child(h_flex().id("roadmap-new-idea").h(26).px(8).gap(5).flex_none().items_center().rounded(6).cursor_pointer()
          .bg(this.adding ? GLASS_STRONG : GLASS).border(1).border_color(this.adding ? t.accent : EDGE)
          .text_size(11.5).text_color(t.foreground).hover((x) => x.bg(veil("1a")))
          .tooltip("Add an idea as a draft spec on the roadmap (groomed when its version comes up)").accessibility_label("New idea")
          .on_click((_e, cx) => this.openIdea(cx))
          .child(svg("mods/workspace-chrome/plus.svg").size(12).flex_none().text_color(t.muted))
          .child("New idea")))
      .child(h_flex().w_full().h(6).gap(2).children(parts.map(([status, n]) => div().h(6).min_w(3).flex_basis(0).flex_grow(n).rounded(2).bg(tone(t, status)))))
      .child(h_flex().w_full().flex_wrap().gap(12).text_size(12).text_color(t.muted).children(parts.map(([status, n]) =>
        h_flex().gap(6).items_center().child(div().size(7).rounded(2).bg(tone(t, status))).child(mono(n)).child(SPEC[status]))))
      .when(this.state === "broken", (el) => el.child(div().text_size(12).text_color(t.blocked).child("The file can't be read now. This is the last good one.")));
  }

  ideaBox(t, cx) {
    const isJira = this.map?.kind === "jira";
    const openStories = isJira ? list(this.map?.versions).filter((v) => (v.status === "planned" || v.status === "proposed") && !v.stage?.at) : [];
    const picked = openStories.some((v) => v.version === this.ideaVersion) ? this.ideaVersion : openStories[0]?.version ?? "";
    return v_flex().w_full().flex_none().px(16).py(12).gap(8).border_b(1).border_color(LINE).bg(GLASS)
      .when(isJira && openStories.length > 0, (el) => el.child(v_flex().gap(4)
        .child(div().text_size(11).text_color(t.dim).child("Story"))
        .child(h_flex().w_full().flex_wrap().gap(5)
          .children(openStories.map((v) => {
            const on = v.version === picked;
            return h_flex().id(`roadmap-idea-story-${v.version}`).h(22).px(7).items_center().rounded(5).cursor_pointer()
              .bg(on ? t.accent + "26" : GLASS).border(1).border_color(on ? t.accent : EDGE)
              .hover((x) => x.bg(GLASS_STRONG)).tooltip(v.name || v.version)
              .on_click((_e, cx) => { this.ideaVersion = v.version; cx.notify(); })
              .child(mono(v.version, 11).text_color(on ? t.accent : t.muted));
          })))))
      .child(h_flex().h(32).px(8).items_center().rounded(6).border(1).border_color(t.input).bg(well("80"))
        .child(Input.new(this.titleInput).flex_1().h_full().text_size(12.5).text_color(t.foreground)))
      .child(h_flex().h(30).px(8).items_center().rounded(6).border(1).border_color(LINE).bg(well("66"))
        .child(Input.new(this.whyInput).flex_1().h_full().text_size(12).text_color(t.muted)))
      .when(Boolean(this.ideaErr), (el) => el.child(div().text_size(11.5).text_color(t.blocked).child(this.ideaErr)))
      .child(h_flex().gap(8).items_center()
        .child(button(t, "roadmap-idea-add", this.saving ? "Adding…" : "Add draft", (cx) => this.submitIdea(cx), { strong: true }))
        .child(button(t, "roadmap-idea-cancel", "Cancel", (cx) => this.openIdea(cx))));
  }

  // Same 7-segment step bar (Plan..Retro) as the left sidebar, colored by driver mode.
  stageStrip(t, st, badge) {
    const steps = [{ key: "plan", label: "Plan" }, ...FLOW];
    const at = steps.findIndex((s) => s.key === st.at);
    const round = Number(st.round ?? 1), waiting = Boolean(st.waiting);
    const mode = badge?.mode ?? "idle";
    const ink = waiting ? t.blocked : badge?.color ?? t.accent;
    const tip = steps.map((s, i) => {
      const name = s.short ?? s.label;
      return i < at ? `${name} ✓` : i === at && round > 1 ? `${name} (r${round})` : name;
    }).join(" · ");
    return v_flex().w_full().gap(4).pt(2)
      .child(div().id(`roadmap-bar-${st.at}-${round}`).relative().w_full().h(4).overflow_hidden().rounded(2).tooltip(tip)
        .child(h_flex().absolute().size_full().gap(2)
          .children(steps.map((_, i) => div().flex_1().h_full().rounded(2).bg(i < at ? t.done : i === at ? ink : veil("1f"))
            .when(i === at && (mode === "railgun" || mode === "orchestrator" || mode === "waiting"), (el) => el.loop("opacity", { from: 1, to: 0.35, period: mode === "waiting" ? 900 : 1400, easing: "ease-in-out" })))))
        .when(mode === "railgun", (el) => el.child(div().absolute().top(0).h_full().w(26).rounded(2).bg("#ffffff").opacity(0.55)
          .loop("left", { from: -30, to: 260, period: 1700, easing: "ease-in-out" }))))
      .when(waiting, (el) => el.child(div().text_size(11.5).text_color(t.blocked).whitespace_normal().child(`Waiting: ${st.waiting}`)));
  }

  // A version on the line: its name, stage or Start button, a block to each spec, and the specs once opened.
  version(t, v, more, lead, cx) {
    const specs = list(v.specs), id = `v${v.version}`, st = stageOf(v);
    const start = v.status === "current" || Boolean(st) || Boolean(v.ready) || lead || specs.some((s) => s.status === "in_progress"), open = this.open(id, start);
    const done = specs.filter((s) => s.status === "complete").length, now = v.status === "current";
    const ask = this.asks.find((x) => x.version === v.version);
    const run = runOf(this.folder, v.version), badge = st ? stageBadge(t, this.folder, v.version, st) : null;
    const { name: leadName, term } = this.lead;
    const runner = this.runner.view(t, `roadmap-${id}`, this.folder, v.version, st?.waiting, st, { way: v.way || st?.way, term, leadName, harness: term?.program?.key ?? null });
    const ahead = v.status === "planned" || v.status === "proposed", planning = !st && ahead ? planState(this.folder, v) : null;
    const startingOrder = !st && ahead ? startState(this.folder, v) : null;
    const folder = this.folder;
    const startOn = startShows({ status: v.status, ready: v.ready === true, begun: Boolean(st || run?.alive), busy: Boolean(planning || startingOrder), continueOn: Boolean(run?.continue) });
    // What Start says, and the lines under the version: the answer decides both (order.js).
    const look = startLook(folder, v.version, { show: startOn }), lines = linesFor(folder, v.version, look.reasons);
    // Its status line, with Try again when the answer failed; then the reasons and the lines, once opened.
    const status = look.show && Boolean(look.text) && (open || look.retry) ? h_flex().w_full().gap(8).items_center()
      .child(div().flex_1().min_w(0).whitespace_normal().text_size(11.5).text_color(look.retry ? t.blocked : t.muted).child(look.text))
      .when(look.retry, (x) => x.child(button(t, `roadmap-startable-retry-${id}`, "Try again", (cx) => retryStartable(this.folder, this.text, cx, () => this.folder === folder), { tip: "Asks again whether it can start" })))
      : null;
    const info = open ? look.reasons.map((r, i) => infoLine(`roadmap-reason-${id}-${i}`, r, t.blocked)) : [];
    const stageMark = st ? mono(badge.text, 11).id(`roadmap-stage-${id}`).min_w(0).truncate().text_color(badge.color).when(Boolean(badge.tip), (x) => x.tooltip(badge.tip)) : null;
    const dot = st ? badge.color : now ? t.accent : v.status === "released" ? t.done : null;
    // The next version, and any later one once opened: Plan until it is ready, then Start.
    const offerPlan = !planning && planShows({ status: v.status, ready: v.ready === true, begun: Boolean(st || run?.alive) });
    const planned = offerPlan ? planLook(folder, v.version) : null, canPlan = Boolean(planned?.show);
    const confirming = this.starting.version === v.version && !planning && !startingOrder;
    const note = noteOf(this.folder, v);
    const recoverOrder = st ? recoverState(this.folder, v) : null;
    const showNote = Boolean(note) && !(startingOrder && note.kind === "start") && !(Boolean(recoverOrder) && note.kind === "recover");
    return div().id(`roadmap-${id}`).relative().w_full().flex_none()
      .when(more, (el) => el.child(div().absolute().left(RAIL).top(17).bottom(-17).w(1).bg(t.input)))
      .child(div().absolute().left(RAIL - 4).top(13).size(9).rounded(5).bg(dot ?? t.surface).border(1).border_color(dot ?? t.idle))
      .child(v_flex().id(`roadmap-row-${id}`).ml(INSET - 8).mr(8).px(8).py(7).gap(6).rounded(8).cursor_pointer().hover((x) => x.bg(GLASS))
        .accessibility_label(`${v.version} ${v.name ?? ""}, ${done} of ${specs.length} done`).on_click((_e, cx) => this.turn(id, start, cx))
        .child(h_flex().w_full().gap(8).items_center().when(open, (el) => el.flex_wrap()) // so a narrow panel breaks no word
          .child(mono(v.version, 12).flex_none().when(open, (el) => el.self_start().line_height("18px")).text_color(st ? badge.color : now ? t.accent : t.muted))
          .child((open ? div().flex_1().min_w(88).whitespace_normal().line_height("18px") : div().flex_1().min_w(0).truncate()).text_size(13).text_color(v.status === "proposed" ? t.muted : t.foreground).child(String(v.name ?? "")))
          .when(isHttpUrl(v.url), (el) => el.child(h_flex().id(`roadmap-jira-${id}`).h(20).px(5).flex_none().items_center().rounded(4).cursor_pointer()
            .hover((x) => x.bg(GLASS_STRONG)).tooltip("Open in Jira")
            .on_click((_e, cx) => { cx.stop_propagation(); exec(helper(), ["open", v.url]).catch(() => null); })
            .child(mono("↗", 11).text_color(t.dim))))
          .when(canPlan, (el) => el.child(h_flex().id(`roadmap-plan-${id}`).h(22).px(8).flex_none().items_center().rounded(5).bg(GLASS).border(1)
            .when(planned.enabled, (x) => x.cursor_pointer().border_color(EDGE).text_color(t.foreground).hover((h) => h.bg(veil("1a"))))
            .when(!planned.enabled, (x) => x.opacity(0.45).border_color(LINE).text_color(t.dim))
            .font_family("Plus Jakarta Sans").font_weight(700).text_size(11)
            .tooltip(planned.tip || `${leadName === "Shepherd" ? "The shepherd" : leadName} works out the specs of ${v.version} and has them challenged. Builds nothing: Start shows here once it is ready`)
            .accessibility_label(`Plan ${v.version}`)
            .on_click((_e, cx) => { cx.stop_propagation(); if (planned.enabled) this.plan(v.version, cx); })
            .child(v.flagged ? "Re-plan" : "Plan")))
          .when(Boolean(planning), (el) => el.child(h_flex().id(`roadmap-planning-${id}`).h(22).px(8).gap(6).flex_none().items_center().rounded(5)
            .border(1).border_color(LINE).text_color(t.muted).font_family("Plus Jakarta Sans").font_weight(700).text_size(11)
            .tooltip(planning === "sending" ? `On its way to ${leadName === "Shepherd" ? "the shepherd" : leadName}` : `${leadName === "Shepherd" ? "The shepherd" : leadName} is working out the specs of ${v.version}`)
            .on_click((_e, cx) => cx.stop_propagation())
            .child(planning === "sending" ? "Sending" : "Planning")))
          .when(!st && Boolean(startingOrder), (el) => el.child(h_flex().id(`roadmap-starting-${id}`).h(22).px(8).gap(6).flex_none().items_center().rounded(5)
            .border(1).border_color(LINE).text_color(t.muted).font_family("Plus Jakarta Sans").font_weight(700).text_size(11)
            .tooltip(startingOrder === "waiting" ? `Waiting for your unsent text in ${leadName === "Shepherd" ? "the shepherd" : leadName}'s chat` : `Sending start order to ${leadName === "Shepherd" ? "the shepherd" : leadName}`)
            .on_click((_e, cx) => cx.stop_propagation())
            .child(startingOrder === "waiting" ? "Waiting…" : "Sending")))
          .when(look.show && !confirming, (el) => el.child(this.startButton(t, id, v, look)))
          .child(h_flex().flex_none().gap(8).items_center().when(open, (el) => el.ml_auto()).child(mono(`${done}/${specs.length}`).text_color(t.dim)).child(chevron(t, open))))
        // On its own line: beside the name it would leave no room for it.
        .when(Boolean(st), (el) => el.child(h_flex().w_full().child(stageMark)))
        .when(Boolean(st), (el) => el.child(this.stageStrip(t, st, badge)))
        .when(Boolean(v.flagged) && !st, (el) => el.child(div().text_size(11.5).text_color(t.blocked).whitespace_normal().child(`Flagged: ${v.flagged}`)))
        .when(Boolean(ask), (el) => el.child(h_flex().child(askPill(t, `roadmap-ask-${id}`, ask))))
        .when(Boolean(status), (el) => el.child(status))
        .children(info)
        .when(!st, (el) => el.child(h_flex().w_full().h(4).gap(2).children(specs.map((s) => div().h(4).flex_1().rounded(1).bg(tone(t, s.status)))))))
      .when(confirming, (el) => el.child(div().ml(INSET).mr(16).my(4).child(this.starting.view(t, `roadmap-${id}`,
        { leadName, harness: term?.program?.key ?? null, folder: this.folder, text: this.text, start: (way, version, cx) => this.launch(way, version, cx) }))))
      .when(Boolean(startingOrder), (el) => el.child(h_flex().ml(INSET).mr(16).pb(4).gap(8).items_center()
        .child(div().flex_1().min_w(0).whitespace_normal().text_size(11.5).text_color(t.muted)
          .child(startingOrder === "waiting"
            ? `Waiting for your unsent text in ${leadName === "Shepherd" ? "the shepherd" : leadName}'s chat`
            : `Sending start order to ${leadName === "Shepherd" ? "the shepherd" : leadName}…`))
        .child(h_flex().id(`roadmap-cancel-start-${id}`).h(20).px(7).flex_none().items_center().rounded(5).cursor_pointer()
          .bg(GLASS).border(1).border_color(EDGE).text_color(t.foreground).hover((h) => h.bg(veil("1a")))
          .font_family("Plus Jakarta Sans").font_weight(600).text_size(10.5)
          .tooltip("Stop waiting to send Start to the shepherd")
          .on_click((_e, cx) => { cx.stop_propagation(); cancelOrder(this.folder, v.version, "start", cx); })
          .child("Cancel"))))
      .when(Boolean(runner), (el) => el.child(div().ml(INSET).mr(16).my(4).child(runner)))
      .when(showNote, (el) => el.child(h_flex().ml(INSET).mr(16).pb(4).gap(8).items_center()
        .child(div().flex_1().min_w(0).whitespace_normal().text_size(11.5).text_color(note.err ? t.blocked : note.waits ? t.muted : t.done).child(note.text))
        .when(Boolean(note.canCancel), (x) => x.child(h_flex().id(`roadmap-cancel-plan-${id}`).h(20).px(7).flex_none().items_center().rounded(5).cursor_pointer()
          .bg(GLASS).border(1).border_color(EDGE).text_color(t.foreground).hover((h) => h.bg(veil("1a")))
          .font_family("Plus Jakarta Sans").font_weight(600).text_size(10.5)
          .tooltip("Stop waiting to send this order to the shepherd")
          .on_click((_e, cx) => { cx.stop_propagation(); cancelOrder(this.folder, v.version, note.kind ?? "plan", cx); })
          .child("Cancel")))))
      .when(open, (el) => el.child(v_flex().ml(INSET).mr(8).pb(8)
        .when(Boolean(v.goal), (x) => x.child(div().pr(8).pt(runner ? 8 : 2).pb(8).text_size(12.5).line_height("18px").text_color(t.muted).whitespace_normal().child(String(v.goal))))
        .children(specs.map((s) => this.spec(t, s)))
        .when(lines.length > 0, (x) => x.child(div().w_full().mt(8).pt(10).pr(8).border_t(1).border_color(LINE).child(relations(t, `roadmap-rel-${id}`, lines))))));
  }

  // Start on a row: pressable while the answer allows it; otherwise greyed, with its reason as the tooltip.
  startButton(t, id, v, look) {
    const tip = look.enabled ? `Builds, reviews, tests, merges and deploys ${v.version}, then checks it live and runs a retro. Asks once more to confirm` : look.tip;
    const base = h_flex().id(`roadmap-start-${id}`).h(22).px(8).flex_none().items_center().rounded(5)
      .font_family("Plus Jakarta Sans").font_weight(700).text_size(11)
      .when(Boolean(tip), (el) => el.tooltip(tip));
    if (!look.enabled) return base.opacity(0.45).bg(GLASS).border(1).border_color(LINE).text_color(t.dim).child("Start");
    return base.cursor_pointer().bg(t.solid).text_color(t.solid_foreground).hover((x) => x.opacity(0.88))
      .on_click((_e, cx) => { cx.stop_propagation(); this.ask(v.version, cx); })
      .child("Start");
  }

  spec(t, s) {
    const id = `s${s.id}`, raw = typeof s.description === "string" ? s.description.trim() : "", stuck = s.status === "blocked", draft = s.status === "draft";
    const deep = Boolean(raw), open = this.open(id, false), link = linkOf(this.map, s);
    return v_flex().id(`roadmap-${id}`).ml(-8).px(8).py(5).gap(3).rounded(6).when(deep, (el) => el.cursor_pointer().hover((x) => x.bg(GLASS)).on_click((_e, cx) => this.turn(id, false, cx)))
      .tooltip(`${s.id}. ${SPEC[s.status] ?? SPEC.pending}${deep ? `. Click to ${open ? "close" : "read more"}` : ""}`)
      .child(h_flex().w_full().gap(8).items_start()
        .child(h_flex().h(18).w(12).flex_none().items_center().justify_center().child(sign(t, s.status)))
        .child(div().flex_1().min_w(0).whitespace_normal().text_size(12.5).line_height("18px").text_color(s.status === "complete" ? t.muted : draft ? t.dim : t.foreground).child(String(s.title ?? s.id)))
        .when(draft, (el) => el.child(mono("draft", 10).flex_none().text_color(t.dim).pt(2)))
        .when(Boolean(link), (el) => el.child(h_flex().id(`roadmap-link-${id}`).h(18).px(4).flex_none().items_center().rounded(4).cursor_pointer().hover((x) => x.bg(GLASS_STRONG))
          .tooltip("Open on GitHub").on_click((_e, cx) => { cx.stop_propagation(); exec(helper(), ["open", link.url]).catch(() => null); })
          .child(mono(`#${link.number}`).text_color(t.dim)))))
      .when(stuck && Boolean(s.blocker), (el) => el.child(div().pl(20).whitespace_normal().text_size(12).line_height("17px").text_color(t.blocked).child(String(s.blocker))))
      .when(open && deep, (el) => el.child(specDescription(t, raw)));
  }
}

function specDescription(t, raw) {
  const lines = raw.replace(/\r\n/g, "\n").split("\n");
  const blocks = [];
  let hadBlank = false;
  for (const line of lines) {
    const trimmed = line.trim();
    if (!trimmed) {
      if (blocks.length > 0) hadBlank = true;
      continue;
    }
    const gapTop = hadBlank ? 4 : 0;
    hadBlank = false;
    const mdHeading = trimmed.match(/^#{1,6}\s+(.+)$/);
    const labelHeading = !mdHeading && /^(?:Requirements(?:\s*\([^)]*\))?|Definition of Done|Context|Scope|Notes|Proof(?:\s*\([^)]*\))?):\s*$/i.test(trimmed);
    if (mdHeading || labelHeading) {
      const headingText = mdHeading ? mdHeading[1].trim() : trimmed.replace(/:\s*$/, "");
      blocks.push(div().pt(blocks.length > 0 ? Math.max(gapTop, 5) : 1).text_size(11.5).line_height("16px").font_weight(600).text_color(t.foreground).whitespace_normal().child(headingText));
      continue;
    }
    const bullet = line.match(/^(\s*)[-*]\s+(.+)$/);
    if (bullet) {
      const indent = Math.min(bullet[1].length, 6) * 4;
      blocks.push(h_flex().w_full().pl(indent).pt(gapTop).gap(6).items_start()
        .child(div().w(8).flex_none().text_size(12).line_height("17px").text_color(t.muted).child("•"))
        .child(div().flex_1().min_w(0).whitespace_normal().text_size(12).line_height("17px").text_color(t.dim).child(bullet[2].trim())));
      continue;
    }
    const numbered = line.match(/^(\s*)(\d+[.)])\s+(.+)$/);
    if (numbered) {
      const indent = Math.min(numbered[1].length, 6) * 4;
      blocks.push(h_flex().w_full().pl(indent).pt(gapTop).gap(6).items_start()
        .child(mono(numbered[2], 11).flex_none().pt(1).text_color(t.muted))
        .child(div().flex_1().min_w(0).whitespace_normal().text_size(12).line_height("17px").text_color(t.dim).child(numbered[3].trim())));
      continue;
    }
    blocks.push(div().pt(gapTop).whitespace_normal().text_size(12).line_height("17px").text_color(t.dim).child(trimmed));
  }
  return v_flex().pl(20).pt(3).pb(2).gap(3).children(blocks);
}

const chevron = (t, open) => svg(`mods/workspace-chrome/chevron-${open ? "down" : "right"}.svg`).size(12).flex_none().text_color(t.dim);

function sign(t, status) {
  if (status === "complete") return svg("mods/workspace-chrome/check.svg").size(12).text_color(t.done);
  if (status === "in_progress") return div().size(8).rounded(4).bg(t.working);
  if (status === "blocked") return div().size(8).rounded(4).bg(t.blocked);
  if (status === "draft") return div().size(7).rounded(4).border(1).border_color(veil("30"));
  return div().size(8).rounded(4).border(1).border_color(t.idle);
}

// Its issue, else its pull request, in the project's repository.
function linkOf(map, s) {
  const number = s.issue ?? s.pullRequest;
  if (!Number.isInteger(number) || !/^[\w.-]+\/[\w.-]+$/.test(map.repository ?? "")) return null;
  return { number, url: `https://github.com/${map.repository}/${s.issue ? "issues" : "pull"}/${number}` };
}
