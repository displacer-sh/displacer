<!--
  @component
  A place the app's UI doesn't draw yet, or a path that names no place:
  its band, and a line saying so.
-->
<script lang="ts">
  import { icon } from "../icons/icons";
  import type { Place } from "./views";

  let { place }: { place: Place } = $props();
</script>

<header class="band"><h1>{place.title}</h1></header>
<div class="empty" data-testid="not-yet">
  {#if place.view === "missing"}
    <h3>Nothing here</h3>
    <p class="secondary">There is no page at this address.</p>
  {:else}
    <span class="ic">{@html icon("overview", "", true)}</span>
    <h3>Not in this window yet</h3>
    <p class="secondary">This view is still being moved over.</p>
  {/if}
</div>
