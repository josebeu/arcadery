// The right panel: Roadmap, Files and Changes, chosen in its own head (PanelHead). It never goes away: closed, it
// folds to a strip of their icons. Also the one switch between a shepherd's chat, its roadmap, and both side
// by side. Each space keeps its own panel.
import { run, shared, spaces, theme } from "herdr";
import { div, svg } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { node, shownView } from "./agents.js";
import { EDGE, GLASS, LINE, display, veil } from "./ui.js";

const PANELS = [["roadmap", "Roadmap", "mods/arcadery/roadmap.svg"], ["files", "Files", "mods/files/file.svg"], ["changes", "Changes", "mods/changes/changes.svg"]];

const FOLDED = 52, OPEN = 368;
export const folded = () => { const p = node("panel"); return !p || p.hidden || node("panel-body")?.hidden || (p.size?.px ?? OPEN) < 120; };
const panelShown = () => folded() ? null : node("panel-body")?.active ?? null;
let wide = OPEN; // the width it had open, to open again at

// Opens one, or (null) folds the panel.
export function setPanel(id) {
  const p = node("panel"), open = !folded();
  if (id) {
    run("layout.select", { stack: "panel-body", child: id });
    if (open) return;
    run("layout.resize", { id: "panel-head", px: 46 });
    run("layout.show", { id: "panel-body" });
    run("layout.resize", { id: "panel", px: wide });
    if (p?.hidden) run("layout.show", { id: "panel" });
    return;
  }
  if (open && (p.size?.px ?? 0) >= 120) wide = p.size.px;
  run("layout.hide", { id: "panel-body" });
  run("layout.resize", { id: "panel-head", weight: 1 });
  run("layout.resize", { id: "panel", px: FOLDED });
  if (p?.hidden) run("layout.show", { id: "panel" });
}

const TIPS = { roadmap: "The project's roadmap", files: "The project's files", changes: "What changed in the project" };
const choices = () => { const can = shared("workspace.panels") ?? ["files", "changes"]; return PANELS.filter(([id]) => id === "roadmap" ? Boolean(node("roadmap")) : can.includes(id)); };

// The panel's head. Open: its three choices in a row, and a button that folds it. Folded: their icons, one under
// another, each opening the panel on it.
export class PanelHead {
  init() {}

  render() {
    const t = theme(), shown = panelShown();
    if (folded()) return v_flex().size_full().pt(8).px(6).gap(4).border_l(1).border_color(LINE)
      .children(choices().map(([id, name, icon]) => h_flex().id(`panel-open-${id}`).w_full().h(40).flex_none().items_center().justify_center().rounded(8).cursor_pointer()
        .text_color(t.muted).hover((x) => x.bg(veil("12")).text_color(t.foreground)).tooltip(`${name}: ${TIPS[id].toLowerCase()}`).accessibility_label(`Open ${name}`)
        .on_click(() => setPanel(id)).child(svg(icon).size(20).flex_none())));
    return h_flex().size_full().px(10).gap(4).items_center().border_b(1).border_color(LINE)
      .children(choices().map(([id, name, icon]) => {
        const on = shown === id;
        return h_flex().id(`panel-${id}`).h(30).px(10).gap(7).flex_none().items_center().rounded(6).cursor_pointer()
          .bg(on ? t.accent + "1f" : "#00000000").text_color(on ? t.accent : t.muted)
          .when(!on, (el) => el.hover((x) => x.bg(veil("12")).text_color(t.foreground)))
          .tooltip(TIPS[id]).accessibility_label(name).on_click(() => setPanel(id))
          .child(svg(icon).size(15).flex_none()).child(display(name, 12.5));
      }))
      .child(div().flex_1())
      .child(h_flex().id("panel-fold").size(30).flex_none().items_center().justify_center().rounded(6).cursor_pointer()
        .text_color(t.dim).hover((x) => x.bg(veil("12")).text_color(t.foreground)).tooltip("Fold the panel").accessibility_label("Fold the panel")
        .on_click(() => setPanel(null)).child(svg("mods/workspace-chrome/chevron-right.svg").size(14).flex_none()));
  }
}

// `stack` holds the views, `back` runs when the chat comes into view. Another view of the stack (How Barrage works) lights neither.
export function viewSwitch(t, key, { stack, chat, roadmap, back }) {
  const active = node(stack)?.active;
  const now = active === roadmap ? "delivery" : !active || active === chat ? "chat" : null;
  const go = (to) => {
    run("layout.select", { stack, child: to === "delivery" ? roadmap : chat });
    if (to === "chat") back?.();
  };
  const items = [
    ["chat", "Chat", "The conversation"],
    ["delivery", "Delivery", "Each version on its way: steps, specs and numbers"],
  ];
  return h_flex().h(28).flex_none().items_center().rounded(6).border(1).border_color(EDGE).overflow_hidden()
    .children(items.map(([id, text, tip], i) => h_flex().id(`${key}-${id}`).h_full().px(12).items_center().when(i > 0, (el) => el.border_l(1).border_color(LINE))
      .bg(now === id ? t.accent + "26" : GLASS).cursor_pointer().hover((x) => x.bg(now === id ? t.accent + "33" : veil("1a")))
      .tooltip(tip).accessibility_label(text).on_click(() => go(id))
      .child(display(text, 12).text_color(now === id ? t.accent : t.muted))));
}

export class Panels {
  constructor() {
    this.chosen = new Map();
  }

  // On each redraw of the rail: going to another space brings back what was open there.
  follow(cx) {
    const space = spaces().find((s) => s.active)?.id, shown = panelShown();
    if (!space) return;
    if (this.space && space !== this.space) {
      const want = this.chosen.get(space) ?? null;
      if (want !== shown) cx.spawn(async () => setPanel(want));
    } else this.chosen.set(space, shown);
    this.space = space;
  }

}
