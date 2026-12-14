/**
 * The marks Activity draws, as fixed icon markup for `{@html}`: an agent's
 * (or the person's), a service's and a machine's vendor's. The daemon
 * decides which mark is which; this only draws them.
 *
 * @module
 */
import type { Mark } from "../api/gen/marks";
import { agentmark, hostmark, icon, svcmark } from "../icons/icons";

/** agentHTML is a session's agent's mark; none is the person. */
export function agentHTML(m: Mark | undefined): string {
  if (!m) return `<span class="av-me" role="img" aria-label="you">${icon("person")}</span>`;
  return agentmark(m.slug, m.title);
}

/** svcHTML is a service's mark, or the generic box. */
export const svcHTML = (m: Mark | undefined): string => svcmark(m) || icon("box");

/** hostHTML is a machine's vendor mark; "" when none is known. */
export const hostHTML = (key: string): string => (key ? `<span class="hm">${hostmark(key)}</span>` : "");

/** emptyAgents are the makers the empty state shows, then the person. */
export const emptyAgents: Mark[] = [
  { slug: "claude", title: "Claude Code" },
  { cat: "agent", title: "Codex" },
  { slug: "cursor", title: "Cursor" },
  { slug: "githubcopilot", title: "GitHub Copilot" },
  { slug: "googlegemini", title: "Gemini CLI" },
];
