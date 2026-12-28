// The "arcadery" layout's own parts, one mod drawn in several places (props.part):
//   bar       the limits, along the bottom beside the sidebar
//   stages    how many agents need you, work or are idle, at the foot of the sidebar
//   brand     the top rail: the name
//   panel-head Roadmap, Files and Changes, over the right panel; folded, their icons
//   nav       the Overview button at the top of the sidebar
//   waiting   the sidebar's cards for agents that need you
//   pan       the always-on session's card, near the foot of the sidebar
//   pan-head  the buttons over his session
//   overview  every agent and every limit on one screen
//   ask       a decision an agent put to the person, as a dialog
//   roadmap   the project's roadmap.json, in the right panel
import { View } from "gpui-kit";
import { props, theme } from "herdr";
import AskDialog from "./asks.js";
import { tune } from "./ui.js";
import Bar from "./bar.js";
import Waiting from "./waiting.js";
import Overview from "./overview.js";
import Pan, { PanHead } from "./pan.js";
import Nav from "./nav.js";
import Brand from "./brand.js";
import { PanelHead } from "./panels.js";
import Stages from "./stages.js";
import Roadmap from "./roadmap.js";
import Diagram, { LeadHead } from "./diagram.js";
import Flow from "./flow.js";

const PARTS = {
  bar: Bar, waiting: Waiting, overview: Overview, pan: Pan, "pan-head": PanHead,
  nav: Nav, brand: Brand, stages: Stages, roadmap: Roadmap, "lead-head": LeadHead, diagram: Diagram, flow: Flow, ask: AskDialog, "panel-head": PanelHead,
};

export default class Arcadery extends View {
  init(_props, cx) {
    this.part = new (PARTS[props()?.part] ?? Bar)();
    this.part.init(cx);
  }

  render(cx) {
    tune(theme());
    return this.part.render(cx);
  }
}
