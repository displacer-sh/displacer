<!--
  @component
  Machines: the hub, four tiles, a card for each machine and the next
  steps a sparse page offers. With this Mac alone it's the empty state
  (Hero), with the poster line and the halftone, and its band has no
  button of its own. machines/model.ts lays it out from what the daemon
  says; this draws it. Set inert when a sheet, such as Add a machine,
  covers the page.
-->
<script lang="ts">
  import "../styles/machines.css";
  import { crescent, icon, trail } from "../icons/icons";
  import Card from "../machines/Card.svelte";
  import { hubGlyph, illustration } from "../machines/glyph";
  import Hero from "../machines/Hero.svelte";
  import { page } from "../machines/model";
  import { machineData } from "../machines/store.svelte";
  import { plural } from "../overview/format";
  import type { Place } from "../shell/views";
  import { paths } from "../shell/views";
  import { fleet } from "../stores/fleet.svelte";

  let { place: _place, inert = false }: { place: Place; inert?: boolean } = $props();

  $effect(() => machineData.start());

  const d = $derived.by(() => {
    const x = machineData.input;
    return x ? page(x) : undefined;
  });
  const error = $derived(fleet.info.error ?? fleet.statuses.error);

  let q = $state("");
  let find = $state<HTMLInputElement>();
  const query = $derived(q.trim().toLowerCase());
  const shown = $derived((d?.cards ?? []).filter((c) => !query || c.search.includes(query)));

  function keydown(ev: KeyboardEvent) {
    if (inert || !find || !(ev.metaKey || ev.ctrlKey) || ev.key !== "f") return;
    ev.preventDefault();
    find.focus();
    find.select();
  }
</script>

<svelte:window onkeydown={keydown} />

<header class="band">
  <h1>Machines</h1>
  {#if d && !d.solo}
    <div class="band-end">
      {#if d.cards.length > 2}
        <label class="find">
          {@html icon("search")}
          <input
            type="search"
            bind:this={find}
            bind:value={q}
            placeholder="Search {plural(d.cards.length, 'machine')}"
            aria-label="Search machines"
            aria-keyshortcuts="Meta+F"
          /><kbd>⌘F</kbd>
        </label>
      {/if}
      <a class="btn" href={paths.addMachine}>Add a machine</a>
    </div>
  {/if}
</header>

{#if !d}
  {#if error}<p class="card-empty" data-testid="error">{error}</p>{/if}
{:else if d.solo}
  <Hero personal={d.personal} />
  <section class="mx-sect" aria-label="This Mac">
    <h2 class="sec">This Mac<span class="n mono">1</span></h2>
    <div class="mx-cards one"><Card c={d.cards[0]!} /></div>
  </section>
{:else}
  <div class="mx" data-testid="machines">
    {#if d.hub && !query}
      <section class="card mx-hub" aria-label="hub">
        <span class="hubg">{@html hubGlyph()}{@html crescent("hub-cm")}</span>
        <div class="hb1"><b>hub</b><span class="mono secondary ellip">{d.hub.addr}</span></div>
        <div class="hkv">
          <span>
            <span class="lb">health</span>
            {#if d.hub.up}<span class="hl"><i class="dot"></i>up</span>
            {:else if d.hub.wait}<span class="hl cn">{@html trail()}connecting</span>
            {:else}<span class="hl ko">{@html icon("alert")}down</span>{/if}
          </span>
          {#if d.hub.team}<span><span class="lb">team</span><span class="mono">{d.hub.team}</span></span>{/if}
        </div>
      </section>
    {/if}

    {#if !query}
      <div class="mx-tiles" class:slim={d.two} data-testid="machine-tiles">
        <section class="card mx-tile t-up" aria-label="Machines up">
          <span class="tt">Machines up</span>
          <span class="big">{d.tiles.up}<span class="of"> / {d.tiles.of}</span></span>
          <span class="pips" aria-hidden="true">
            {#each d.tiles.pips as p, i (i)}
              {#if p === "dn"}<i class="p dn">{@html icon("alert")}</i>{:else}<i class="p {p}"></i>{/if}
            {/each}
          </span>
        </section>
        <section class="card mx-tile t-ct" aria-label="Containers">
          <span class="tt">Containers</span>
          <span class="big">{d.tiles.containers}</span>
        </section>
        <section class="card mx-tile t-mem" aria-label="Memory">
          <span class="tt">Memory</span>
          {#if d.tiles.memOf}
            <span class="big">{d.tiles.memUsed}<span class="of"> / {d.tiles.memOf} GB</span></span>
            <span class="segs">
              {#each d.tiles.segs as s, i (i)}
                <i class:free={s.free} style:flex="{s.flex} 1 0" title={s.name || undefined}>
                  {#if s.label}<b>{s.name}</b>{/if}
                </i>
              {/each}
            </span>
          {:else}<span class="big">—</span>{/if}
        </section>
        {#if d.hub && !d.two}
          <section class="card mx-tile t-rel" aria-label="Relayed now">
            <span class="tt">Relayed now</span>
            <span class="big">
              {#if d.tiles.relayed}{@html crescent("relay-cm")}{/if}{d.tiles.relayed}
            </span>
            <span class="sub mono ellip">{d.tiles.relayCap || "all direct"}</span>
          </section>
        {/if}
      </div>
    {/if}

    <section class="mx-sect" aria-label="Machines" hidden={!shown.length}>
      <h2 class="sec">Machines<span class="n mono">{shown.length}</span></h2>
      <div class="mx-cards" class:two={d.two}>
        {#each d.cards as c (c.id)}<Card {c} hidden={!shown.includes(c)} />{/each}
      </div>
    </section>

    {#if d.next.length && !query}
      <section class="mx-sect" aria-label="Next steps">
        <div class="mx-next">
          {#each d.next as n (n.title)}
            <span class="nx">
              {@html illustration(n.ill)}<b>{n.title}</b><a class="btn sm" href={n.href}>{n.button}</a>
            </span>
          {/each}
        </div>
      </section>
    {/if}
    {#if query && !shown.length}<p class="mx-none">No machine matches.</p>{/if}
  </div>
{/if}
