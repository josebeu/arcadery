// The Theme button's popup: Arcadery's three looks with their pictures. Herdr keeps the choice, the
// same one its Settings show. The bottom bar fits the picture and the glass to whatever is chosen.
import { closeOverlay, exec, openOverlay, props, run, settings } from "herdr";
import { div, image } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { helper, veil } from "./veil.js";

const LOOKS = [
  ["umbra", "Umbra", "Dark, smoke and emerald", false, "umbra"],
  ["cloud9", "Cloud 9", "Anime clouds, emerald and light", true, "cloud9-2"],
  ["dawn", "Dawn", "The sun over misty ridges", true, "dawn-2"],
];

export const chosen = () => { const s = settings() ?? {}; return s.dark ? s.theme_dark : s.theme_light; };
export const pickTheme = () => openOverlay({ mod: "arcadery-sidebar", kind: "popup", width: 300, props: { menu: "themes" } });

export class Themes {
  constructor(cx) {
    this.focus = cx.focus_handle();
    this.focus.focus();
  }

  pick(name, light, cx) {
    cx.spawn(async (cx) => {
      run("app.theme", { name });
      const r = await exec(helper(), ["paint", name, light ? "light" : "dark", "--keep"]).catch((e) => ({ code: 1, stderr: String(e) }));
      if (r.code) { this.error = (r.stderr || "The theme couldn't be changed.").trim(); cx.notify(); return; }
      closeOverlay(props().overlay);
    });
  }

  render(t) {
    const now = chosen();
    return v_flex().id("theme-menu").track_focus(this.focus).w_full().p(8).gap(4).bg(t.popover).text_color(t.foreground)
      .on_key_down((e) => { if (e.key === "escape") closeOverlay(props().overlay); })
      .child(div().px(6).pt(2).pb(4).text_size(12.5).text_color(t.dim).child("Theme"))
      .children(LOOKS.map(([name, title, about, light, picture]) => h_flex().id(`theme-${name}`).w_full().p(6).gap(12).items_center().rounded(8).cursor_pointer()
        .accessibility_label(title).border(1).border_color(name === now ? t.accent : "#00000000")
        .when(name === now, (el) => el.bg(t.accent + "14")).hover((s) => s.bg(veil("14")))
        .on_click((_e, cx) => this.pick(name, light, cx))
        .child(image(`mods/arcadery/themes/${picture}.png`).w(88).h(55).flex_none().rounded(6))
        .child(v_flex().flex_1().min_w(0).gap(2)
          .child(div().text_size(13.5).font_weight(700).child(title))
          .child(div().text_size(12).text_color(t.dim).whitespace_normal().child(about)))))
      .when(Boolean(this.error), (el) => el.child(div().px(6).text_size(12).text_color(t.blocked).whitespace_normal().child(this.error)));
  }
}
