<!--
  @component
  The histogram: events per interval over the range (failed red, live
  tangerine). Drag across it to brush a range; the arrow keys step one.
  Heights go through the style directive (the CSSOM), never markup.
-->
<script lang="ts">
  import { binsOf } from "./filter";
  import type { Item } from "./model";
  import { dayShort, hm, MIN } from "./view";

  let {
    items,
    start,
    now,
    step,
    look,
    brush = $bindable(),
    label,
  }: {
    items: Item[];
    start: number;
    now: number;
    step: number;
    look: number;
    brush: [number, number] | null;
    label: string;
  } = $props();

  let height = $state(58);
  let hover = $state(-1);
  let drag: number | null = null;

  const chart = $derived(binsOf(items, start, now, step));
  const bins = $derived(chart.bins);
  const W = $derived(chart.w);
  const max = $derived(Math.max(4, ...bins.map((b) => b.ok + b.ko + b.go)));
  const H = $derived(Math.max(20, height - 4));
  const px = (v: number) => (v ? Math.max(2, Math.round((v / max) * H)) : 0);
  const x = (t: number) => ((t - W[0]) / (W[1] - W[0])) * 100;
  const tickLabel = (t: number) => (step === 360 ? `${dayShort(t)} ${new Date(t).getDate()}` : hm(t));
  const ticks = $derived.by(() => {
    const every = ({ 5: 15, 10: 30, 30: 180, 360: 1440 }[step] ?? 180) * MIN;
    const tz = new Date(W[0]).getTimezoneOffset() * MIN;
    const out: number[] = [];
    for (let t = Math.ceil((W[0] - tz + (W[1] - W[0]) * 0.07) / every) * every + tz; t < W[1] - every * 0.6; t += every)
      out.push(t);
    return out;
  });
  const lookShown = $derived(!!look && look > W[0] && step < 360);
  const out = (i: number) => !!brush && (bins[i]!.t + step * MIN <= brush[0] || bins[i]!.t >= brush[1]);

  function binAt(ev: PointerEvent): number {
    const r = (ev.currentTarget as HTMLElement).getBoundingClientRect();
    return Math.max(0, Math.min(bins.length - 1, Math.floor(((ev.clientX - r.left) / r.width) * bins.length)));
  }
  function setBrush(i: number, j: number): void {
    brush = [bins[Math.min(i, j)]!.t, Math.min(now, bins[Math.max(i, j)]!.t + step * MIN)];
  }
  function keydown(ev: KeyboardEvent): void {
    if (ev.key !== "ArrowLeft" && ev.key !== "ArrowRight") return;
    ev.preventDefault();
    ev.stopPropagation();
    let i = brush ? Math.floor((brush[0] - W[0]) / (step * MIN)) : bins.length;
    i = Math.max(0, Math.min(bins.length - 1, i + (ev.key === "ArrowLeft" ? -1 : 1)));
    setBrush(i, i);
  }
</script>

<section class="av-hg av-busy" aria-label="Events over time">
  <div class="av-hgb" bind:clientHeight={height}>
    {#if brush}
      <div
        class="av-band on"
        style:left="{x(Math.max(brush[0], W[0]))}%"
        style:width="{x(Math.min(brush[1], W[1])) - x(Math.max(brush[0], W[0]))}%"
      ></div>
    {/if}
    <div
      class="av-bins"
      tabindex="0"
      role="slider"
      aria-label="Time range"
      aria-valuetext={label}
      aria-valuenow={brush ? brush[0] : W[0]}
      data-testid="histogram"
      onpointerdown={(ev) => {
        drag = binAt(ev);
        (ev.currentTarget as HTMLElement).setPointerCapture(ev.pointerId);
        setBrush(drag, drag);
      }}
      onpointermove={(ev) => {
        hover = binAt(ev);
        if (drag !== null) setBrush(drag, hover);
      }}
      onpointerleave={() => (hover = -1)}
      onpointerup={() => (drag = null)}
      onkeydown={keydown}
    >
      {#each bins as b, i (b.t)}
        <span class="bin" class:z={!(b.ok + b.ko + b.go)} class:out={out(i)} class:hv={i === hover}>
          <span class="bk">
            {#if b.go}<i class="go" style:height="{px(b.go)}px"></i>{/if}
            {#if b.ko}<i class="ko" style:height="{px(b.ko)}px"></i>{/if}
            {#if b.ok}<i style:height="{px(b.ok)}px"></i>{/if}
          </span>
        </span>
      {/each}
    </div>
    {#if lookShown}
      <div class="av-look" class:lft={x(look) > 80} style:left="{x(look)}%"><b>Last looked</b></div>
    {/if}
    {#if hover >= 0 && bins[hover]}
      {@const b = bins[hover]!}
      {@const n = b.ok + b.ko + b.go}
      <div class="av-rd on" aria-hidden="true" style:left="{((hover + 0.5) / bins.length) * 100}%">
        <b>{hm(b.t)}</b><span>{n} event{n === 1 ? "" : "s"}</span>
        {#if b.ko}<span class="ko">{b.ko} failed</span>{/if}
        {#if b.go}<span class="go">{b.go} live</span>{/if}
      </div>
    {/if}
  </div>
  <div class="av-ax" aria-hidden="true">
    <span class="a0">{tickLabel(W[0])}</span>
    {#each ticks as t (t)}<span style:left="{x(t)}%">{tickLabel(t)}</span>{/each}
    <span class="nw">now</span>
  </div>
</section>
