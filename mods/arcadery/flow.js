// How Barrage works, a view over Pan opened from the start box: ONE canonical full-width swimlane architecture diagram of Barrage
// (same flow for every project), fed live by `arcadery flow` so skills (+ line counts),
// tools, isolation flags, limits, preflight checks, session engine stages, gates,
// internal decisions, and transition edges stay synced with Go code.
import { div } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { appHome, checking, exec, theme } from "herdr";
import { helper } from "./env.js";
import { closeFlow } from "./runner.js";
import { modeHelp, modeLabel } from "./stage.js";
import { GLASS, GLASS_STRONG, LINE, MONO, PANEL, button, display, infoIcon, label, mono, openModeLabelDialog, veil } from "./ui.js";

export default class Flow {
  init(cx) {
    this.spec = null;
    this.error = "";
    this.loading = false;
    this.selected = "build";
    this.showRules = false;
    if (!checking()) this.load(cx);
  }

  load(cx) {
    this.loading = true;
    this.error = "";
    cx.notify();
    cx.spawn(async (cx) => {
      try {
        const r = await exec(helper(), ["flow", "--folder", `${appHome()}/mine/pan`]);
        if (r.code) throw new Error((r.stderr || r.stdout || `exit ${r.code}`).trim());
        this.spec = JSON.parse(r.stdout);
      } catch (e) {
        this.error = String(e.message ?? e);
      } finally {
        this.loading = false;
        cx.notify();
      }
    });
  }

  render() {
    const t = theme(), spec = this.spec;
    const barName = modeLabel("barrage");
    const stepsByKey = new Map((spec?.steps ?? []).map((s) => [s.key, s]));
    const nodesByKey = new Map([
      ...(spec?.gates ?? []).map((g) => [g.key, g]),
      ...(spec?.engine ?? []).map((g) => [g.key, g]),
    ]);
    const validKey = (k) => stepsByKey.has(k) || nodesByKey.has(k);

    const cShep = t.working;
    const cBar = t.accent;
    const cNext = t.done;
    const cBack = t.ansi3 ?? t.working;
    const cGate = t.working;
    const cEng = t.ansi6 ?? t.accent;
    const cStop = t.blocked;

    const edgeColor = (kind) => ({ next: cNext, gate: cGate, back: cBack, stop: cStop }[kind] ?? t.muted);
    const sizeColor = (lines) => lines > 250 ? t.blocked : lines > 120 ? t.working : t.done;

    const pill = (text, color, bg) => mono(text, 9.5).px(6).py(2).rounded(4).flex_none()
      .bg(bg ?? (color + "20")).text_color(color);

    const hArrow = (color, labelText, grow = false) => h_flex()
      .when(grow, (x) => x.flex_1())
      .when(!grow, (x) => x.min_w(38).flex_none())
      .items_center().gap(0).px(2)
      .child(div().flex_1().h(1.5).bg(color))
      .when(Boolean(labelText), (x) => x.child(mono(labelText, 8.5).px(4).py(1).rounded(3).flex_none()
        .bg(t.background).border(1).border_color(color + "55").text_color(color)))
      .when(Boolean(labelText), (x) => x.child(div().w(6).h(1.5).bg(color)))
      .child(div().text_size(9).line_height("9px").text_color(color).ml(-1).child("▶"));

    const downStem = (color, text) => h_flex().gap(6).items_center()
      .child(v_flex().items_center().gap(0)
        .child(div().w(1.5).h(10).bg(color))
        .child(div().text_size(8).line_height("8px").text_color(color).child("▼")))
      .when(Boolean(text), (x) => x.child(mono(text, 9).px(5).py(1).rounded(3)
        .bg(t.background).border(1).border_color(color + "55").text_color(color)));

    const stepCard = (key, flexGrow = 1, color = cBar) => {
      const s = stepsByKey.get(key);
      if (!s) return div().flex_1();
      const active = this.selected === key;
      const skills = s.skills.map((x) => x.name).join(" + ");
      const lines = s.skills.reduce((a, x) => a + (x.lines ?? 0), 0);
      const modelShort = s.modelNormal === s.modelStrong
        ? (s.modelNormal || s.harnessName || s.harness)
        : `${s.modelNormal} → ${s.modelStrong}`;

      return v_flex().id(`fd-node-${key}`).flex_grow(flexGrow).flex_basis(0).min_w(130).rounded(9).overflow_hidden()
        .bg(active ? color + "1e" : PANEL).border(active ? 2 : 1).border_color(active ? color : LINE)
        .cursor_pointer().hover((x) => x.bg(color + "1c").border_color(color))
        .on_click((_e, cx) => { this.selected = key; cx.notify(); })
        .child(div().w_full().h(2.5).bg(color))
        .child(v_flex().w_full().px(11).py(9).gap(3)
          .child(h_flex().w_full().items_center().gap(6)
            .child(mono(String(s.index).padStart(2, "0"), 10).text_color(color))
            .child(div().flex_1().min_w(0).truncate().text_size(12.5).line_height("16px").font_weight(700).text_color(t.foreground).child(s.label))
            .when(lines > 0, (x) => x.child(mono(`${lines}l`, 9).text_color(sizeColor(lines)))))
          .child(mono(skills || s.owner, 9.5).line_height("13px").truncate().text_color(color))
          .child(mono(`${s.harnessName || s.harness} · ${s.tools.length} tools`, 9).line_height("13px").truncate().text_color(t.dim))
          .child(mono(modelShort, 8.5).line_height("12px").truncate().text_color(t.muted))
          .child(div().mt(2).px(5).py(2).rounded(4).bg(veil("0c"))
            .font_family(MONO).text_size(8.5).line_height("12px").text_color(t.muted).truncate()
            .child(s.verdict)));
    };

    const nodeCard = (key, flexGrow = 1, overrideColor = null) => {
      const n = nodesByKey.get(key);
      if (!n) return div().flex_1();
      const color = overrideColor ?? (
        n.kind === "person" ? cStop :
        n.kind === "stop" ? t.muted :
        n.kind === "engine" ? cEng :
        cGate
      );
      const isGate = n.kind === "gate";
      const active = this.selected === key;

      return v_flex().id(`fd-node-${key}`).flex_grow(flexGrow).flex_basis(0).min_w(118)
        .rounded(isGate ? 12 : 9).overflow_hidden()
        .bg(active ? color + "20" : PANEL).border(active ? 2 : 1)
        .border_color(active ? color : isGate ? color + "80" : LINE)
        .cursor_pointer().hover((x) => x.bg(color + "1c").border_color(color))
        .on_click((_e, cx) => { this.selected = key; cx.notify(); })
        .when(!isGate, (el) => el.child(div().w_full().h(2.5).bg(color)))
        .child(v_flex().w_full().px(11).py(9).gap(3)
          .child(h_flex().w_full().items_center().gap(5)
            .when(isGate, (x) => x.child(mono("◆", 9).text_color(color)))
            .child(div().flex_1().min_w(0).truncate().text_size(11.5).line_height("15px").font_weight(700).text_color(t.foreground).child(n.label)))
          .child(mono(n.badge, 9).line_height("13px").truncate().text_color(color))
          .child(div().text_size(9.5).line_height("13px").text_color(t.muted).whitespace_normal().child(n.summary)));
    };

    const lane = (title, sub, color, tint, content, borderBottom = true) => h_flex()
      .w_full().items_stretch().bg(color + tint)
      .when(borderBottom, (x) => x.border_b(1).border_color(veil("14")))
      .child(v_flex().w(128).flex_none().px(14).py(14).justify_center().gap(3)
        .border_r(1).border_color(veil("10"))
        .child(label(title).text_color(color))
        .child(mono(sub, 9).line_height("13px").text_color(t.dim).whitespace_normal()))
      .child(v_flex().flex_1().min_w(0).px(16).py(14).gap(10).child(content));

    const diagram = () => {
      const rounds = spec?.limits?.roundsMost ?? 3;
      const stops = spec?.limits?.stopMost ?? 3;
      const answerIn = spec?.limits?.answerIn ?? "15m0s";

      return v_flex().w_full().rounded(12).overflow_hidden().bg(PANEL).border(1).border_color(LINE)
        // Top loop bar: Retro -> next version -> Plan
        .child(h_flex().w_full().px(16).py(7).gap(10).items_center().bg(cShep + "0c").border_b(1).border_color(veil("10"))
          .child(mono("◀", 9).text_color(cShep))
          .child(div().flex_1().h(1.5).bg(cShep + "88"))
          .child(mono("07 Retro complete → next version in 01 Plan", 9.5).px(7).py(2).rounded(4)
            .bg(t.background).border(1).border_color(cShep + "55").text_color(cShep))
          .child(div().flex_1().h(1.5).bg(cShep + "88"))
          .child(mono("▲", 8).text_color(cShep)))

        // ── Lane 1: Shepherd ─────────────────────────────────────────
        .child(lane("Shepherd", "owns gates & one-way doors", cShep, "07",
          v_flex().w_full().gap(8)
            .child(h_flex().w_full().items_stretch().gap(0)
              .child(stepCard("plan", 1.25, cShep))
              .child(h_flex().flex_grow(1.6).flex_basis(0).min_w(80).items_center().px(10)
                .child(div().flex_1().h(1.5).bg(veil("28")))
                .child(mono(`${barName} runs automated middle (00 → 02 → 03 → 04)`, 9).px(8).py(2).rounded(4).flex_none()
                  .bg(cBar + "14").border(1).border_color(cBar + "44").text_color(cBar))
                .child(div().flex_1().h(1.5).bg(veil("28")))
                .child(div().text_size(9).text_color(cNext).child("▶")))
              .child(stepCard("ship", 1.0, cShep))
              .child(hArrow(cShep, "ok"))
              .child(stepCard("live", 1.0, cShep))
              .child(hArrow(cShep, "live"))
              .child(stepCard("retro", 1.0, cShep)))
            // Return annotations along Shepherd lane
            .child(h_flex().w_full().gap(10).items_center().flex_wrap()
              .child(downStem(cNext, "ready = true · needs met · shepherd alive → 00 Prepare"))
              .child(div().flex_1())
              .child(pill("05 Ship rollback → 02 Build", cBack))
              .child(pill("06 Live broken → 05 Ship rollback", cBack))
              .child(pill("01 Plan flagged ← Consult answer stop", cGate)))))

        // ── Lane 2: Pipeline (Main automated pipeline) ────────────────
        .child(lane(barName, "automated worktree pipeline", cBar, "08",
          v_flex().w_full().gap(10)
            .child(h_flex().w_full().items_stretch().gap(0)
              .child(nodeCard("prepare", 1.05, cGate))
              .child(hArrow(cNext, "ok"))
              .child(stepCard("build", 1.2, cBar))
              .child(hArrow(cNext, "BUILT"))
              .child(stepCard("review", 1.2, cBar))
              .child(hArrow(cNext, "PASS"))
              .child(nodeCard("read", 0.9, cGate))
              .child(hArrow(cNext, "go"))
              .child(nodeCard("moved", 0.85, cGate))
              .child(hArrow(cNext, "same"))
              .child(stepCard("test", 1.15, cBar)))
            // Explicit branch/return connector rail
            .child(h_flex().w_full().gap(8).items_center().flex_wrap()
              .child(pill("Prepare fail → Person", cStop))
              .child(pill(`STOPPED → Shepherd consult (${answerIn})`, cGate))
              .child(pill(`Review BLOCKED → Send back (r < ${rounds})`, cBack))
              .child(pill("Read diff? stop → Send back", cBack))
              .child(pill("Branch moved? new SHA → re-run 03 Review", cGate))
              .child(pill(`Test BROKEN → Send back (r < ${rounds})`, cBack))
              .child(div().flex_1())
              .child(pill("Test PASS → tell() Shepherd 05 Ship ▲", cNext)))))

        // ── Lane 3: Session Engine (runs inside Build/Review/Test) ───
        .child(lane("Session Engine", "shared loop inside 02 · 03 · 04", cEng, "06",
          v_flex().w_full().gap(8)
            .child(h_flex().w_full().items_stretch().gap(0)
              .child(nodeCard("engine-start", 1.1, cEng))
              .child(hArrow(cEng, "open"))
              .child(nodeCard("engine-arrive", 1.0, cEng))
              .child(hArrow(cEng, "alive"))
              .child(nodeCard("engine-dialog", 1.0, cGate))
              .child(hArrow(cEng, "ok"))
              .child(nodeCard("engine-wait", 1.15, cEng)))
            .child(h_flex().w_full().gap(8).items_center().flex_wrap()
              .child(pill("failedStart → Person", cStop))
              .child(pill("unknown dialog / permission → Person", cStop))
              .child(pill("rate-limit → Waiting (auto-resumes)", cGate))
              .child(pill("valid verdict → exits to parent step", cNext)))))

        // ── Lane 4: Exits & Human Loop ───────────────────────────────
        .child(lane("Exits", "escalations, retries & manual", cStop, "06",
          h_flex().w_full().items_stretch().gap(12)
            .child(nodeCard("consult", 1.15, cGate))
            .child(nodeCard("back", 1.15, cBack))
            .child(nodeCard("person", 1.4, cStop))
            .child(nodeCard("stop", 0.9, t.muted)),
          false))

        // Bottom legend
        .child(h_flex().w_full().px(16).py(9).gap(16).items_center().flex_wrap().border_t(1).border_color(veil("12")).bg(veil("04"))
          .child(h_flex().gap(5).items_center().child(div().w(12).h(2).bg(cNext)).child(mono("advance", 9.5).text_color(t.dim)))
          .child(h_flex().gap(5).items_center().child(div().w(12).h(2).bg(cBack)).child(mono("send back / rollback", 9.5).text_color(t.dim)))
          .child(h_flex().gap(5).items_center().child(div().w(12).h(2).bg(cEng)).child(mono("session engine", 9.5).text_color(t.dim)))
          .child(h_flex().gap(5).items_center().child(div().w(12).h(2).bg(cStop)).child(mono("hard stop / person", 9.5).text_color(t.dim)))
          .child(h_flex().gap(5).items_center().child(mono("◆", 9.5).text_color(cGate)).child(mono("decision gate (click any box to inspect)", 9.5).text_color(t.dim)))
          .child(div().flex_1())
          .child(mono(`STOPPED cap ${stops} · rounds cap ${rounds} · answer ${answerIn}`, 9).text_color(t.muted)));
    };

    const edgeChip = (ownerKey, e, i) => {
      const ec = edgeColor(e.kind);
      const jump = validKey(e.to);
      return h_flex().id(`fd-edge-${ownerKey}-${i}`).px(8).py(4).gap(6).items_center().rounded(6)
        .bg(ec + "12").border(1).border_color(ec + "40")
        .when(jump, (x) => x.cursor_pointer().hover((h) => h.bg(ec + "24").border_color(ec))
          .on_click((_ev, cx) => { this.selected = e.to; cx.notify(); }))
        .child(mono(`${e.on} → ${e.to}`, 10).text_color(ec))
        .when(Boolean(e.note), (x) => x.child(mono(`(${e.note})`, 9).text_color(t.dim)));
    };

    const inspector = () => {
      if (!spec) return null;

      // Gate, Engine, or Exit node inspector
      const n = nodesByKey.get(this.selected);
      if (n) {
        const col = n.kind === "person" ? cStop : n.kind === "stop" ? t.muted : n.kind === "engine" ? cEng : cGate;
        return v_flex().id(`fd-insp-${n.key}`).w_full().rounded(12).overflow_hidden().bg(PANEL).border(1).border_color(col + "66")
          .child(div().w_full().h(2.5).bg(col))
          .child(h_flex().w_full().px(18).py(12).gap(10).items_center().flex_wrap().border_b(1).border_color(veil("14"))
            .when(n.kind === "gate", (x) => x.child(mono("◆", 11).text_color(col)))
            .child(display(n.label, 15, 700).text_color(t.foreground))
            .child(pill(n.lane, col))
            .child(pill(n.badge, t.foreground, veil("10")))
            .child(div().flex_1())
            .child(mono(n.source, 9.5).text_color(t.dim)))
          .child(v_flex().w_full().px(18).py(14).gap(12)
            .child(div().text_size(12.5).line_height("18px").text_color(t.foreground).whitespace_normal().child(n.summary))
            .when(Boolean(n.detail), (x) => x.child(div().text_size(11.5).line_height("16px").text_color(t.muted).whitespace_normal().child(n.detail)))
            .child(v_flex().w_full().gap(6).child(label("Rules & decisions").text_color(t.dim))
              .child(v_flex().p(11).gap(5).rounded(8).bg(veil("07")).border(1).border_color(veil("12"))
                .children(n.decisions.map((d, i) => div().text_size(11.5).line_height("16px").text_color(t.foreground).whitespace_normal().child(`${i + 1}. ${d}`)))))
            .when(Boolean(n.edges?.length), (x) => x.child(h_flex().w_full().flex_wrap().gap(6).items_center()
              .child(label("Goes to").text_color(t.dim))
              .children(n.edges.map((e, i) => edgeChip(n.key, e, i))))));
      }

      // Canonical 7-step inspector
      const s = stepsByKey.get(this.selected) ?? spec.steps[0];
      if (!s) return null;
      const oc = s.owner === "barrage" ? cBar : cShep;
      return v_flex().id(`fd-insp-${s.key}`).w_full().rounded(12).overflow_hidden().bg(PANEL).border(1).border_color(LINE)
        .child(div().w_full().h(2.5).bg(oc))
        .child(h_flex().w_full().px(18).py(12).gap(10).items_center().flex_wrap().border_b(1).border_color(veil("14"))
          .child(mono(String(s.index).padStart(2, "0"), 11).text_color(oc))
          .child(display(s.label, 15, 700).text_color(t.foreground))
          .child(pill(s.owner === "barrage" ? barName : "Shepherd", oc))
          .child(pill(`default: ${s.harnessName || s.harness}`, t.foreground, veil("10")))
          .when(Boolean(s.modelNormal), (el) => el.child(mono(s.modelNormal === s.modelStrong ? s.modelNormal : `${s.modelNormal} → ${s.modelStrong}`, 10.5).text_color(t.muted)))
          .child(div().flex_1())
          .child(pill(s.verdict, t.muted, veil("0c"))))
        .child(v_flex().w_full().px(18).py(14).gap(12)
          .when(Boolean(s.note), (el) => el.child(div().text_size(12).line_height("17px").text_color(t.muted).whitespace_normal().child(s.note)))
          .child(h_flex().w_full().flex_wrap().gap(8).items_center()
            .child(label("Skills").text_color(t.dim))
            .children(s.skills.map((sk) => h_flex().id(`fd-sk-${s.key}-${sk.name}`).px(9).py(5).gap(7).items_center().rounded(6).bg(GLASS).border(1).border_color(LINE)
              .tooltip(`${sk.path}${sk.files?.length ? `\nFiles: ${sk.files.join(", ")}` : ""}`)
              .child(mono(sk.name, 11).text_color(sk.exists ? t.foreground : t.blocked))
              .child(mono(sk.role, 9.5).text_color(t.dim))
              .child(pill(sk.exists ? `${sk.lines}l` : "missing", sk.exists ? sizeColor(sk.lines) : t.blocked)))))
          .child(h_flex().w_full().flex_wrap().gap(12).items_start()
            .child(v_flex().flex_1().min_w(220).gap(5).child(label("Tools").text_color(t.dim))
              .child(v_flex().p(10).gap(4).rounded(8).bg(veil("07")).border(1).border_color(veil("12"))
                .children(s.tools.map((x) => mono(`· ${x}`, 10.5).text_color(t.foreground).whitespace_normal()))))
            .child(v_flex().flex_1().min_w(260).gap(5).child(label("Isolation & flags").text_color(t.dim))
              .child(v_flex().p(10).gap(4).rounded(8).bg(veil("07")).border(1).border_color(veil("12"))
                .children(s.isolation.map((x) => mono(`· ${x}`, 10.5).text_color(t.muted).whitespace_normal()))))
            .child(v_flex().flex_grow(1.2).flex_basis(0).min_w(280).gap(5).child(label("Decisions inside this step").text_color(t.dim))
              .child(v_flex().p(10).gap(5).rounded(8).bg(veil("07")).border(1).border_color(veil("12"))
                .children(s.decisions.map((d, i) => div().text_size(11.5).line_height("16px").text_color(t.foreground).whitespace_normal().child(`${i + 1}. ${d}`))))))
          .when(Boolean(s.unlimited?.length), (el) => el.child(v_flex().p(10).gap(3).rounded(8).bg(t.working + "12").border(1).border_color(t.working + "38")
            .children(s.unlimited.map((u) => div().text_size(11).line_height("15px").text_color(t.working).whitespace_normal().child(`! ${u}`)))))
          .child(h_flex().w_full().flex_wrap().gap(6).items_center()
            .child(label("Goes to").text_color(t.dim))
            .children(s.edges.map((e, i) => edgeChip(s.key, e, i))))
          .child(div().w_full().p(10).rounded(8).bg(veil("07")).border(1).border_color(veil("12"))
            .font_family(MONO).text_size(10.5).line_height("15px").text_color(t.muted).whitespace_normal().child(`Prompt: ${s.prompt}`)));
    };

    return v_flex().id("flow-view").size_full().overflow_y_scrollbar().mode("hover")
      .child(v_flex().w_full().px(20).pt(16).pb(28).gap(14)

        // Full-width single-flow header
        .child(h_flex().w_full().gap(10).items_center().flex_wrap()
          .child(button(t, "fd-back", "Back", () => closeFlow(), { tip: "Back to where you were" }))
          .child(v_flex().gap(2)
            .child(h_flex().gap(8).items_center()
              .child(div().id("fd-title").cursor_pointer().tooltip("Right-click to rename mode")
                .on_mouse_down("right", (_e, cx) => { cx.stop_propagation(); openModeLabelDialog("barrage"); })
                .child(display(`How ${barName} works`, 19, 700).text_color(t.foreground)))
              .child(infoIcon(t, "fd-mode-info", modeHelp("barrage")))
              .child(pill("arcadery flow · live", cBar)))
            .child(div().text_size(11.5).text_color(t.dim).child("Same flow for every project. Projects only override which harness runs build, review, or test.")))
          .child(div().flex_1())
          .when(Boolean(spec), (el) => el.child(h_flex().id("fd-rules-btn").h(26).px(9).items_center().rounded(6).cursor_pointer()
            .bg(GLASS).border(1).border_color(LINE).hover((x) => x.bg(GLASS_STRONG).border_color(cBar))
            .on_click((_e, cx) => { this.showRules = !this.showRules; cx.notify(); })
            .child(mono(`worker-rules.md (${spec.workerRules.lines}l)`, 10.5).text_color(t.muted))))
          .child(button(t, "fd-refresh", this.loading ? "…" : "Refresh", (cx) => this.load(cx), { tip: `Re-read live ${barName} config` })))

        // Global limits + live preflight chips
        .when(Boolean(spec), (el) => el.child(h_flex().w_full().gap(7).items_center().flex_wrap()
          .child(pill(`rounds ≤ ${spec.limits.roundsMost}`, t.foreground, veil("0e")))
          .child(pill(`stops ≤ ${spec.limits.stopMost}`, t.foreground, veil("0e")))
          .child(pill(`answer ${spec.limits.answerIn}`, t.muted, veil("0a")))
          .child(pill(`arrive ${spec.limits.arriveIn}`, t.muted, veil("0a")))
          .child(pill(`open ${spec.limits.openIn}`, t.muted, veil("0a")))
          .child(pill(`quiet ${spec.limits.quietFor}`, t.muted, veil("0a")))
          .child(pill(`again ${spec.limits.againIn}`, t.muted, veil("0a")))
          .child(div().w(1).h(14).bg(LINE))
          .children(spec.preflight.map((c) => {
            const ok = c.status === "ok" || c.status === "enforced";
            const col = ok ? t.done : c.status === "blocked" ? t.muted : t.blocked;
            const name = c.harness !== "all" && !c.name.toLowerCase().includes(c.harness) ? `${c.harness} ${c.name}` : c.name;
            return h_flex().id(`fd-pf-${c.harness}-${c.name}`).tooltip(c.rule).child(pill(`${name}: ${c.status}`, col));
          }))))

        .when(this.showRules && Boolean(spec?.workerRules?.text), (x) => x.child(v_flex().w_full().p(12).gap(5).rounded(10).bg(PANEL).border(1).border_color(LINE)
          .child(mono(`worker-rules.md · ${spec.workerRules.lines} lines · ${spec.workerRules.bytes} B`, 10).text_color(t.dim))
          .child(div().w_full().font_family(MONO).text_size(10.5).line_height("16px").text_color(t.muted).whitespace_normal().child(spec.workerRules.text))))

        .when(Boolean(this.error), (el) => el.child(div().w_full().p(12).rounded(8).bg(t.blocked + "18").border(1).border_color(t.blocked)
          .font_family(MONO).text_size(11.5).text_color(t.blocked).whitespace_normal().child(this.error)))

        .when(!spec && !this.error, (el) => el.child(div().py(32).text_size(13).text_color(t.dim).child(this.loading ? `Reading live ${barName} configuration…` : "No flow loaded yet.")))

        // Full-width responsive swimlane diagram (scrolls horizontally only on very narrow panes)
        .when(Boolean(spec), (el) => el.child(div().id("fd-diagram-scroll").w_full().overflow_x_scrollbar().mode("hover").child(diagram())))

        // Full-width node inspector
        .when(Boolean(spec), (el) => el.child(inspector())));
  }
}
