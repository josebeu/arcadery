// The folded sidebar: one big icon to a row, each row as wide as the sidebar.
import { veil } from "./veil.js";
import { div } from "gpui-kit";
import { h_flex } from "gpui-base";

export const RAIL_ICON = 22;
const ROW = 44;

// `badge` sits over the icon's corner.
export function railRow(t, id, content, { on, badge } = {}) {
  return h_flex().id(id).relative().w_full().h(ROW).flex_none().items_center().justify_center().rounded(8).cursor_pointer()
    .text_color(on ? t.foreground : t.muted)
    .when(Boolean(on), (el) => el.bg(veil("14")))
    .when(!on, (el) => el.hover((s) => s.bg(veil("0d")).text_color(t.foreground)))
    .child(content)
    .when(Boolean(badge), (el) => el.child(div().absolute().top(5).right(5).child(badge)));
}
