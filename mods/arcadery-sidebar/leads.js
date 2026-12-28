// The shepherds of our own, from mine/leads: which project each leads. Read once; a new
// one shows after a reload.
import { image } from "gpui-kit";
import { checking, exec, setShared, shared, terminals } from "herdr";
import { helper, samePath } from "./veil.js";

const same = (a, b) => a.localeCompare(b, undefined, { sensitivity: "base" }) === 0;
export const leadOf = (space) => space.machine ? null
  : (shared("leads") ?? []).find((l) => samePath(l.folder, space.folder) || same(l.project, space.name)) ?? null;
// The shepherd running in a terminal, if one is (`arcadery lead <id>`, or the `terminal` their lead.json names).
export function leadIn(address) {
  const live = terminals().find((x) => x.address === address && x.state === "live"), argv = live?.argv ?? [];
  const named = live && (shared("leads") ?? []).find((l) => l.terminal === address);
  return named ? named : argv.at(-2) === "lead" ? (shared("leads") ?? []).find((l) => l.id === argv.at(-1)) ?? null : null;
}

// Its face shows how it is, like Pan's. Drawn at two sizes: 24, and 16 for lists.
const MOODS = ["working", "blocked", "off"];
export const face = (lead, mood, size = 24) => image(`${lead.face}/${MOODS.includes(mood) ? mood : "idle"}${size < 24 ? "-small" : ""}.svg`).size(size).flex_none();

// Whether a bot of Orca's has been replaced by one of ours.
export const replaced = (o) => (shared("leads") ?? []).some((l) => same(l.name, o.bot ?? ""));

export function readLeads(cx) {
  if (checking()) return;
  cx.spawn(async () => {
    try {
      const r = await exec(helper(), ["list-leads"]);
      if (r && !r.code) {
        const leads = JSON.parse((r.stdout || "").trim() || "[]");
        if (Array.isArray(leads)) setShared("leads", leads);
      }
    } catch {}
  });
}
