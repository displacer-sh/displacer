/**
 * Keyboard shortcuts, the same everywhere:
 *
 * - ⌘1 Overview, ⌘2 Machines, ⌘3 Projects, ⌘K Search, ⌘, Settings
 * - ⌘⇧A the open project's Activity, or all activity with none open
 * - ⌘⇧M the open project's Map
 * - ⌃⌘S the sidebar, ⌘[ back, ⌘] forward
 *
 * @module
 */
import { paths } from "./views";

/** Command is what a shortcut asks for: a path to go to, or something to do. */
export type Command = { go: string } | { do: "search" | "sidebar" | "back" | "forward" };

/** KeyLike is the part of a KeyboardEvent {@link command} reads. */
export interface KeyLike {
  key: string;
  metaKey: boolean;
  ctrlKey: boolean;
  shiftKey: boolean;
  altKey: boolean;
}

/** command is what a key press asks for, given the open project's instance ID ("" for none). */
export function command(ev: KeyLike, project: string): Command | undefined {
  if (!ev.metaKey || ev.altKey) return undefined;
  const k = ev.key.toLowerCase();
  if (ev.ctrlKey) return k === "s" ? { do: "sidebar" } : undefined;
  if (ev.shiftKey) {
    if (k === "a") return { go: paths.activity(project) };
    if (k === "m" && project) return { go: paths.map(project) };
    return undefined;
  }
  switch (k) {
    case "1":
      return { go: paths.overview };
    case "2":
      return { go: paths.machines };
    case "3":
      return { go: paths.projects };
    case "k":
      return { do: "search" };
    case ",":
      return { go: paths.settings };
    case "[":
      return { do: "back" };
    case "]":
      return { do: "forward" };
  }
  return undefined;
}
