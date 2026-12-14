/**
 * The UI's router. The path is the History API's, so the host's back and
 * forward and a reload all land where they should. Views read `route.path`.
 * Each entry carries its depth in this window's history, so the chrome can
 * say whether back and forward lead anywhere.
 *
 * @module
 */

class Route {
  path = $state(location.pathname + location.search);
  /** How many entries lie behind this one. */
  depth = $state(depthOf(history.state));
  /** How many entries lie ahead, after going back. */
  ahead = $state(0);
}

function depthOf(s: unknown): number {
  const d = typeof s === "object" && s !== null && "depth" in s ? s.depth : undefined;
  return typeof d === "number" ? d : 0;
}

/** route is the path shown and where it sits in this window's history. */
export const route = new Route();

/**
 * go shows path, adding a history entry unless replace is set. A #hash is
 * kept in the URL for the view to read, and left out of route.path.
 */
export function go(path: string, replace = false): void {
  const bare = path.split("#")[0]!;
  if (bare === route.path && !path.includes("#")) return;
  if (replace) history.replaceState({ depth: route.depth }, "", path);
  else {
    route.depth++;
    route.ahead = 0;
    history.pushState({ depth: route.depth }, "", path);
  }
  route.path = bare;
}

/** follow keeps route in step with the browser's own back and forward. */
export function follow(): () => void {
  const on = () => {
    const d = depthOf(history.state);
    route.ahead = Math.max(0, route.ahead + route.depth - d);
    route.depth = d;
    route.path = location.pathname + location.search;
  };
  addEventListener("popstate", on);
  return () => removeEventListener("popstate", on);
}

/** nav goes back or forward, but only when there's an entry to go to. */
export const nav = {
  back: () => {
    if (route.depth > 0) history.back();
  },
  forward: () => {
    if (route.ahead > 0) history.forward();
  },
};

/**
 * internal turns a click on a same-origin link into go(), leaving clicks
 * with a modifier, other targets and other origins to the browser. A link
 * to a hash in the same view changes the hash in place and tells the view
 * with a `hashchange` event.
 */
export function internal(e: MouseEvent): void {
  if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  const a = e.target instanceof Element ? e.target.closest("a") : null;
  if (!a || a.target || a.origin !== location.origin) return;
  e.preventDefault();
  if (a.pathname === location.pathname && a.hash) {
    history.replaceState(history.state, "", a.hash);
    dispatchEvent(new HashChangeEvent("hashchange"));
    document.getElementById(a.hash.slice(1))?.scrollIntoView();
    return;
  }
  go(a.pathname + a.search + a.hash);
}
