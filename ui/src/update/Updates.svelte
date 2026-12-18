<!--
  @component
  Settings' Updates group: the app's version, what the daemon offers and
  the one action. It's the only place a patch shows: a patch is never
  announced, so it waits here with an Update button. A new minor shows
  here too, besides the sidebar's row and What's new.
-->
<script lang="ts">
  import { app } from "../host/app.svelte";
  import { paths } from "../shell/views";
  import { minor, since, suggested } from "./model";
  import { updates } from "./store.svelte";

  const o = $derived(updates.offer);
  const i = $derived(updates.install);
  const version = $derived(app.prefs?.version ?? o?.current ?? "");
  const checked = $derived(o?.checked ? Date.parse(o.checked) : 0);
  let checking = $state(false);

  async function check() {
    checking = true;
    await updates.read(true);
    checking = false;
  }
</script>

<section class="grp" aria-label="Updates">
  <h2>Updates</h2>
  <div class="box">
    <div class="r">
      <span class="l">Displacer</span>
      <span class="v"><span class="mono">{version || "—"}</span></span>
    </div>
    <div class="r" data-testid="update-status">
      <span class="l">
        {#if i.phase === "failed"}
          Update stopped{i.error ? `: ${i.error}` : ""}
        {:else if i.phase === "ready"}
          {o?.version} is ready to install
        {:else if i.phase !== "idle"}
          Getting {o?.version}… {Math.round(i.progress * 100)}%
        {:else if o?.version}
          {o.version} is available{#if suggested(o)}. <a href={paths.whatsNew}>What's new in {minor(o.version)}</a>{/if}
        {:else if o?.channel}
          Up to date{#if checked}<span class="s">, checked {since(Date.now() - checked)}</span>{/if}
        {:else}
          <span class="s">
            The daemon isn't checking for updates. A development build checks only when DISPLACER_UPDATE_URL names a
            channel.
          </span>
        {/if}
      </span>
      <span class="v">
        {#if i.phase === "ready"}
          <button class="btn sm pri" type="button" onclick={() => updates.restart()}>Restart to finish</button>
        {:else if o?.version && (i.phase === "idle" || i.phase === "failed") && updates.canInstall}
          <button class="btn sm pri" type="button" onclick={() => updates.update()}>
            {i.phase === "failed" ? "Try again" : "Update"}
          </button>
        {:else if o?.channel && i.phase === "idle"}
          <button class="btn sm" type="button" disabled={checking} onclick={check}>Check now</button>
        {/if}
      </span>
    </div>
  </div>
</section>
