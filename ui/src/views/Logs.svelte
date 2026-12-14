<!--
  @component
  Logs: a placeholder for a project's logs, which aren't in this UI yet.
-->
<script lang="ts">
  import NotYet from "../shell/NotYet.svelte";
  import type { Place } from "../shell/views";

  let { place }: { place: Place } = $props();
</script>

<NotYet {place} />
