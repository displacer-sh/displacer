<!--
  @component
  A session's outcome: live (the trail; animated only where a person
  watches), failed or done, with a word when the panel shows it.
-->
<script lang="ts">
  import { icon, trail } from "../icons/icons";
  import type { Outcome } from "./sessions";

  let { out, word = "", anim = false }: { out: Outcome; word?: string; anim?: boolean } = $props();
</script>

{#if out === "live"}
  <span class="oc go" title="live">
    {@html trail(anim)}{#if word}<span>{word}</span>{/if}
  </span>
{:else if out === "failed"}
  <span class="oc ko" title="failed">
    {@html icon("alert")}{#if word}<span>{word}</span>{/if}
  </span>
{:else}
  <span class="oc ok" title="done">
    {@html icon("check")}{#if word}<span>{word}</span>{/if}
  </span>
{/if}
