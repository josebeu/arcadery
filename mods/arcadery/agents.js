// Agents as the parts here show them. Everything comes from the app's live data.
import { div, svg, image } from "gpui-kit";
import { agents, terminals, focused, layout, run } from "herdr";

export const STAGES = [["blocked", "Needs you"], ["working", "Working"], ["done", "Done"], ["idle", "Idle"]];

// The longest waiting first.
export const needing = () => agents().filter((a) => a.status === "blocked").sort((a, b) => (a.since ?? 0) - (b.since ?? 0));

// What each agent last said it is doing or asking, by address.
export function reports() {
  return new Map(terminals().map((x) => [x.address, String(x.report?.msg ?? "").replace(/\s+/g, " ").trim()]));
}

export const titleOf = (a) => a.pane_name || a.title || a.program.name;

export function span(ms) {
  const m = Math.floor(Math.max(0, ms) / 60_000);
  return m < 1 ? "now" : m < 60 ? `${m}m` : m < 1440 ? `${Math.floor(m / 60)}h` : `${Math.floor(m / 1440)}d`;
}

export function node(id, at = layout()) {
  if (!at || at.id === id) return at ?? null;
  for (const child of at.children ?? []) {
    const hit = node(id, child);
    if (hit) return hit;
  }
  return null;
}

// What the middle of the window shows: "main" (the tab), "overview" or "pan-view".
export const shownView = () => node("stage")?.active ?? "main";
export const overviewShown = () => shownView() === "overview";

// The pane that last had the keyboard, to give it back (the bar keeps it).
export const last = { pane: null };

export function show(view) {
  run("layout.select", { stack: "stage", child: view });
  if (view === "main" && last.pane) run("pane.focus", { pane: last.pane });
}

// Whether the overview has settled in since it was opened. A hidden part isn't drawn, so
// it can't see itself go: the bar, always drawn, clears this.
export const visit = { settled: false };

export const showOverview = (on) => show(on ? "overview" : "main");

// The middle's roadmap views: which was just shown, to take the keyboard once, and when one was asked
// for along with another session.
export const roadmaps = { shown: null, asked: 0 };

// A session is opened on its chat.
export function open(address) {
  if (node("lead-body")?.active === "lead-diagram") run("layout.select", { stack: "lead-body", child: "lead-chat" });
  if (shownView() !== "main") run("layout.select", { stack: "stage", child: "main" });
  run("agent.focus", { terminal: address });
}

export function mark(t, status, size = 8) {
  if (status === "working") return svg("mods/arcadery/ring.svg").size(size + 3).flex_none().text_color(t.working).spin(900);
  const dot = div().size(size).flex_none().rounded(size / 2);
  return status === "idle" ? dot.border(1).border_color(t.idle) : dot.bg(t[status] ?? t.idle);
}

export function logo(t, a, size = 14) {
  const { icon, tint } = a.program;
  if (!icon) return div().size(size).flex_none();
  return tint ? svg(icon).size(size).flex_none().text_color(t.foreground) : image(icon).size(size).flex_none();
}

// The agent waiting longest; on it already, the one after. With none, one that finished.
export function next() {
  const here = focused()?.terminal, asking = needing();
  const line = asking.length ? asking : agents().filter((a) => a.status === "done");
  const at = line.findIndex((a) => a.address === here);
  const to = line[(at + 1) % line.length];
  if (to) open(to.address);
}
