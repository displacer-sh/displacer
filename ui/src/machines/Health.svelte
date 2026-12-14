<!--
  @component
  A machine's health in a word: up, connecting, unreachable, or
  incompatible when its build is outside this one's protocol window.
-->
<script lang="ts">
  import { icon, trail } from "../icons/icons";

  let {
    down,
    wait,
    refused = false,
    anim = false,
  }: { down: boolean; wait: boolean; refused?: boolean; anim?: boolean } = $props();
</script>

{#if refused}
  <span class="hl ko">{@html icon("alert")}incompatible</span>
{:else if down}
  <span class="hl ko">{@html icon("alert")}unreachable</span>
{:else if wait}
  <span class="hl cn">{@html trail(anim)}connecting</span>
{:else}
  <span class="hl"><i class="dot"></i>up</span>
{/if}
