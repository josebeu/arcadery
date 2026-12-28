// What the search box opens: go to a project, session or agent, or do something. The app's own
// list of commands can't be reworded (it says "space"), so it is only the last row here.
import { pickTheme } from "./themes.js";
import { veil } from "./veil.js";
import { div, image, svg } from "gpui-kit";
import { h_flex, v_flex, Input, InputState, ScrollHandle } from "gpui-base";
import { agents, closeOverlay, props, run, spaces } from "herdr";
import { newProject, startMenu } from "./projects.js";
import { showSessions } from "./sessions.js";
import { elsewhere, openOutside } from "./elsewhere.js";

const ICONS = "mods/workspace-chrome/";
const STATES = { blocked: "Needs you", working: "Working", done: "Done", idle: "Idle" };

// Every row: its group, what it says, what else finds it, and what it does.
function everything() {
  const all = spaces(), here = all.find((s) => s.active);
  const tab = here?.tabs.find((x) => x.active);
  const go = (command, args) => () => { showSessions(); run(command, args); };
  const act = (title, icon, action, words = "") => ({ group: "Actions", title, icon, words, action });
  return [
    ...all.map((s) => ({ group: "Projects", title: s.name, icon: "folder", note: s.active ? "Open now" : "", words: s.folder ?? "", action: go("space.select", { id: s.id }) })),
    ...all.flatMap((s) => s.tabs.length < 2 ? [] : s.tabs.map((x) => ({ group: "Sessions", title: x.name, icon: "terminal", note: s.name, words: s.name, action: go("tab.select", { id: x.id }) }))),
    ...agents().map((a) => ({ group: "Agents", title: a.pane_name || a.title || a.program?.name || "Agent", program: a.program, note: STATES[a.status] ?? "", status: a.status,
      words: `${a.program?.name ?? ""} ${a.space_name ?? ""}`, action: go("agent.focus", { terminal: a.address }) })),
    ...elsewhere().map((o) => ({ group: "Agents", title: o.title, program: o.program, note: `${o.app} · ${STATES[o.state]}`, words: `${o.app} ${o.agent}`, action: () => openOutside(o) })),
    act("New session", "plus", () => { showSessions(); startMenu(); }, "terminal agent start tab"),
    act("New project", "folder-plus", () => newProject(), "open folder"),
    ...(here ? [
      act("Rename project", "square-pen", () => run("space.rename", { id: here.id }), here.name),
      act("Close project", "x", () => run("space.close", { id: here.id }), here.name),
    ] : []),
    ...(tab ? [
      act("Rename session", "square-pen", () => run("tab.rename", { id: tab.id }), tab.name),
      act("Close session", "x", () => run("tab.close", { id: tab.id }), tab.name),
      act("Split right", "panel-right", go("pane.split", { direction: "right" }), "pane terminal"),
      act("Split down", "panel-bottom", go("pane.split", { direction: "down" }), "pane terminal"),
    ] : []),
    act("Overview", "layers", () => run("layout.select", { stack: "stage", child: "overview" })),
    { ...act("Pan", null, () => run("layout.select", { stack: "stage", child: "pan-view" }), "ask pan"), program: { icon: "mods/arcadery/pan/idle.svg" } },
    act("Theme", "monitor", () => pickTheme(), "look light dark umbra cloud 9 dawn colors appearance"),
    act("Settings", "settings", () => run("app.settings"), "look theme updates keyboard"),
    act("All app commands…", "search", () => run("app.palette"), "palette more"),
  ];
}

export class Find {
  constructor(cx) {
    this.at = 0;
    this.filter = "";
    this.scroll = ScrollHandle.new();
    this.input = InputState.new({ placeholder: "Find a project, session, agent or action" });
    this.input.on("change", (_e, cx) => { this.filter = this.input.value(); this.at = 0; cx.notify(); });
    this.input.on("submit", () => this.go(this.rows()[this.at]));
    this.input.focus();
    this.handle = cx.focus_handle();
  }

  rows() {
    const words = this.filter.toLowerCase().split(/\s+/).filter(Boolean);
    return everything().filter((r) => { const text = `${r.title} ${r.group} ${r.words}`.toLowerCase(); return words.every((w) => text.includes(w)); });
  }

  go(row) {
    if (!row) return;
    closeOverlay(props().overlay);
    row.action();
  }

  render(t) {
    const rows = this.rows(), items = [];
    this.at = Math.max(0, Math.min(this.at, rows.length - 1));
    let shown = 0;
    rows.forEach((r, i) => {
      if (r.group !== rows[i - 1]?.group) items.push(div().flex_none().px(10).pt(i ? 12 : 4).pb(4).text_size(12).text_color(t.dim).child(r.group));
      if (i === this.at) shown = items.length;
      items.push(h_flex().id(`find-${i}`).flex_none().h(34).px(10).gap(10).items_center().rounded(6).cursor_pointer()
        .text_color(t.foreground).when(i === this.at, (el) => el.bg(veil("14"))).hover((x) => x.bg(veil("1a")))
        .accessibility_label(r.title).on_click(() => this.go(r))
        .child(r.program?.icon && !r.program.tint ? image(r.program.icon).size(16).flex_none()
          : svg(r.program?.icon ?? `${ICONS}${r.icon ?? "terminal"}.svg`).size(15).flex_none().text_color(t.muted))
        .child(div().flex_1().min_w(0).truncate().child(r.title))
        .when(Boolean(r.note), (el) => el.child(div().flex_none().max_w(200).truncate().text_size(12).text_color(r.status === "blocked" ? t.blocked : t.dim).child(r.note))));
    });
    const move = (by, cx) => { this.at = (this.at + by + rows.length) % rows.length; this.reveal = true; cx.stop_propagation(); cx.notify(); };
    if (this.reveal) { this.reveal = false; this.scroll.scroll_to_item(shown); }
    return v_flex().id("find").track_focus(this.handle).size_full().min_h(0).p(10).gap(8).bg(t.popover).text_size(13.5)
      .on_key_down((e, cx) => {
        if (e.key === "escape") closeOverlay(props().overlay);
        else if (rows.length && e.key === "down") move(1, cx);
        else if (rows.length && e.key === "up") move(-1, cx);
      })
      .child(h_flex().h(38).flex_none().px(10).gap(8).items_center().rounded(6).border(1).border_color(t.input)
        .child(svg(`${ICONS}search.svg`).size(15).flex_none().text_color(t.dim))
        .child(Input.new(this.input).flex_1().h_full().text_color(t.foreground)))
      .child(v_flex().id("find-rows").flex_1().min_h(0).track_scroll(this.scroll).overflow_y_scrollbar().mode("hover").children(items)
        .when(!rows.length, (el) => el.child(div().px(10).py(8).text_color(t.dim).child("Nothing by that name."))));
  }
}
