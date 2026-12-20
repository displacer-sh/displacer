<!--
  @component
  The hub the machines meet at: its address, whether it's up, what it
  runs on, its version and each machine's path through it. The Team page
  shows it in a team; working solo, Settings' Network section does.
-->
<script lang="ts">
  import type { TeamView } from "../api/gen/daemon";
  import { hostglyph, icon } from "../icons/icons";
  import Update from "../machines/Update.svelte";
  import { fleet } from "../stores/fleet.svelte";
  import { hubOf } from "./hub";

  let { t }: { t: TeamView | undefined } = $props();

  const hub = $derived(hubOf(fleet.info.value?.agents ?? [], !!t?.admin));
</script>

<section class="grp" aria-label="Hub">
  <h2>Hub</h2>
  <div class="box">
    {#if hub}
      <div class="r tall">
        <span class="l">
          {@html icon("hub", "", true)}
          <span class="l2"><b>{hub.name}</b><span class="s mono">{hub.addr}</span></span>
        </span>
        <span class="v">
          {#if hub.up}
            <span class="ok-t"><i class="dot"></i>Up</span>
          {:else}
            <span class="ko-t ok-t"><i class="dot ko"></i>Unreachable</span>
          {/if}
        </span>
      </div>
      {#if hub.runsOn}
        <div class="r">
          <span class="l">Runs on</span>
          <span class="v"><span class="m">{@html hostglyph(hub.host)}{hub.runsOn}</span></span>
        </div>
      {/if}
      {#if hub.fingerprint}
        <div class="r">
          <span class="l">Fingerprint</span>
          <span class="v"><span class="mono s">{hub.fingerprint}</span></span>
        </div>
      {/if}
      {#if hub.version.text}
        <div class="r" data-testid="hub-version">
          <span class="l">Version</span>
          <span class="v">
            <span class="mono s" title={hub.version.note}>{hub.version.text}</span>
            {#if hub.update}<Update name={hub.name} shown={`The hub ${hub.name}`} u={hub.update} hub />{/if}
          </span>
        </div>
      {/if}
      {#if hub.links.length}
        <div class="tbl hl lk">
          <div class="th"><span>Machine</span><span>Path</span></div>
          {#each hub.links as l (l.name)}
            <div class="tr static">
              <span class="m">{@html hostglyph(l.host)}{l.name}</span>
              <span class:ko-t={l.down}>{l.path}</span>
            </div>
          {/each}
        </div>
      {/if}
    {:else}
      <div class="empty">
        {@html icon("hub", "ic", true)}
        <h3>No hub</h3>
        <p class="secondary">A hub lets machines with no open port reach each other. Join one from the command line.</p>
        <div class="acts-row"><code>displacer hub join HOST:PORT TOKEN</code></div>
      </div>
    {/if}
  </div>
</section>
