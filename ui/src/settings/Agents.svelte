<!--
  @component
  The Coding agents section: the agents connected now, and per project
  whether the files they need are in its repository.
-->
<script lang="ts">
  import type { Info } from "../api/gen/daemon";
  import { agentmark, icon } from "../icons/icons";
  import { link } from "../stores/fleet.svelte";
  import { agents } from "./setup.svelte";
  import { upFor } from "./store.svelte";

  let { info }: { info: Info | undefined } = $props();

  // How many projects the table lists before "N more, all set up".
  const shownRows = 5;

  const projects = $derived([...new Set((info?.projects ?? []).map((p) => p.project))].sort());
  const names = $derived(projects.join("\n"));
  $effect(() => {
    void agents.read(names ? names.split("\n") : []);
  });

  const connected = $derived(
    (info?.codingAgents ?? []).map((a) => {
      const inst = info?.projects.find((p) => p.name === a.instance);
      const [project, worktree] = inst ? [inst.project, inst.branch ?? ""] : (a.instance ?? "").split(".");
      return { a, project: project ?? "", worktree: worktree ?? "" };
    }),
  );

  const rows = $derived.by(() => {
    const known = projects.map((p) => agents.files[p]).filter((f) => f !== undefined);
    const missing = known.filter((f) => !f.done);
    const done = known.filter((f) => f.done);
    const room = Math.max(0, shownRows - missing.length);
    return {
      list: [...missing, ...done.slice(0, room)],
      more: Math.max(0, done.length - room),
      missing: missing.filter((f) => !f.other).length,
    };
  });

  const now = $derived(link.now);
</script>

<section class="grp" aria-label="Connected">
  <h2>Connected<span class="n">{connected.length}</span></h2>
  <div class="box">
    {#if connected.length}
      <div class="tbl ag4">
        <div class="th"><span>Client</span><span>Project</span><span>Worktree</span><span>Since</span></div>
        {#each connected as { a, project, worktree } (a.id)}
          <div class="tr static">
            <span class="m">
              <span class="ag">{@html agentmark(a.mark, a.name || a.title || a.client)}</span>
              <span>{a.name || a.title || a.client}</span>
              {#if a.version}<span class="mono s">{a.version}</span>{/if}
            </span>
            <span class="ellip">{project || "—"}</span>
            <span class="mono ellip">{worktree || "—"}</span>
            <span class="mono s">{upFor(now - Date.parse(a.since))}</span>
          </div>
        {/each}
      </div>
    {:else}
      <p class="card-empty">
        No coding agents connected. Agents started in a project displacer set up connect by themselves.
      </p>
    {/if}
  </div>
</section>

<section class="grp" aria-label="Per project">
  <h2>
    Per project
    {#if rows.missing}
      <span class="end">
        <button class="btn sm" type="button" disabled={agents.busy} onclick={() => agents.setUp(projects)}>
          Set up all
        </button>
      </span>
    {/if}
  </h2>
  <div class="box">
    {#if rows.list.length}
      <div class="tbl as">
        <div class="th">
          <span>Project</span><span>MCP</span><span>Hook</span><span class="mono">AGENTS.md</span><span></span>
        </div>
        {#each rows.list as f (f.project)}
          <div class="tr static" data-project={f.project}>
            <span class="m">{@html icon("project", "pj")}{f.project}</span>
            {#each [f.mcp, f.hook, f.notes] as ok, i (i)}
              {#if !f.known}
                <span class="miss">—</span>
              {:else if ok}
                <span class="tick" role="img" aria-label="set up">{@html icon("check")}</span>
              {:else}
                <span class="miss" role="img" aria-label="missing">—</span>
              {/if}
            {/each}
            <span class="a keep">
              {#if f.other}
                <span class="s" title="A repository has one displacer server per agent">Set up for {f.other}</span>
              {:else if f.known && !f.done}
                <button
                  class="btn sm"
                  type="button"
                  disabled={agents.busy}
                  onclick={() => agents.setUp(projects, f.project)}
                >
                  {f.mcp || f.hook || f.notes ? "Repair" : "Set up"}
                </button>
              {/if}
            </span>
          </div>
        {/each}
      </div>
      {#if rows.more}<div class="more-n">{@html icon("check")}{rows.more} more, all set up</div>{/if}
    {:else}
      <p class="card-empty">No projects yet. Run <code>displacer up</code> in a project's directory.</p>
    {/if}
  </div>
</section>
