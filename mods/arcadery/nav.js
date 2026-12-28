// The top of the sidebar: the way into the overview, always in sight.
import { div, svg } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { agents, theme } from "herdr";
import { mono, navRow } from "./ui.js";
import { needing, node, overviewShown, showOverview } from "./agents.js";

export default class Nav {
  init() {}

  render() {
    const t = theme(), on = overviewShown(), asking = needing().length, working = agents().filter((a) => a.status === "working").length;
    const narrow = (node("sidebar")?.size?.px ?? 268) < 160;
    const count = asking ? `${asking} waiting` : working ? `${working} working` : "";
    return v_flex().size_full().justify_center().px(narrow ? 6 : 8)
      .child(navRow(t, "nav-overview", on, narrow)
        .tooltip("Every agent and every limit on one screen").accessibility_label("Overview").on_click(() => showOverview(!on))
        .child(svg("mods/arcadery/grid.svg").size(narrow ? 22 : 16).flex_none().text_color(on ? t.accent : t.muted))
        .when(!narrow, (el) => el.child(div().flex_1().child("Overview"))
          .child(mono(count).flex_none().text_color(asking ? t.blocked : t.dim))));
  }
}
