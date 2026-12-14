/**
 * Needs attention: the daemon's problems (/app/v1/attention), as Overview's
 * rows. The daemon judges what's a problem, so the sidebar's count, the
 * menu bar panel and these rows agree. This only says each in a line.
 *
 * @module
 */
import type { Problem } from "../api/gen/daemon";
import { paths } from "../shell/views";
import { clock, plural } from "./format";
import type { Machine } from "./machines";

/** ProblemRow is one problem as a row of Needs attention. */
export interface ProblemRow {
  key: string;
  /** Machine says the subject is a machine (shown by its host mark), else a project (its icon). */
  machine: boolean;
  host: string;
  subject: string;
  /** The instance: a worktree's branch, or main. */
  branch: string;
  /** What's wrong, like "unreachable · 4 services", "api exited 1" or "db, cache down". */
  what: string;
  /** Since when, like "15:04"; "" when unknown. */
  time: string;
  href: string;
}

/**
 * problemRows is the problems as rows. An instance's row links to its map
 * when services are down, else to its activity. Anything else is a machine
 * that's down, or this computer's Docker, and links to the machine's page.
 */
export function problemRows(problems: Problem[], ms: Machine[]): ProblemRow[] {
  const byNode = new Map(ms.map((m) => [m.node, m]));
  return problems.map((p): ProblemRow => {
    const key = `${p.kind}:${p.subject}:${p.instance ?? ""}`;
    const time = clock(p.since);
    if (p.kind === "instance") {
      const id = p.instance || p.subject;
      return {
        key,
        machine: false,
        host: "",
        subject: p.subject,
        branch: p.branch || "main",
        what: p.what,
        time,
        href: p.down?.length ? paths.map(id) : paths.activity(id),
      };
    }
    const m = byNode.get(p.subject);
    return {
      key,
      machine: true,
      host: m?.host ?? "",
      subject: m?.name ?? p.subject,
      branch: "",
      what: p.services ? `${p.what} · ${plural(p.services, "service")}` : p.what,
      time,
      href: paths.machine(p.subject),
    };
  });
}
