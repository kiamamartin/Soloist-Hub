import type { Hub } from "./hub.svelte";

// Focus left behind by a click doesn't claim keys; focus moved by Tab does.
// :focus-visible can't tell them apart, as the key press itself turns it on.
let tabbed = false;
window.addEventListener("pointerdown", () => (tabbed = false), true);
window.addEventListener(
  "keydown",
  (e) => {
    if (e.key === "Tab") tabbed = true;
  },
  true,
);

/** Ctrl+K anywhere, or / outside a text field */
export function opensBar(e: KeyboardEvent): boolean {
  if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey)
    return e.key.toLowerCase() === "k";
  const typing =
    e.target instanceof HTMLElement &&
    e.target.closest("input, select, textarea, dialog");
  return e.key === "/" && !e.altKey && !typing;
}

/** Keyboard control, unless the key belongs to something focused. */
export function shortcut(e: KeyboardEvent, hub: Hub, onStage: boolean) {
  if (e.ctrlKey || e.metaKey || e.altKey || e.repeat) return;
  const target = e.target instanceof HTMLElement ? e.target : null;
  if (target?.closest("input, select, textarea, dialog")) return;
  const widget = target?.closest<HTMLElement>("button, a, summary, [tabindex]");
  if (widget && tabbed) return;
  if (!hub.usable || !hub.playback?.item) return;

  const volume = hub.playback.volume;
  const actions: Record<string, [scope: string, run: () => unknown]> = {
    " ": ["control", () => hub.togglePlay()],
    ArrowLeft: ["control", () => hub.seek(hub.position() - 10_000)],
    ArrowRight: ["control", () => hub.seek(hub.position() + 10_000)],
    "shift+ArrowLeft": ["control", hub.previous],
    "shift+ArrowRight": ["control", hub.next],
    s: ["control", () => hub.toggleShuffle()],
    r: ["control", () => hub.cycleRepeat()],
    ...(onStage && {
      ArrowUp: ["volume", () => hub.setVolume(volume + 5)],
      ArrowDown: ["volume", () => hub.setVolume(volume - 5)],
    }),
  };
  const action = actions[e.shiftKey ? `shift+${e.key}` : e.key];
  if (!action || !hub.can(action[0])) return;
  e.preventDefault();
  widget?.blur(); // or Space would also press it
  void action[1]();
}
