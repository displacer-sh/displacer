/**
 * The team's bases: projects whose base the team runs from main on a
 * server, or that this person runs their own base of instead.
 *
 * @module
 */
import type { Status } from "../api/gen/controller";
import { upFor } from "./store.svelte";

/** TeamBase is one project's base as the Team page lists it. */
export interface TeamBase {
  project: string;
  id: string;
  /** own: this person runs their own base instead of the team's. */
  own: boolean;
  team: string;
  node: string;
  sha: string;
  /** commit is main's commit on GitHub, when it is known. */
  commit: string;
  /** updated says how long ago main was last brought in. */
  updated: string;
  error: string;
}

/** basesOf lists the bases with a team's base, or an own one chosen over it, by project. */
export function basesOf(statuses: Record<string, Status>, now: number): TeamBase[] {
  const out: TeamBase[] = [];
  for (const st of Object.values(statuses)) {
    if (st.base || (!st.team && !st.ownBase)) continue;
    const t = st.team;
    out.push({
      project: st.project,
      id: st.id,
      own: !!st.ownBase,
      team: t?.team ?? "",
      node: t?.node ?? "",
      sha: t?.sha ?? "",
      commit: t?.repo && t.sha ? `https://github.com/${t.repo}/commit/${t.sha}` : "",
      updated: t?.updated && !t.updated.startsWith("0001") ? upFor(now - Date.parse(t.updated)) : "",
      error: t?.error ?? "",
    });
  }
  return out.sort((a, b) => a.project.localeCompare(b.project));
}
