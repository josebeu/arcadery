// Decisions agents put to the person (`arcadery ask`, mine/ask.go): one file each in mine/asks. The
// bar watches them and shares them as "mine.asks"; the sidebar's card, the shepherd's face,
// its header, its version on the roadmap and the overview all point to the same form. The answer goes to
// the agent's terminal through `arcadery answer`, as if the person had typed it.
import { div } from "gpui-kit";
import { h_flex, v_flex, Input, InputState } from "gpui-base";
import { agents, appHome, checking, closeOverlay, exec, notify, openOverlay, props, setShared, shared, terminals, theme, watchFolder } from "herdr";
import { helper } from "./env.js";
import { led, portrait } from "./leads.js";
import { logo, needing, open, show, span, titleOf } from "./agents.js";
import { GLASS, GLASS_STRONG, LINE, button, display, mono, veil, well } from "./ui.js";

const alive = (address) => terminals().find((x) => x.address === address && x.state === "live") ?? null;

// Who asks, and where the answer goes. A shepherd's session may have moved since.
function asker(ask) {
  const mine = ask.lead ? led().find((x) => x.lead.id === ask.lead) : null;
  const x = (ask.lead === "pan" || ask.lead === "jack") ? alive(terminals().find((x) => (x.name === "pan" || x.name === "jack") && x.state === "live")?.address) : alive(mine?.terminal ?? ask.terminal);
  if (!x) return null;
  if (mine) return { address: x.address, name: mine.lead.name, project: mine.space.name, lead: mine.lead };
  if ((x.name === "pan" || x.name === "jack")) return { address: x.address, name: "Pan", project: "Arcadery", pan: true };
  const agent = agents().find((a) => a.address === x.address);
  return { address: x.address, name: agent ? titleOf(agent) : x.title || "An agent", project: agent?.space_name ?? "", agent };
}

// Open decisions whose asker is still there, the longest waiting first.
export const decisions = () => (shared("mine.asks") ?? []).map((ask) => ({ ...ask, by: asker(ask) })).filter((ask) => ask.by)
  .sort((a, b) => String(a.asked).localeCompare(String(b.asked)));
export const askOf = (address) => decisions().find((ask) => ask.by.address === address) ?? null;
// Agents stopped at a question or a prompt of their own, which only their terminal can take.
export const stuck = () => { const asked = new Set(decisions().map((x) => x.by.address)); return needing().filter((a) => !asked.has(a.address)); };
export const decide = (id) => openOverlay({ mod: "arcadery", kind: "dialog", width: 560, props: { part: "ask", id } });
const goTo = (by) => by.pan ? show("pan-view") : open(by.address);

export const faceOf = (t, by, size = 32) => by.lead ? portrait(by.lead, "blocked")
  : by.agent ? logo(t, by.agent, Math.min(size, 20)) : div().size(8).rounded(4).bg(t.blocked);

// Run by the bar.
export class AskWatch {
  look(cx) {
    if (this.on || checking()) return;
    this.on = true;
    const dir = `${appHome()}/mine/asks`;
    cx.spawn(async (cx) => {
      for (let known = null; ;) {
        const res = await exec(helper(), ["list-asks"]).catch(() => ({ code: 1, stdout: "[]" }));
        let raw = [];
        try { raw = res && !res.code ? JSON.parse((res.stdout || "").trim() || "[]") : []; } catch {}
        const found = (Array.isArray(raw) ? raw : []).filter((x) => x?.id && x.questions?.length);
        if (JSON.stringify(found) !== JSON.stringify(shared("mine.asks") ?? [])) setShared("mine.asks", found);
        for (const ask of known ? found.filter((x) => !known.has(x.id)) : []) {
          const by = asker(ask);
          if (by) notify({ title: `${by.name} needs a decision`, body: ask.questions[0].text, level: "warning" });
        }
        known = new Set(found.map((x) => x.id));
        cx.notify();
        try { await watchFolder(dir); } catch { await cx.sleep(5_000); }
        await cx.sleep(150);
      }
    });
  }
}

// The form for one ask. Picking only marks; nothing is sent before the button.
export class AskForm {
  picks = new Map();  // question -> the options picked
  inputs = new Map(); // question -> the person's own words
  typing = null;      // the question whose field has the keyboard

  toggle(i, n, many, cx) {
    const now = this.picks.get(i) ?? [];
    this.picks.set(i, now.includes(n) ? now.filter((x) => x !== n) : many ? [...now, n].sort() : [n]);
    this.error = "";
    cx.notify();
  }

  write(i, cx) {
    const input = InputState.new({ placeholder: "In your own words, or a note to your choice" });
    input.on("change", (_e, cx) => { this.error = ""; cx.notify(); });
    input.on("focus", () => { this.typing = i; });
    input.on("blur", () => { if (this.typing === i) this.typing = null; });
    this.typing = i;
    this.inputs.set(i, input);
    input.focus();
    cx.notify();
  }

  answers(ask) {
    return ask.questions.map((_q, i) => ({ options: this.picks.get(i) ?? [], text: this.inputs.get(i)?.value().trim() ?? "" }));
  }

  send(ask, done, cx) {
    if (this.sending) return;
    this.sending = true;
    this.error = "";
    cx.notify();
    cx.spawn(async (cx) => {
      const r = await exec(helper(), ["answer", ask.id, ask.by.address, JSON.stringify(this.answers(ask))]).catch((e) => ({ code: 1, stderr: String(e) }));
      this.sending = false;
      if (r.code) this.error = (r.stderr || "The answer didn't get through.").replace(/^arcadery: /, "").trim();
      else {
        setShared("mine.asks", (shared("mine.asks") ?? []).filter((x) => x.id !== ask.id));
        done?.();
      }
      cx.notify();
    });
  }

  option(t, ask, i, q, o, n) {
    const on = (this.picks.get(i) ?? []).includes(n);
    return h_flex().id(`ask-${ask.id}-${i}-${n}`).w_full().px(12).py(9).gap(11).items_start().rounded(9).cursor_pointer()
      .border(1).border_color(on ? t.accent : LINE).bg(on ? t.accent + "1a" : GLASS).hover((x) => x.bg(on ? t.accent + "26" : GLASS_STRONG))
      .accessibility_label(`${o.label}${o.best ? ", recommended" : ""}${on ? ", picked" : ""}`)
      .on_click((_e, cx) => this.toggle(i, n, q.many, cx))
      .child(h_flex().size(16).mt(1).flex_none().items_center().justify_center().rounded(q.many ? 4 : 8).border(1).border_color(on ? t.accent : t.input)
        .when(on, (el) => el.child(div().size(8).rounded(q.many ? 2 : 4).bg(t.accent))))
      .child(v_flex().flex_1().min_w(0).gap(1)
        .child(h_flex().w_full().gap(8).items_center()
          .child(div().min_w(0).text_size(13.5).line_height("18px").font_weight(700).text_color(t.foreground).whitespace_normal().child(o.label))
          .when(Boolean(o.best), (el) => el.child(div().flex_none().px(6).py(1).rounded(4).bg(t.accent + "26").text_size(11).text_color(t.accent).child("Recommended"))))
        .when(Boolean(o.about), (el) => el.child(div().text_size(12.5).line_height("17px").text_color(t.muted).whitespace_normal().child(o.about))));
  }

  render(t, ask, done) { return v_flex().w_full().gap(18).child(this.body(t, ask)).child(this.foot(t, ask, done)); }

  body(t, ask) {
    return v_flex().w_full().flex_none().gap(18)
      .children(ask.questions.map((q, i) => v_flex().w_full().gap(7)
        .child(div().text_size(15).line_height("21px").font_weight(700).text_color(t.foreground).whitespace_normal().child(q.text))
        .when(Boolean(q.why), (el) => el.child(div().pb(2).text_size(12.5).line_height("18px").text_color(t.muted).whitespace_normal().child(q.why)))
        .when(Boolean(q.many), (el) => el.child(div().text_size(12).text_color(t.dim).child("Pick as many as you like")))
        .children(q.options.map((o, n) => this.option(t, ask, i, q, o, n)))
        .child(this.inputs.has(i)
          ? h_flex().w_full().h(34).px(10).items_center().rounded(9).border(1).border_color(t.input).bg(well("80"))
            .child(Input.new(this.inputs.get(i)).flex_1().h_full().text_size(13).text_color(t.foreground))
          : h_flex().child(div().id(`ask-own-${ask.id}-${i}`).px(6).py(3).rounded(5).cursor_pointer().text_size(12.5).text_color(t.dim)
            .hover((x) => x.bg(veil("14")).text_color(t.foreground)).on_click((_e, cx) => this.write(i, cx)).child("Something else, or add a note")))));
  }

  foot(t, ask, done) {
    const left = this.answers(ask).filter((a) => !a.options.length && !a.text).length, ready = !left;
    return v_flex().w_full().flex_none().gap(8)
      .when(Boolean(this.error), (el) => el.child(div().text_size(12.5).text_color(t.blocked).whitespace_normal().child(this.error)))
      .child(h_flex().w_full().gap(8).items_center()
        .child(ready ? button(t, `ask-send-${ask.id}`, this.sending ? "Sending…" : `Answer ${ask.by.name}`, (cx) => this.send(ask, done, cx), { strong: true })
          : h_flex().h(30).items_center().text_size(12.5).text_color(t.dim).child(ask.questions.length > 1 ? `${left} left to answer` : "Pick one to answer"))
        .child(div().flex_1())
        .child(button(t, `ask-chat-${ask.id}`, "Open chat", () => { done?.(); goTo(ask.by); }, { tip: `Read what ${ask.by.name} wrote before` })));
  }
}

const wait = (ask) => span(Date.now() - Date.parse(ask.asked));
export const askHead = (t, ask) => h_flex().w_full().gap(11).items_center()
  .child(faceOf(t, ask.by))
  .child(v_flex().flex_1().min_w(0)
    .child(display(ask.by.name, 14, 700).text_color(t.foreground))
    .child(div().truncate().text_size(12).text_color(t.dim).child([ask.by.project, ask.version].filter(Boolean).join(" · "))))
  .child(mono(wait(ask)).flex_none().text_color(t.dim));

// The popup, from the sidebar's card, the header or the roadmap. After one, the next that waits.
export default class AskDialog {
  init() { this.id = props()?.id; this.form = new AskForm(); }

  render() {
    const t = theme(), all = decisions();
    let ask = all.find((x) => x.id === this.id);
    if (!ask && this.next && all[0]) { ask = all[0]; this.id = ask.id; this.form = new AskForm(); this.next = false; }
    const close = () => closeOverlay(props().overlay);
    if (!ask) {
      return v_flex().p(20).gap(12).bg(t.popover).child(div().text_size(13.5).text_color(t.foreground).child("This one is settled."))
        .child(h_flex().child(button(t, "ask-close", "Close", close)));
    }
    // Who asks and the button stay put; the questions scroll between them. Not overflow_y_scrollbar():
    // it wraps the box, so the height limit never reaches it.
    return v_flex().w_full().bg(t.popover)
      .child(div().w_full().flex_none().px(20).pt(18).pb(14).border_b(1).border_color(LINE).child(askHead(t, ask)))
      .child(v_flex().id(`ask-scroll-${ask.id}`).w_full().max_h(560).min_h(0).overflow_y_scroll().px(20).py(16).child(this.form.body(t, ask)))
      .child(div().w_full().flex_none().px(20).py(14).border_t(1).border_color(LINE).child(this.form.foot(t, ask, () => { if (all.length > 1) this.next = true; else close(); })));
  }
}

// The small sign that points to a decision.
export const askPill = (t, id, ask) => h_flex().id(id).h(22).px(8).gap(6).flex_none().items_center().rounded(5).cursor_pointer()
  .bg(t.blocked + "26").hover((x) => x.bg(t.blocked + "40")).text_size(11.5).text_color(t.blocked)
  .tooltip(ask.questions[0].text).accessibility_label("Needs your decision").on_click((_e, cx) => { cx.stop_propagation(); decide(ask.id); })
  .child(div().size(6).rounded(3).bg(t.blocked)).child("Needs your decision");
