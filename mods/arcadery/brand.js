// The top rail: the name, then the Line (line.js) at the right: where each project's version stands. Roadmap,
// Files and Changes are in the right panel's head (panels.js). Sessions belong to the sidebar, never here.
import { div } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { checking, exec, run, setShared, setWindowTitle, settings, shared, theme, window } from "herdr";
import { helper } from "./env.js";
import { Panels } from "./panels.js";
import { node } from "./agents.js";
import { button, display, mono, openUpdateDialog } from "./ui.js";
import { theLine } from "./line.js";

const NAME = "Arcadery";
const VERSION_KEY = "mine.version";
const UPDATE_KEY = "mine.update";
const VERSION_RETRY_MS = 60_000;
const UPDATE_RETRY_MS = 10 * 60_000;
let versionLoading = false;
let versionNextTry = 0;
let updateLoading = false;
let updateNextTry = 0;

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

// Refreshes available release metadata from `arcadery update --check --json` into shared state.
export function refreshUpdateInfo(cx, force = false) {
  if (checking() || updateLoading || !cx) return;
  const now = Date.now();
  if (!force && now < updateNextTry) return;
  updateLoading = true;
  updateNextTry = now + UPDATE_RETRY_MS;
  try {
    cx.spawn(async (cx) => {
      try {
        const r = await exec(helper(), ["update", "--check", "--json"]).catch(() => null);
        if (r && !r.code && r.stdout) {
          try {
            const info = JSON.parse(r.stdout);
            if (info && typeof info === "object") {
              setShared(UPDATE_KEY, info);
              cx.notify();
            }
          } catch {}
        }
      } finally {
        updateLoading = false;
      }
    });
  } catch {
    updateLoading = false;
  }
}

export default class Brand {
  init(cx) {
    this.panels = new Panels();
    if (!checking()) {
      setWindowTitle(NAME);
      refreshBuildVersion(cx, true);
      refreshUpdateInfo(cx, true);
      cx.timer.every(VERSION_RETRY_MS, (cx) => { if (window()?.visible) refreshBuildVersion(cx, true); });
      cx.timer.every(UPDATE_RETRY_MS, (cx) => { if (window()?.visible) refreshUpdateInfo(cx, true); });
    }
  }

  render(cx) {
    if (!checking()) this.panels.follow(cx);
    const t = theme(), w = window();
    const ver = buildVersion(cx);
    const upd = shared(UPDATE_KEY);
    const hasUpdate = Boolean(upd?.updateAvailable && upd?.latest);
    // macOS puts its window buttons over this corner, except in full screen.
    const lights = w?.platform === "macos" && !w.fullscreen ? 78 / (settings()?.zoom ?? 1) : 0;
    return h_flex().size_full().pl(lights || 16).gap(10).items_center().accessibility_label(NAME)
      .child(v_flex().flex_none().justify_center().gap(1)
        .child(h_flex().flex_none().items_baseline()
          .child(display(NAME, 30, 800).line_height("28px").text_color(t.foreground)).child(display(".", 30, 800).line_height("28px").text_color(t.accent)))
        .child(h_flex().flex_none().items_center().gap(6)
          .child(h_flex().id("brand-version").flex_none().items_center().px(4).py(1).rounded(4).cursor_pointer()
            .hover((x) => x.bg(t.accent + "1f"))
            .tooltip("Check for updates or rollback")
            .on_click((_e, cx) => { cx.stop_propagation(); openUpdateDialog({ current: ver, ...(upd && typeof upd === "object" ? upd : {}) }); })
            .child(mono(ver, 10.5).line_height("12px").text_color(t.dim)))
          .when(hasUpdate, (el) => el.child(h_flex().id("brand-update").flex_none().items_center().px(6).py(1).rounded(4).cursor_pointer()
            .bg(t.accent + "22").border(1).border_color(t.accent)
            .hover((x) => x.bg(t.accent + "33"))
            .accessibility_label(`Update ${upd.latest}`)
            .tooltip(`Update Arcadery to ${upd.latest}`)
            .on_click((_e, cx) => { cx.stop_propagation(); openUpdateDialog({ current: ver, ...upd }); })
            .child(mono(`Update ${upd.latest}`, 10).line_height("12px").text_color(t.accent))))))
      .when(Boolean(node("sidebar")?.hidden), (el) => el.child(button(t, "show-sidebar", "Show sidebar", () => run("layout.show", { id: "sidebar" }))))
      .child(div().flex_1())
      .child(theLine(t));
  }
}
