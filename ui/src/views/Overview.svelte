<!--
  @component
  Overview, the home page: what needs attention first, four stat tiles,
  who is working now, the projects, capacity, the machines (More room
  when this Mac is alone) and the quiet projects. overview.ts lays it
  out from what the shell reads; this draws it.
-->
<script lang="ts">
  import { agentmark, hostmark, icon, trail } from "../icons/icons";
  import Capacity from "../overview/Capacity.svelte";
  import CardHead from "../overview/CardHead.svelte";
  import { cells } from "../overview/format";
  import Hex from "../overview/Hex.svelte";
  import NoProject from "../overview/NoProject.svelte";
  import Skeleton from "../overview/Skeleton.svelte";
  import { overview } from "../overview/overview";
  import Tile from "../overview/Tile.svelte";
  import { pins } from "../shell/pins.svelte";
  import { paths } from "../shell/views";
  import { fleet, link } from "../stores/fleet.svelte";

  const d = $derived.by(() => {
    const info = fleet.info.value;
    const statuses = fleet.statuses.value?.statuses;
    if (!info || !statuses) return undefined;
    return overview({
      info,
      statuses,
      attention: fleet.attention.value,
      stats: fleet.stats.value,
      pins: pins.list,
      now: link.now,
    });
  });
  const error = $derived(fleet.info.error ?? fleet.statuses.error);
</script>

{#snippet hm(name: string, host: string)}<span class="hm" title={name}>{@html hostmark(host)}</span>{/snippet}
{#snippet keycap(a: { slug: string; name: string })}<span class="ag" title={a.name}>
    {@html agentmark(a.slug, a.name)}
  </span>{/snippet}

<header class="band"><h1>Overview</h1></header>
{#if !d}
  {#if error}<p class="card-empty" data-testid="error">{error}</p>{:else}<Skeleton />{/if}
{:else if d.none}
  <NoProject />
{:else}
  <div class="ov-grid" class:has-atn={d.attention.length} class:solo={d.solo}>
    {#if d.attention.length}
      <section class="card ko ov-atn" aria-label="Needs attention" data-testid="attention">
        <CardHead title="Needs attention" ko={d.attention.length} />
        <div class="rows">
          {#each d.attention as p (p.key)}
            <a class="row ov-pb" href={p.href}>
              {@html icon("alert")}
              <span class="pbs">
                {#if p.machine}{@render hm(p.subject, p.host)}{:else}{@html icon("project", "sb-pj", true)}{/if}
                <b>{p.subject}</b>
              </span>
              <span class="pbw">
                {#if p.branch}<span class="mono">{p.branch}</span>{" · "}{/if}{p.what}
              </span>
              <span class="pbt mono">{p.time}</span>
              {@html icon("chevron-right")}
            </a>
          {/each}
        </div>
      </section>
    {/if}

    <div class="tiles ov-tiles" class:three={d.tiles.length === 3} data-testid="tiles">
      {#each d.tiles as t (t.label)}<Tile {t} />{/each}
    </div>

    <section class="card ov-work" aria-label="Working now" data-testid="work">
      <CardHead title="Working now" n={d.work.length} more="Activity" href={paths.activity()} />
      {#if d.work.length}
        <div class="rows">
          {#each d.work as w (w.key)}
            <a class="row ov-wr" href={w.href}>
              <span class="agn">
                {@render keycap(w.agent)}{#if w.n > 1}<span class="n mono" aria-label="{w.n} agents">×{w.n}</span>{/if}
              </span>
              <span class="br mono">{w.branch}</span>
              <span class="live" class:said={!w.busy}>
                {#if w.busy}{@html trail(w.anim)}{/if}{#if w.live}<span>{w.live}</span>{/if}
              </span>
              <span class="pj">{w.project}</span>
              <span class="du mono">{w.since}</span>
            </a>
          {/each}
        </div>
      {:else}
        <p class="card-empty">No agent working</p>
      {/if}
    </section>

    <section class="card ov-proj" id="projects" aria-label="Projects" data-testid="projects">
      <CardHead title="Projects" n={d.all} more="All" href={paths.projects} />
      <div class="tbl ov-pt">
        <div class="th" aria-hidden="true">
          <span>Project</span><span>Agents</span><span>Worktrees</span><span>Running</span><span class="c-m">
            Machines
          </span>
        </div>
        {#each d.projects as p (p.name)}
          {@const c = cells(p.active, p.total)}
          <div class="tr">
            <a class="cell-name" href={p.href}>{@html icon("project", "sb-pj", true)}<span>{p.name}</span></a>
            <span class="ags">
              {#each p.agents as a, i (i)}{@render keycap(a)}{/each}{#if p.live}{@html trail()}{/if}
            </span>
            <span class="wcs">
              {#if c.cells.length}
                <svg
                  class="wc"
                  viewBox="0 0 {c.width.toFixed(1)} 12"
                  width={c.width.toFixed(1)}
                  height="12"
                  aria-hidden="true"
                >
                  {#each c.cells as h, i (i)}<polygon class={h.on ? "a" : "o"} points={h.points} />{/each}
                </svg>
              {/if}
              <span class="mono"><b>{p.active}</b><span class="of">/{p.total}</span></span>
            </span>
            <span class="cell-num"><b>{p.running}</b></span>
            <span class="hms c-m">
              {#each p.hosts as h (h.name)}{@render hm(h.name, h.host)}{/each}
            </span>
            <span class="acts">
              <button
                class="ib"
                class:on={p.pinned}
                type="button"
                aria-pressed={p.pinned}
                aria-label="{p.pinned ? 'Unpin' : 'Pin'} {p.name}"
                onclick={() => pins.set(p.name, !p.pinned)}
              >
                {@html icon("pin")}
              </button>
              <a class="ib" href={paths.activity(p.id)} aria-label="{p.name} Activity">{@html icon("activity")}</a>
              <a class="ib" href={p.href} aria-label="{p.name} Map">{@html icon("map")}</a>
            </span>
          </div>
        {/each}
      </div>
      {#if d.quiet.length}
        <a class="card-foot ov-more" href={paths.projects}>
          {@html icon("all-projects", "", true)}<span>{d.quiet.length} more</span>{@html icon("chevron-right")}
        </a>
      {/if}
    </section>

    {#if d.capacity.length}<Capacity resources={d.capacity} machines={d.capMachines} />{/if}

    {#if d.solo}
      <section class="card ov-room" aria-label="More room">
        <CardHead title="More room" />
        <div class="ov-roomb">
          <div class="ov-nx sm"><Hex /></div>
          <span class="ov-roomacts">
            <a class="btn" href={paths.addMachine}>Add a machine</a>
            {#if fleet.team.value?.teams}<a class="btn" href="{paths.team}#join">Join a team</a>{/if}
          </span>
        </div>
      </section>
    {:else}
      <section class="card ov-mach" aria-label="Machines" data-testid="machines">
        <CardHead title="Machines" n={d.machines.length} more="All" href={paths.machines} />
        <div class="rows">
          {#each d.machines as m (m.node)}
            <a class="row tight ov-mr" href={m.href}>
              {@render hm(m.name, m.host)}
              <span class="nm mono ellip">{m.name}</span>
              <span class="lk" class:ko={m.down}>
                {#if m.down}{@html icon("alert")}{:else}<i class="dot"></i>{/if}<span>{m.link}</span>
              </span>
              <span class="cores mono">{m.cores}</span>
              <span class="ct mono">{m.containers}</span>
            </a>
          {/each}
        </div>
      </section>
    {/if}

    {#if d.quiet.length}
      <section class="card ov-quiet" aria-label="Quiet">
        <CardHead title="Quiet" n={d.quiet.length} />
        <div class="ov-qg">
          {#each d.quiet as p (p.name)}
            <a class="qc" href={p.href}>
              {@html icon("project", "sb-pj", true)}<span class="qn">{p.name}</span>
              {#if p.hosts[0]}{@render hm(p.hosts[0].name, p.hosts[0].host)}{/if}
              <span class="qs mono">{p.running || ""}</span>
            </a>
          {/each}
        </div>
      </section>
    {/if}
  </div>
{/if}
