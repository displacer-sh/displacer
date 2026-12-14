<!--
  @component
  A project's worktrees as hex cells, the ones up filled and the rest
  outlined, ten at most.
-->
<script lang="ts">
  let { active, total }: { active: number; total: number } = $props();

  const r = 4.6;
  const cells = $derived(
    Array.from({ length: Math.min(total, 10) }, (_, i) => {
      const cx = 5 + i * 8.6;
      const pts = Array.from({ length: 6 }, (_, k) => {
        const a = ((60 * k - 90) * Math.PI) / 180;
        return `${(cx + r * Math.cos(a)).toFixed(2)},${(6 + r * Math.sin(a)).toFixed(2)}`;
      }).join(" ");
      return { pts, on: i < active };
    }),
  );
  const w = $derived(5 + (cells.length - 1) * 8.6 + 5);
</script>

{#if cells.length}
  <svg class="wc" viewBox="0 0 {w.toFixed(1)} 12" width={w.toFixed(1)} height="12" aria-hidden="true">
    {#each cells as c, i (i)}<polygon class={c.on ? "a" : "o"} points={c.pts} />{/each}
  </svg>
{/if}
