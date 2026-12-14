/**
 * Coding agents' setup: which of the files a coding agent needs each
 * project's repository has (the MCP server's entry, the SessionStart hook
 * and AGENTS.md), and writing the missing ones.
 *
 * @module
 */
import { get, post } from "../api/client";
import type { AgentFiles, AgentsSetUp } from "../api/gen/daemon";
import { toast } from "../shell/toast.svelte";

class AgentSetup {
  files = $state<Record<string, AgentFiles>>({});
  busy = $state(false);

  /** read asks about each project, in parallel. */
  async read(projects: string[]): Promise<void> {
    const got = await Promise.all(
      projects.map((p) => get<AgentFiles>(`/v1/projects/${encodeURIComponent(p)}/agents`).catch(() => undefined)),
    );
    const next: Record<string, AgentFiles> = {};
    for (const f of got) if (f) next[f.project] = f;
    this.files = next;
  }

  /** setUp writes a project's missing files; with no project, every project that lacks any. */
  async setUp(projects: string[], one?: string): Promise<void> {
    const todo = one ? [one] : projects.filter((p) => this.files[p] && !this.files[p].done && !this.files[p].other);
    this.busy = true;
    let n = 0;
    const notes: string[] = [];
    const failed: string[] = [];
    for (const p of todo) {
      try {
        const r = await post<AgentsSetUp>(`/v1/projects/${encodeURIComponent(p)}/agents`);
        for (const c of r.changes ?? []) {
          n++;
          notes.push(`${p}: ${c.path}: ${c.what}`);
        }
      } catch (e) {
        failed.push(`${p}: ${e instanceof Error ? e.message : String(e)}`);
      }
    }
    this.busy = false;
    await this.read(projects);
    if (failed.length) toast("bad", "Couldn't set up every project", failed);
    else toast("ok", `Wrote ${n} ${n === 1 ? "file" : "files"}. Commit them.`, notes);
  }
}

/** agents is each project's coding agent files. */
export const agents = new AgentSetup();
