// A project is a folder with its sessions. (The app calls it a space; nothing shown here does.)
import { openOverlay, pickFolder, run, spaces } from "herdr";
import { showSessions } from "./sessions.js";

const tidy = (path) => path.replace(/\/+$/, "") || "/";

// Asks for the folder; one that is a project already is shown, not made twice.
export async function newProject() {
  const folder = await pickFolder({ prompt: "Open project" });
  if (!folder) return;
  showSessions();
  const known = spaces().find((s) => !s.machine && s.folder && tidy(s.folder) === tidy(folder));
  if (known) run("space.select", { id: known.id });
  else run("space.new", { folder });
}

// What to start in the project shown.
export const startMenu = () => openOverlay({ mod: "arcadery-sidebar", kind: "popup", width: 230, height: 420, props: { menu: "start" } });
