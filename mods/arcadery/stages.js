// The foot of the sidebar: where the agents stand. "Needs you" goes to who has waited
// longest. Finished ones count as idle, so every agent is in one of the three.
import { div } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { agents, theme } from "herdr";
import { mark, next, node, showOverview } from "./agents.js";
import { decisions, stuck } from "./asks.js";
import { GLASS_STRONG, LINE, display } from "./ui.js";

const CELLS = [["Needs you", ["blocked"]], ["Working", ["working"]], ["Idle", ["idle", "done"]]];

export default class Stages {
  init() {}

  render() {
    // Live sessions in Arcadery only, matching the Overview's live pulse.
    const count = (at, of) => at === 0 ? decisions().length + stuck().length : all.filter((a) => of.includes(a.status)).length;
    const go = (asks) => asks && !decisions().length ? next() : showOverview(true);
    const t = theme(), all = agents(), narrow = (node("sidebar")?.size?.px ?? 268) < 160;
    const tip = (name, n, asks) => `${name}: ${n}. ${asks ? "See what is asked" : "Open the overview"}`;
    // Folded: a status mark and its count to a row.
    const row = ([name, of], at) => {
      const n = count(at, of), asks = at === 0 && n > 0;
      return h_flex().id(`stage-${of[0]}`).flex_1().w_full().gap(10).items_center().justify_center().cursor_pointer()
        .hover((x) => x.bg(GLASS_STRONG))
        .when(asks, (el) => el.bg(t.blocked + "1f"))
        .tooltip(tip(name, n, asks)).accessibility_label(`${name}: ${n}`)
        .on_click(() => go(asks))
        .child(h_flex().w(12).flex_none().justify_center().child(n || at === 2 ? mark(t, of[0], 9) : div().size(9).rounded_full().bg(t.idle)))
        .child(display(String(n), 16).text_color(asks ? t.blocked : n ? t.foreground : t.idle));
    };
    if (narrow) return v_flex().size_full().py(4).border_t(1).border_color(LINE).children(CELLS.map(row));

    const cell = ([name, of], at) => {
      const n = count(at, of), asks = at === 0 && n > 0;
      const ink = asks ? t.blocked : n ? t.foreground : t.idle;
      return v_flex().id(`stage-${of[0]}`).flex_1().min_w(0).h_full().gap(1).justify_center().cursor_pointer().overflow_hidden()
        .hover((x) => x.bg(GLASS_STRONG))
        .when(at > 0, (el) => el.border_l(1).border_color(LINE))
        .when(asks, (el) => el.bg(t.blocked + "1f"))
        .px(14).child(div().truncate().text_size(11.5).text_color(asks ? t.blocked : t.dim).child(name))
        .tooltip(tip(name, n, asks)).accessibility_label(`${name}: ${n}`)
        .on_click(() => go(asks))
        .child(display(String(n), 14).text_color(ink));
    };
    return h_flex().size_full().border_t(1).border_color(LINE).children(CELLS.map(cell));
  }
}
