<!--
  @component
  A card's header: its title with a count, a red count of problems, and
  a "More ›" link.
-->
<script lang="ts">
  import { icon } from "../icons/icons";

  let {
    title,
    n,
    ko = 0,
    more = "",
    href = "",
  }: { title: string; n?: number | string; ko?: number; more?: string; href?: string } = $props();
</script>

<header class="card-h">
  <h2>
    {title}{#if n}<span class="n mono">{n}</span>{/if}
  </h2>
  {#if ko}<span class="ko-n">{@html icon("alert")}<b>{ko}</b></span>{/if}
  {#if href}<a class="more" {href}>{more}{@html icon("chevron-right")}</a>{/if}
</header>
