<!-- @component
The Map: a project's containers on its machines, the worktree strip beside
it, and the cards for what's picked. The canvas draws itself (map/canvas.ts)
into the elements here. This frame shows the strip, the cards and the
controls from what the canvas says. Each new answer goes to the canvas, which
skips one whose version it has drawn.
-->
<script lang="ts">
  import { onMount, untrack } from "svelte";
  import type { MapView, StreamMessage } from "../api/gen/daemon";
  import { crescent, icon } from "../icons/icons";
  import { MapCanvas } from "../map/canvas";
  import Cards from "../map/Cards.svelte";
  import Offline from "../map/Offline.svelte";
  import type { Els } from "../map/scene.svelte";
  import Strip from "../map/Strip.svelte";
  import { paths, projectOf } from "../shell/views";
  import { fleet } from "../stores/fleet.svelte";
  import { Resource } from "../stores/resource.svelte";

  let { id }: { id: string } = $props();

  const changed = (m: StreamMessage) => m.type === "event" || (m.type === "snapshot" && (m.changed?.length ?? 0) > 0);
  const res = untrack(() => new Resource<MapView>(`/app/v1/map/${encodeURIComponent(id)}`, changed));

  const els = {} as Els;
  let canvas = $state<MapCanvas | null>(null);
  const ui = $derived(canvas?.S.ui);
  const narrow = () => innerWidth < 1100;
  let folded = $state(narrow());
  let pop = $state(false);

  onMount(() => {
    const c = new MapCanvas(els, id);
    const stop = c.start();
    const stopRes = res.start();
    canvas = c;
    window.displacerMap = c.hooks();
    let was = narrow();
    const resize = () => {
      if (narrow() === was) return;
      was = narrow();
      folded = was;
      pop = false;
    };
    addEventListener("resize", resize);
    return () => {
      stop();
      stopRes();
      removeEventListener("resize", resize);
      delete window.displacerMap;
    };
  });

  let first = true;
  $effect(() => {
    const v = res.value;
    if (!v || !canvas) return;
    untrack(() => {
      canvas!.receive(v);
      if (first) {
        first = false;
        const svc = new URLSearchParams(location.search).get("service");
        if (svc) canvas!.pickService(svc);
      }
    });
  });

  function toggle() {
    if (narrow()) pop = !pop;
    else folded = !folded;
  }
  // Escape closes the worktree panel: from inside it, and when it floats
  // over a narrow window from anywhere that has no Escape of its own (a
  // picked card, a dialog, the filter). A click elsewhere leaves it open.
  // Capture runs before the map's own Escape clears the picked card.
  function escape(e: KeyboardEvent) {
    const t = e.target as Element;
    if (e.key !== "Escape" || !(pop || !folded) || t.closest?.("input[type=search]")) return;
    if (document.querySelector("dialog[open]")) return;
    const inside = !!t.closest?.(".wts");
    if (!inside && !(pop && t === document.body && !canvas?.S.picked)) return;
    if (pop) pop = false;
    else folded = true;
  }
</script>

<svelte:document onkeydowncapture={escape} />

<div class="map" class:wt-c={folded} class:wt-pop={pop} bind:this={els.root} data-testid="map">
  <Strip
    {canvas}
    project={projectOf(id)}
    expanded={!folded || pop}
    ontoggle={toggle}
    onopen={() => folded && !pop && (pop = true)}
  />
  <div class="canvas" bind:this={els.canvas} role="application" aria-label="Map of {projectOf(id)}">
    <div class="world" bind:this={els.world}>
      <svg class="layer" aria-hidden="true" bind:this={els.layer}>
        <defs bind:this={els.defs}></defs>
        <path class="ground" fill="url(#gpat-out)" fill-rule="evenodd" bind:this={els.grid} />
        <g class="bands" bind:this={els.bands}></g>
        <path class="terr" bind:this={els.terr} />
        <rect class="gridr-in" fill="url(#gpat-in)" clip-path="url(#tclip)" bind:this={els.gridIn} />
        <g class="glow" bind:this={els.glow}></g>
        <g class="flash" bind:this={els.flash}></g>
        <g class="trail" bind:this={els.trail}></g>
        <path class="terr-edge" bind:this={els.terrEdge} />
        <path class="terr-down" bind:this={els.terrDown} />
        <path class="inv-edge" bind:this={els.invEdge} />
        <path class="slot" bind:this={els.slots} />
        <g class="targets" bind:this={els.targets}></g>
        <path class="tie" bind:this={els.tie} />
      </svg>
      <svg class="layer mlinks" aria-hidden="true" bind:this={els.mlinks}>
        <path class="sampler" bind:this={els.sampler} />
      </svg>
      <svg class="layer lines" aria-hidden="true" bind:this={els.lines}></svg>
      <div class="tiles" bind:this={els.tiles}></div>
      <button class="hub" type="button" hidden bind:this={els.hub}>
        <span class="hin">{@html crescent("hub-cm")}<b></b><s></s></span>
      </button>
      <div class="labels" bind:this={els.labels}></div>
      <div class="invite" role="group" aria-label="Add a machine" hidden bind:this={els.invite}>
        <span class="ig">{@html icon("machines")}</span>
        <a class="btn" href={paths.addMachine}>{@html icon("new")}Add a machine</a>
        {#if fleet.team.value?.teams}<a class="btn" href={paths.team}>{@html icon("team")}Join a team</a>{/if}
      </div>
      <div class="ztag" hidden bind:this={els.ztag}></div>
    </div>

    {#if canvas}<Cards {canvas} /><Offline {canvas} />{/if}

    <div class="ctl" role="toolbar" aria-label="Map view">
      <button type="button" title="Zoom in (+)" aria-label="Zoom in" onclick={() => canvas?.zoom("in")}>
        {@html icon("zoom-in")}
      </button>
      <button type="button" title="Zoom out (−)" aria-label="Zoom out" onclick={() => canvas?.zoom("out")}>
        {@html icon("zoom-out")}
      </button>
      <button type="button" title="Fit to view (0)" aria-label="Fit to view" onclick={() => canvas?.zoom("fit")}>
        {@html icon("fit")}
      </button>
      <button
        type="button"
        class="pct"
        title="Reset to 100%"
        aria-label="Zoom 100%, reset"
        onclick={() => canvas?.zoom("reset")}
      >
        {ui?.pct ?? 100}%
      </button>
    </div>
    {#if !ui?.drawn}
      <p class="map-wait" role="status">{res.error ?? "Laying out the map…"}</p>
    {/if}
  </div>
</div>
