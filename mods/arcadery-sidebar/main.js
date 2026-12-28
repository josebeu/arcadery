// Modified for Arcadery from Herdr's Apache-2.0 shipped sheet-side mod (see THIRD-PARTY-NOTICES.txt and LICENSES/Apache-2.0.txt).
import { tune, veil } from "./veil.js";
import { View, div, image, svg } from "gpui-kit";
import { h_flex, v_flex, ScrollHandle } from "gpui-base";
import { agents, checking, keys, layout, openOverlay, props, run, setShared, settings, spaces, theme, updates, window } from "herdr";
import { AgentList, groupedBySpace } from "./agents.js";
import { SidebarMenu, formatShortcut, icon } from "./menus.js";
import { label } from "./label.js";
import { RAIL_ICON, railRow } from "./rail.js";
import { newSession } from "./sessions.js";
import { newProject } from "./projects.js";
import { Find } from "./find.js";
import { Themes, pickTheme } from "./themes.js";
import { unplaced } from "./elsewhere.js";
import { SpaceList } from "./spaces.js";
import { SIDEBAR, DEFAULT_SIDEBAR_WIDTH, expanded, findNode, rememberWidth, toggleSidebar } from "./sidebar.js";

const find = () => openOverlay({ mod: "arcadery-sidebar", kind: "popup", at: "top", offset: 60, width: 560, height: 460, props: { menu: "find" } });
const AGENTS_MOST = 442, BELOW = 8;

export default class SheetSide extends View {
  init(_props, cx) {
    const options = props();
    if (options?.menu === "find") { this.menu = new Find(cx); return; }
    if (options?.menu === "themes") { this.menu = new Themes(cx); return; }
    if (options?.menu) { this.menu = new SidebarMenu(options, cx); return; }
    this.part = options?.part ?? "spaces";
    const persist = !checking();
    if (this.part === "spaces") {
      this.spaces = new SpaceList(cx, persist);
      this.scroll = ScrollHandle.new();
    } else if (this.part === "agents") {
      this.agents = new AgentList(cx, persist);
    }
  }

  button(t, id, glyph, label, action) {
    return h_flex().id(id).size(26).flex_none().items_center().justify_center().rounded(6)
      .text_color(t.dim).hover(s => s.bg(veil("0d")).text_color(t.foreground)).cursor_pointer().tooltip(label)
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation()).on_click(action).child(icon(glyph, 15));
  }

  search(t, mac, width) {
    return h_flex().id("sheet-search").h(28).flex_1().min_w(0).items_center().px(9).gap(8).rounded(6)
      .border(1).border_color(t.input).text_color(t.dim).hover(s => s.bg(veil("0d")).text_color(t.foreground)).cursor_pointer()
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation()).on_click(find)
      .child(icon("search", 14).flex_none())
      .child(div().flex_1().min_w(0).truncate().text_size(12.5).child("Search or run"));
  }

  top(t, narrow, mac, width) {
    const label = narrow ? "Expand sidebar" : "Fold sidebar";
    const toggle = this.button(t, "sheet-sidebar-toggle", "sidebar", label,
      toggleSidebar);
    const hasLights = false; // they are over the top rail
    if (narrow) {
      return v_flex().size_full().px(6).pt(6)
        .child(railRow(t, "sheet-sidebar-toggle", icon("sidebar", RAIL_ICON)).tooltip(label).on_click(toggleSidebar))
        .child(railRow(t, "sheet-search", icon("search", RAIL_ICON)).tooltip("Search or run").on_click(find));
    }

    // The window buttons take this row's left side, so the search field sits under them.
    // pt(11): the row's middle meets the tab labels' (46 - 35/2), one line across the top.
    if (hasLights) return h_flex().size_full().pt(11).pr(8).items_center().justify_end().child(toggle);
    return h_flex().size_full().pt(11).pl(10).pr(8).gap(3).items_center().child(this.search(t, mac, width)).child(toggle);
  }

  // Active agents only: Needs you + Working (never Done or Idle noise).
  agentsTitle(t) {
    const list = agents().filter(a => a.status === "blocked" || a.status === "working");
    const needs = groupedBySpace() ? list.filter(a => a.status === "blocked").length : 0;
    return h_flex().gap(8).items_center().child(label("Active"))
      .when(list.length > 0, el => el.child(div().text_color(t.dim).opacity(0.8).child(String(list.length))))
      .when(needs > 0, el => el.child(div().text_color(t.blocked).child(`${needs} ${needs === 1 ? "needs" : "need"} you`)));
  }

  heading(t, title) {
    return h_flex().h(30).flex_none().px(8).items_center().justify_between()
      .text_size(12.5).text_color(t.dim).child(title);
  }

  footer(t, narrow) {
    const { app, mode } = updates();
    const update = app.ready || (app.available && !(mode === "auto" && app.downloading));
    const dot = update ? div().size(7).flex_none().rounded_full().bg(t.accent) : null;
    const open = () => run("app.settings");
    const openModes = () => openOverlay({ mod: "arcadery-dialog", kind: "dialog", modal: true, frame: "none", width: 540, height: 480, props: { mode: "mode-labels", way: null } });
    if (narrow) return v_flex().size_full().px(6).justify_center().border_t(1).border_color(veil("24"))
      .child(railRow(t, "sheet-settings", icon("settings", RAIL_ICON), { badge: dot }).tooltip("Settings").on_click(open));
    return v_flex().size_full().px(8).justify_center().border_t(1).border_color(veil("24"))
      .child(h_flex().w_full().gap(2).items_center().child(h_flex().id("sheet-settings").flex_1().h(32).px(10).gap(10).items_center().rounded(6).cursor_pointer()
        .text_size(13.5).text_color(t.muted).hover(s => s.bg(veil("14")).text_color(t.foreground)).on_click(open)
        .child(icon("settings", 16)).child(div().flex_1().child("Settings"))
        .when(Boolean(dot), el => el.child(dot)))
        .child(h_flex().id("sheet-mode-labels").h(32).px(7).flex_none().items_center().justify_center().rounded(6).cursor_pointer()
          .text_size(11).font_family("DM Mono").text_color(t.muted).hover(s => s.bg(veil("14")).text_color(t.foreground))
          .tooltip("Delivery mode names (edit Pipeline, Multi-Harness, Single-Harness labels)").accessibility_label("Delivery mode names")
          .on_click(openModes).child("Modes"))
        .child(h_flex().id("sheet-theme").size(32).flex_none().items_center().justify_center().rounded(6).cursor_pointer()
          .text_color(t.muted).hover(s => s.bg(veil("14")).text_color(t.foreground)).tooltip("Theme").accessibility_label("Theme")
          .on_click(() => pickTheme()).child(svg("mods/arcadery-sidebar/palette.svg").size(16).flex_none())));
  }

  revealSpace() {
    if (this.spaces.activeAt >= 0) this.scroll.scroll_to_item(this.spaces.activeAt);
  }

  cancelSpaceDrag(cx) {
    if (this.spaces.pressed === null) return;
    this.spaces.pressed = this.spaces.over = null;
    cx.notify();
  }

  spaceList(t, narrow, mac, width) {
    const searchRow = false;
    const allSpaces = spaces();
    const spaceRows = this.spaces.rows(t, narrow, allSpaces);
    const active = allSpaces.find(s => s.active)?.id;
    if (active !== this.revealed || this.spaces.activeAt !== this.revealedAt || this.narrow !== narrow) {
      this.revealed = active;
      this.revealedAt = this.spaces.activeAt;
      this.narrow = narrow;
      this.revealSpace();
    }
    return v_flex().size_full().min_h(0).text_size(13)
      .on_window_mouse_move((e, cx) => {
        if (e.pressed_button !== "left") this.cancelSpaceDrag(cx);
      })
      .when(searchRow, el => el.child(h_flex().flex_none().px(8).child(this.search(t, mac, width))))
      .when(narrow, el => el.child(div().flex_none().px(6)
        .child(railRow(t, "sheet-new-space", icon("plus", RAIL_ICON)).tooltip("New session or project").on_click(() => newSession()))))
      .when(!narrow, el => el.child(this.heading(t, label("Projects")).mt(1).mx(8)
        .child(this.button(t, "sheet-new-space", "plus", "New project", () => newProject()))))
      .child(v_flex().id("sheet-spaces").flex_1().min_h(0).px(narrow ? 6 : 8)
        .overflow_y_scrollbar().mode("hover").track_scroll(this.scroll)
        .on_size_change((_size, cx) => {
          if (this.spaces.activeAt < 0) return;
          this.revealSpace();
          cx.notify();
        })
        .on_mouse_up("left", (_e, cx) => this.cancelSpaceDrag(cx))
        .children(spaceRows));
  }

  // The list is as tall as its agents, up to a limit; past that it scrolls. Projects get the rest.
  fitAgents(height) {
    if (checking()) return;
    const px = Math.ceil(Math.min(height, AGENTS_MOST));
    if (findNode(layout(), "agents")?.size?.px !== px) run("layout.resize", { id: "agents", px });
  }

  agentList(t, narrow) {
    const active = agents().filter(a => a.status === "blocked" || a.status === "working");
    const empty = active.length === 0;
    if (empty) {
      this.fitAgents(narrow ? 6 : 36);
      return v_flex().size_full().min_h(0).text_size(12.5)
        .when(!narrow, el => el.child(h_flex().h(30).px(16).mt(3).items_center().text_color(t.dim).child("No active agents")));
    }
    const above = narrow ? 6 : 36;
    const grouped = groupedBySpace();
    const sort = this.button(t, "sheet-agent-sort", grouped ? "layers" : "clock",
      grouped ? "Grouped by project. Click to sort by who needs you" : "Sorted by who needs you. Click to group by project",
      () => setShared("agents.sort", grouped ? "priority" : "grouped"));
    return v_flex().size_full().min_h(0).text_size(13).when(narrow, el => el.pt(6))
      .when(!narrow, el => el.child(this.heading(t, this.agentsTitle(t)).mx(8).mt(6).child(sort)))
      .child(v_flex().id("sheet-agents").flex_1().min_h(0).px(narrow ? 6 : 8)
        .overflow_y_scrollbar().mode("always")
        .child(v_flex().id("sheet-agents-rows").w_full().flex_none()
          .on_size_change(({ height }) => this.fitAgents(height / settings().zoom + above + BELOW))
          .children(this.agents.rows(t, narrow))));
  }

  render() {
    const t = theme();
    tune(t);
    if (this.menu) return this.menu.render(t);
    const root = layout();
    const node = findNode(root, SIDEBAR.id);
    const width = node?.size?.px ?? DEFAULT_SIDEBAR_WIDTH;
    const narrow = !expanded(width);
    if (this.part === "top") rememberWidth(root, node);
    switch (this.part) {
      case "top": return this.top(t, narrow, window()?.platform === "macos", width);
      case "foot": return this.footer(t, narrow);
      case "agents": return this.agents ? this.agentList(t, narrow) : div().size_full();
      default: return this.spaces ? this.spaceList(t, narrow, window()?.platform === "macos", width) : div().size_full();
    }
  }
}
