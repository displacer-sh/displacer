/**
 * What the Map asks the daemon to do: place (a move or a restart), fork and
 * unfork, sync, bring a project here (home), and read logs. Each route here
 * must also be on the Mac app's allow-list of forwarded routes.
 *
 * @module
 */
import { ApiError, post, get } from "../api/client";
import type { HomeResult, PlaceResult, SyncResult } from "../api/gen/controller";
import type { HomePlan } from "../api/gen/daemon";
import { homed, placed, returned, synced } from "./format";

/** Done is an action's outcome as the toast shows it. */
export interface Done {
  ok: boolean;
  text: string;
  notes?: string[];
  /** taken: a move refused because its target has data of its own (place's keepAside moves anyway). */
  taken?: boolean;
}

const proj = (inst: string) => `/v1/projects/${encodeURIComponent(inst)}`;
const failed = (e: unknown): Done => ({
  ok: false,
  text: e instanceof Error ? e.message : String(e),
  taken: e instanceof ApiError && e.code === "taken",
});

/**
 * place runs service on machine: a move, or a restart where it is. With
 * keepAside, a target with data of its own keeps it under a dated name and
 * the move goes ahead (without it, the move is refused as `taken`).
 */
export async function place(
  inst: string,
  service: string,
  machine: string,
  verb = "moved",
  keepAside = false,
): Promise<Done> {
  try {
    const r = await post<PlaceResult>(proj(inst) + "/place", { service, placement: machine, keepAside });
    return { ok: true, text: placed(r, verb), notes: r.notes };
  } catch (e) {
    return failed(e);
  }
}

/** fork gives the worktree its own copy of service; unfork goes back to main's. */
export async function fork(inst: string, service: string, back: boolean): Promise<Done> {
  try {
    if (back) {
      await post(proj(inst) + "/unfork", { service });
      return { ok: true, text: `${service}: unforked; the base's copy serves it again` };
    }
    const r = await post<PlaceResult>(proj(inst) + "/fork", { service, placement: "" });
    return { ok: true, text: placed(r, "forked"), notes: r.notes };
  } catch (e) {
    return failed(e);
  }
}

/** sync brings a worktree up to date with what it changed. */
export async function sync(inst: string): Promise<Done> {
  try {
    const r = await post<SyncResult>(proj(inst) + "/sync");
    return { ok: true, text: synced(r), notes: r.notes };
  } catch (e) {
    return failed(e);
  }
}

/**
 * home brings a project to this machine, as `displacer offline` does: with
 * scope, the base only (base), the base and inst's worktree (worktree) or
 * every worktree (all, the default).
 */
export async function home(inst: string, scope = ""): Promise<Done> {
  try {
    const r = await post<HomeResult[] | null>("/v1/home", { project: inst, scope });
    const h = homed(r);
    return { ok: !h.notes.length || h.text !== "Nothing to bring here", text: h.text, notes: h.notes };
  } catch (e) {
    return failed(e);
  }
}

/** homePlan is what going offline would bring here from inst's project, choice by choice. It throws when the daemon refuses. */
export function homePlan(inst: string): Promise<HomePlan> {
  return get<HomePlan>(proj(inst) + "/home");
}

/** online sends what offline brought here from inst's project back to its servers, as `displacer online` does. */
export async function online(inst: string): Promise<Done> {
  try {
    const r = await post<HomeResult[] | null>("/v1/home", { project: inst, undo: true });
    const h = returned(r);
    return { ok: !h.notes.length, text: h.text, notes: h.notes };
  } catch (e) {
    return failed(e);
  }
}

/** logs reads the last 400 lines of a service's logs. It throws when the daemon refuses. */
export async function logs(inst: string, service: string): Promise<string> {
  const q = new URLSearchParams({ service, tail: "400" });
  const r = await get<{ logs: string }>(`${proj(inst)}/logs?${q}`);
  return r.logs;
}
