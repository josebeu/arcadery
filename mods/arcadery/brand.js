// The top rail: the name, then the Line (line.js) at the right: where each project's version stands. Roadmap,
// Files and Changes are in the right panel's head (panels.js). Sessions belong to the sidebar, never here.
import { div } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { checking, exec, run, setShared, setWindowTitle, settings, shared, theme, window } from "herdr";
import { helper } from "./env.js";
import { Panels } from "./panels.js";
import { node } from "./agents.js";
import { button, display, mono } from "./ui.js";
import { theLine } from "./line.js";

const NAME = "Arcadery";
const VERSION_KEY = "mine.version";
const VERSION_RETRY_MS = 60_000;
let versionLoading = false;
let versionNextTry = 0;

// Refreshes the compiled build version from `arcadery version` into shared state when changed.
export function refreshBuildVersion(cx, force = false) {
  if (checking() || versionLoading || !cx) return;
  const now = Date.now();
  if (!force && now < versionNextTry) return;
  versionLoading = true;
  versionNextTry = now + VERSION_RETRY_MS;
  try {
    cx.spawn(async (cx) => {
      try {
        const r = await exec(helper(), ["version"]).catch(() => null);
        const ver = r && !r.code ? (r.stdout || "").trim() : "";
        if (ver && ver !== shared(VERSION_KEY)) {
          setShared(VERSION_KEY, ver);
          cx.notify();
        }
      } finally {
        versionLoading = false;
      }
    });
  } catch {
    versionLoading = false;
  }
}

// Reads the compiled build version from shared state, triggering an initial fetch if unset.
export function buildVersion(cx) {
  const cached = shared(VERSION_KEY);
  if (typeof cached === "string" && cached.length > 0) return cached;
  refreshBuildVersion(cx, false);
  return "dev";
}

export default class Brand {
  init(cx) {
    this.panels = new Panels();
    if (!checking()) {
      setWindowTitle(NAME);
      refreshBuildVersion(cx, true);
      cx.timer.every(VERSION_RETRY_MS, (cx) => { if (window()?.visible) refreshBuildVersion(cx, true); });
    }
  }

  render(cx) {
    if (!checking()) this.panels.follow(cx);
    const t = theme(), w = window();
    const ver = buildVersion(cx);
    // macOS puts its window buttons over this corner, except in full screen.
    const lights = w?.platform === "macos" && !w.fullscreen ? 78 / (settings()?.zoom ?? 1) : 0;
    return h_flex().size_full().pl(lights || 16).gap(10).items_center().accessibility_label(NAME)
      .child(v_flex().flex_none().justify_center().gap(1)
        .child(h_flex().flex_none().items_baseline()
          .child(display(NAME, 30, 800).line_height("28px").text_color(t.foreground)).child(display(".", 30, 800).line_height("28px").text_color(t.accent)))
        .child(mono(ver, 10.5).pl(1).line_height("12px").text_color(t.dim)))
      .when(Boolean(node("sidebar")?.hidden), (el) => el.child(button(t, "show-sidebar", "Show sidebar", () => run("layout.show", { id: "sidebar" }))))
      .child(div().flex_1())
      .child(theLine(t));
  }
}
