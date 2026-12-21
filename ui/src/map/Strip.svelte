<!-- @component
The worktree strip: main on its own as the base, then the project's
worktrees, each saying what it is (its branch, or its checkout), what it runs
of its own, and its coding agent. Folded, it's a strip of colour bars.
It stays open until its chevron or Escape closes it (views/Map.svelte). Worktrees
the daemon judged inactive are folded behind a count until the person shows them, which is
remembered per project; the filter always searches them all.
-->
<script lang="ts">
  import { post } from "../api/client";
  import type { MapWorktree } from "../api/gen/daemon";
  import { agentmark, hostmark, icon, trail } from "../icons/icons";
  import { toast } from "../shell/toast.svelte";
  import { paths } from "../shell/views";
  import { fleet } from "../stores/fleet.svelte";
  import { sync } from "./actions";
  import type { MapCanvas } from "./canvas";
  import { ALERT } from "./dom";
  import { count, second } from "./format";

  let {
    canvas,
    project,
    expanded,
    ontoggle,
    onopen,
  }: {
    canvas: MapCanvas | null;
    project: string;
    expanded: boolean;
    ontoggle: () => void;
    onopen: () => void;
  } = $props();

  const EXPLAINED = "map-worktrees";
  const view = $derived.by(() => {
    if (!canvas) return null;
    void canvas.S.ui.rev;
    const D = canvas.S.D;
    return D ? { id: D.id, worktrees: D.worktrees ?? [], idle: D.idle } : null;
  });
  const sel = $derived(canvas?.S.ui.sel ?? "main");
  const main = $derived(view?.worktrees.find((w) => w.main));
  const others = $derived(view?.worktrees.filter((w) => !w.main) ?? []);
  const total = $derived(others.length + (view?.idle ?? 0));
  const stale = $derived(others.filter((w) => w.stale).length);
  let q = $state("");
  const staleKey = $derived("displacer-map-stale:" + project);
  let showStale = $state(false);
  $effect(() => {
    showStale = readStale(staleKey);
  });
  let closed = $state(false);
  const explained = $derived(closed || (fleet.prefs.value?.dismissed ?? []).includes(EXPLAINED));
  let syncing = $state<string | null>(null);

  const match = (w: MapWorktree) => {
    const f = q.trim().toLowerCase();
    if (!f) return w.main || showStale || !w.stale || w.key === sel;
    return w.main || w.branch.toLowerCase().includes(f) || w.key.toLowerCase().includes(f);
  };

  function readStale(key: string): boolean {
    try {
      return localStorage.getItem(key) === "1";
    } catch {
      return false;
    }
  }

  function toggleStale() {
    showStale = !showStale;
    try {
      localStorage.setItem(staleKey, showStale ? "1" : "0");
    } catch {
      /* storage is unavailable: the choice lasts this page only */
    }
  }

  async function dismiss() {
    closed = true;
    try {
      await post("/v1/prefs", { dismiss: EXPLAINED });
    } catch {
      /* the note stays hidden on this page all the same */
    }
  }

  async function doSync(e: MouseEvent, w: MapWorktree) {
    e.preventDefault();
    e.stopPropagation();
    syncing = w.instance;
    const r = await sync(w.instance);
    syncing = null;
    toast(r.ok ? "ok" : "bad", r.ok ? r.text : "Sync: " + r.text, r.notes);
  }

  function click(e: MouseEvent) {
    if (!expanded && (e.target as Element).closest(".wt")) {
      e.preventDefault();
      onopen();
    }
  }
</script>

{#snippet hex(cls: string)}
  <svg class="hx6 {cls}" viewBox="0 0 12 12" aria-hidden="true">
    <polygon points="6.00,1.40 9.98,3.70 9.98,8.30 6.00,10.60 2.02,8.30 2.02,3.70" />
  </svg>
{/snippet}

{#snippet row(w: MapWorktree)}
  <label
    class="wt hue-{w.hue}"
    class:main={w.main}
    class:stale={w.stale}
    data-key={w.key}
    hidden={!match(w)}
    title={w.staleReason ?? null}
  >
    <input
      class="sr"
      type="radio"
      name="map-wt"
      value={w.key}
      checked={w.key === sel}
      onchange={() => canvas?.select(w.key)}
    />
    <span class="bar"></span>
    <span class="br">{w.main ? w.branch : w.key}</span>
    <span class="end">
      {#if !w.main}
        {#if w.own}<span
            class="n own"
            role="img"
            title={count(w.own, "own copy", "own copies")}
            aria-label={count(w.own, "own copy", "own copies")}
          >
            {@html icon("fork")}{w.own}
          </span>{/if}
        <span
          class="n"
          role="img"
          title={count(w.uses.length, "container")}
          aria-label={count(w.uses.length, "container")}
        >
          {@render hex("mn")}{w.uses.length}
        </span>
      {/if}
      {#if w.sync}
        <button
          class="wsync"
          type="button"
          disabled={syncing === w.instance}
          title="Sync {count(w.sync, 'change')} (displacer sync)"
          aria-label="Sync {w.branch}"
          onclick={(e) => doSync(e, w)}
        >
          {@html icon("sync")}<span>{w.sync}</span>
        </button>
      {/if}
      {#if w.problem}<span class="ko" role="img" aria-label={w.problem}>{@html ALERT}</span>{/if}
      {#if w.live}{@html trail()}{/if}
    </span>
    <span class="sub">
      {#if w.main}
        <span class="runs" role="img" aria-label={count(w.own, "container")} title={count(w.own, "container")}>
          <span class="n">{@render hex("mn")}{w.own}</span>
        </span>
        <span class="hosts">
          {@html (w.marks ?? [])
            .filter((m, i, a) => a.indexOf(m) === i)
            .map(hostmark)
            .join("")}
        </span>
      {:else}
        {#if w.agent}<span class="agm">{@html agentmark(w.agent.slug, w.agent.name)}</span>{/if}
        <span class="what" title={w.dir ?? ""}>{second(w)}</span>
      {/if}
    </span>
  </label>
{/snippet}

<nav class="wts" aria-label="Worktrees" onclickcapture={click}>
  <header class="band whead">
    <h1>{project}</h1>
    <button class="wt-tog" type="button" aria-label="Worktrees" aria-expanded={expanded} onclick={ontoggle}>
      {@html icon("chevron-right")}
    </button>
  </header>
  {#if view && view.worktrees.length + view.idle >= 5}
    <label class="wfilter">
      {@html icon("search")}<input
        type="search"
        placeholder="Filter"
        aria-label="Filter worktrees"
        bind:value={q}
      /><span class="fn">{view.worktrees.length + view.idle}</span>
    </label>
  {/if}
  {#if view}
    <div class="wlist" role="radiogroup" aria-label="Worktree shown">
      {#if main}
        <div class="wsec">Base</div>
        {@render row(main)}
      {/if}
      <div class="wsec">Worktrees<span class="wn">{total}</span></div>
      {#if !explained && total}
        <p class="wexp">
          <span>Each worktree runs its own copy of what it changed. The rest comes from main.</span>
          <button class="ib" type="button" aria-label="Dismiss" title="Dismiss" onclick={dismiss}>
            {@html icon("x")}
          </button>
        </p>
      {/if}
      {#each others as w (w.key)}{@render row(w)}{/each}
      {#if !total}
        <div class="wt none">
          <span class="bar"></span><span class="br">No worktrees</span><span class="sub">
            Agents' worktrees show here
          </span>
        </div>
      {/if}
      {#if stale && !q.trim()}
        <button class="wt fold wstale" type="button" aria-expanded={showStale} onclick={toggleStale}>
          <span class="chev">{@html icon("chevron-right")}</span><span>
            {showStale ? "Hide inactive" : count(stale, "inactive worktree")}
          </span>
        </button>
      {/if}
      {#if view.idle}
        <a class="wt fold" href={paths.activity(view.id)}>
          <span class="chev">{@html icon("chevron-right")}</span><span>{view.idle} idle</span>
        </a>
      {/if}
    </div>
  {/if}
</nav>
