<!--
  @component
  Projects: the fleet in totals, then a row per project, the ones that
  need a look first and then the most recent. A total that counts
  something to act on filters the list; a row opens the project's map. The
  route names no project or machine here, so the place prop goes unused.
-->
<script lang="ts">
  import type { ProjectRow } from "../api/gen/daemon";
  import { hostmark, icon, trail } from "../icons/icons";
  import WorktreeCells from "../projects/WorktreeCells.svelte";
  import { bytes, cpus, keeps, share, since, sorted, type Filter } from "../projects/rows";
  import { pins, projects } from "../projects/store.svelte";
  import type { Place } from "../shell/views";
  import { paths } from "../shell/views";

  let _props: { place: Place } = $props();

  const data = projects();
  let now = $state(Date.now());
  $effect(() => {
    const stop = data.start();
    const tick = setInterval(() => (now = Date.now()), 15_000);
    return () => {
      stop();
      clearInterval(tick);
    };
  });

  let filter = $state<Filter>("");
  const view = $derived(data.value);
  const all = $derived(sorted(view?.projects ?? []));
  const rows = $derived(all.filter((r) => keeps(filter, r)));
  const t = $derived(view?.totals);
  const pinned = $derived(new Set(pins.list()));
  const mostCPU = $derived(Math.max(0, ...all.map((r) => r.cpu)));
  const mostMem = $derived(Math.max(0, ...all.map((r) => r.memUsed)));

  const toggle = (f: Filter) => (filter = filter === f ? "" : f);

  const empty: Record<Filter, string> = {
    "": "",
    running: "No project has services running",
    worktrees: "No project has a worktree up",
    failed: "No services have failed",
    advice: "No advice is waiting",
  };
</script>

{#snippet total(f: Filter, label: string, n: number, of: number | undefined, cap: string, ko = false)}
  <button
    type="button"
    class="tile pj-t"
    class:ko={ko && n > 0}
    aria-pressed={filter === f}
    data-filter={f}
    onclick={() => toggle(f)}
  >
    <span class="tile-l">{label}</span>
    <span class="tile-n">
      {n}{#if of !== undefined}<span class="of">/{of}</span>{/if}
    </span>
    <span class="tile-cap"><span class="t">{cap}</span></span>
  </button>
{/snippet}

{#snippet figure(label: string, value: string, cap: string)}
  {@const [n, unit] = value.split(" ")}
  <div class="tile pj-t">
    <span class="tile-l">{label}</span>
    <span class="tile-n">
      {n}{#if unit}<span class="of">{unit}</span>{/if}
    </span>
    <span class="tile-cap"><span class="t">{cap}</span></span>
  </div>
{/snippet}

{#snippet health(r: ProjectRow)}
  {#if r.health === "problem"}
    <span class="pj-h ko" role="img" aria-label="needs a look: {r.problem ?? 'a problem'}" title={r.problem}>
      {@html icon("alert")}
    </span>
  {:else if r.health === "live"}
    <span class="pj-h">{@html trail()}</span>
  {:else}
    <span class="pj-h" role="img" aria-label={r.health === "up" ? "running" : "idle"}>
      <i class="dot" class:idle={r.health === "idle"}></i>
    </span>
  {/if}
{/snippet}

{#snippet meter(v: number, most: number, text: string)}
  <span class="mbar">
    <span class="meter" aria-hidden="true"><i style:width="{share(v, most)}%"></i></span><span class="v">{text}</span>
  </span>
{/snippet}

<header class="band"><h1>Projects</h1></header>

{#if data.error && !view}
  <p class="pj-err" data-testid="error">{data.error}</p>
{:else if view && t}
  <section class="pj-tiles" aria-label="Totals" data-testid="totals">
    {@render total("running", "Running", t.servicesUp, t.services, "services")}
    {@render total("worktrees", "Worktrees", t.worktreesUp, t.worktrees, "up")}
    {@render figure("Machines", String(t.machines), "in use")}
    {@render figure("CPU", t.measured ? cpus(t.cpu) : "–", "CPUs busy")}
    {@render figure("Memory", t.measured ? bytes(t.memUsed) : "–", "in use")}
    {@render total("failed", "Failed", t.failed, undefined, "down", true)}
    {@render total("advice", "Advice", t.advice, undefined, "waiting")}
  </section>

  <section class="card pj-card" aria-label="Projects">
    <div class="card-h">
      <h2>Projects <span class="n">{filter ? `${rows.length} of ${all.length}` : all.length}</span></h2>
      {#if filter}
        <button type="button" class="more" onclick={() => (filter = "")}>Show all</button>
      {/if}
    </div>
    {#if all.length === 0}
      <div class="empty">
        {@html icon("project", "ic", true)}
        <h3>No projects yet</h3>
        <p class="secondary">Run <code>displacer up</code> in a folder with a compose file.</p>
      </div>
    {:else if rows.length === 0}
      <p class="card-empty">{empty[filter]}</p>
    {:else}
      <div class="tbl pj-tbl">
        <div class="th" aria-hidden="true">
          <span></span>
          <span>Project</span>
          <span class="c-b">Branch</span>
          <span>Worktrees</span>
          <span>Services</span>
          <span>Machines</span>
          <span class="c-u">CPU</span>
          <span class="c-u">Memory</span>
          <span class="c-l">Last</span>
        </div>
        {#each rows as r (r.name)}
          {@const on = pinned.has(r.name)}
          <div class="tr" class:ko={r.health === "problem"} data-project={r.name}>
            <span class="pj-pin">
              <button
                type="button"
                class="ib"
                class:on
                aria-pressed={on}
                aria-label="{on ? 'Unpin' : 'Pin'} {r.name}"
                onclick={() => pins.toggle(r.name, !on)}
              >
                {@html icon("pin")}
              </button>
            </span>
            <a class="cell-name pj-open" href={paths.map(r.id)}>
              {@render health(r)}<span>{r.name}</span>
            </a>
            <span class="c-b mono ellip secondary">{r.branch ?? ""}</span>
            <span class="wcs">
              {#if r.worktrees}
                <WorktreeCells active={r.worktreesUp} total={r.worktrees} />
                <span class="mono"><b>{r.worktreesUp}</b><span class="of">/{r.worktrees}</span></span>
              {:else}
                <span class="secondary">none</span>
              {/if}
            </span>
            <span class="cell-num" class:pj-ko={r.failed > 0}>
              {#if r.failed}{@html icon("alert")}{/if}{#if r.services}<span>
                  <b>{r.servicesUp}</b><span class="of">/{r.services}</span>
                </span>{:else}<span class="secondary">none</span>{/if}
            </span>
            <span class="hms">
              {#each r.machines ?? [] as m (m.name)}
                <span class="hm" title={m.name}>{@html hostmark(m.host ?? "")}</span>
              {/each}
            </span>
            <span class="c-u">
              {#if r.measured}{@render meter(r.cpu, mostCPU, cpus(r.cpu))}{:else}<span class="secondary">–</span>{/if}
            </span>
            <span class="c-u">
              {#if r.measured}{@render meter(r.memUsed, mostMem, bytes(r.memUsed))}{:else}<span class="secondary">
                  –
                </span>{/if}
            </span>
            <span class="c-l mono secondary" title={r.lastWhat}>
              {r.last ? since(r.last, now) : "–"}
            </span>
          </div>
        {/each}
      </div>
    {/if}
  </section>
{/if}
