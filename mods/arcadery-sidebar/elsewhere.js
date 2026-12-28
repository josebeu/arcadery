// Agents of other apps (Orca, Codex, Antigravity), as the native helper finds them. Read only:
// a click resumes a chat in a terminal here, or opens the app it lives in.
import { checking, exec, knownAgents, run, setShared, shared, spaces, terminals, window } from "herdr";
import { helper, normPath, samePath } from "./veil.js";
import { showSessions } from "./sessions.js";
import { readLeads, replaced } from "./leads.js";

const EVERY = 60_000;

// The ones not already open in a terminal here.
export function elsewhere() {
  const open = terminals().filter((x) => x.state === "live").map((x) => (x.argv ?? []).join(" ")).join("\n");
  return (shared("elsewhere") ?? []).filter((o) => !open.includes(o.id) && !replaced(o));
}

// The bot that leads a project, and the ones that lead none here.
const same = (a, b) => a.localeCompare(b, undefined, { sensitivity: "base" }) === 0;
const leads = (o, space) => Boolean(o.project) && !space.machine && (same(o.project, space.name) || same(o.project, normPath(space.folder).split("/").pop() ?? ""));
export const leaderOf = (space) => elsewhere().find((o) => leads(o, space)) ?? null;
export const unplaced = () => { const all = spaces(); return elsewhere().filter((o) => !all.some((s) => leads(o, s))); };

export function followElsewhere(cx) {
  if (checking()) return;
  readLeads(cx);
  cx.spawn(async (cx) => {
    const programs = new Map((await knownAgents().catch(() => [])).map((p) => [p.key, { name: p.name, icon: p.icon, tint: p.tint }]));
    let before = "";
    for (;;) {
      // Nobody looking: wait, but never before the first reading.
      const seen = !before || window()?.visible !== false;
      if (seen) {
        try {
          const { code, stdout } = await exec(helper(), ["elsewhere"]);
          if (code === 0 && stdout !== before) {
            before = stdout;
            const drawn = (o) => ({ ...o, program: programs.get(o.agent) ?? null, kids: (o.kids ?? []).map(drawn) });
            setShared("elsewhere", JSON.parse(stdout).map(drawn));
          }
        } catch {}
      }
      await cx.sleep(seen ? EVERY : 5_000);
    }
  });
}

export function openOutside(o) {
  if (o.argv) {
    showSessions();
    const project = spaces().find((s) => !s.machine && s.folder && samePath(s.folder, o.folder));
    return run("tab.new", { argv: o.argv, name: o.title, ...(o.folder ? { folder: o.folder } : {}), ...(project ? { space: project.id } : {}) });
  }
  if (o.bot) return exec("orca", ["bot", "chats", "open", o.id, "--focus", "--bot", o.bot]).catch(() => null).then(() => exec(helper(), ["open", "--app", "Orca"])).catch(() => null);
  const app = () => exec(helper(), ["open", "--app", o.app]).catch(() => null);
  return o.worktree ? exec("orca", ["worktree", "activate", "--worktree", o.worktree]).catch(() => null).then(app) : app();
}
