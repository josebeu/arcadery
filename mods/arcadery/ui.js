// The pieces every part is made of, after Umbra 2.1: Plus Jakarta Sans for titles and
// buttons, Atkinson Hyperlegible for everything read, DM Mono for data only. No italics, no
// tracked capitals. Panels are glass: the window's background shows through them.
import { div, image, svg } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { openOverlay } from "herdr";

export const MONO = "DM Mono", DISPLAY = "Plus Jakarta Sans";

// Glass over the window's picture. It follows the theme: light on a dark one, the theme's own ink
// on a light one. main.js calls tune() before each draw; never write a hex color in a part.
export let GLASS, GLASS_STRONG, PANEL, LINE, EDGE; // EDGE: around a control
let ink = "#ffffff", deep = "#090b0a";
export function tune(t) {
  const light = isLight(t);
  ink = light ? t.foreground : "#ffffff";
  deep = light ? "#ffffff" : "#090b0a";
  // On a light sky the panels are nearly solid: contrast must not depend on the picture behind them.
  GLASS = veil(light ? "0f" : "0d"); GLASS_STRONG = veil(light ? "1c" : "14"); LINE = veil(light ? "3d" : "24");
  PANEL = light ? `${t.surface}ee` : "#111312a3";
  EDGE = light ? t.input : veil("38");
}
// How light a color is: enough to tell a light theme from a dark one.
export const isLight = (t) => [1, 3, 5].reduce((sum, i) => sum + parseInt(t.background.slice(i, i + 2), 16), 0) > 384;
export const veil = (alpha) => ink + alpha;  // lines, hovers, quiet fills
export const well = (alpha) => deep + alpha; // sunken: text fields

// A day and time, "22 Dec, 15:52", "" for none. Put together by hand: the app's engine ignores toLocaleDateString's options.
export function when(text) {
  const d = new Date(text ?? ""), two = (n) => String(n).padStart(2, "0");
  if (isNaN(d)) return "";
  return `${d.getDate()} ${["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"][d.getMonth()]}, ${two(d.getHours())}:${two(d.getMinutes())}`;
}

// Data: numbers, times, places.
export const mono = (text, size = 11) => div().font_family(MONO).text_size(size).child(String(text));
export const label = (text, size = 12.5) => div().flex_none().text_size(size).child(text);
export const display = (text, size, weight = 700) => div().font_family(DISPLAY).font_weight(weight).text_size(size).line_height(`${Math.round(size * 1.2)}px`).child(text);

// A row of the sidebar that opens a view: accent, with an edge, while it is the one shown.
export const navRow = (t, id, on, narrow) => h_flex().id(id).relative().h(narrow ? 44 : 32).px(narrow ? 0 : 10).gap(10).items_center().rounded(narrow ? 8 : 6).cursor_pointer()
  .overflow_hidden().text_size(13.5).text_color(on ? t.accent : t.muted)
  .when(narrow, (el) => el.justify_center())
  .when(on, (el) => el.bg(t.accent + "1f").child(div().absolute().left(0).top(0).bottom(0).w(2).bg(t.accent)))
  .when(!on, (el) => el.hover((x) => x.bg(GLASS_STRONG).text_color(t.foreground)));

export function button(t, id, text, act, { icon, picture, strong, on, tip, off } = {}) {
  const solid = Boolean(strong) && !off;
  return h_flex().id(id).h(30).px(12).gap(8).flex_none().items_center().rounded(6)
    .when(!off, (el) => el.cursor_pointer())
    .when(Boolean(off), (el) => el.opacity(0.45))
    .font_family(DISPLAY).font_weight(700).text_size(12)
    .accessibility_label(text).when(Boolean(tip), (el) => el.tooltip(tip))
    .on_click((_e, cx) => { cx.stop_propagation(); if (!off) act(cx); })
    .when(solid, (el) => el.bg(t.solid).text_color(t.solid_foreground).hover((x) => x.opacity(0.88)))
    .when(!solid && !off, (el) => el.bg(on ? GLASS_STRONG : GLASS).border(1).border_color(on ? t.accent : EDGE).text_color(t.foreground).hover((x) => x.bg(veil("1a"))))
    .when(Boolean(off), (el) => el.bg(GLASS).border(1).border_color(LINE).text_color(t.dim))
    .when(Boolean(icon), (el) => el.child(svg(icon).size(14).flex_none().text_color(solid ? t.solid_foreground : off ? t.dim : t.muted)))
    .when(Boolean(picture), (el) => el.child(image(picture).size(16).flex_none()))
    .child(div().child(text));
}

// Compact hoverable (i) badge for concise inline explanations.
export function infoIcon(t, id, tip) {
  return h_flex().id(id).size(15).flex_none().items_center().justify_center().rounded(8)
    .bg(GLASS_STRONG).border(1).border_color(LINE).cursor_pointer().tooltip(tip)
    .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
    .child(mono("i", 9.5).text_color(t.muted));
}

// How a version stands to the others (order.js linesFor): a row each, its label, then the version numbers.
export const relations = (t, key, rows) => v_flex().w_full().gap(6).children(rows.map((row, i) => h_flex().w_full().gap(10).items_start()
  .child(div().w(104).flex_none().text_size(11.5).line_height("19px").text_color(t.dim).child(row.label))
  .child(h_flex().flex_1().min_w(0).flex_wrap().gap(4).children(row.versions.map((v) => mono(v.version, 11).id(`${key}-${i}-${v.version}`)
    .px(6).line_height("19px").rounded(4).bg(GLASS_STRONG).text_color(t.muted)
    .when(Boolean(v.tip), (el) => el.tooltip(v.tip).hover((x) => x.text_color(t.foreground))))))));

export function openArcaderyDialog(props, { width = 640, height = 620 } = {}) {
  return openOverlay({ mod: "arcadery-dialog", kind: "dialog", modal: true, frame: "none", width, height, props });
}
export const openModeLabelDialog = (way = null) => openArcaderyDialog(
  { mode: "mode-labels", way },
  { width: way ? 460 : 540, height: way ? 290 : 480 },
);
export const openStepConfigDialog = ({ folder, project, step, startConfirm = false }) => openArcaderyDialog(
  { mode: "step-config", folder, project, step, startConfirm },
  { width: 680, height: 680 },
);
export const openRiskWarningDialog = ({ folder, project, version, risks, source = "delivery" }) => openArcaderyDialog(
  { mode: "risk-warning", folder, project, version, risks, source },
  { width: 580, height: 480 },
);
export const openSetupWizardDialog = ({ folder = "", project = "" } = {}) => openArcaderyDialog(
  { mode: "setup-wizard", folder, project },
  { width: 600, height: 640 },
);
export const openAutomapDialog = ({ folder = "", project = "" } = {}) => openArcaderyDialog(
  { mode: "automap", folder, project },
  { width: 580, height: 440 },
);
export const openUpdateDialog = (info = {}) => openArcaderyDialog(
  { mode: "update", ...info },
  { width: 520, height: 340 },
);

// What holds text that a dark theme leaves straight on the picture: on a light one, a sheet of the panels' own color. Nothing on a dark one.
export const sheet = (t, el, x = 10, y = 4) => isLight(t) ? el.px(x).py(y).rounded(8).bg(PANEL).border(1).border_color(LINE) : el;
