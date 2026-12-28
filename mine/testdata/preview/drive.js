// Only in a preview's copy of Arcadery (mine/preview.go), never in the app itself: does what a click on
// the named button does, one line of the file "drive" at a time, and says through a file when it has.
import { appHome, closeOverlay, exec, readTextFile, shared } from "herdr";
import { decide } from "./asks.js";
import { helper } from "./env.js";

const say = (file, text) => exec(helper(), ["_preview-ready", `${appHome()}/${file}`, text]).catch(() => null);

export function drive(part, name, cx) {
  cx.spawn(async (cx) => {
    if (name === "overview") {
      // Overview has no this.map; wait until setup-status check finishes (or brief settle).
      for (let i = 0; i < 20 && !part.setupChecked; i++) await cx.sleep(150);
    } else {
      while (!part.map) await cx.sleep(200);
    }
    await say(`ready-${name}`, "yes");
    for (let last = ""; ;) {
      const text = ((await readTextFile(`${appHome()}/drive`).catch(() => null)) ?? "").trim();
      if (text && text !== last) {
        last = text;
        const [n, who, what, arg] = text.split(" ");
        if (who === name) {
          let wrong = "";
          try { asClicked(cx, (cx) => act(part, name, what, arg, cx)); cx.notify(); } catch (e) { wrong = String(e?.message ?? e); }
          await say(`did-${n}`, wrong || "yes");
        }
      }
      await cx.sleep(150);
    }
  });
}

// A click's context ends with its handler: whatever keeps it for later must fail here too, as it does in the app.
function asClicked(cx, handler) {
  let over = false;
  const click = new Proxy({}, {
    get(_, name) {
      if (over) throw new Error(`the click's context is used after the click: cx.${String(name)}`);
      const x = cx[name];
      return typeof x === "function" ? x.bind(cx) : x;
    },
  });
  try { handler(click); } finally { over = true; }
}

// Each is the button's own handler. Whether the button is offered, and can be pressed, is for the picture to show: it isn't checked here.
function act(part, name, what, arg, cx) {
  if (what === "closeDialog") {
    const id = shared("mine.dialogId");
    if (id) closeOverlay(id);
    return;
  }
  if (what === "decide") {
    if (!arg) throw new Error("decide needs an ask id");
    decide(arg);
    return;
  }
  if (what === "wizard") {
    if (typeof part.openWizard !== "function") throw new Error(`${name} has no openWizard()`);
    part.openWizard(cx);
    return;
  }
  if (what === "automap") {
    if (typeof part.openAutomap !== "function") throw new Error(`${name} has no openAutomap()`);
    part.openAutomap(cx);
    return;
  }
  if (what === "modes") {
    if (typeof part.openModes !== "function") throw new Error(`${name} has no openModes()`);
    part.openModes(cx);
    return;
  }
  if (what === "step") {
    if (typeof part.openStep !== "function") throw new Error(`${name} has no openStep()`);
    part.openStep(arg || "review", cx);
    return;
  }
  if (what === "confirm") {
    if (typeof part.openStepConfirm !== "function") throw new Error(`${name} has no openStepConfirm()`);
    part.openStepConfirm(arg || "review", cx);
    return;
  }
  if (what === "risk") {
    if (typeof part.openRisk !== "function") throw new Error(`${name} has no openRisk()`);
    part.openRisk(arg || "", cx);
    return;
  }
  if (name === "overview") throw new Error(`overview does not support action ${what}`);

  const box = part.starting, runner = part.runner;
  part.picked?.set(part.folder, box?.version ?? arg ?? part.picked.get(part.folder)); // Delivery shows one version
  if (what === "ask") { part.ask(arg, cx); return; }
  if (what === "pick") {
    if (!box.version) throw new Error("the start box isn't open");
    box.pick(arg, (way, v, cx) => part.launch(way, v, cx), cx);
    return;
  }
  if (what === "cancel") { box.cancel(cx); return; }
  if (what === "plan") { part.plan(arg, cx); return; }
  if (what === "continue") { runner.start(part.folder, arg, cx); return; }
  if (what === "dismiss") { runner.dismiss(part.folder, arg, cx); return; }
  // The first press asks, the second does it.
  if (what === "stop") { if (runner.stopping === arg) runner.stop(part.folder, arg, cx); else runner.stopping = arg; return; }
  throw new Error(`there is no action ${what}`);
}
