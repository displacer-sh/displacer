<!--
  @component
  A stat tile: its label, the numeral (of a total), a thin bar that means
  something, and a caption. A tile that leads somewhere is a link.
-->
<script lang="ts">
  import { hostglyph, icon, trail } from "../icons/icons";
  import type { Tile } from "./tiles";

  let { t }: { t: Tile } = $props();
</script>

{#snippet body()}
  <span class="tile-l">{t.label}</span>
  <span class="tile-n">
    {t.num}{#if t.of !== undefined}<span class="of">/{t.of}</span>{/if}
  </span>
  {#if t.bar.length}
    <span class="tile-bar" aria-hidden="true">
      {#each t.bar as s, i (i)}<i class={s.cls || undefined} style:flex="{s.flex} 1 0"></i>{/each}
    </span>
  {/if}
  <span class="tile-cap">
    {#each t.cap as c, i (i)}
      {#if c.wide !== undefined}
        <span class="t"><span class="wide-only">{c.wide}</span>{c.text}</span>
      {:else}
        <span class={c.tone}>
          {#if c.tone === "go"}{@html trail()}{:else if c.icon}{@html icon(c.icon)}{:else if c.host}{@html hostglyph(
              c.host,
            )}{/if}<span>{c.text}</span>
        </span>
      {/if}
    {/each}
  </span>
{/snippet}

{#if t.href}
  <a class="tile" href={t.href} aria-label={t.label}>{@render body()}</a>
{:else}
  <section class="tile" aria-label={t.label}>{@render body()}</section>
{/if}
