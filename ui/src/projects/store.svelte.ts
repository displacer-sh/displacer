/**
 * The Projects page's data: /app/v1/projects, read again on any event, a
 * snapshot that changed something, or new stats. Also pins, posted the way
 * the sidebar posts them, so the two show the same stars.
 *
 * @module
 */
import "../styles/projects.css";
import { post } from "../api/client";
import type { Prefs, ProjectsView } from "../api/gen/daemon";
import { toast } from "../shell/toast.svelte";
import { fleet } from "../stores/fleet.svelte";
import { Resource } from "../stores/resource.svelte";

/** projectsPath is the route the Projects page reads. */
export const projectsPath = "/app/v1/projects";

/** projects makes the page's resource; the page starts and stops it. */
export const projects = () => new Resource<ProjectsView>(projectsPath);

/** Pins are the projects starred, with changes shown before the daemon confirms them. */
class Pins {
  /** pending is a pin shown at once, until the daemon's answer settles it. */
  pending = $state<Record<string, boolean>>({});

  /** list is the pinned projects' names, with pending changes applied. */
  list(): string[] {
    const p = [...(fleet.prefs.value?.pinned ?? [])];
    for (const [name, on] of Object.entries(this.pending)) {
      const i = p.indexOf(name);
      if (on && i < 0) p.push(name);
      if (!on && i >= 0) p.splice(i, 1);
    }
    return p;
  }

  /** toggle pins or unpins a project, and says so in a toast if the daemon refuses. */
  async toggle(name: string, on: boolean): Promise<void> {
    this.pending[name] = on;
    try {
      fleet.prefs.value = await post<Prefs>("/v1/prefs", on ? { pin: name } : { unpin: name });
    } catch (e) {
      toast("bad", `${on ? "Pin" : "Unpin"} ${name}: ${e instanceof Error ? e.message : String(e)}`);
    }
    delete this.pending[name];
  }
}

/** pins is the page's one set of pins. */
export const pins = new Pins();
