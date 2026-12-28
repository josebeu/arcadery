// The sidebar's cards. First the decisions agents put to you: a click opens the options. Then the
// agents stopped at a question or prompt in their own terminal: a click goes there.
import { div } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { theme, window } from "herdr";
import { GLASS, GLASS_STRONG, LINE, mono } from "./ui.js";
import { logo, open, reports, span, titleOf } from "./agents.js";
import { decide, decisions, faceOf, stuck } from "./asks.js";

const CARD = 74, GAP = 6, PAD = 8, MORE = 22, MOST = 3;

// The block's height for n agents (the bar sets it).
export function heightFor(n) {
  if (!n) return 0;
  const cards = Math.min(n, MOST);
  return PAD * 2 + cards * CARD + (cards - 1) * GAP + (n > MOST ? MORE : 0);
}

export default class Waiting {
  init(cx) {
    cx.timer.every(60_000, (cx) => { if (window()?.visible && (decisions().length || stuck().length)) cx.notify(); });
  }

  render() {
    const t = theme(), asks = decisions(), asking = stuck(), says = reports(), all = asks.length + asking.length;
    const choices = (ask) => ask.questions.length > 1 ? `${ask.questions.length} questions` : `${ask.questions[0].options.length} options`;
    return v_flex().size_full().px(8).py(PAD).gap(GAP).overflow_hidden()
      .children(asks.slice(0, MOST).map((ask) => h_flex().id(`decide-${ask.id}`).h(CARD).flex_none().px(10).py(8).gap(10).items_start()
        .rounded(10).border(1).border_color(t.blocked + "80").bg(t.blocked + "14").cursor_pointer().hover((x) => x.bg(t.blocked + "26"))
        .accessibility_label(`${ask.by.name} needs a decision. ${ask.questions[0].text}`).on_click(() => decide(ask.id))
        .child(faceOf(t, ask.by))
        .child(v_flex().flex_1().min_w(0).gap(3)
          .child(h_flex().w_full().gap(6).items_center().text_size(13)
            .child(div().flex_1().min_w(0).truncate().font_medium().text_color(t.foreground).child(`${ask.by.name} asks`))
            .child(mono(choices(ask)).flex_none().text_color(t.blocked)))
          .child(div().h(33).overflow_hidden().whitespace_normal().text_size(12).line_height("16px").text_color(t.muted).child(ask.questions[0].text)))))
      .children(asking.slice(0, Math.max(0, MOST - asks.length)).map((a) => v_flex().id(`ask-${a.address}`).h(CARD).flex_none().px(10).py(8).gap(3)
        .rounded(10).border(1).border_color(LINE).bg(GLASS).cursor_pointer().hover((x) => x.bg(GLASS_STRONG))
        .on_click(() => open(a.address))
        .child(h_flex().gap(6).items_center().text_size(13)
          .child(div().size(5).flex_none().rounded(3).bg(t.blocked))
          .child(logo(t, a, 13))
          .child(div().flex_1().min_w(0).truncate().font_medium().text_color(t.foreground).child(titleOf(a)))
          .when(Boolean(a.since), (el) => el.child(mono(span(Date.now() - a.since)).flex_none().text_color(t.dim))))
        .child(div().h(33).overflow_hidden().whitespace_normal().text_size(12).line_height("16px").text_color(t.muted)
          .child(says.get(a.address) || "Waiting for your answer"))))
      .when(all > MOST, (el) => el.child(mono(`${all - MOST} more waiting`).h(MORE - GAP).px(10).text_color(t.dim)));
  }
}
