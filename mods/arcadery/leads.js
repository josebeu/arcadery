// Keeps the shepherds there, as Pan is: each one whose project is open has a session
// running `mine lead <id>`. That restarts Claude Code by itself; this is for when the session
// is gone. mods/arcadery-sidebar/leads.js reads who they are and shares them as "leads".
import { image } from "gpui-kit";
import { appHome, focused, panes, run, shared, spaces, terminals } from "herdr";
import { helper, samePath } from "./env.js";

// `terminal` in lead.json: a session begun before the shepherd had a name. It counts as theirs until it ends; then
// their own takes over, on the conversation in their .session.
const runs = (x, lead) => x.state === "live" && ((x.argv ?? []).slice(-2).join(" ") === `lead ${lead.id}` || x.address === lead.terminal);
const placeOf = (lead) => spaces().find((s) => !s.machine && samePath(s.folder, lead.folder));
const missing = () => (shared("leads") ?? []).map((lead) => ({ lead, space: placeOf(lead) }))
  .filter(({ lead, space }) => space && !terminals().some((x) => runs(x, lead)));

// The projects with a shepherd, in the sidebar's order: who leads, and in which terminal.
export const led = () => spaces().flatMap((space) => {
  const lead = (shared("leads") ?? []).find((l) => placeOf(l)?.id === space.id);
  return lead ? [{ lead, space, terminal: terminals().find((x) => runs(x, lead))?.address ?? null }] : [];
});

// The live terminal of a project's shepherd, null when none runs. Pan, Arcadery's own, is in no space.
export function shepherdOf(folder) {
  const live = (find) => terminals().find((x) => x.state === "live" && find(x)) ?? null;
  if (!folder) return null;
  if (samePath(folder, `${appHome()}/mine/pan`)) return live((x) => (x.name === "pan" || x.name === "jack"));
  const entry = led().find((x) => samePath(x.lead?.folder, folder));
  if (entry?.terminal) return live((x) => x.address === entry.terminal);
  const space = spaces().find((s) => !s.machine && samePath(s.folder, folder));
  const tab = (space?.tabs ?? []).find((t) => t.named && (t.name === "Shepherd" || t.name === "Orchestrator"));
  const pane = tab ? panes().find((p) => p.tab === tab.id && p.program?.agent) : null;
  return pane ? live((x) => x.address === pane.terminal) : null;
}

const MOODS = ["working", "blocked", "off"];
export const portrait = (lead, mood) => image(`${lead.face}/${MOODS.includes(mood) ? mood : "idle"}-large.svg`).size(32).flex_none();

// Whether the keyboard is in a shepherd's session: closing leaves that one alone.
export function inLead() {
  const x = terminals().find((x) => x.address === focused()?.terminal);
  return Boolean(x) && (shared("leads") ?? []).some((lead) => runs(x, lead));
}

export class LeadWatch {
  tries = new Map(); // id -> when it was last started

  // On each redraw of the bar.
  look(cx) {
    if (this.busy || !missing().length) return;
    this.busy = true;
    cx.spawn(async (cx) => {
      try {
        await cx.sleep(3_000); // the app may still be loading its sessions
        for (const { lead, space } of missing()) {
          if (Date.now() - (this.tries.get(lead.id) ?? 0) < 60_000) continue;
          this.tries.set(lead.id, Date.now());
          // After a reboot its session is an empty shell of the same name: replace that.
          const left = (space.tabs ?? []).filter((tab) => tab.named && tab.name === lead.name && !tab.status);
          run("tab.new", { space: space.id, folder: lead.folder, name: lead.name, focus: false, argv: [helper(), "lead", lead.id] });
          for (let i = 0; i < 40 && !terminals().some((x) => runs(x, lead)); i++) await cx.sleep(250);
          if (terminals().some((x) => runs(x, lead))) for (const tab of left) run("tab.close", { id: tab.id });
        }
        if (missing().length) await cx.sleep(60_000);
      } finally { this.busy = false; }
      cx.notify();
    });
  }
}
