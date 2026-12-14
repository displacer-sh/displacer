<!--
  @component
  This Mac alone: the poster line, what to do next and the two ways to
  do it, over the halftone afterimage the content's edge crops. Join a
  team only shows to a team of one, in a build that joins teams.
-->
<script lang="ts">
  import "../styles/machines-empty.css";
  import { icon } from "../icons/icons";
  import { paths } from "../shell/views";
  import { afterimage } from "./halftone";

  let { join }: { join: boolean } = $props();

  const after = afterimage(16);
</script>

<section class="mx-hero" aria-labelledby="mx-poster" data-testid="machines-empty">
  <svg class="after" viewBox={after.box.join(" ")} aria-hidden="true"><path d={after.d} /></svg>
  <div class="copy">
    <h2 class="poster" id="mx-poster">One machine<br />so far</h2>
    <p>
      Run <code>displacer agent</code> on a server or another Mac, then add it here with the one-time code it prints.
    </p>
    <div class="mx-acts">
      <a class="btn pri" href={paths.addMachine}>{@html icon("new")}Add a machine</a>
      {#if join}<a class="btn" href={paths.team}>{@html icon("team")}Join a team</a>{/if}
    </div>
  </div>
</section>
