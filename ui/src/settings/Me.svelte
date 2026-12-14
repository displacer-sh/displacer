<!--
  @component
  The person at this Mac: their name, the identity they signed in with and
  this Mac's device.
-->
<script lang="ts">
  import type { TeamView } from "../api/gen/daemon";
  import { icon } from "../icons/icons";
  import { accountName } from "../shell/side";

  let { t }: { t: TeamView | undefined } = $props();

  const name = $derived(t?.members?.find((m) => m.you)?.name || accountName(t?.identity || t?.person || "") || "You");
</script>

<div class="r tall" data-testid="me">
  <span class="l">
    <span class="st-av" aria-hidden="true">{@html icon("person")}</span>
    <span class="l2"><b>{name}</b><span class="s mono">{t?.identity || "no identity yet"}</span></span>
  </span>
  <span class="v">
    {#if t?.device}<span class="mono s" title="This Mac's device">{t.device}</span>{/if}
  </span>
</div>
