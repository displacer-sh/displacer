/**
 * The Settings page's data: the daemon's variables and what saving one
 * answers. A save asks the daemon, which checks the whole file it would
 * write and names each bad variable. Nothing is written until every one is
 * good.
 *
 * @module
 */
import { get, put } from "../api/client";
import type { Setting, SettingsAnswer, SettingsResult } from "../api/gen/daemon";
import { toast } from "../shell/toast.svelte";

class SettingsStore {
  answer = $state<SettingsAnswer | undefined>(undefined);
  error = $state<string | undefined>(undefined);
  /** errors says what is wrong with a variable the last save refused. */
  errors = $state<Record<string, string>>({});

  /** read fetches the daemon's variables. */
  async read(): Promise<void> {
    try {
      this.answer = await get<SettingsAnswer>("/app/v1/settings");
      this.error = undefined;
    } catch (e) {
      this.error = e instanceof Error ? e.message : String(e);
    }
  }

  /** vars is a section's variables. */
  vars(section: string): Setting[] {
    return (this.answer?.vars ?? []).filter((v) => v.section === section);
  }

  /** pending is how many of a section's settings wait for a restart. */
  pending(section: string): number {
    return this.vars(section).filter((v) => v.pending).length;
  }

  /** save sets and unsets variables; false says the daemon refused (see errors). */
  async save(set: Record<string, string>, unset: string[] = []): Promise<boolean> {
    try {
      const res = await put<SettingsResult>("/app/v1/settings", { set, unset });
      const bad = res.errors ?? [];
      const next: Record<string, string> = {};
      for (const e of bad) next[e.var || ""] = e.message;
      this.errors = next;
      if (bad.length > 0) {
        const loose = bad.filter((e) => !e.var);
        if (loose.length) toast("bad", loose.map((e) => e.message).join("; "));
        return false;
      }
      this.answer = res.settings;
      return true;
    } catch (e) {
      toast("bad", e instanceof Error ? e.message : String(e));
      return false;
    }
  }

  /** reset removes every setting the env file holds that the page can change. */
  async reset(): Promise<boolean> {
    const held = (this.answer?.vars ?? []).filter((v) => v.file && !v.readOnly).map((v) => v.env);
    if (held.length === 0) {
      toast("", "Nothing to reset");
      return true;
    }
    return this.save({}, held);
  }
}

/** settings is the daemon's variables and the last save's refusals. */
export const settings = new SettingsStore();

/** shown is what a row's control shows: the file's value, else what runs. */
export const shown = (v: Setting): string => v.file || v.value;

/** tilde shortens a path in a home directory to ~/…. */
export function tilde(p: string | undefined): string {
  const m = /^\/Users\/[^/]+(\/.*)?$/.exec(p ?? "");
  return m ? "~" + (m[1] ?? "") : (p ?? "");
}

/** upFor is how long ago a time was, roughly: 40 s, 12 min, 5 h 20 min, 3 days. */
export function upFor(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000));
  if (s < 60) return `${s} s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m} min`;
  const h = Math.floor(m / 60);
  if (h < 48) return m % 60 ? `${h} h ${m % 60} min` : `${h} h`;
  return `${Math.floor(h / 24)} days`;
}
