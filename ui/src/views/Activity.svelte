<!--
  @component
  Activity: every project's (/activity) or one's (/p/{id}/activity). One
  toolbar (the title, the FilterBar, the range and the grouping), a
  histogram of events, the sessions as rows, and the selected session's
  panel: a side column when the content is at least 1000 wide, a sheet
  over the list below that. Sessions are grouped here from the daemon's
  structured events (activity/sessions.ts).

  One live trail animates at a time: the open panel's, else the first live
  row's. Once the first page is in, the range widens to hold the newest
  session, and a session is selected: the one the address names, else the
  newest failure in range when there's room beside the list. A selection
  the filters hide is dropped. The sheet only slides once the page has
  painted, and opening the FilterBar closes it, since it covers the bar.
-->
<script lang="ts">
  import { onMount, untrack } from "svelte";
  import "../activity/activity.css";
  import { History } from "../activity/data.svelte";
  import FilterBar from "../activity/FilterBar.svelte";
  import {
    inRange,
    matchText,
    matchTokens,
    presets,
    rangeStart,
    type Group,
    type Preset,
    type Token,
  } from "../activity/filter";
  import Histogram from "../activity/Histogram.svelte";
  import List from "../activity/List.svelte";
  import { agentHTML, emptyAgents } from "../activity/marks";
  import { itemOf, type Fleet } from "../activity/model";
  import Panel from "../activity/Panel.svelte";
  import { quiet, sessionsOf } from "../activity/sessions";
  import { dayShort, hm, MIN } from "../activity/view";
  import { icon } from "../icons/icons";
  import type { Place } from "../shell/views";
  import { paths } from "../shell/views";
  import { fleet } from "../stores/fleet.svelte";

  let { place }: { place: Place } = $props();
  const project = untrack(() => place.project);
  const global = !project;
  const hist = new History(project);

  let now = $state(Date.now());
  let root = $state<HTMLElement>();
  let width = $state(0);
  let filterBar: FilterBar;
  let ready = $state(false);

  let tokens = $state<Token[]>([]);
  let text = $state("");
  let preset = $state<Preset>("24h");
  let brush = $state<[number, number] | null>(null);
  let group = $state<Group>("day");
  let sel = $state<string | null>(null);
  let menu = $state<"" | "range" | "group">("");
  const groupings: [Group, string][] = [
    ["day", "Day"],
    ["wt", "Worktree"],
    ["none", "None"],
  ];

  const side = $derived(width >= 1000);
  const view = $derived<Fleet>({
    info: fleet.info.value,
    statuses: fleet.statuses.value?.statuses ?? {},
    agents: hist.agents,
    services: hist.services,
  });
  const sessions = $derived(
    sessionsOf(
      [...hist.events, ...hist.calls],
      fleet.info.value?.codingAgents ?? [],
      fleet.info.value?.projects ?? [],
      now,
    ),
  );
  const items = $derived(sessions.map((s) => itemOf(s, view, now)));
  let showQuiet = $state(false);
  const matched = $derived(items.filter((it) => matchTokens(it, tokens) && matchText(it, text)));
  const filtered = $derived(showQuiet ? matched : matched.filter((it) => !quiet(it.s)));
  const start = $derived(rangeStart(preset, now, hist.look));
  const range = $derived<[number, number]>(brush ?? [start, now]);
  const visible = $derived(filtered.filter((it) => inRange(it, range[0], range[1])));
  const quietN = $derived(
    showQuiet ? 0 : matched.filter((it) => quiet(it.s) && inRange(it, range[0], range[1])).length,
  );
  const selected = $derived(items.find((it) => it.id === sel));
  const lookOffered = $derived(!!hist.look && hist.look > now - 180 * MIN);
  const day = (t: number) => (new Date(t).toDateString() === new Date(now).toDateString() ? "" : dayShort(t) + " ");
  const rangeLabel = $derived(
    brush ? `${day(brush[0])}${hm(brush[0])} – ${brush[1] >= now ? "now" : hm(brush[1])}` : presets[preset].label,
  );
  const reduced = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
  const anim = $derived(
    reduced ? "" : selected?.out === "live" ? selected.id : (visible.find((it) => it.out === "live")?.id ?? ""),
  );

  onMount(() => {
    const stop = hist.start();
    const tick = setInterval(() => (now = Date.now()), 20_000);
    const t = setTimeout(() => (ready = true), 400);
    return () => {
      stop();
      clearInterval(tick);
      clearTimeout(t);
    };
  });

  let started = false;
  $effect(() => {
    if (!hist.loaded || started) return;
    started = true;
    untrack(() => {
      now = hist.now;
      const first = items[0];
      if (first && first.s.t1 < now - presets["24h"].back) preset = "7d";
      const want = decodeURIComponent(location.hash.slice(1));
      const wanted = items.find((it) => it.id === want);
      if (wanted && quiet(wanted.s)) showQuiet = true;
      if (wanted) sel = want;
      else if (side) sel = items.find((it) => it.out === "failed" && it.s.t0 >= start)?.id ?? null;
    });
  });

  $effect(() => {
    if (sel && hist.loaded && !visible.some((it) => it.id === sel)) untrack(() => (sel = null));
  });

  function select(id: string | null, focus = true): void {
    sel = id;
    if (!id || !focus) return;
    const r = root?.querySelector<HTMLElement>(`.av-r[data-id="${CSS.escape(id)}"]`);
    r?.focus({ preventScroll: true });
    r?.scrollIntoView({ block: "nearest" });
  }
  function step(d: number): void {
    const ids = [...(root?.querySelectorAll<HTMLElement>(".av-r") ?? [])].map((r) => r.dataset.id!);
    if (!ids.length) return;
    const i = sel ? ids.indexOf(sel) : -1;
    select(ids[Math.max(0, Math.min(ids.length - 1, i < 0 ? 0 : i + d))]!);
  }
  function clear(): void {
    tokens = [];
    text = "";
    brush = null;
  }
  function choose(p: Preset): void {
    preset = p;
    brush = null;
    menu = "";
  }

  function keydown(ev: KeyboardEvent): void {
    const t = ev.target as HTMLElement;
    if (ev.key === "Escape") {
      if (filterBar?.isOpen() || menu) {
        filterBar?.close();
        menu = "";
      } else if (sel) select(null);
      else brush = null;
      return;
    }
    if ((ev.metaKey || ev.ctrlKey) && ev.key.toLowerCase() === "f") {
      ev.preventDefault();
      filterBar?.focus();
      return;
    }
    if (ev.metaKey || ev.ctrlKey || ev.altKey) return;
    if (t.closest?.("input, textarea, select, .av-bins, .pop")) return;
    if (ev.key === "ArrowDown" || ev.key === "ArrowUp") {
      ev.preventDefault();
      step(ev.key === "ArrowDown" ? 1 : -1);
    }
  }
</script>

<svelte:window onkeydown={keydown} />
<svelte:document
  onclick={(ev) => {
    if (!(ev.target as Element).closest?.(".av-dd")) menu = "";
  }}
/>

<div
  class="av"
  class:av-empty={hist.loaded && !items.length}
  class:av-side={side}
  class:open={!!selected}
  class:ready
  bind:this={root}
  bind:clientWidth={width}
  data-testid="activity"
>
  <div class="av-lc">
    <header class="band">
      <h1>Activity</h1>
      <FilterBar
        bind:this={filterBar}
        bind:tokens
        bind:text
        {items}
        fleet={view}
        {global}
        onopen={() => {
          menu = "";
          if (!side && sel) select(null, false);
        }}
      />
      <div class="av-tbr av-busy">
        <div class="av-dd" class:open={menu === "range"} class:set={!!brush}>
          <button
            class="av-ctl"
            type="button"
            aria-haspopup="menu"
            aria-expanded={menu === "range"}
            onclick={() => (menu = menu === "range" ? "" : "range")}
          >
            {@html icon("clock")}<span class="av-rngl">{rangeLabel}</span>{@html icon("chevron-down")}
          </button>
          <button class="av-ctlx" type="button" aria-label="Clear range" onclick={() => (brush = null)}>
            {@html icon("x")}
          </button>
          <div class="pop menu av-rp" class:open={menu === "range"} role="menu" aria-label="Time range">
            {#each Object.entries(presets) as [k, p] (k)}
              {#if k !== "look" || lookOffered}
                <button
                  class="mi"
                  type="button"
                  role="menuitemradio"
                  aria-checked={!brush && preset === k}
                  onclick={() => choose(k as Preset)}
                >
                  <span>{p.label}</span>{#if k === "look"}<span class="mik">{hm(hist.look)}</span>{/if}
                </button>
              {/if}
            {/each}
            <div class="av-rpc">
              <span class="av-rpf"><i>From</i><b>{day(range[0])}{hm(range[0])}</b></span>
              <span class="av-rpf"><i>To</i><b>{range[1] >= now ? "now" : hm(range[1])}</b></span>
            </div>
          </div>
        </div>
        <div class="av-dd" class:open={menu === "group"}>
          <button
            class="av-ctl"
            type="button"
            aria-haspopup="menu"
            aria-expanded={menu === "group"}
            onclick={() => (menu = menu === "group" ? "" : "group")}
          >
            {@html icon("group")}<span>{{ day: "Day", wt: "Worktree", none: "None" }[group]}</span>{@html icon(
              "chevron-down",
            )}
          </button>
          <div class="pop menu av-gp" class:open={menu === "group"} role="menu" aria-label="Group by">
            {#each groupings as [g, l] (g)}
              <button
                class="mi"
                type="button"
                role="menuitemradio"
                aria-checked={group === g}
                onclick={() => {
                  group = g;
                  menu = "";
                }}
              >
                <span>{l}</span>
              </button>
            {/each}
          </div>
        </div>
      </div>
    </header>

    <Histogram
      items={filtered}
      {start}
      {now}
      step={presets[preset].step}
      look={hist.look}
      bind:brush
      label={rangeLabel}
    />

    <div class="av-tbl av-busy" role="grid" aria-label="Sessions">
      <div class="av-th" role="row">
        <span>Worktree</span><span>Changes</span><span class="rt c-n">Events</span><span></span><span class="rt">
          Duration
        </span><span class="rt">Start</span>
      </div>
      <List
        items={visible}
        {group}
        look={hist.look}
        {global}
        {sel}
        {anim}
        onselect={(id) => select(sel === id ? null : id)}
        more={hist.more}
        loading={hist.loading}
        onolder={() => hist.older()}
      />
      {#if quietN || showQuiet}
        <div class="av-quiet" data-testid="quiet">
          {#if showQuiet}
            <span class="secondary">Showing sessions that changed nothing.</span>
          {:else}
            <span class="secondary">
              {quietN}
              {quietN === 1 ? "session" : "sessions"} changed nothing: an agent connecting or a project starting again.
            </span>
          {/if}
          <button class="btn sm" type="button" onclick={() => (showQuiet = !showQuiet)}>
            {showQuiet ? "Hide them" : "Show them"}
          </button>
        </div>
      {/if}
      {#if !visible.length && !quietN && items.length}
        <div class="av-none on">
          <b>No sessions</b><button class="btn sm" type="button" onclick={clear}>Clear filters</button>
        </div>
      {/if}
    </div>

    {#if hist.error && !hist.loaded}
      <p class="av-err" role="alert">{hist.error}</p>
    {/if}

    <div class="av-blank">
      <div class="av-stack">
        {#each emptyAgents as m (m.title)}<span class="av-ag">{@html agentHTML(m)}</span>{/each}
        <span class="av-ag">{@html icon("person")}</span>
      </div>
      <h2>No sessions yet</h2>
      <p class="secondary">A session starts when a coding agent connects, or when you move or change a service.</p>
      <a class="btn" href={paths.settings}>{@html icon("agent")}Connect an agent</a>
    </div>
  </div>

  <Panel
    it={selected}
    {global}
    anim={!!selected && anim === selected.id}
    onprev={() => step(-1)}
    onnext={() => step(1)}
    onclose={() => select(null)}
  />
</div>
