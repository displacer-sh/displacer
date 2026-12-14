<!--
  @component
  Capacity: the CPU and memory free across this person's machines. Each
  opens its machines on hover or focus; a click keeps it open until a
  click elsewhere or Escape.
-->
<script lang="ts">
  import { hostmark, icon } from "../icons/icons";
  import { place } from "../shell/popover";
  import CardHead from "./CardHead.svelte";
  import { num, pct, plural } from "./format";
  import type { Resource } from "./machines";

  let { resources, machines }: { resources: Resource[]; machines: number } = $props();

  const pops: Record<string, HTMLElement> = {};
  const openers: Record<string, HTMLElement> = {};
  const timers: Record<string, ReturnType<typeof setTimeout>> = {};
  let pinned = $state("");
  let open = $state("");

  function show(key: string) {
    clearTimeout(timers[key]);
    const p = pops[key];
    const o = openers[key];
    if (!p || !o) return;
    for (const k of Object.keys(pops)) if (k !== key) hide(k, true);
    if (!p.matches(":popover-open")) p.showPopover();
    place(p, o.getBoundingClientRect(), "bottom-start");
    open = key;
  }

  function hide(key: string, now = false) {
    clearTimeout(timers[key]);
    const go = () => {
      if (pinned === key && !now) return;
      if (pops[key]?.matches(":popover-open")) pops[key]!.hidePopover();
      if (open === key) open = "";
      if (pinned === key) pinned = "";
    };
    if (now) go();
    else timers[key] = setTimeout(go, 120);
  }

  function click(key: string) {
    pinned = pinned === key ? "" : key;
    show(key);
  }

  function keydown(ev: KeyboardEvent, key: string) {
    if (ev.key === "Enter" || ev.key === " ") {
      ev.preventDefault();
      click(key);
    }
  }

  $effect(() => {
    const away = (ev: MouseEvent) => {
      const t = ev.target as Element | null;
      if (!pinned || t?.closest(".res, .cap-pop")) return;
      hide(pinned, true);
    };
    const esc = (ev: KeyboardEvent) => {
      if (ev.key === "Escape") for (const k of Object.keys(pops)) hide(k, true);
    };
    document.addEventListener("click", away);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("click", away);
      document.removeEventListener("keydown", esc);
      for (const t of Object.values(timers)) clearTimeout(t);
    };
  });
</script>

<section class="card ov-cap" aria-label="Capacity">
  <CardHead title="Capacity" n={plural(machines, "machine")} />
  {#each resources as r (r.key)}
    <div
      class="res"
      tabindex="0"
      role="button"
      aria-haspopup="dialog"
      aria-expanded={open === r.key}
      aria-label="{r.label}: {num(r.free)} of {num(r.total)} {r.unit} free"
      bind:this={openers[r.key]}
      onmouseenter={() => !pinned && show(r.key)}
      onmouseleave={() => hide(r.key)}
      onfocus={() => !pinned && show(r.key)}
      onblur={() => hide(r.key)}
      onclick={() => click(r.key)}
      onkeydown={(ev) => keydown(ev, r.key)}
    >
      <span class="res-l">
        <span>{r.label}</span><span class="res-f">
          <b>{num(r.free)}</b><span class="of">{` / ${num(r.total)} ${r.unit} free`}</span>
        </span>
      </span>
      <span class="meter" aria-hidden="true"><i style:width={pct(r.used)}></i></span>
    </div>
    <div
      class="pop cap-pop"
      id="pop-{r.key}"
      popover="manual"
      role="dialog"
      tabindex="-1"
      aria-label="{r.label} by machine"
      bind:this={pops[r.key]}
      onmouseenter={() => clearTimeout(timers[r.key])}
      onmouseleave={() => hide(r.key)}
    >
      <div class="pop-l">
        {#each r.rows as c (c.node)}
          <a class="cap-r" href={c.href}>
            <span class="hm" title={c.name}>{@html hostmark(c.host)}</span>
            <span class="cap-n mono">
              {c.name}<span class="pc" title="{c.containers} containers">{@html icon("container")}{c.containers}</span>
            </span>
            <span class="meter"><i style:width={pct(c.used)}></i></span>
            <span class="cap-f mono"><b>{num(c.free)}</b><span class="of">{` / ${num(c.total)}`}</span></span>
          </a>
        {/each}
      </div>
      <div class="cap-t">
        <span></span><span class="cap-n">{plural(r.rows.length, "machine")}</span><span></span>
        <span class="cap-f mono">
          <b>{num(r.free)}</b><span class="of">{` / ${num(r.total)} ${r.unit} free`}</span>
        </span>
      </div>
    </div>
  {/each}
</section>
