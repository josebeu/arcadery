// Pan: one agent session that is always there, near the foot of the sidebar. He is
// a terminal named "pan" (accepting legacy "jack" during upgrade), in no space, so he isn't in the agents list; the
// layout's "pan-view" block shows him by that name. The helper starts him
// and keeps him going (mine/pan.go); the bar, always drawn, watches with Watch.
import { div, image } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { appHome, checking, exec, focused, run, setShared, shared, terminals, theme } from "herdr";
import { helper } from "./env.js";
import { mark, node, reports, shownView, show } from "./agents.js";
import { viewSwitch } from "./panels.js";
import { sendOnce } from "./send.js";
import { modeLabel, wayName } from "./stage.js";
import { crew, crewRow, panVersion, stepOf, versionRow } from "./crew.js";
import { GLASS, GLASS_STRONG, LINE, button, display, openSetupWizardDialog, veil } from "./ui.js";

const VIEW = "pan-view", TERMINAL = "pan-terminal", DOWN = "mine.panDown";

export const findPan = () => terminals().find((x) => (x.name === "pan" || x.name === "jack") && x.state === "live") ?? null;

export function togglePan() {
  if (shared(DOWN)) setShared(DOWN, null); // asked for again: the watch tries again
  if (node(VIEW)) show(shownView() === VIEW ? "main" : VIEW);
}

export class Watch {
  // On each redraw of the bar.
  look(cx) {
    const pan = findPan();
    if (!pan && !this.starting && !shared(DOWN)) this.start(cx);
    if (pan && node("stage") && !node(TERMINAL) && !this.mending) this.mend(cx);
    this.focus(cx, pan);
  }

  // The app takes a terminal's block out of the layout when the terminal ends, sometimes
  // after the next one is already there: put it back, and look again until it stays.
  mend(cx) {
    this.mending = true;
    cx.spawn(async (cx) => {
      try {
        for (let i = 0; i < 10; i++) {
          await cx.sleep(i ? 1_000 : 400);
          if (!findPan() || node(TERMINAL)) break;
          await exec(helper(), ["pan-view"]).catch(() => null);
        }
      } finally { this.mending = false; }
      this.given = null; // the keyboard goes to the new one
      cx.notify();
    });
  }

  // His terminal restarts Claude Code by itself; this is for when there is no terminal.
  start(cx) {
    this.starting = true;
    cx.spawn(async (cx) => {
      await cx.sleep(500);
      const r = await exec(helper(), ["pan"]).catch((e) => ({ code: 1, stderr: String(e) }));
      for (let i = 0; !r.code && i < 40 && !findPan(); i++) await cx.sleep(250);
      this.starting = false;
      if (findPan()) cx.notify();
      else setShared(DOWN, r.stderr.trim() || "He ended as soon as he started.");
    });
  }

  // The keyboard goes to him when he comes into view; once it goes elsewhere, so does the view.
  focus(cx, pan) {
    if (shownView() !== VIEW) { this.given = null; this.had = false; return; }
    // His roadmap hides his terminal: back in the chat the keyboard is given to him anew. Without
    // this, wherever it went meanwhile looked like the person leaving, and the view left too.
    if (node("pan-body")?.active && node("pan-body")?.active !== TERMINAL) { this.given = null; this.had = false; return; }
    if (!pan || !node(TERMINAL)) return;
    const at = focused()?.terminal;
    if (at === pan.name || at === pan.address) this.had = true;
    else if (this.had && at && this.given === pan.address) { this.had = false; cx.spawn(async () => run("layout.select", { stack: "stage", child: "main" })); return; }
    if (this.given !== pan.address) {
      this.given = pan.address;
      this.had = false;
      cx.spawn(async (cx) => { await cx.sleep(50); run("pane.focus", { terminal: pan.name }); });
    }
  }
}

// His face shows how he is: idle, working, waiting for you, or off.
const FACES = { working: "working", blocked: "blocked", off: "off" };
const face = (mood, size) => image(`mods/arcadery/pan/${FACES[mood] ?? "idle"}.svg`).size(size).flex_none();

// How he is, and the line that says so.
function now() {
  const pan = findPan(), down = shared(DOWN);
  if (!pan) return { mood: "off", says: down ? "Stopped. Click to start him" : "Waking up", down };
  const mood = pan.status ?? "idle", report = reports().get(pan.address);
  if ((shared("mine.asks") ?? []).some((x) => x.lead === "pan" || x.lead === "jack" || x.terminal === pan.address)) return { mood: "blocked", says: "Needs your decision" };
  if (mood === "blocked") return { mood, says: report || "Needs you" };
  if (mood === "working") return { mood, says: report || "Working" };
  const going = panVersion();
  if (going) { // a version of his is under way: he waits on its step, he isn't done
    const busy = crew().some((x) => stepOf(x, going.version) && (x.agent?.status ?? x.tab.status) === "working");
    const way = wayName(going) || modeLabel("barrage");
    return { mood: "idle", says: busy ? `Waiting for the ${way}: ${going.at} ${going.version}` : `${way} at ${going.at} ${going.version}, nobody at work` };
  }
  return { mood, says: mood === "done" ? report || "Done. Have a look" : "Ready when you are" };
}

// His card, near the foot of the sidebar: glass like every panel, his face the only color.
export default class Pan {
  init() {}

  render() {
    const t = theme(), { mood, says, down } = now(), on = shownView() === VIEW;
    const narrow = (node("sidebar")?.size?.px ?? 268) < 160;
    const dot = mood === "working" || mood === "blocked" || mood === "done" ? mark(t, mood, 7) : null;
    // His sessions; those on a step of the version under way give way to its row.
    const going = narrow ? null : panVersion(), all = narrow ? [] : crew();
    const own = going ? all.filter((x) => !stepOf(x, going.version)) : all;
    const busy = going && (going.way === "solo" && mood === "working" // in Solo he does the steps himself
      || all.some((x) => stepOf(x, going.version) && (x.agent?.status ?? x.tab.status) === "working"));
    return v_flex().size_full().px(narrow ? 6 : 8).py(7).border_t(1).border_color(LINE)
      .child(h_flex().id("pan").relative().w_full().flex_1().min_h(0).px(narrow ? 0 : 9).gap(11).items_center().rounded(10).cursor_pointer().overflow_hidden()
        .when(narrow, (el) => el.justify_center())
        .border(1).border_color(on ? t.accent : LINE).bg(on ? GLASS_STRONG : GLASS).hover((x) => x.bg(GLASS_STRONG))
        .tooltip(["Pan runs Arcadery and directs the other agents", says, down].filter(Boolean).join("\n"))
        .accessibility_label(`Pan. ${says}`).on_click(() => togglePan())
        .child(face(mood, 40))
        .when(!narrow, (el) => el
          .child(v_flex().flex_1().min_w(0)
            .child(display("Pan", 14).text_color(t.foreground))
            .child(div().w_full().truncate().text_size(12.5).text_color(mood === "blocked" ? t.blocked : t.dim).child(says)))
          .when(Boolean(dot), (x) => x.child(dot)))
        .when(narrow && Boolean(dot), (el) => el.child(div().absolute().top(4).right(4).child(dot))))
      .children(own.map((x, i) => crewRow(t, x, !going && i === own.length - 1)))
      .when(Boolean(going), (el) => el.child(versionRow(t, going, busy, true)));
  }
}

// Asked of Pan himself, as only he can write his handover; the helper refuses while it is old.
const freshPrompt = () => `Fresh start, from my button: rewrite HANDOFF.md for the next Pan (where things stand, what runs, what waits for me, what is next; include unfinished work and where it is), then run "${helper()}" pan-restart --update --fresh. It updates Claude Code and starts a new conversation that reads it.`;
const restart = (...flags) => exec(helper(), ["pan-restart", ...flags]).catch(() => null);
function freshStart() {
  const pan = findPan();
  if (pan?.program?.key === "claude") return sendOnce(pan.address, freshPrompt());
  return restart("--update"); // the others keep one conversation
}

// The strip over his session (the harness switcher + usage now lives in the top rail).
export class PanHead {
  init() {}

  render() {
    const t = theme(), { mood, says } = now();
    return h_flex().size_full().pl(14).pr(12).gap(11).items_center().border_b(1).border_color(LINE)
      .child(face(mood, 40))
      .child(v_flex().flex_1().min_w(0)
        .child(display("Pan", 14).text_color(t.foreground))
        .child(div().w_full().truncate().text_size(12.5).text_color(mood === "blocked" ? t.blocked : t.dim).child(says)))
      .child(button(t, "pan-setup-wizard", "Setup Wizard", () => openSetupWizardDialog({ folder: `${appHome()}/mine/pan`, project: "Arcadery" }),
        { tip: "Onboard a new project shepherd or run Recommended Auto-map my skills" }))
      .child(button(t, "pan-update", "Update and restart", () => freshStart(),
        { tip: "Pan writes a handover, Claude Code is updated, and a new Pan starts from the handover. Waits for what Pan is doing now" }))
      .child(button(t, "pan-restart", "Restart only", () => restart(),
        { tip: "At once, on the same conversation, with the newest rules and helper" }))
      .child(viewSwitch(t, "pan-mode", { stack: "pan-body", chat: TERMINAL, roadmap: "pan-diagram" }));
  }
}
