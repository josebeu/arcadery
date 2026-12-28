// Takes the planning mark off a version (`arcadery roadmap planning`) when its shepherd left the work without
// finishing it: Plan is offered again. Run by the bar, for every project, whichever view is open.
import { checking, exec, shared } from "herdr";
import { helper, samePath } from "./env.js";
import { decisions } from "./asks.js";
import { shepherdOf } from "./leads.js";
import { refreshRoadmap } from "./stage.js";

const QUIET = 60_000, LOOK = 5_000;

export class PlanWatch {
  quiet = new Map(); // "<folder> <version>" -> since when nobody is at it
  busy = false;

  // Kept for callers that trigger on redraw; unconditional background polling calls tick(cx) from Bar.init.
  look(cx) { this.tick(cx); }

  tick(cx) {
    if (this.busy || checking()) return;
    const list = marked();
    if (!list.length) { this.quiet.clear(); return; }
    this.busy = true;
    cx.spawn(async () => {
      try {
        for (const x of list) await this.see(x);
      } finally {
        this.busy = false;
      }
    });
  }

  // A shepherd counts as at it while it works (also when its turn is over and an agent of its own still runs: the app
  // reports that as working), stands at a prompt, or has a question open about this version.
  async see({ folder, version, since }) {
    const key = `${folder} ${version}`, now = Date.now();
    const busy = ["working", "blocked"].includes(shepherdOf(folder)?.status)
      || decisions().some((x) => x.version === version && samePath(x.folder, folder));
    if (busy) { this.quiet.delete(key); return; }
    if (!this.quiet.has(key)) this.quiet.set(key, now);
    if (now - this.quiet.get(key) < QUIET || now - Date.parse(since) < QUIET) return;
    this.quiet.delete(key);
    await exec(helper(), ["roadmap", "planning", version, "--over", "--folder", folder]).catch(() => null);
    await refreshRoadmap(folder, { force: true });
  }
}

const marked = () => Object.entries(shared("mine.planning") ?? {}).flatMap(([folder, list]) => list.map((x) => ({ folder, ...x })));
