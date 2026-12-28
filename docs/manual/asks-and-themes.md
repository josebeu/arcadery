# Asks, Themes & Keyboard Shortcuts

Arcadery is designed for mouse-first control: every user action has a visible button, with keyboard shortcuts provided as optional accelerators.

## Ask Cards (Agent Decisions)

When Pan or a project shepherd needs a product or release decision that only you can make, it runs `arcadery ask` with 2–4 concrete options (marking one as **Recommended**) and pauses its turn.

### Where Ask Cards Appear

- **Sidebar Waiting block:** Amber decision card right above the footer.
- **Overview:** The full interactive Ask form renders inline so you can pick options directly.
- **Shepherd / Pan card & header:** Amber badge on the asking agent's portrait and header.
- **Roadmap panel:** Attached to the version the decision belongs to.

### Answering an Ask

1. Click your chosen option(s) (or click **In your own words** to type a note alongside or instead of a preset option).
2. Click the send button — nothing is sent until you confirm.
3. Arcadery delivers your formatted answer into the asking agent's terminal via `arcadery answer`.

### Why Permission Prompts Stay Separate

Terminal tool/shell permission prompts are **not** Ask cards: they remain inside the agent's terminal so you always inspect and approve live shell or access prompts directly. Agents cannot answer Ask cards on your behalf (`arcadery answer` refuses to run inside an agent terminal).

## Themes

Arcadery ships three curated themes built on high-contrast dark and light surface rules:

- **Dark (default):** Deep smoke canvas (`#090b0a`), dark translucent glass rails, and calm emerald accent (`#20b67e`).
- **Cloud 9 (light):** Dimmed sky clouds with high-contrast deep teal/emerald ink (`#00552a`) so light mode stays comfortable over long sessions.
- **Dawn (light):** Warm misty ridges with dimmed light surfaces.

### Switching Themes

Click the **Theme** button in the sidebar footer (beside **Mode names** and **Settings**) or pick the theme in Herdr Settings. Arcadery automatically syncs the background image, translucent glass surfaces, and light-theme terminal `minimum_contrast` (`4.5` on light themes, restored to `1` on dark).

## Keyboard Shortcuts

Configured in `keys.json` under `layout:arcadery` (every action is also reachable via visible UI buttons):

| Shortcut | Action | What It Does |
| --- | --- | --- |
| `cmd-j` | `arcadery.next` | Jump to the next agent needing attention |
| `cmd-alt-0` | `arcadery.overview` | Toggle the Overview command center |
| `cmd-alt-j` | `arcadery.pan` | Toggle Pan's view |
| `cmd-w` | `arcadery.close` | Close Overview or Pan when shown (never closes the tab hidden behind them); otherwise closes the active tab (leaving sticky shepherds protected) |
| `cmd-shift-w` | `arcadery.close-pane` | Close Overview/Pan when shown, otherwise closes the active pane |

Inside **Overview**: `j` / `k` or arrow keys navigate cards, `Enter` opens the selected item, and `Esc` returns to your session.

## Related Pages

- [Overview & Sidebar](overview-and-sidebar.md)
- [Walkthrough: Answering Agent Asks](../guides/answering-asks.md)
