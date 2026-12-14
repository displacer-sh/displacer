<!--
  @component
  The full wordmark at the top of the sidebar: "displacer" with its
  afterimage behind it in the Crescent mark's dots (shared/brand.js),
  outlined so the page loads no font. At this size a 7 unit dot pitch keeps
  the dots apart.
-->
<script lang="ts">
  import { halftoneWordmark, wordmarkBox } from "../../../shared/brand.js";
  const inner = halftoneWordmark("wm-sb", false, 7);
</script>

<svg class="wm" viewBox={wordmarkBox.join(" ")} aria-hidden="true">{@html inner}</svg>
