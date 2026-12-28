// Umbra 2.1 design tokens and primitives for mods/arcadery-dialog (self-contained; no host shadow/glow).
import { div } from "gpui-kit";
import { h_flex } from "gpui-base";

export const MONO = "DM Mono", DISPLAY = "Plus Jakarta Sans";

export let GLASS, GLASS_STRONG, PANEL, LINE, EDGE, MODAL_BG;
let ink = "#ffffff", deep = "#090b0a";

export const isLight = (t) => [1, 3, 5].reduce((sum, i) => sum + parseInt(t.background.slice(i, i + 2), 16), 0) > 384;
export const veil = (alpha) => ink + alpha;
export const well = (alpha) => deep + alpha;

export function tune(t) {
  const light = isLight(t);
  ink = light ? t.foreground : "#ffffff";
  deep = light ? "#ffffff" : "#090b0a";
  GLASS = veil(light ? "0f" : "0d");
  GLASS_STRONG = veil(light ? "1c" : "14");
  LINE = veil(light ? "3d" : "24");
  PANEL = light ? `${t.surface}f5` : "#111312f2";
  MODAL_BG = light ? `${t.surface}fa` : "#121514fa";
  EDGE = light ? t.input : veil("38");
}

export const mono = (text, size = 11) => div().font_family(MONO).text_size(size).child(String(text));
export const label = (text, size = 12) => div().flex_none().text_size(size).child(String(text));
export const display = (text, size, weight = 700) => div().font_family(DISPLAY).font_weight(weight).text_size(size).line_height(`${Math.round(size * 1.2)}px`).child(String(text));

export function infoIcon(t, id, tip) {
  return h_flex().id(id).size(16).flex_none().items_center().justify_center().rounded(8)
    .bg(GLASS_STRONG).border(1).border_color(LINE).cursor_pointer().tooltip(tip)
    .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
    .child(mono("i", 10).text_color(t.muted));
}

export function badge(t, text, tone) {
  return mono(text, 10).flex_none().px(6).py(2).rounded(4).bg(tone + "24").text_color(tone);
}

export function button(t, id, text, act, { strong, danger, tip, off } = {}) {
  const solid = Boolean(strong) && !off;
  return h_flex().id(id).h(30).px(12).gap(6).flex_none().items_center().rounded(6)
    .when(!off, (el) => el.cursor_pointer())
    .when(Boolean(off), (el) => el.opacity(0.45))
    .font_family(DISPLAY).font_weight(700).text_size(12)
    .accessibility_label(text).when(Boolean(tip), (el) => el.tooltip(tip))
    .on_click((_e, cx) => { cx.stop_propagation(); if (!off) act(cx); })
    .when(solid, (el) => el.bg(danger ? t.blocked : t.solid).text_color(t.solid_foreground).hover((x) => x.opacity(0.88)))
    .when(!solid && !off, (el) => el.bg(GLASS).border(1).border_color(danger ? t.blocked : EDGE).text_color(danger ? t.blocked : t.foreground).hover((x) => x.bg(veil("1a"))))
    .when(Boolean(off), (el) => el.bg(GLASS).border(1).border_color(LINE).text_color(t.dim))
    .child(div().child(text));
}

export function chip(t, id, text, active, act, { tip, tone } = {}) {
  const col = tone ?? t.accent;
  return h_flex().id(id).h(26).px(9).gap(5).flex_none().items_center().rounded(6).cursor_pointer()
    .bg(active ? col + "26" : GLASS).border(1).border_color(active ? col : LINE)
    .hover((x) => x.bg(GLASS_STRONG))
    .when(Boolean(tip), (el) => el.tooltip(tip))
    .on_click((_e, cx) => { cx.stop_propagation(); act(cx); })
    .child(mono(text, 11).text_color(active ? col : t.foreground));
}
