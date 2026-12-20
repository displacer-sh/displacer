<!--
  @component
  Team: who is in it and its roles, the join waiting, the hub the machines
  meet at and the bases the team runs from main. Joining a team and
  leaving it are done here. Working solo there is no team to show, only
  the way to join one; the hub is in Settings' Network section then.
-->
<script lang="ts">
  import { post } from "../api/client";
  import type { TeamView } from "../api/gen/daemon";
  import { icon } from "../icons/icons";
  import { onMount, untrack } from "svelte";
  import { toast } from "../shell/toast.svelte";
  import type { Place } from "../shell/views";
  import { fleet, link } from "../stores/fleet.svelte";
  import { Resource } from "../stores/resource.svelte";
  import { basesOf } from "../settings/bases";
  import Confirm from "../settings/Confirm.svelte";
  import Frame from "../settings/Frame.svelte";
  import HubBox from "../settings/HubBox.svelte";
  import JoinSheet from "../settings/JoinSheet.svelte";
  import Me from "../settings/Me.svelte";

  let { place }: { place: Place } = $props();

  // The team's own read: people and a join waiting come with the summary.
  const team = new Resource<TeamView>("/v1/team", (m) => m.type === "event");
  $effect(() => team.start());

  const t = $derived(team.value);
  const bases = $derived(basesOf(fleet.statuses.value?.statuses ?? {}, link.now));

  let confirm: Confirm;
  let sheets: JoinSheet;

  // #join opens the join sheet, as the sidebar's menu link asks.
  const fromHash = () => {
    if (location.hash === "#join" && sheets && teams) sheets.open();
  };
  // The sheet opens once the daemon says this build joins teams.
  const teams = $derived(!!t?.teams);
  $effect(() => {
    if (teams) untrack(fromHash);
  });
  onMount(() => {
    addEventListener("hashchange", fromHash);
    return () => removeEventListener("hashchange", fromHash);
  });

  const refresh = () => {
    void team.read();
    void fleet.team.read();
    void fleet.info.read();
  };

  async function act(path: string, body: unknown, ok: string) {
    try {
      await post(path, body);
      toast("ok", ok);
    } catch (e) {
      toast("bad", e instanceof Error ? e.message : String(e));
    }
    refresh();
  }

  const askLeave = (name: string) =>
    confirm.ask(
      `Leave ${name}?`,
      "This Mac stops reaching the team's machines. An admin invites you to come back.",
      "Leave",
      () => act("/v1/team/leave", {}, "Left the team"),
    );
  const askCancel = () =>
    confirm.ask("Stop asking to join?", "Your request to join is withdrawn.", "Stop asking", () =>
      act("/v1/team/leave", {}, "Stopped asking to join"),
    );
  const askBase = (b: (typeof bases)[number]) =>
    b.own
      ? confirm.ask(
          `Use the team's base for ${b.project}?`,
          "Your containers of it are removed; their volumes are kept.",
          "Use the team's",
          () => act(`/v1/projects/${encodeURIComponent(b.id)}/base`, { own: false }, `${b.project}: the team's base`),
        )
      : confirm.ask(
          `Run your own base of ${b.project}?`,
          "It starts with empty volumes. The team's base keeps running.",
          "Run my own",
          () =>
            act(
              `/v1/projects/${encodeURIComponent(b.id)}/base`,
              { own: true, empty: true },
              `${b.project}: your own base`,
            ),
        );
</script>

<Frame title={place.title} active="team">
  <section class="grp" aria-label="You"><div class="box"><Me {t} /></div></section>

  {#if fleet.team.error && !t}<div class="rb ko" role="alert">
      {@html icon("alert")}<span>{fleet.team.error}</span>
    </div>{/if}

  {#if t?.joining}
    <section class="grp" aria-label="Waiting to join">
      <h2>Waiting to join</h2>
      <div class="box">
        <div class="r tall">
          <span class="l">
            <span class="st-tt" aria-hidden="true">{@html icon("team")}</span>
            <span class="l2">
              <b>Read these words to your admin</b><span class="words">{t.joining.words.join(" ")}</span>
            </span>
          </span>
          <span class="v"><button class="btn sm" type="button" onclick={askCancel}>Cancel…</button></span>
        </div>
      </div>
    </section>
  {/if}

  {#if t?.personal}
    <section class="grp" aria-label="No team">
      <div class="box">
        <div class="empty">
          {@html icon("team", "ic", true)}
          <h3>Working solo</h3>
          {#if t.teams}
            <p class="secondary">Your machines are yours alone. To work with others, join a team with an invite.</p>
            <div class="acts-row">
              <button class="btn pri" type="button" onclick={() => sheets.open()}>Join a team…</button>
            </div>
          {:else}
            <p class="secondary">Your machines are yours alone.</p>
          {/if}
        </div>
      </div>
    </section>
  {:else if t}
    <section class="grp" aria-label="Team">
      <h2>
        Team{#if t.teams}<span class="end">
            <button class="btn sm" type="button" onclick={() => sheets.open()}>Join a team…</button>
          </span>{/if}
      </h2>
      <div class="box">
        <div class="r tall">
          <span class="l">
            <span class="st-tt" aria-hidden="true">{@html icon("team")}</span>
            <span class="l2">
              <b>{t.name}</b>
              <span class="s">{t.role}{t.admin ? " · admin" : ""} · control plane {t.controlAt || "—"}</span>
            </span>
          </span>
          <span class="v">
            <span><b>{t.people}</b> {t.people === 1 ? "member" : "members"}</span>
            <button class="btn sm" type="button" onclick={() => askLeave(t.name)}>Leave…</button>
          </span>
        </div>
        {#if t.minBuild}
          <div class="r">
            <span class="l">Oldest build the team accepts</span>
            <span class="v">
              <span class="mono">{t.minBuild}</span>{#if t.build}<span class="s">this Mac runs {t.build}</span>{/if}
            </span>
          </div>
        {/if}
        {#if t.waiting}
          <div class="r">
            <span class="l">Waiting for approval</span>
            <span class="v"><span><b>{t.waiting}</b></span><code>displacer approve</code></span>
          </div>
        {/if}
      </div>
    </section>

    {#if t.members?.length}
      <section class="grp" aria-label="Members">
        <h2>Members<span class="n">{t.people}</span></h2>
        <div class="box">
          <div class="tbl pe">
            <div class="th"><span>Person</span><span>Identity</span><span>Role</span><span>Devices</span></div>
            {#each t.members as m (m.id)}
              <div class="tr static" data-person={m.name}>
                <span class="m">
                  {@html icon("person")}<span class="ellip">{m.name}</span>{#if m.you}<span class="you">you</span>{/if}
                </span>
                <span class="mono s ellip">{m.identity}</span>
                <span><span class="rolechip" class:admin={m.admin}>{m.admin ? "admin" : m.role}</span></span>
                <span class="mono s">{m.devices}</span>
              </div>
            {/each}
          </div>
        </div>
      </section>
    {/if}
  {/if}

  {#if t && !t.personal}<HubBox {t} />{/if}

  {#if bases.length}
    <section class="grp" aria-label="Bases on main">
      <h2>Bases on main</h2>
      <div class="box">
        {#each bases as b (b.id)}
          <div class="r tall" data-base={b.project}>
            <span class="l">
              <span class="st-tt" aria-hidden="true">{@html icon("project")}</span>
              <span class="l2">
                <b>{b.project}</b>
                <span class="s">
                  {#if b.own}
                    Your own base{b.node ? ` · ${b.team}'s runs on ${b.node}` : ""}
                  {:else}
                    {b.team}'s base on {b.node}{#if b.sha}
                      · main @{#if b.commit}<a
                          class="lnk mono"
                          href={b.commit}
                          target="_blank"
                          rel="noopener noreferrer"
                        >
                          {b.sha.slice(0, 7)}
                        </a>{:else}<span class="mono">{b.sha.slice(0, 7)}</span>{/if}{/if}{b.updated
                      ? ` · ${b.updated} ago`
                      : ""}
                  {/if}
                </span>
                {#if b.error}<span class="s ko-t">The last update from main failed: {b.error}</span>{/if}
              </span>
            </span>
            <span class="v">
              <button class="btn sm" type="button" onclick={() => askBase(b)}>
                {b.own ? "Use the team's" : "Run my own…"}
              </button>
            </span>
          </div>
        {/each}
      </div>
    </section>
  {/if}
</Frame>
<Confirm bind:this={confirm} />
<JoinSheet bind:this={sheets} done={refresh} />
