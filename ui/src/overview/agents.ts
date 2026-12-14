/**
 * A coding agent's name and mark from what its MCP client calls itself, by
 * the same rules as internal/marks/agent.go: the first rule whose match the
 * client's name or title contains wins, and a match under four letters must
 * be a whole word. A slug of "" shows displacer's own agent glyph, for marks
 * whose owners forbid this use. Keep the two tables the same.
 *
 * @module
 */
import type { CodingAgent } from "../api/gen/daemon";

const rules: [slug: string, match: string, name: string][] = [
  ["claude", "claude-code", "Claude Code"],
  ["claude", "claude", "Claude"],
  ["", "codex", "Codex"],
  ["cursor", "cursor", "Cursor"],
  ["googlegemini", "gemini", "Gemini CLI"],
  ["githubcopilot", "copilot", "GitHub Copilot"],
  ["windsurf", "windsurf", "Windsurf"],
  ["cline", "cline", "Cline"],
  ["zedindustries", "zed", "Zed"],
  ["opencode", "opencode", "opencode"],
  ["warp", "warp", "Warp"],
  ["jetbrains", "jetbrains", "JetBrains"],
  ["qwen", "qwen", "Qwen Code"],
  ["goose", "goose", "Goose"],
  ["", "kiro", "Kiro"],
  ["amp", "amp", "Amp"],
  ["", "visual studio code", "VS Code"],
];

/** AgentMark is a coding agent's mark slug and shown name. */
export interface AgentMark {
  slug: string;
  name: string;
}

/** agentMark is a coding agent's mark and name: a rule's, else its title or client. */
export function agentMark(a: Pick<CodingAgent, "client" | "title">): AgentMark {
  const text = `${a.client} ${a.title ?? ""}`.toLowerCase();
  const words = text.split(/[^a-z0-9]+/).filter(Boolean);
  for (const [slug, match, name] of rules) {
    if ((match.length >= 4 && text.includes(match)) || words.includes(match)) return { slug, name };
  }
  return { slug: "", name: a.title || a.client };
}
