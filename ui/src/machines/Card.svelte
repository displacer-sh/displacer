<!--
  @component
  One machine on Machines: its mark, name, version and kind, health and
  link, its capacity glyph, CPU and memory, and what of yours runs on it
  by project. A build that doesn't plainly fit says how under the name.
-->
<script lang="ts">
  import { crescent, hostglyph, hostmark, svcmark } from "../icons/icons";
  import { paths } from "../shell/views";
  import { spark } from "./glyph";
  import Health from "./Health.svelte";
  import { gbShort, pctShort, type Card } from "./model";
  import { num } from "../overview/format";

  let { c, hidden = false }: { c: Card; hidden?: boolean } = $props();

  const GB = 1 << 30;
  const s = $derived(c.sample);
  const memUsed = $derived(s ? s.memUsed / GB : 0);
  const memTotal = $derived(s ? s.memTotal / GB : 0);
  const clamp = (v: number) => `${Math.max(0, Math.min(100, v))}%`;
</script>

<a class="mc card" class:st-down={c.down} href={paths.machine(c.id)} data-m={c.id} data-testid="machine-card" {hidden}>
  <header>
    <span class="hostm">
      <span class="hm">{@html hostmark(c.host)}</span>{#if c.cluster && c.host !== "kubernetes"}<span
          class="k8s"
          title="Kubernetes"
        >
          {@html hostglyph("kubernetes")}
        </span>{/if}
    </span>
    <span class="nt">
      <span class="nl">
        <b class="ellip">{c.name}</b>
        {#if c.version.text}<span class="ver {c.version.state}" title="displacer build">{c.version.text}</span>{/if}
        {#if c.update}<span class="upd" title="displacer {c.update.to} is available">update</span>{/if}
      </span>
      <span class="kr mono">{c.kind}</span>
    </span>
    <span class="hs">
      <Health down={c.down} wait={c.wait} refused={c.refused} />
      {#if c.link}<span class="lkw mono">
          {#if c.relayed}{@html crescent("relay-cm")}{/if}{c.link}
        </span>{/if}
    </span>
  </header>
  {#if c.version.note}<p class="compat" data-testid="compat">{c.version.note}</p>{/if}
  <div class="mid">
    <span class="thw">{@html c.glyph}</span>
    <div class="meters">
      <span class="mtr">
        <span class="lb">CPU</span>
        <span class="bar"><i style:width={clamp(s?.cpuPercent ?? 0)}></i></span>
        <span class="v">{s ? pctShort(s.cpuPercent) : "—"}</span>
      </span>
      <span class="mtr sp"><span></span><span>{@html spark(c.cpuTrace)}</span><span></span></span>
      <span class="mtr">
        <span class="lb">Memory</span>
        <span class="bar"><i style:width={clamp(memTotal ? (100 * memUsed) / memTotal : 0)}></i></span>
        <span class="v">
          {s ? gbShort(memUsed) : "—"}
          {#if s}<span class="secondary">/ {num(memTotal)} GB</span>{/if}
        </span>
      </span>
    </div>
  </div>
  <footer>
    {#each c.groups as g (g.project)}
      <span class="pg"><span class="pn">{g.project}</span>{@html g.marks.map(svcmark).join("")}</span>
    {:else}
      <span class="pn">nothing of yours yet</span>
    {/each}
  </footer>
</a>
