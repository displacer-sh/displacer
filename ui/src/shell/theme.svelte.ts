/**
 * The theme and the sidebar's collapsed state, both kept in this web view.
 *
 * The theme is Dark, Light or the system's. It sets `<html data-theme>` to
 * "dark" or "light", and the stylesheet's colours follow it. index.html's
 * early script sets it before anything is drawn.
 *
 * @module
 */

/** Pick is the theme chosen in Settings. */
export type Pick = "system" | "dark" | "light";

const KEY = "displacer-theme";
const light = matchMedia("(prefers-color-scheme: light)");

function stored(): Pick {
  try {
    const v = localStorage.getItem(KEY);
    return v === "dark" || v === "light" ? v : "system";
  } catch {
    return "system";
  }
}

class Theme {
  pick = $state<Pick>(stored());
  shown = $state<"dark" | "light">("dark");

  /** start applies the theme and follows the system's until the returned function is called. */
  start(): () => void {
    this.apply();
    const on = () => this.apply();
    light.addEventListener("change", on);
    return () => light.removeEventListener("change", on);
  }

  /** set picks a theme and remembers it. */
  set(p: Pick): void {
    this.pick = p;
    try {
      localStorage.setItem(KEY, p);
    } catch {
      /* storage is unavailable: the pick lasts this page only */
    }
    this.apply();
  }

  private apply(): void {
    this.shown = this.pick === "system" ? (light.matches ? "light" : "dark") : this.pick;
    document.documentElement.dataset.theme = this.shown;
  }
}

/** theme is the theme picked and the one shown. */
export const theme = new Theme();

const SB = "displacer-sb-off";

class Sidebar {
  off = $state(read());

  /** toggle folds the sidebar away or brings it back, and remembers which. */
  toggle(): void {
    this.off = !this.off;
    try {
      localStorage.setItem(SB, this.off ? "1" : "0");
    } catch {
      /* storage is unavailable: the state lasts this page only */
    }
  }
}

function read(): boolean {
  try {
    return localStorage.getItem(SB) === "1";
  } catch {
    return false;
  }
}

/** sidebar is the sidebar's collapsed state (⌃⌘S). */
export const sidebar = new Sidebar();
