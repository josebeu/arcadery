// Modified for Arcadery from Herdr's Apache-2.0 shipped agents/sidebar mod (see THIRD-PARTY-NOTICES.txt and LICENSES/Apache-2.0.txt).
import { veil } from "./veil.js";
import { label as tracked } from "./label.js";
import { RAIL_ICON, railRow } from "./rail.js";
import { onSessions, showSessions } from "./sessions.js";
import { face, leadIn } from "./leads.js";
import { followElsewhere, openOutside, unplaced } from "./elsewhere.js";
import { div, image, svg } from "gpui-kit";
import { h_flex } from "gpui-base";
import { agents, terminals, panes, focused, spaces, hc, run, shared, setAgentOrder, window, layoutOptions } from "herdr";

const rank = { blocked: 4, done: 3, working: 2, idle: 1 };
const urgency = status => rank[status] ?? 0;
const sections = { blocked: "Needs you", done: "Done", working: "Working", idle: "Idle" };
export const groupedBySpace = () => shared("agents.sort") === "grouped";

// Keep the same title rules as the shipped Agents list.
const clean = s => (s ?? "").replace(/^(?:\[ [!.] \] |[✋⏳]\uFE0F?(?=\s)|(?!(?:\p{Emoji}\uFE0F|[#*]\u20E3))[^\p{L}\p{N}\p{Ps}\p{Pi}\p{Emoji_Presentation}])+/u, "").trim();

function labelsFor(list) {
  const leads = new Map();
  for (const pane of panes()) {
    if (!pane.terminal) continue;
    const lead = leads.get(pane.tab);
    if (!lead || (!lead.program?.agent && (pane.program?.agent || (!lead.focused && pane.focused)))) leads.set(pane.tab, pane);
  }
  const tabs = new Map(spaces().flatMap(s => s.tabs).map(tab => [tab.id, tab]));
  const counts = new Map();
  for (const a of list) counts.set(a.tab, (counts.get(a.tab) ?? 0) + 1);
  const labels = new Map();
  const seen = new Map();
  for (const a of list) {
    const tab = tabs.get(a.tab);
    const many = counts.get(a.tab) > 1;
    const lead = many ? a : leads.get(a.tab);
    const program = lead?.program?.name;
    const live = clean(lead?.title);
    const path = /^[~/]|^[A-Za-z]:\\/.test((lead?.title ?? "").replace(/^[^\p{L}\p{N}~/]+/u, ""));
    const telling = live && live !== (lead?.terminal ?? lead?.address) && live !== program && !path && !live.includes("@") && live.toLowerCase() !== lead?.program?.key;
    const label = tab ? ((tab.name === program || !tab.named || many) && telling ? live : tab.name) : a.title || a.program?.name || "";
    const detail = /^\d+$/.test(label) ? null : label;
    const key = JSON.stringify([a.space_name, detail]);
    seen.set(key, (seen.get(key) ?? 0) + 1);
    labels.set(a.address, { label, detail, key });
  }
  for (const entry of labels.values()) {
    if (entry.detail === null && seen.get(entry.key) > 1) entry.detail = entry.label;
  }
  return labels;
}

function age(ms) {
  const minutes = Math.floor(ms / 60000);
  if (minutes < 1) return "<1m";
  if (minutes < 60) return `${minutes}m`;
  const hours = Math.floor(minutes / 60);
  return hours < 24 ? `${hours}h` : `${Math.floor(hours / 24)}d`;
}

function appIcon(program, size, t) {
  if (!program?.icon) return null;
  return program.tint
    ? svg(program.icon).size(size).flex_none().text_color(t.foreground)
    : image(program.icon).size(size).flex_none();
}

export function mark(t, status, compact = false) {
  if (status === "blocked") return h_flex().h(18).px(compact ? 4 : 6).flex_none().items_center().justify_center().rounded(3)
    .bg(t.blocked + "26").text_color(t.blocked).text_size(11).child(compact ? "!" : "Needs you");
  const slot = h_flex().w(14).flex_none().items_center().justify_center();
  if (status === "working") return slot.child(svg("mods/workspace-chrome/spinner.svg").size(12).text_color(t.working).spin(900));
  const dot = div().size(7).rounded_full();
  if (status === "idle") return slot.child(dot.border(1.5).border_color(t.idle ?? t.dim));
  return status === "done" ? slot.child(dot.bg(t.done)) : slot;
}


export class AgentList {
  constructor(cx, persist) {
    this.persist = persist;
    // Idle ones are listed too, until the person folds them.
    this.idleOpen = localStorage.getItem("idle.open") !== "false";
    if (persist) followElsewhere(cx);
    this.folded = new Set();
    this.outsideOpen = new Map();
    this.pendingPins = new Map();
    this.writingPins = new Set();
    this.restoringPins = new Set();
    try { this.changed = JSON.parse(localStorage.getItem("agents.changed") ?? "{}"); }
    catch { this.changed = {}; }
    if (!this.changed || typeof this.changed !== "object" || Array.isArray(this.changed)) this.changed = {};

    if (persist) cx.timer.every(30000, cx => { if (window()?.visible && agents().length) cx.notify(); });
  }

  restorePins(all) {
    const stored = localStorage.getItem("agents.pendingPins");
    if (!stored) return;
    let pins;
    try { pins = JSON.parse(stored); } catch { return; }
    if (!Array.isArray(pins) || !pins.length) return;

    const live = new Map(all.filter(terminal => terminal.state === "live").map(terminal => [terminal.address, terminal]));
    // The core's label is the confirmation, even if the write was sent earlier.
    const pending = pins.filter(address => {
      if (typeof address !== "string" || !address) return false;
      const terminal = live.get(address);
      if (!terminal || terminal.labels?.["herdr.pinned"]) {
        this.restoringPins.delete(address);
        return !terminal;
      }
      if (!this.restoringPins.has(address)) {
        this.restoringPins.add(address);
        run("terminal.pin", { terminal: address, pinned: true });
      }
      return true;
    });
    if (pending.length !== pins.length) localStorage.setItem("agents.pendingPins", JSON.stringify(pending));
  }

  togglePin(agent, cx) {
    const request = this.pendingPins.get(agent.address);
    this.writePin(agent.address, !(request?.visible ? request.pinned : agent.pinned), cx);
  }

  writePin(address, pinned, cx) {
    const request = { pinned, accepted: false, visible: true };
    this.pendingPins.set(address, request);
    this.hovered = null;
    cx.notify();
    // The feedback can expire while an older request still holds up this one.
    cx.timer.after(4000, cx => {
      if (this.pendingPins.get(address) !== request) return;
      request.visible = false;
      if (request.accepted) this.pendingPins.delete(address);
      cx.notify();
    });

    // Use the same core label as terminal.pin, with a result we can check.
    // Serialize clicks on one row so a slow pin cannot overwrite a newer unpin.
    if (this.writingPins.has(address)) return;
    this.writingPins.add(address);
    cx.spawn(async cx => {
      try {
        for (let next = this.pendingPins.get(address); next; next = this.pendingPins.get(address)) {
          let accepted = false;
          try {
            const result = await hc(["label", address, `herdr.pinned=${next.pinned ? "1" : ""}`]);
            accepted = result.code === 0;
          } catch {}
          if (this.pendingPins.get(address) !== next) continue;
          if (accepted && next.visible) next.accepted = true;
          else this.pendingPins.delete(address);
          cx.notify();
          break;
        }
      } finally {
        this.writingPins.delete(address);
      }
    });
  }

  track(list, now) {
    let dirty = false;
    for (const a of list) {
      const status = a.status === "done" ? "idle" : a.status;
      const previous = this.changed[a.address];
      if ((previous?.s ?? previous?.status) === status) continue;
      this.changed[a.address] = { s: status, at: now };
      dirty = true;
    }
    if (!dirty) return;
    const addresses = new Set(list.map(a => a.address));
    for (const [address, entry] of Object.entries(this.changed)) {
      if (!addresses.has(address) && now - entry.at > 30 * 86400000) {
        delete this.changed[address];
      }
    }
    if (this.persist) localStorage.setItem("agents.changed", JSON.stringify(this.changed));
  }

  row(t, a, { label, detail }, now, byPriority) {
    const duration = age(now - this.changed[a.address].at);
    const machine = a.address.includes("/") ? a.address.split("/")[0] : null;
    const led = leadIn(a.address);
    const pic = led?.face ? face(led, a.status, 16) : appIcon(a.program, 15, t);
    const full = byPriority || a.pinned;
    const title = full ? a.space_name || label : detail ?? (/^\d+$/.test(label) ? a.program?.name || label : label);
    return h_flex().id(`agent-${a.address}`).h(30).px(8).gap(7).rounded(6).flex_none().items_center()
      .when(a.focused && onSessions(), el => el.bg(veil("14")))
      .hover(s => s.bg(veil("0d"))).cursor_pointer()
      .tooltip([a.space_name, detail, machine].filter(Boolean).join(" · "))
      .on_hover((over, cx) => {
        if (over) this.hovered = a.address;
        else if (this.hovered === a.address) this.hovered = null;
        cx.notify();
      })
      .on_click(() => { showSessions(); run("pane.focus", { pane: a.pane }); })
      .when(Boolean(pic), el => el.child(div().id(`agent-icon-${a.address}`).flex_none().child(pic)))
      .child(h_flex().flex_1().min_w(0).items_center().gap(5)
        .child(div().min_w(0).max_w(full && detail ? 112 : 200).truncate().text_color(a.status === "idle" && !a.focused ? t.muted : t.foreground).child(title))
        .when(full && Boolean(detail), el => el.child(div().flex_1().min_w(0).truncate().text_color(t.dim).child(`· ${detail}`))))
      .when(Boolean(machine), el => el.child(div().text_size(10).text_color(t.dim).child(machine)))
      .when(this.hovered === a.address, el => el.child(
        div().id(`pin-${a.address}`).p(2).rounded(4).flex_none().text_color(t.dim).cursor_pointer()
          .hover(s => s.bg(veil("0d")).text_color(t.foreground))
          .tooltip(a.pinned ? "Unpin" : "Pin to the top")
          .on_click((_e, cx) => {
            cx.stop_propagation();
            this.togglePin(a, cx);
          })
          .child(svg(`mods/workspace-chrome/${a.pinned ? "pin-off" : "pin"}.svg`).size(13))))
      .when(this.hovered !== a.address, el => el.child(div().flex_none().font_family("DM Mono").text_size(11).text_color(t.dim).child(duration)))
      .child(mark(t, a.status, byPriority && !a.pinned));
  }

  // An agent of another app: its title, and which app. A bot's chats hang
  // below it, open until folded.
  outsideRows(t, o, now, byPriority, lines = [], bot = o.bot) {
    const kids = o.kids ?? [], deep = lines.length > 0;
    const busy = kids.some(k => k.state === "working" || k.state === "blocked");
    const open = this.outsideOpen.get(o.id) ?? (!deep || busy);
    const toggle = (_e, cx) => { cx.stop_propagation(); this.outsideOpen.set(o.id, !open); cx.notify(); };
    const row = h_flex().id(`outside-${o.id}`).h(deep ? 26 : 30).pl(deep ? 12 : 8).pr(8).gap(deep ? 6 : 7).rounded(6).flex_none().items_center()
      .hover(s => s.bg(veil("0d"))).cursor_pointer()
      .tooltip([o.title, o.argv ? `${o.app}. Click to resume it here` : `Click to open ${o.app}`].filter(Boolean).join(" · "))
      .on_click(() => openOutside({ ...o, bot }))
      .children(lines.map(line => div().relative().w(9).h_full().flex_none()
        .when(line === "│" || line === "├", el => el.child(div().absolute().left(0).top(0).bottom(0).w(1).bg(t.input)))
        .when(line === "└" || line === "├", el => el.child(div().absolute().left(0).top(0).w(9).h(13).border_b(1).border_color(t.input)
          .when(line === "└", x => x.border_l(1).rounded_bl(5))))))
      .child(appIcon(o.program, deep ? 13 : 15, t) ?? svg("mods/workspace-chrome/terminal.svg").size(deep ? 13 : 15).flex_none().text_color(t.dim))
      .child(div().flex_1().min_w(0).truncate().when(deep, el => el.text_size(12.5)).text_color(deep || o.state === "idle" ? t.muted : t.foreground).child(o.title))
      .when(kids.length > 0, el => el.child(h_flex().id(`outside-fold-${o.id}`).h(18).px(3).gap(2).rounded(4).flex_none().items_center().cursor_pointer()
        .text_size(11.5).text_color(t.dim).hover(s => s.bg(veil("14")).text_color(t.foreground)).tooltip(open ? "Hide what is below" : "Show what is below").on_click(toggle)
        .child(svg(`mods/workspace-chrome/chevron-${open ? "down" : "right"}.svg`).size(11)).child(String(kids.length))))
      .when(byPriority && !deep, el => el.child(div().flex_none().text_size(11.5).text_color(t.dim).child(o.app)))
      .child(div().flex_none().font_family("DM Mono").text_size(11).text_color(t.dim).child(age(now - o.updated)))
      .child(mark(t, o.state, byPriority));
    if (!open) return [row];
    const above = lines.map(line => line === "└" || !line ? "" : "│");
    return [row, ...kids.flatMap((k, i) => this.outsideRows(t, k, now, byPriority, [...above, i === kids.length - 1 ? "└" : "├"], bot))];
  }

  rows(t, rail) {
    const all = terminals();
    if (this.persist) this.restorePins(all);
    const list = agents().map(agent => {
      const request = this.pendingPins.get(agent.address);
      if (!request?.visible) return agent;
      if (request.accepted && agent.pinned === request.pinned) {
        this.pendingPins.delete(agent.address);
        return agent;
      }
      return { ...agent, pinned: request.pinned };
    });
    const listed = new Map(list.map(a => [a.address, a.status]));
    const families = new Map();
    for (const k of all) {
      if (!k.parent || k.state !== "live") continue;
      if (!families.has(k.parent)) families.set(k.parent, []);
      families.get(k.parent).push(k);
    }
    const tree = (parent, lead = []) => {
      const members = families.get(parent) ?? [];
      return members.flatMap((k, i) => {
        const last = i === members.length - 1;
        const status = listed.get(k.address) ?? (k.status === "error" ? "blocked" : k.status === "done" ? "idle" : k.status);
        return [{ terminal: k, status, lines: [...lead, last ? "└" : "├"] }, ...tree(k.address, [...lead, last ? "" : "│"])];
      });
    };
    const helpers = new Map(list.map(a => [a.address, tree(a.address)]));
    const nested = new Set([...helpers.values()].flatMap(ks => ks.map(k => k.terminal.address)));
    const status = a => [a.status, ...helpers.get(a.address).map(k => k.status === "done" ? "idle" : k.status)]
      .reduce((top, next) => urgency(next) > urgency(top) ? next : top, null);
    const now = Date.now();
    this.track(list, now);
    const top = list.filter(a => a.pinned || !nested.has(a.address)).map(a => ({ agent: a, state: status(a) }));
    const byPriority = !groupedBySpace();
    if (byPriority) top.sort((a, b) => urgency(b.state) - urgency(a.state)
      || this.changed[b.agent.address].at - this.changed[a.agent.address].at
      || b.agent.seq - a.agent.seq);
    const pinned = top.filter(item => item.agent.pinned);
    const rest = top.filter(item => !item.agent.pinned);

    const ordered = [...pinned, ...rest];
    setAgentOrder(ordered.map(({ agent }) => agent.address));
    const active = item => item.state === "blocked" || item.state === "working";
    const activeOrdered = ordered.filter(active);
    const seen = onSessions() ? focused()?.agent : null;
    const peek = k => { showSessions(); run(listed.has(k.address) ? "pane.focus" : "terminal.peek", { terminal: k.address }); };
    if (rail) return activeOrdered.flatMap(({ agent: a }, i) => [
      railRow(t, `agent-${a.address}`, appIcon(a.program, RAIL_ICON, t) ?? div().text_size(16).child(String(i + 1)), { on: a.focused && onSessions(), badge: mark(t, status(a) ?? a.status, true) })
        .tooltip(`${a.space_name} · ${a.tab_name}`).on_click(() => { showSessions(); run("pane.focus", { pane: a.pane }); }),
    ]);

    const titles = labelsFor(activeOrdered.map(({ agent }) => agent));
    const shown = seen;
    const activePinned = pinned.filter(active);
    const activeRest = rest.filter(active);
    const groups = activePinned.length ? [{ id: "pinned", label: "Pinned", members: activePinned }] : [];
    for (const item of activeRest) {
      const { agent, state } = item;
      const section = state ?? "working";
      const id = byPriority ? `status-${section}` : `space-${agent.space}`;
      if (groups.at(-1)?.id === id) groups.at(-1).members.push(item);
      else groups.push({ id, label: byPriority ? sections[section] : agent.space_name, members: [item], state: byPriority ? section : null });
    }
    if (byPriority) groups.sort((a, b) => (b.id === "pinned") - (a.id === "pinned") || urgency(b.state) - urgency(a.state));
    return groups.flatMap(({ id, label, members, state, outside = [] }) => {
      const idle = state === "idle";
      const open = idle ? this.idleOpen : !this.folded.has(id);
      const top = members.reduce((top, { agent }) => urgency(agent.status) > urgency(top) ? agent.status : top, null);
      const header = h_flex().id(`agent-section-${id}`).mt(4).h(26).px(8).gap(7).flex_none().items_center().text_size(12.5)
        .text_color(idle ? t.muted : t[state] ?? t.dim).child(byPriority ? tracked(label) : div().truncate().text_size(11).child(label))
        .when(byPriority || !open, el => el.child(div().text_color(t.dim).child(String(members.length + outside.length))))
        .rounded(6).hover(s => s.bg(veil("0d"))).cursor_pointer()
        .on_click((_e, cx) => {
          if (idle) {
            this.idleOpen = !open;
            if (this.persist) localStorage.setItem("idle.open", String(this.idleOpen));
          } else if (open) this.folded.add(id);
          else this.folded.delete(id);
          cx.notify();
        })
        .child(div().flex_1())
        .when(!open && !byPriority && top && top !== "idle", el => el.child(mark(t, top, true)))
        .when(!open || idle, el => el.child(svg(`mods/workspace-chrome/chevron-${open ? "down" : "right"}.svg`).size(13).text_color(t.dim)));
      // Subagents aren't listed: their agent shows the most urgent state among them.
      return [header, ...(open ? members.map(({ agent: a, state }) => this.row(t, { ...a, status: state ?? a.status }, titles.get(a.address), now, byPriority)) : []), ...(open ? outside.flatMap(o => this.outsideRows(t, o, now, byPriority)) : [])];
    });
  }
}
