/**
 * `window.displacer` is the page's one contract with what hosts it, as this
 * directory's README describes. The Mac app calls `receive(m)` with each line
 * of the daemon's /app/v1/stream, and `back()` and `forward()` for ⌘[ and ⌘].
 * In a plain browser, during development and tests, the page reads the
 * stream itself.
 *
 * @module
 */
import type { StreamMessage } from "../api/gen/daemon";
import { follow } from "./stream";

/** HostBridge is what the page puts on `window.displacer` for its host to call. */
export interface HostBridge {
  receive(m: StreamMessage): void;
  back(): void;
  forward(): void;
}

declare global {
  interface Window {
    displacer?: HostBridge;
    webkit?: { messageHandlers?: Record<string, { postMessage(m: unknown): Promise<unknown> }> };
  }
}

/** inApp says the page is shown in the Mac app's window. */
export function inApp(): boolean {
  return document.documentElement.dataset.app === "mac" || window.webkit?.messageHandlers?.displacerApp !== undefined;
}

type Listener = (m: StreamMessage) => void;
const listeners = new Set<Listener>();

/** listen hears every stream message until the returned function is called. */
export function listen(fn: Listener): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

function receive(m: StreamMessage): void {
  for (const fn of listeners) fn(m);
}

/**
 * install sets `window.displacer` up and, outside the app, follows the
 * stream itself. It returns a function that undoes both.
 */
export function install(nav: { back(): void; forward(): void }): () => void {
  window.displacer = { receive, back: nav.back, forward: nav.forward };
  if (inApp()) return () => delete window.displacer;
  const ac = new AbortController();
  void follow(receive, ac.signal);
  return () => {
    ac.abort();
    delete window.displacer;
  };
}
