// Hash routes, so the hub only ever has to serve index.html.

export const views = {
  stage: "Stage",
  queue: "Queue",
  stats: "Stats",
  history: "History",
  device: "Device",
  access: "Access",
  settings: "Settings",
  more: "More",
} as const;
export type View = keyof typeof views;

function parse(hash: string): { view: View; param: string } {
  const [view = "", param = ""] = hash.replace(/^#\/?/, "").split("/");
  return { view: view in views ? (view as View) : "stage", param };
}

class Route {
  current = $state.raw(parse(location.hash));
  /** A pairing code that arrived in a #/pair/CODE link */
  pairingCode = $state("");

  constructor() {
    this.#read();
    window.addEventListener("hashchange", () => this.#read());
  }

  #read() {
    const pair = /^#\/pair\/([\w-]{8,9})$/.exec(location.hash);
    if (pair) {
      this.pairingCode = pair[1]!;
      // Don't leave the code in the address bar or history.
      history.replaceState(null, "", "#/stage");
    }
    this.current = parse(location.hash);
  }
}

export const route = new Route();
