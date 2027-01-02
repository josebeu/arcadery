// The app cuts a draw off after about a quarter of a second, and then shows the last one that worked, or nothing,
// until the part is drawn again. On a busy computer that can happen to any draw, however short. A part that was cut
// off is drawn again until one gets to its end.
import { checking, window } from "herdr";

const AGAIN = 2_000;

// Draws a part, and knows whether the last draw got to its end.
export function drawn(part, draw) {
  part.cut = true;
  const el = draw();
  part.cut = false;
  return el;
}

// From the part's init.
export function drawAgain(part, cx) {
  if (checking()) return;
  cx.timer.every(AGAIN, (cx) => { if (part.cut && window()?.visible) cx.notify(); });
}
