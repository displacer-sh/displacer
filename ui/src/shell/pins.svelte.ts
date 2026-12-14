/**
 * Pins: the sidebar's and Overview's stars. A pin shows at once, and the
 * daemon's answer to `POST /v1/prefs` settles it so every star agrees.
 *
 * @module
 */
import { post } from "../api/client";
import type { Prefs } from "../api/gen/daemon";
import { fleet } from "../stores/fleet.svelte";
import { toast } from "./toast.svelte";

class Pins {
  pending = $state<Record<string, boolean>>({});

  /** list is the pinned projects in order, with any change on its way. */
  get list(): string[] {
    const p = [...(fleet.prefs.value?.pinned ?? [])];
    for (const [name, on] of Object.entries(this.pending)) {
      const i = p.indexOf(name);
      if (on && i < 0) p.push(name);
      if (!on && i >= 0) p.splice(i, 1);
    }
    return p;
  }

  /** set pins (on) or unpins a project. */
  async set(name: string, on: boolean): Promise<void> {
    this.pending[name] = on;
    try {
      fleet.prefs.value = await post<Prefs>("/v1/prefs", on ? { pin: name } : { unpin: name });
    } catch (e) {
      toast("bad", `${on ? "Pin" : "Unpin"} ${name}: ${e instanceof Error ? e.message : String(e)}`);
    }
    delete this.pending[name];
  }
}

/** pins is the pinned projects, shared by every star. */
export const pins = new Pins();
