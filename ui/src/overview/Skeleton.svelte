<!--
  @component
  Overview before the daemon has answered: the page's own shape, its four
  tiles and the Working now and Projects cards with their titles, and quiet
  bars where the numbers and rows will be. It shows at once, so the window
  never opens on an empty page.
-->
<script lang="ts">
  import CardHead from "./CardHead.svelte";

  const rows = (n: number) => Array.from({ length: n }, (_, i) => i);
</script>

<div class="ov-grid skel" aria-busy="true" aria-label="Loading" data-testid="overview-skeleton">
  <div class="tiles ov-tiles" aria-hidden="true">
    {#each rows(4) as i (i)}
      <div class="tile">
        <span class="sk sk-l"></span>
        <span class="sk sk-n"></span>
        <span class="sk sk-c"></span>
      </div>
    {/each}
  </div>
  <section class="card ov-work" aria-hidden="true">
    <CardHead title="Working now" />
    <div class="rows">
      {#each rows(2) as i (i)}<div class="row sk-row"><span class="sk"></span></div>{/each}
    </div>
  </section>
  <section class="card ov-proj" aria-hidden="true">
    <CardHead title="Projects" />
    <div class="rows">
      {#each rows(3) as i (i)}<div class="row sk-row"><span class="sk"></span></div>{/each}
    </div>
  </section>
</div>
