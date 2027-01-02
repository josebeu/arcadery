// The bottom footer: merged harness switcher (Claude / Antigravity / Codex / Grok Build) + live usage
// limits. Always on screen, so it also keeps house for the other parts: key commands,
// sidebar heights, waiting cards, Pan/lead/stage watches, and the shepherd header.
import { div, image, svg } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { agents, appHome, checking, exec, focused, nextCommand, run, setShared, settings, shared, theme, window } from "herdr";
import { helper, samePath } from "./env.js";
import { last, next, node, overviewShown, roadmaps, show, showOverview, shownView, span, visit } from "./agents.js";
import { GLASS_STRONG, LINE, MONO, display, isLight, openStepConfigDialog } from "./ui.js";
import { Watch, findPan, togglePan } from "./pan.js";
import { LeadWatch, inLead } from "./leads.js";
import { PlanWatch } from "./planning.js";
import { SendWatch } from "./send.js";
import { RunWatch, leaveFlow } from "./runner.js";
import { StageWatch } from "./stage.js";
import { AskWatch, decide, decisions, stuck } from "./asks.js";
import { activeOrchestrator, roadmapShown } from "./diagram.js";
import { setPanel } from "./panels.js";
import { CREW, VERSION_ROW, crew, panVersion, stepOf } from "./crew.js";
import { followLimits, forecast, meter, refreshCodex, refreshGrok, standing, windowName } from "./limits.js";
import { heightFor } from "./waiting.js";

// The sidebar's blocks, open and folded (one big icon to a row).
const HEIGHTS = { "sidebar-top": [50, 94], nav: [38, 46], pan: [70, 64], "sidebar-footer": [45, 57], stages: [50, 100] };

// Each harness cell: `arcadery on` arg, program key, display name, icon, limits service key.
const HARNESSES = [
  ["claude", "claude", "Claude", "icons/claude.svg", "claude"],
  ["agy", "antigravity", "Antigravity", "icons/antigravity.svg", "gemini"],
  ["codex", "codex", "Codex", "icons/codex.svg", "codex"],
  ["grok", "grok", "Grok Build", "icons/grok.svg", "grok"],
  ["opencode", "opencode", "OpenCode", "icons/opencode.svg", ""],
  ["vibe", "vibe", "Mistral Vibe", "mods/arcadery/vibe.svg", ""],
];

// Once a limit is reached it is the only one that matters: the service shows just that.
function telling(limits) {
  const reached = limits.filter((l) => Math.round(standing(l).used) >= 100);
  return reached.length ? reached : limits;
}

export default class Bar {
  init(cx) {
    this.services = [];
    this.pan = new Watch();
    this.leads = new LeadWatch();
    this.stages = new StageWatch();
    this.runs = new RunWatch();
    this.asks = new AskWatch();
    this.plans = new PlanWatch();
    this.sends = new SendWatch();
    this.modeLabelsAt = 0;
    this.openStepAt = 0;
    followLimits(cx, (services, cx) => { this.services = services; cx.notify(); });
    if (checking()) return;
    this.refreshModeLabels(cx);
    cx.spawn(async (cx) => {
      for (;;) { this.command(await nextCommand()); cx.notify(); }
    });
    // Unconditional background timers: keep stage/planning sync, stale planning cleanup, and detached plan-send hydration running even while hidden/minimized.
    cx.timer.every(5_000, (cx) => { this.stages.tick(cx); this.plans.tick(cx); });
    cx.timer.every(1_000, (cx) => { this.sends.tick(cx); });
    this.stages.tick(cx);
    this.plans.tick(cx);
    this.sends.tick(cx);
    // The countdowns: redraw only when one reads differently.
    cx.timer.every(60_000, (cx) => { if (window()?.visible && this.reading() !== this.read) cx.notify(); });
    // Codex and Grok have no status line: look now and then.
    cx.timer.every(600_000, () => { if (window()?.visible) { refreshCodex(); refreshGrok(); } });
  }

  refreshModeLabels(cx) {
    if (checking()) return;
    cx.spawn(async (cx) => {
      const r = await exec(helper(), ["mode", "labels", "--json"]).catch(() => null);
      if (!r || r.code || !r.stdout) return;
      try {
        const labels = JSON.parse(r.stdout)?.labels;
        if (labels && JSON.stringify(labels) !== JSON.stringify(shared("mine.modeLabels") ?? null)) {
          setShared("mine.modeLabels", labels);
          cx.notify();
        }
      } catch {}
    });
  }

  reading() {
    return this.services.flatMap((s) => s.limits.map((l) => { const x = standing(l); return `${Math.round(x.used)} ${span(x.left ?? 0)}`; })).join();
  }

  command(name) {
    if (name === "overview") showOverview(!overviewShown());
    if (name === "next") next();
    if (name === "decide" && decisions().length) decide(decisions()[0].id);
    if (name === "pan") togglePan();
    // Closing closes what is on screen, never the tab hidden behind it.
    if (name === "close" || name === "close-pane") {
      if (shownView() !== "main") show("main");
      else if (!inLead()) run(name === "close" ? "tab.close" : "pane.close");
    }
  }

  // Runs on each redraw, acts only on a change.
  keep(cx) {
    if (checking()) return;
    const codex = agents().filter((a) => a.program.key === "codex").map((a) => a.address + a.status).join();
    if (codex !== this.codex) { this.codex = codex; refreshCodex(); }
    const grok = agents().filter((a) => a.program.key === "grok").map((a) => a.address + a.status).join();
    if (grok !== this.grok) { this.grok = grok; refreshGrok(); }

    // The right panel never goes away: hidden by anything, it comes back folded.
    if (node("panel")?.hidden && !this.folding) {
      this.folding = true;
      cx.spawn(async () => { setPanel(null); this.folding = false; });
    }
    const narrow = (node("sidebar")?.size?.px ?? 268) < 160;
    const going = panVersion(), list = crew(), rows = going ? list.filter((x) => !stepOf(x, going.version)).length : list.length;
    const own = rows * CREW + (going ? VERSION_ROW : 0);
    HEIGHTS.pan[0] = 70 + own;
    const off = Object.entries(HEIGHTS).filter(([id, px]) => node(id) && node(id).size?.px !== px[+narrow]);
    if (off.length && (narrow !== this.narrow || own !== this.own)) cx.spawn(async () => { for (const [id, px] of off) run("layout.resize", { id, px: px[+narrow] }); });
    this.narrow = narrow;
    this.own = own;
    const height = narrow ? 0 : heightFor(decisions().length + stuck().length);
    if (height !== this.height) {
      this.height = height;
      cx.spawn(async () => {
        if (height) run("layout.resize", { id: "waiting", px: height });
        run(height ? "layout.show" : "layout.hide", { id: "waiting" });
      });
    }
    // The theme was changed, here, in Settings or by the system: fit the picture and the glass to it.
    const s = settings() ?? {}, light = isLight(theme()), look = `${(light ? s.theme_light : s.theme_dark) ?? ""} ${light ? "light" : "dark"}`;
    if (look !== this.look) {
      this.look = look;
      exec(helper(), ["paint", ...look.split(" ")]).catch(() => null);
    }
    if (!overviewShown()) visit.settled = false;
    const dlgRes = shared("mine.dialogResult");
    if (dlgRes?.kind === "mode-labels" && dlgRes.at && dlgRes.at !== this.modeLabelsAt) {
      this.modeLabelsAt = dlgRes.at;
      this.refreshModeLabels(cx);
    }
    if (dlgRes?.kind === "open-step" && dlgRes.at && dlgRes.at !== this.openStepAt && dlgRes.folder) {
      this.openStepAt = dlgRes.at;
      const isPan = samePath(dlgRes.folder, `${appHome()}/mine/pan`);
      cx.spawn(async () => {
        run("layout.select", { stack: "stage", child: isPan ? "pan-view" : "main" });
        run("layout.select", { stack: isPan ? "pan-body" : "lead-body", child: isPan ? "pan-diagram" : "lead-diagram" });
        openStepConfigDialog({ folder: dlgRes.folder, project: dlgRes.project || (isPan ? "Arcadery" : "this project"), step: dlgRes.step || "review" });
      });
    }
    this.pan.look(cx);
    this.leads.look(cx);
    this.stages.look(cx);
    this.runs.look(cx);
    this.asks.look(cx);
    this.plans.look(cx);
    leaveFlow(cx);
    // Show the Chat / Delivery strip only over a shepherd's session.
    const orch = activeOrchestrator(), onOrch = Boolean(orch);
    if (!roadmapShown()) roadmaps.shown = null;
    // Another session is shown on its chat, whatever the last one was on, unless its roadmap was asked for.
    const tabNow = orch?.tab.id ?? null;
    if (tabNow !== this.orchTab) {
      const want = onOrch && Date.now() - roadmaps.asked < 3_000 ? "lead-diagram" : "lead-chat";
      if (this.orchTab !== undefined && node("lead-body") && node("lead-body").active !== want) cx.spawn(async () => run("layout.select", { stack: "lead-body", child: want }));
      this.orchTab = tabNow;
    }
    if (onOrch !== this.onOrch && node("lead-head")) {
      this.onOrch = onOrch;
      cx.spawn(async () => run(onOrch ? "layout.show" : "layout.hide", { id: "lead-head" }));
    }
    // Going to another tab or space leaves the overview, or Pan.
    const tab = focused()?.tab;
    if (focused()?.pane) last.pane = focused().pane;
    if (this.tab && tab && tab !== this.tab && shownView() !== "main") cx.spawn(async () => run("layout.select", { stack: "stage", child: "main" }));
    if (tab) this.tab = tab;
  }

  // 2: everything, 1: no reset times, 0: no meters either. By estimated widths.
  detail(entries) {
    const room = this.width ?? Infinity, n = entries.reduce((sum, e) => sum + e.own.length, 0);
    return room >= entries.length * 60 + n * 136 ? 2 : room >= entries.length * 60 + n * 108 ? 1 : 0;
  }

  render(cx) {
    this.keep(cx);
    this.read = this.reading();
    const t = theme();
    const activeKey = findPan()?.program?.key ?? null;
    const entries = HARNESSES.map(([to, program, name, icon, svcKey]) => {
      const svc = this.services.find((s) => s.key === svcKey);
      return { to, program, name, icon, svc, own: svc ? telling(svc.limits.filter((l) => !l.group)) : [] };
    });
    const detail = this.detail(entries);

    const limit = (l, full) => {
      const s = standing(l);
      const pct = Math.round(s.used);
      if (!full) {
        return h_flex().flex_none().gap(4).items_center().font_family(MONO).text_size(10.5).text_color(t.dim)
          .child(windowName(l))
          .child(div().text_color(pct >= 80 ? t.ansi1 : t.muted).child(`${pct}%`));
      }
      return h_flex().flex_none().gap(7).items_center().font_family(MONO).text_size(11).text_color(t.dim)
        .child(windowName(l))
        .when(detail > 0, (el) => el.child(meter(t, s, 36)))
        .child(div().text_color(pct >= 80 ? t.ansi1 : t.foreground).child(`${pct}%`))
        .when(detail > 1 && s.left != null, (el) => el.child(span(s.left)));
    };

    const harnessCell = ({ to, program, name, icon, svc, own }) => {
      const on = activeKey === program;
      const tip = [
        on ? `Pan and the shepherds run on ${name}` : `Click to switch Pan and the shepherds to ${name} (takes conversation along; stops current work)`,
        ...(svc?.limits ?? []).map((l) => `${[l.group, windowName(l)].filter(Boolean).join(" ")}: ${Math.round(standing(l).used)}%. ${forecast(standing(l))}`),
      ].join("\n");
      if (!on) {
        return h_flex().id(`bar-on-${to}`).h_full().px(11).gap(8).flex_none().items_center()
          .border_l(1).border_color(LINE).cursor_pointer().hover((x) => x.bg(GLASS_STRONG))
          .on_click(() => exec(helper(), ["on", to]).catch(() => null))
          .accessibility_label(`Switch to ${name}`).tooltip(tip)
          .child(program === "grok" || program === "opencode" ? svg(icon).size(15).flex_none().text_color(t.foreground) : image(icon).size(15).flex_none())
          // No usage numbers yet: the name is what makes the cell readable, as the meters do for the others.
          .when(own.length === 0, (el) => el.child(display(name, 12, 700).text_color(t.foreground)))
          .when(own.length > 0, (el) => el.child(v_flex().gap(1).justify_center().children(own.map((l) => limit(l, false)))));
      }
      return v_flex().id(`bar-on-${to}`).relative().h_full().px(14).gap(2).flex_none().justify_center()
        .border_l(1).border_color(LINE).bg(t.accent + "1a")
        .accessibility_label(`Running on ${name}`).tooltip(tip)
        .child(div().absolute().left(0).right(0).top(0).h(2).bg(t.accent))
        .child(h_flex().gap(6).items_center().text_size(11.5).text_color(t.dim)
          .child(program === "grok" || program === "opencode" ? svg(icon).size(13).flex_none().text_color(t.accent) : image(icon).size(13).flex_none())
          .child(display(name, 12, 700).text_color(t.accent))
          .when(Boolean(svc?.plan), (el) => el.child(svc.plan)))
        .when(own.length > 0, (el) => el.child(h_flex().h(17).gap(16).items_center().children(own.map((l) => limit(l, true)))));
    };

    return h_flex().id("bar").size_full().border_t(1).border_color(LINE).overflow_hidden()
      .on_size_change(({ width }, cx) => {
        const w = Math.round(width / (settings()?.zoom ?? 1));
        if (w !== this.width) { this.width = w; cx.notify(); }
      })
      .justify_end().children(entries.map(harnessCell));
  }
}
