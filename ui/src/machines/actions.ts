/**
 * What the Machines pages ask the daemon to do: drain a machine, update
 * it, take one out of the team, and add one (offer, then confirm or cancel). The Mac app
 * forwards only the routes on its allow-list
 * (macos/Sources/Displacer/AppRoutes.swift), so a new route goes there too.
 *
 * @module
 */
import { post } from "../api/client";
import type { DrainResult, MachineUpdate } from "../api/gen/daemon";
import { place, type Done } from "../map/actions";
import { plural } from "../overview/format";

const failed = (e: unknown): Done => ({ ok: false, text: e instanceof Error ? e.message : String(e) });

/** drained says what a drain did, as the CLI does. */
export function drained(r: DrainResult, from: string, to: string): Done {
  const moved = r.moved ?? [];
  const failures = r.failed ?? [];
  const notes = failures.map((f) => `${f.service} of ${f.instance}: ${f.error}`);
  if (!moved.length && !failures.length) return { ok: true, text: `Nothing of yours runs on ${from}` };
  const text = `Moved ${plural(moved.length, "service")} from ${from} to ${to}`;
  if (failures.length) return { ok: false, text: `${text}. ${plural(failures.length, "service")} didn't move.`, notes };
  return { ok: true, text };
}

/** drain moves everything of yours on machine to another. */
export async function drain(machine: string, to: string, shown: { from: string; to: string }): Promise<Done> {
  try {
    const r = await post<DrainResult>(`/v1/machines/${encodeURIComponent(machine)}/drain`, { to });
    return drained(r, shown.from, shown.to);
  } catch (e) {
    return failed(e);
  }
}

/** remove takes a machine away: it's no longer one of yours (or the team's). */
export async function remove(name: string): Promise<Done> {
  try {
    await post("/v1/machines/rm", { name });
    return { ok: true, text: `${name} is removed` };
  } catch (e) {
    return failed(e);
  }
}

/** moveHere runs a service of yours on machine. */
export const moveHere = (id: string, service: string, machine: string): Promise<Done> => place(id, service, machine);

/** Offer is what a machine's agent offers: the six words to compare. */
export interface Offer {
  name: string;
  words: string[];
}

/** offer connects to a machine's agent with its one-time code; addr "" reaches it through the hub. */
export const offer = (name: string, addr: string, code: string): Promise<Offer> =>
  post<Offer>("/v1/machines/offer", { name, addr, code });

/** confirm adds the machine that offered itself, with tags. */
export const confirm = (name: string, tags: string[]): Promise<unknown> => post("/v1/machines/confirm", { name, tags });

/** cancel drops a machine's offer. */
export const cancel = (name: string): Promise<unknown> => post("/v1/machines/cancel", { name }).catch(() => undefined);

/** tagsOf splits "gpu, env:dev" into tags. */
export const tagsOf = (s: string): string[] => s.split(/[\s,]+/).filter(Boolean);

/**
 * askUpdate asks a machine, or with hub the joined hub, to update now, or with check only what it would do. It
 * restarts, so this can take minutes.
 */
export const askUpdate = (name: string, check: boolean, hub = false): Promise<MachineUpdate> =>
  post<MachineUpdate>(hub ? "/v1/hub/update" : `/v1/machines/${encodeURIComponent(name)}/update`, { check });

/** updated says what came of an update, shown as the machine is named. */
export function updated(r: MachineUpdate, shown: string): Done {
  switch (r.outcome) {
    case "current":
      return { ok: true, text: `${shown} already runs ${r.from}` };
    case "updated":
      return { ok: true, text: `${shown} runs ${r.to ?? r.offered ?? "the new build"}` };
    case "rolledBack":
      return { ok: false, text: `${shown} went back to ${r.from}: ${r.to ?? "the new build"} didn't come up` };
    case "refused":
      return {
        ok: false,
        text: `${shown} won't take ${r.offered ?? "that release"}`,
        notes: r.reason ? [r.reason] : [],
      };
  }
  return { ok: false, text: `${shown}: ${r.outcome}` };
}

/** update asks for the update and says what came of it. */
export async function update(name: string, shown: string, hub = false): Promise<Done> {
  try {
    return updated(await askUpdate(name, false, hub), shown);
  } catch (e) {
    return failed(e);
  }
}
