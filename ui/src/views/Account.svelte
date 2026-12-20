<!--
  @component
  Account: who this Mac is signed in as, and its place in the team. Working
  solo there is no team to show, only the way to join one.
-->
<script lang="ts">
  import { paths } from "../shell/views";
  import type { Place } from "../shell/views";
  import { fleet } from "../stores/fleet.svelte";
  import { Resource } from "../stores/resource.svelte";
  import type { TeamView } from "../api/gen/daemon";
  import Frame from "../settings/Frame.svelte";
  import Me from "../settings/Me.svelte";

  let { place }: { place: Place } = $props();

  const team = new Resource<TeamView>("/v1/team", (m) => m.type === "event");
  $effect(() => team.start());
  const t = $derived(team.value);
</script>

<Frame title={place.title} active="account">
  <section class="grp" aria-label="You"><div class="box"><Me {t} /></div></section>
  {#if t && !t.personal}
    <section class="grp" aria-label="In the team">
      <h2>In {t.name}</h2>
      <div class="box">
        <div class="r">
          <span class="l">Role</span>
          <span class="v"><span class="s">{t.role || "—"}{t.admin ? " · admin" : ""}</span></span>
        </div>
        <div class="r">
          <span class="l">This Mac's device</span>
          <span class="v"><span class="mono s">{t.device || "—"}</span></span>
        </div>
        <div class="r">
          <span class="l">Team</span>
          <span class="v"><a class="lnk" href={paths.team}>{t.name}</a></span>
        </div>
      </div>
    </section>
  {:else if t?.teams}
    <section class="grp" aria-label="Teams">
      <h2>Teams</h2>
      <div class="box">
        <div class="r">
          <span class="l">Working solo. Join a team with an invite from its admin.</span>
          <span class="v"><a class="btn sm" href="{paths.team}#join">Join a team…</a></span>
        </div>
      </div>
    </section>
  {:else if fleet.team.error}
    <div class="rb ko" role="alert"><span>{fleet.team.error}</span></div>
  {/if}
</Frame>
