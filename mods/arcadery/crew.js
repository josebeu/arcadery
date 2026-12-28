// Pan's own agents: the sessions he starts on a copy of Arcadery's code (a worktree under
// ~/.config/herdr-app-worktrees). They show under his card, not among the projects
// (mods/arcadery-sidebar/spaces.js leaves them out).
import { div, svg } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { agents, appHome, run, shared, spaces } from "herdr";
import { normPath } from "./env.js";
import { logo, mark, shownView, titleOf } from "./agents.js";
import { GLASS_STRONG, infoIcon, openModeLabelDialog, veil } from "./ui.js";
import { FLOW as STEPS, modeHelp, wayName } from "./stage.js";
const FLOW = [{ key: "plan", label: "Plan" }, ...STEPS];

export const CREW = 28; // a row
const arcaderySpace = (space) => {
  if (space.machine || !space.folder) return false;
  const folder = normPath(space.folder).toLowerCase() + "/";
  const baseApp = normPath(appHome()).toLowerCase();
  const wt = `${baseApp.replace(/\/[^/]+$/, "")}/herdr-app-worktrees`;
  return folder.startsWith(`${baseApp}/`) || folder.startsWith(`${wt}/`);
};

export const crew = () => spaces().filter(arcaderySpace).flatMap((space) => (space.tabs ?? []).map((tab) => ({
  tab, space, agent: agents().find((a) => a.tab === tab.id) ?? null,
})));

// Arcadery's own version under way (its stage), or null.
export const panVersion = () => {
  const st = shared("mine.stages")?.[normPath(`${appHome()}/mine/pan`)];
  return st?.version && st.at ? st : null;
};

// A session working on a step of that version ("build 0.7.1", "Review PAY-101"): the version row stands for it.
const STEP = /^(runner|build|review|test|ship|live|retro) (\d+\.\d+\.\d+|[A-Z][A-Z0-9_]+-[0-9]+)$/i;
export const stepOf = ({ tab, space }, version) => [tab.named ? tab.name : "", space.name]
  .some((n) => STEP.exec(n ?? "")?.[2] === version);

// The version under way, under his card: its number, name and step, and a bar of the steps filled as far as it
// has come, amber when it waits for the person. A click opens his Delivery.
export const VERSION_ROW = 38;
export function versionRow(t, st, busy, last) {
  const at = FLOW.findIndex((s) => s.key === st.at), step = FLOW[at];
  const word = st.at === "live" ? "Live check" : step?.label ?? st.at, way = wayName(st), named = way ? `${way} · ${word}` : word, ink = st.waiting ? t.blocked : t.accent;
  const open = () => { run("layout.select", { stack: "stage", child: "pan-view" }); run("layout.select", { stack: "pan-body", child: "pan-diagram" }); };
  return div().relative().w_full().h(VERSION_ROW).flex_none()
    .child(div().absolute().left(29).top(-2).w(14).h(VERSION_ROW / 2 + 2).border_l(1).border_b(1).border_color(t.input).rounded_bl(5))
    .when(!last, (el) => el.child(div().absolute().left(29).top(0).bottom(0).w(1).bg(t.input)))
    .child(v_flex().id("pan-version").h_full().ml(46).mr(4).px(8).gap(5).justify_center().rounded(6).cursor_pointer()
      .hover((x) => x.bg(veil("0d"))).on_click(open)
      .tooltip(`Arcadery ${st.version}${st.name ? ` ${st.name}` : ""}: ${String(word).toLowerCase()}${way ? ` (${way})` : ""}${st.round > 1 ? `, try ${st.round}` : ""}${st.waiting ? `\nWaiting: ${st.waiting}` : ""}\nStep ${at + 1} of ${FLOW.length}. Click for its Delivery`)
      .accessibility_label(`Arcadery ${st.version}, ${named}, step ${at + 1} of ${FLOW.length}`)
      .child(h_flex().gap(8).items_center()
        .child(svg("mods/arcadery/roadmap.svg").size(13).flex_none().text_color(ink))
        .child(div().flex_none().font_family("DM Mono").text_size(12).text_color(t.foreground).child(st.version))
        .child(div().flex_1().min_w(0).truncate().text_size(12).text_color(t.dim).child(st.name ?? ""))
        .child(h_flex().gap(4).items_center().flex_none()
          .when(Boolean(st.way), (x) => x.on_mouse_down("right", (_e, cx) => { cx.stop_propagation(); openModeLabelDialog(st.way); }))
          .child(div().flex_none().text_size(11.5).text_color(st.waiting ? t.blocked : t.muted).child(st.waiting ? "Needs you" : named))
          .when(Boolean(st.way), (el) => el.child(infoIcon(t, "pan-ver-way-info", modeHelp(st.way))))))
      // While someone works on it the step breathes and a glint runs along the bar; waiting, it pulses amber.
      .child(div().relative().ml(21).h(4).overflow_hidden().rounded(2)
        .child(h_flex().absolute().size_full().gap(2)
          .children(FLOW.map((_, i) => div().flex_1().h_full().rounded(2).bg(i < at ? t.done : i === at ? ink : veil("1f"))
            .when(i === at && (busy || st.waiting), (el) => el.loop("opacity", { from: 1, to: 0.35, period: st.waiting ? 900 : 1300, easing: "ease-in-out" })))))
        .when(busy && !st.waiting, (el) => el.child(div().absolute().top(0).h_full().w(26).rounded(2).bg("#ffffff").opacity(0.55)
          .loop("left", { from: -30, to: 230, period: 1700, easing: "ease-in-out" })))));
}

export function crewRow(t, { tab, space, agent }, last) {
  const said = agent ? titleOf(agent) : "";
  const name = tab.named ? tab.name : said && said !== agent.address && said !== agent.program.name ? said : space.name, status = agent?.status ?? tab.status ?? "idle";
  const on = shownView() === "main" && space.active && tab.active, asks = status === "blocked";
  return div().relative().w_full().h(CREW).flex_none()
    .child(div().absolute().left(29).top(-2).w(14).h(CREW / 2 + 2).border_l(1).border_b(1).border_color(t.input).rounded_bl(5))
    .when(!last, (el) => el.child(div().absolute().left(29).top(0).bottom(0).w(1).bg(t.input)))
    .child(h_flex().id(`crew-${tab.id}`).h_full().ml(46).mr(4).px(8).gap(8).items_center().rounded(6).cursor_pointer()
      .when(on, (el) => el.bg(GLASS_STRONG)).hover((x) => x.bg(veil("0d")))
      .tooltip(`${name}, on ${space.name}${asks ? "\nNeeds you" : ""}`).accessibility_label(`${name}, for Pan${asks ? ". Needs you" : ""}`)
      .on_click(() => { run("layout.select", { stack: "stage", child: "main" }); run("space.select", { id: space.id }); run("tab.select", { id: tab.id }); })
      .when(Boolean(agent), (el) => el.child(logo(t, agent, 14)))
      .child(div().flex_1().min_w(0).truncate().text_size(12.5).text_color(asks ? t.blocked : on ? t.foreground : t.muted).child(name))
      .when(status !== "idle", (el) => el.child(mark(t, status, 7))));
}
