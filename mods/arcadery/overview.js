// Overview: Arcadery's bold command center — masthead, live pulse, side-by-side project
// cards with live workflow stage & Diagram jump, loose agents, and service quota cards.
// Keys: j k or the arrows move, enter opens, esc goes back.
import { div, image } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { agents, appHome, checking, exec, run, setShared, shared, spaces, theme, window } from "herdr";
import { helper } from "./env.js";
import { STAGES, logo, mark, needing, open, overviewShown, reports, roadmaps, show, showOverview, span, titleOf, visit } from "./agents.js";
import { led, portrait } from "./leads.js";
import { findPan } from "./pan.js";
import { buildVersion } from "./brand.js";
import { crew as panCrew } from "./crew.js";
import { barrageProjects, barrageRow } from "./line.js";
import { stageBadge } from "./runner.js";
import { shownStage } from "./working.js";
import { AskForm, askHead, askOf, decide, decisions, stuck } from "./asks.js";
import { modeHelp, modeLabel } from "./stage.js";
import { GLASS, GLASS_STRONG, LINE, MONO, PANEL, button, display, infoIcon, label, mono, openAutomapDialog, openModeLabelDialog, openSetupWizardDialog, veil, sheet } from "./ui.js";
import { followLimits, forecast, meter, standing, windowName } from "./limits.js";

export default class Overview {
  init(cx) {
    this.services = [];
    this.prompts = shared("mine.prompts") ?? null;
    this.promptAt = 0;
    this.prompting = false;
    this.setupStatus = null;
    this.setupChecked = false;
    this.lastDlgAt = 0;
    this.forms = new Map(); // ask -> what the person has picked so far
    this.handle = cx.focus_handle();
    followLimits(cx, (services, cx) => { this.services = services; if (overviewShown()) cx.notify(); });
    if (!checking()) {
      this.refreshPrompts(cx);
      this.refreshSetupStatus(cx);
      cx.timer.every(60_000, (cx) => {
        if (window()?.visible && overviewShown()) {
          this.refreshPrompts(cx);
          this.refreshSetupStatus(cx);
          cx.notify();
        }
      });
    }
  }

  refreshSetupStatus(cx) {
    if (checking()) return;
    cx.spawn(async (cx) => {
      try {
        const res = await exec(helper(), ["setup-status", "--json"]);
        if (!res?.code && res?.stdout) {
          this.setupStatus = JSON.parse(res.stdout);
        }
      } catch {}
      this.setupChecked = true;
      if (overviewShown()) cx.notify();
    });
  }

  openWizard() {
    openSetupWizardDialog({ folder: `${appHome()}/mine/pan`, project: "Arcadery" });
  }

  openAutomap() {
    openAutomapDialog({ folder: `${appHome()}/mine/pan`, project: "Arcadery" });
  }

  openModes() {
    openModeLabelDialog(null);
  }

  refreshPrompts(cx) {
    if (checking() || this.prompting) return;
    this.prompting = true;
    cx.spawn(async (cx) => {
      try {
        const res = await exec(helper(), ["prompts"]);
        if (!res?.code && res?.stdout) {
          const data = JSON.parse(res.stdout);
          if (Array.isArray(data?.harnesses)) {
            this.prompts = data;
            this.promptAt = Date.now();
            setShared("mine.prompts", data);
            if (overviewShown()) cx.notify();
          }
        }
      } catch { /* keep last known prompt stats */ }
      this.prompting = false;
    });
  }

  // Takes the keyboard, and closes the overview once something else has it: typing must
  // never land in a terminal that is out of sight. Pauses while an Arcadery modal dialog is open,
  // and re-focuses Overview immediately when the dialog closes so Esc/Cancel never bounces to main.
  async hold(cx) {
    await cx.sleep(50);
    this.handle.focus();
    let wasDialogOpen = false;
    for (;;) {
      await cx.sleep(200);
      if (!overviewShown()) return;
      if (shared("mine.dialogOpen")) {
        wasDialogOpen = true;
        continue;
      }
      if (wasDialogOpen) {
        wasDialogOpen = false;
        this.handle.focus();
        await cx.sleep(50);
        continue;
      }
      if (!this.handle.is_focused() && !this.writing()) break;
    }
    if (overviewShown()) run("layout.select", { stack: "stage", child: "main" });
  }

  // The keyboard is in an answer, not in a terminal out of sight.
  writing() { return [...this.forms.values()].some((f) => f.typing != null); }

  key(e, rows, cx) {
    if (this.writing()) return;
    const at = rows.findIndex((a) => a.address === this.picked);
    const step = { j: 1, down: 1, k: -1, up: -1 }[e.key];
    if (step && rows.length) this.picked = rows[at < 0 ? 0 : Math.min(rows.length - 1, Math.max(0, at + step))].address;
    else if (e.key === "enter" && at >= 0) open(this.picked);
    else if (e.key === "escape") showOverview(false);
    else return;
    cx.stop_propagation();
    cx.notify();
  }

  render(cx) {
    const t = theme(), shown = overviewShown();
    if (shown && !visit.settled) {
      visit.settled = true;
      this.picked = (needing()[0] ?? agents().find((a) => a.focused) ?? agents()[0])?.address;
      if (Date.now() - this.promptAt > 30_000) this.refreshPrompts(cx);
      this.refreshSetupStatus(cx);
      cx.spawn((cx) => this.hold(cx));
    }
    const dlgRes = shared("mine.dialogResult");
    if (dlgRes?.kind === "setup-done" && dlgRes.at && dlgRes.at !== this.lastDlgAt) {
      this.lastDlgAt = dlgRes.at;
      this.refreshSetupStatus(cx);
    }
    if (!shown) return div().size_full();

    const all = agents(), says = reports(), places = new Map(spaces().map((s) => [s.id, s]));
    const stageMap = shared("mine.stages") ?? {};
    const costMap = shared("mine.costs") ?? {};
    const barrages = barrageProjects();
    const panFolder = `${appHome()}/mine/pan`;
    const panTerm = findPan();
    const panSpace = spaces().find((s) => !s.machine && s.folder?.replace(/\/+$/, "") === appHome()) ?? null;
    const panHelpers = panCrew().map((c) => c.agent).filter((a) => a && a.address !== panTerm?.address);
    const panTeam = {
      isPan: true,
      lead: { id: "pan", name: "Pan", face: "mods/arcadery/pan" },
      space: { id: panSpace?.id ?? "pan", name: "Arcadery", folder: panFolder, branch: panSpace?.branch ?? "" },
      terminal: panTerm?.address ?? null,
      boss: panTerm ? (all.find((a) => a.address === panTerm.address) ?? panTerm) : null,
      crew: panHelpers,
      stage: shownStage(panFolder, stageMap[panFolder]) ?? null,
      cost: costMap[panFolder] ?? null,
    };
    const teams = [...led().map(({ lead, space, terminal }) => {
      const folderKey = space.folder?.replace(/\/+$/, "");
      return {
        lead, space, terminal,
        boss: all.find((a) => a.address === terminal) ?? null,
        crew: all.filter((a) => a.space === space.id && a.address !== terminal),
        stage: shownStage(folderKey, stageMap[folderKey]) ?? null,
        cost: costMap[folderKey] ?? null,
      };
    }), panTeam];
    const claimed = new Set(teams.flatMap((team) => [team.terminal, ...team.crew.map((a) => a.address)].filter(Boolean)));
    const loose = (a) => !claimed.has(a.address) && !teams.some((team) => !team.isPan && team.space.id === a.space);
    const groups = STAGES.map(([status, name]) => ({
      status, name,
      rows: (status === "blocked" ? needing() : all.filter((a) => a.status === status)).filter(loose),
    })).filter((g) => g.rows.length);

    // In visual order, for keyboard navigation.
    const rows = [...teams.flatMap((team) => [...(team.boss ? [team.boss] : []), ...team.crew]), ...groups.flatMap((g) => g.rows)];
    const tabs = new Map(spaces().flatMap((s) => s.tabs ?? []).map((tab) => [tab.id, tab]));

    const asks = decisions(), asking = asks.length + stuck().length;
    const working = all.filter((a) => a.status === "working").length;
    const idleCount = all.filter((a) => a.status !== "blocked" && a.status !== "working").length;

    const headline = asking
      ? `${asking} ${asking === 1 ? "thing needs" : "things need"} your call.`
      : working
        ? `${working} in motion. Keep shipping.`
        : "All quiet. What are we building next?";
    const subline = asking
      ? (working ? `${working} more working in the background.` : "Nothing else is running.")
      : working
        ? "Nothing blocked. Every running session is moving on its own."
        : "Shepherds are standing by. Pick a project or ask Pan.";

    const heading = (text, count) => h_flex().pb(8).child(sheet(t, h_flex().gap(8).items_center().text_color(t.dim)
      .child(label(text))
      .when(count != null, (el) => el.child(mono(count, 11).text_color(t.muted)))));

    const table = (list) => v_flex().w_full().rounded(10).border(1).border_color(LINE).bg(PANEL).overflow_hidden()
      .children(list.map((el, i) => div().w_full().when(i > 0, (x) => x.border_t(1).border_color(LINE))
        .child(el.when(i === 0, (x) => x.rounded_t(9)).when(i === list.length - 1, (x) => x.rounded_b(9)))));

    const answer = (a) => button(t, `answer-${a.address}`, "Answer", () => open(a.address), { strong: true });
    const since = (a) => div().w(34).flex_none().flex().justify_end().font_family(MONO).text_size(11).text_color(t.dim).child(a?.since ? span(Date.now() - a.since) : "");
    const sign = (a) => h_flex().w(12).flex_none().justify_center().when(Boolean(a), (el) => el.child(mark(t, a.status)));

    const openProject = (team, diagram) => {
      if (team.isPan) {
        if (diagram) roadmaps.asked = Date.now();
        run("layout.select", { stack: "stage", child: "pan-view" });
        run("layout.select", { stack: "pan-body", child: diagram ? "pan-diagram" : "pan-terminal" });
        return;
      }
      if (diagram) roadmaps.asked = Date.now();
      if (team.boss) open(team.boss.address);
      else {
        run("layout.select", { stack: "stage", child: "main" });
        if (team.terminal) run("pane.focus", { terminal: team.terminal });
      }
      run("layout.select", { stack: "lead-body", child: diagram ? "lead-diagram" : "lead-chat" });
    };

    const member = (a, i, list) => {
      const tab = tabs.get(a.tab), said = a.status === "idle" ? "" : says.get(a.address);
      return div().relative().w_full()
        .child(div().absolute().left(28).top(i ? 0 : -6).w(16).h(i ? 18 : 24).border_l(1).border_b(1).border_color(t.input).rounded_bl(5))
        .when(i < list.length - 1, (el) => el.child(div().absolute().left(28).top(i ? 0 : -6).bottom(0).w(1).bg(t.input)))
        .child(h_flex().id(`agent-${a.address}`).ml(48).mr(10).px(8).h(34).gap(8).items_center().rounded(7).cursor_pointer()
          .when(a.address === this.picked, (el) => el.bg(GLASS_STRONG)).hover((x) => x.bg(GLASS_STRONG)).on_click(() => open(a.address))
          .child(logo(t, a, 14))
          .child(div().flex_none().max_w(190).truncate().text_size(12.5).text_color(t.foreground).child(tab?.named ? tab.name : titleOf(a)))
          .child(div().flex_1().min_w(0).truncate().text_size(12).text_color(a.status === "blocked" ? t.blocked : t.dim).child(said || ""))
          .when(a.status === "blocked", (el) => el.child(answer(a)))
          .child(since(a)).child(sign(a)));
    };

    const fmtTok = (n) => n >= 1e6 ? `${(n / 1e6).toFixed(1)}M` : n >= 1e3 ? `${Math.round(n / 1e3)}k` : String(n ?? 0);

    // Bold side-by-side project command card.
    const teamCard = (team) => {
      const { lead, space, terminal, boss, crew, stage, cost } = team;
      const costRow = (id, tag, data, accent, about, way = null) => {
        const inp = data ? (data.medInput ?? data.avgInput) : 0;
        const out = data ? (data.medOutput ?? data.avgOutput) : 0;
        const hit = data ? (data.medCacheHit ?? data.cacheHit) : 0;
        const tip = data
          ? (about ? `${about}\n` : "") + `Mean: ${fmtTok(data.avgInput)} in · ${fmtTok(data.avgOutput)} out · ${data.cacheHit}% cache` +
            (data.outlier ? `\nOutlier: ${data.outlier.version} (${fmtTok(data.outlier.input)} in)` : "")
          : (about || "");
        return h_flex().id(id).gap(5).items_center().when(Boolean(tip), (x) => x.tooltip(tip))
          .child(div().id(`${id}-tag`)
            .when(Boolean(way), (x) => x.cursor_pointer().on_mouse_down("right", (_e, cx) => { cx.stop_propagation(); openModeLabelDialog(way); }))
            .child(mono(data ? `${tag} (${data.versions})` : tag, 10).px(5).py(1).rounded(3)
              .bg(accent ? t.accent + "22" : veil("0c")).text_color(accent ? t.accent : t.muted)))
          .when(Boolean(way), (x) => x.child(infoIcon(t, `${id}-info`, modeHelp(way))))
          .child(mono(data ? `${fmtTok(inp)} in · ${fmtTok(out)} out · ${hit}% cache` : "no runs yet", 10.5)
            .text_color(data ? t.muted : t.dim))
          .when(Boolean(data?.outlier), (x) => x.child(mono(`outlier ${data.outlier.version}`, 9.5).px(4).py(1).rounded(3)
            .bg(t.working + "1a").text_color(t.working)));
      };
      const ask = boss ? askOf(boss.address) : null;
      const badge = stage?.at ? stageBadge(t, space.folder, stage.version, stage) : null;
      // Its subagents work while the shepherd only waits for them.
      const mood = ask || stage?.waiting || boss?.status === "blocked" ? "blocked" : badge?.working ? "working" : (boss?.status ?? "off");
      const said = boss ? says.get(boss.address) : "";
      const line = ask ? ask.questions[0].text : (mood === "working" || mood === "blocked") && said ? said
        : { working: "Working", blocked: "Needs you", done: "Done. Have a look", off: terminal ? "Waiting in its session" : "Waking up" }[mood] ?? "Ready when you are";
      const topBar = mood === "blocked" ? t.blocked : mood === "working" ? t.working : badge ? badge.color : stage?.ready ? t.accent : veil("24");

      return v_flex().id(`project-card-${lead.id}`).flex_1().min_w(360).rounded(12).overflow_hidden().bg(PANEL).border(1).border_color(mood === "blocked" ? t.blocked : LINE)
        .child(div().w_full().h(2).bg(topBar))
        // Project header strip
        .child(h_flex().w_full().px(16).pt(12).pb(10).gap(8).items_center().border_b(1).border_color(veil("14"))
          .child(display(space.name, 15, 700).text_color(t.foreground))
          .when(Boolean(space.branch), (el) => el.child(mono(space.branch, 10.5).px(6).py(1).rounded(4).bg(veil("0c")).text_color(t.dim)))
          .when(Boolean(stage?.at), (el) => el.child(mono(`${stage.version} · ${badge.text}`, 10.5).px(6).py(2).rounded(4)
            .bg(badge.color + "26").text_color(badge.color).id(`stage-${space.id}`).when(Boolean(badge.tip), (x) => x.tooltip(badge.tip))))
          .when(!stage?.at && Boolean(stage?.ready), (el) => el.child(mono(`${stage.version} · ready`, 10.5).px(6).py(2).rounded(4)
            .bg(t.accent + "26").text_color(t.accent)))
          .child(div().flex_1())
          .child(h_flex().id(`ov-diag-${lead.id}`).h(24).px(8).items_center().rounded(5).cursor_pointer()
            .bg(GLASS).border(1).border_color(LINE).hover((x) => x.bg(GLASS_STRONG).border_color(t.accent))
            .tooltip(`Open ${space.name}'s Delivery: steps, specs and numbers of each version`).on_click(() => openProject(team, true))
            .child(mono("Delivery", 10.5).text_color(t.muted))))
        // Shepherd row
        .child(h_flex().id(`chief-${lead.id}`).w_full().px(16).py(14).gap(12).items_center().cursor_pointer()
          .when(Boolean(boss) && boss.address === this.picked, (el) => el.bg(GLASS_STRONG)).hover((x) => x.bg(GLASS))
          .accessibility_label(`${lead.name}, shepherd of ${space.name}. ${line}`)
          .on_click(() => openProject(team, false))
          .child(team.isPan ? image(`mods/arcadery/pan/${["working", "blocked", "off"].includes(mood) ? mood : "idle"}.svg`).size(32).flex_none() : portrait(lead, mood))
          .child(v_flex().flex_1().min_w(0).gap(2)
            .child(h_flex().gap(8).items_center()
              .child(display(lead.name, 15, 700).text_color(t.foreground))
              .child(div().text_size(11.5).text_color(t.dim).child(team.isPan ? "Head of Arcadery" : "Shepherd")))
            .child(div().text_size(12.5).line_height("18px").text_color(mood === "blocked" ? t.blocked : t.muted)
              .when(mood === "blocked", (x) => x.whitespace_normal()).when(mood !== "blocked", (x) => x.truncate()).child(line)))
          .when(mood === "blocked" && Boolean(boss), (el) => el.child(ask ? button(t, `decide-${ask.id}`, "Decide", () => decide(ask.id), { strong: true }) : answer(boss)))
          .child(since(boss)).child(sign(boss)))
        .when(crew.length > 0, (el) => el.child(v_flex().w_full().pb(10).children(crew.map(member))))
        .when(Boolean(cost), (el) => el.child(v_flex().w_full().px(16).py(9).gap(5).border_t(1).border_color(veil("12"))
          .child(mono("Median / version", 10).text_color(t.dim))
          .child(h_flex().w_full().flex_wrap().gap(10).items_center()
            .when(Boolean(cost.old), (x) => x.child(costRow(`cost-old-${lead.id}`, "Older", cost.old, false, `Built before ${modeLabel("barrage")}, ${modeLabel("flock")} and ${modeLabel("solo")} were recorded`)))
            .child(costRow(`cost-go-${lead.id}`, modeLabel("barrage"), cost.go, Boolean(cost.go), modeHelp("barrage"), "barrage"))
            .when(Boolean(cost.flock), (x) => x.child(costRow(`cost-flock-${lead.id}`, modeLabel("flock"), cost.flock, true, modeHelp("flock"), "flock")))
            .when(Boolean(cost.solo), (x) => x.child(costRow(`cost-solo-${lead.id}`, modeLabel("solo"), cost.solo, true, modeHelp("solo"), "solo"))))));
    };

    const row = (a) => {
      const place = places.get(a.space), said = says.get(a.address);
      const where = [place?.name ?? a.space_name, place?.branch].filter(Boolean).join(" / ");
      return h_flex().id(`agent-${a.address}`).w_full().px(16).py(11).gap(10).items_start().cursor_pointer()
        .when(a.address === this.picked, (el) => el.bg(GLASS_STRONG)).hover((x) => x.bg(GLASS_STRONG)).on_click(() => open(a.address))
        .child(h_flex().w(12).h(19).flex_none().items_center().justify_center().child(mark(t, a.status)))
        .child(h_flex().h(19).flex_none().items_center().child(logo(t, a, 15)))
        .child(v_flex().flex_1().min_w(0).gap(2)
          .child(div().truncate().text_size(13).line_height("19px").text_color(t.foreground).child(titleOf(a)))
          .when(Boolean(said), (el) => el.child(div().text_size(12).line_height("17px").text_color(t.muted)
            .when(a.status === "blocked", (x) => x.whitespace_normal()).when(a.status !== "blocked", (x) => x.truncate()).child(said))))
        .when(a.status === "blocked", (el) => el.child(button(t, `answer-${a.address}`, "Answer", () => open(a.address), { strong: true }).mt(-4)))
        .child(div().max_w(240).flex_none().truncate().font_family(MONO).text_size(11).line_height("19px").text_color(t.dim).child(where))
        .child(div().w(36).flex_none().flex().justify_end().font_family(MONO).text_size(11).line_height("19px").text_color(t.dim).child(a.since ? span(Date.now() - a.since) : ""));
    };

    // Compact per-service quota card.
    const serviceCard = (s) => v_flex().id(`ov-limit-${s.key}`).flex_1().min_w(250).p(14).gap(10).rounded(12).bg(PANEL).border(1).border_color(LINE)
      .child(h_flex().w_full().items_center().gap(8)
        .child(display(s.name, 14, 700).text_color(t.foreground))
        .when(Boolean(s.plan), (el) => el.child(mono(s.plan, 10.5).px(6).py(1).rounded(4).bg(veil("0c")).text_color(t.dim))))
      .children(s.limits.map((l, i) => {
        const x = standing(l);
        const pct = Math.round(x.used);
        const labelText = [l.group, windowName(l)].filter(Boolean).join(" ");
        return v_flex().w_full().gap(4).when(i > 0, (el) => el.pt(8).border_t(1).border_color(veil("12")))
          .child(h_flex().w_full().items_center().gap(8)
            .child(mono(labelText, 11).text_color(t.muted))
            .child(div().flex_1())
            .child(mono(`${pct}%`, 12).text_color(pct >= 80 ? t.ansi1 : t.foreground)))
          .child(meter(t, x, 220))
          .child(h_flex().w_full().items_center().gap(8)
            .child(div().flex_1().min_w(0).truncate().text_size(11).text_color(x.out || pct >= 100 ? t.foreground : t.dim).child(forecast(x)))
            .when(x.left != null, (el) => el.child(mono(span(x.left), 10.5).flex_none().text_color(t.dim))));
      }));

    const promptData = this.prompts ?? shared("mine.prompts");
    const promptHarnesses = Array.isArray(promptData?.harnesses) ? promptData.harnesses : [];
    const promptDays = promptData?.windowDays ?? 7;
    const promptCard = (h) => {
      const has = (h.turns ?? 0) > 0;
      const tip = has
        ? `${h.name} (last ${promptDays}d)\nMean prompt: ${fmtTok(h.avgPrompt)} tok/turn\nMedian prompt: ${fmtTok(h.medPrompt)} tok/turn\nAvg uncached: ${fmtTok(h.avgUncached)} · Avg cached: ${fmtTok(h.avgCached)} (${h.cacheHit}%)\n${h.turns} turns across ${h.sessions} ${h.sessions === 1 ? "session" : "sessions"}`
        : `${h.name}: no recorded turns in the last ${promptDays} days`;
      return v_flex().id(`ov-prompt-${h.key}`).flex_1().min_w(175).p(14).gap(6).rounded(12).bg(PANEL).border(1).border_color(LINE)
        .tooltip(tip)
        .child(h_flex().w_full().items_center().gap(6)
          .child(display(h.name, 13.5, 700).text_color(t.foreground))
          .child(div().flex_1())
          .child(mono(has ? `${h.turns}` : "0", 10.5).px(5).py(1).rounded(4).bg(veil("0c")).text_color(has ? t.muted : t.dim)))
        .child(h_flex().items_baseline().gap(6)
          .child(mono(has ? fmtTok(h.avgPrompt) : "—", 22).text_color(has ? t.foreground : t.dim))
          .child(mono(has ? "tok / turn" : "no turns", 10.5).text_color(t.dim)))
        .child(mono(has ? `med ${fmtTok(h.medPrompt)} · ${h.cacheHit}% cache` : `last ${promptDays}d`, 10.5)
          .text_color(has ? t.muted : t.dim));
    };

    const pulseStat = (num, text, color, bordered) => v_flex().pl(bordered ? 20 : 0).gap(2)
      .when(bordered, (el) => el.border_l(1).border_color(LINE))
      .child(mono(String(num), 26).text_color(color))
      .child(div().text_size(11.5).text_color(t.dim).child(text));

    return div().id("overview").track_focus(this.handle).on_key_down((e, cx) => this.key(e, rows, cx)).size_full()
      .child(v_flex().id("overview-scroll").size_full().overflow_y_scrollbar().mode("hover").items_center()
        .child(v_flex().w_full().max_w(1040).px(36).pt(40).pb(44).gap(28)

          // 1. BOLD ARCADERY MASTHEAD + LIVE PULSE
          .child(v_flex().w_full().gap(18)
            .child(sheet(t, h_flex().w_full().flex_wrap().gap(24).items_end(), 22, 18)
              .child(v_flex().flex_1().min_w(320).gap(8)
                .child(v_flex().gap(2)
                  .child(h_flex().items_baseline()
                    .child(display("Arcadery", 64, 800).text_color(t.foreground))
                    .child(display(".", 64, 800).text_color(t.accent)))
                  .child(mono(buildVersion(cx), 12.5).pl(2).text_color(t.dim)))
                .child(h_flex().gap(10).items_center()
                  .child(div().w(3).h(22).rounded(2).bg(asking ? t.blocked : working ? t.working : t.accent))
                  .child(display(headline, 20, 700).text_color(asking ? t.blocked : t.foreground)))
                .child(div().pl(13).text_size(13.5).line_height("20px").text_color(t.muted).child(subline)))
              .child(h_flex().gap(20).pb(4).items_center().flex_none()
                .child(pulseStat(asking, "Needs you", asking ? t.blocked : t.dim, false))
                .child(pulseStat(working, "Working", working ? t.working : t.dim, true))
                .child(pulseStat(idleCount, "Idle", t.muted, true))))

            // Action dock
            .child(h_flex().w_full().p(8).gap(8).items_center().flex_wrap().rounded(10).bg(PANEL).border(1).border_color(LINE)
              .child(button(t, "ask-pan", "Ask Pan", () => show("pan-view"), { picture: "mods/arcadery/pan/idle.svg", strong: true, tip: "Open Pan, head of Arcadery" }))
              .child(button(t, "ov-setup-btn", "Setup Wizard", () => this.openWizard(), { tip: "Onboard a project shepherd or run Recommended Auto-map my skills" }))
              .child(button(t, "ov-modes-btn", "Mode names", () => this.openModes(), { tip: "Rename Pipeline, Multi-Harness, and Single-Harness display labels" }))
              .child(div().flex_1())
              .child(button(t, "overview-back", "Back to session", () => showOverview(false)))))

          // First-run Setup Wizard card (keyed strictly off setup-status.needsSetup, never !teams.length)
          .when(Boolean(this.setupStatus?.needsSetup), (el) => el.child(h_flex().id("ov-setup-card").w_full().p(18).gap(16).items_center().flex_wrap()
            .rounded(12).bg(PANEL).border(1).border_color(t.accent)
            .child(v_flex().flex_1().min_w(260).gap(4)
              .child(h_flex().gap(8).items_center()
                .child(display("Welcome to Arcadery · Setup Wizard", 16, 700).text_color(t.foreground))
                .child(mono("First run", 10.5).px(6).py(2).rounded(4).bg(t.accent + "24").text_color(t.accent)))
              .child(div().text_size(12.5).line_height("18px").text_color(t.muted).whitespace_normal()
                .child("No project shepherds are configured yet. Add your first repository (SemVer or Jira) and run Recommended Auto-map my skills with Pan.")))
            .child(h_flex().gap(8).items_center()
              .child(button(t, "ov-setup-start", "Launch Setup Wizard", () => this.openWizard(), { strong: true }))
              .child(button(t, "ov-setup-automap", "Auto-map my skills", () => this.openAutomap(), { tip: "Recommended · Discover and harden skills in an isolated preview loop" })))))

          // What waits for the person, ready to answer on the spot
          .when(asks.length > 0, (el) => el.child(v_flex().w_full().gap(10)
            .child(heading("Decisions", asks.length))
            .children(asks.map((ask) => {
              if (!this.forms.has(ask.id)) this.forms.set(ask.id, new AskForm());
              return v_flex().id(`ov-ask-${ask.id}`).w_full().p(18).gap(16).rounded(12).bg(PANEL).border(1).border_color(t.blocked + "80")
                .child(askHead(t, ask)).child(this.forms.get(ask.id).render(t, ask));
            }))))

          // 2. LIVE BARRAGE PER PROJECT (aligned 7-step rails)
          .when(barrages.length > 0, (el) => el.child(v_flex().w_full().gap(10)
            .child(heading("Deliveries", barrages.length))
            .child(v_flex().w_full().rounded(12).border(1).border_color(LINE).bg(PANEL).overflow_hidden()
              .children(barrages.map((w, i) => div().w_full()
                .when(i > 0, (x) => x.border_t(1).border_color(LINE))
                .child(barrageRow(t, w, { onOpen: () => { roadmaps.asked = Date.now(); } })))))))

          // 3. SIDE-BY-SIDE PROJECT COMMAND CARDS
          .when(teams.length > 0, (el) => el.child(v_flex().w_full().gap(10)
            .child(heading("Projects", teams.length))
            .child(h_flex().w_full().flex_wrap().gap(14).items_stretch().children(teams.map(teamCard)))))

          // 3. OTHER AGENTS (if any outside led projects)
          .children(groups.map((g) => v_flex().w_full().child(heading(g.name, g.rows.length)).child(table(g.rows.map(row)))))
          .when(!rows.length && !teams.length, (el) => el.child(v_flex().p(20).gap(4).rounded(12).bg(PANEL).border(1).border_color(LINE)
            .child(display("No agents running", 15).text_color(t.foreground))
            .child(div().text_size(13).text_color(t.muted).child("Start one from the dock above or ask Pan to kick something off."))))

          // 4. AVERAGE PROMPT SIZE PER HARNESS
          .when(promptHarnesses.length > 0, (el) => el.child(v_flex().w_full().gap(10)
            .child(heading(`Average prompt size (${promptDays}d)`))
            .child(h_flex().w_full().flex_wrap().gap(12).items_stretch().children(promptHarnesses.map(promptCard)))))

          // 5. SERVICE QUOTA CARDS (side-by-side)
          .when(this.services.length > 0, (el) => el.child(v_flex().w_full().gap(10)
            .child(heading("Limits"))
            .child(h_flex().w_full().flex_wrap().gap(14).items_stretch().children(this.services.map(serviceCard)))))));
  }
}
