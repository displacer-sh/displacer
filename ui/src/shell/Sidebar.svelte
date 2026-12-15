<!--
  @component
  The sidebar: Overview and Machines with the machines that need a look,
  the pinned and active projects, then the team, Settings and the account
  at the foot. side.ts decides what's in it.
-->
<script lang="ts">
  import "../styles/whats-new.css";
  import { crescent, hostglyph, icon, trail } from "../icons/icons";
  import { fleet } from "../stores/fleet.svelte";
  import { pins } from "./pins.svelte";
  import { placed } from "./popover";
  import { route } from "./router.svelte";
  import { side, type SideProject } from "./side";
  import { paths, place } from "./views";
  import Wordmark from "./Wordmark.svelte";
  import { row } from "../update/model";
  import { updates } from "../update/store.svelte";

  let { onsearch }: { onsearch: () => void } = $props();

  const here = $derived(place(route.path));
  const d = $derived(
    side({
      place: here,
      info: fleet.info.value,
      statuses: fleet.statuses.value?.statuses,
      attention: fleet.attention.value,
      live: fleet.live.value,
      pins: pins.list,
      team: fleet.team.value,
    }),
  );

  const up = $derived(row(updates.offer, updates.install));
  const patch = $derived(updates.offer?.kind === "patch");

  const pin = (p: SideProject) => pins.set(p.name, !p.pinned);

  const machOn = () => here.view === "machines" || here.view === "add-machine";
  const current = (on: boolean) => (on ? "page" : undefined);
</script>

{#snippet ko(n: number, label: string)}
  <span class="sb-ko" role="img" aria-label={n ? `${n} ${label}` : label}>
    {@html icon("alert")}{#if n}<span>{n}</span>{/if}
  </span>
{/snippet}

{#snippet hub(t: { hasHub: boolean; hubDown: boolean })}
  {#if t.hasHub}
    {#if t.hubDown}
      <span class="sb-hub ko"><i class="sb-dot ko" aria-hidden="true"></i>hub unreachable</span>
    {:else}
      <span class="sb-hub"><i class="sb-dot" aria-label="hub up"></i>hub</span>
    {/if}
  {/if}
{/snippet}

{#snippet project(p: SideProject)}
  <div class="sb-p" class:open={p.open}>
    <a
      class="sb-row"
      href={paths.project(p.id)}
      aria-current={current(here.view === "project" && here.project === p.id)}
    >
      {@html icon("project", "sb-pj", true)}<span class="sb-l">{p.name}</span>
      <span class="sb-end">
        {#if p.live}{@html trail()}{/if}{#if p.bad}{@render ko(0, "problem")}{/if}
      </span>
    </a>
    <button
      class="sb-star"
      class:on={p.pinned}
      type="button"
      aria-pressed={p.pinned}
      aria-label="{p.pinned ? 'Unpin' : 'Pin'} {p.name}"
      onclick={() => pin(p)}
    >
      {@html icon("pin")}
    </button>
  </div>
  {#if p.open}
    <div class="sb-kids">
      <a
        class="sb-row sb-kid"
        class:on={p.activityOn}
        href={paths.activity(here.project)}
        aria-current={current(p.activityOn)}
      >
        {@html icon("activity")}<span class="sb-l">Activity</span><span class="sb-end"><kbd>⌘⇧A</kbd></span>
      </a>
      <a class="sb-row sb-kid" class:on={p.mapOn} href={paths.map(here.project)} aria-current={current(p.mapOn)}>
        {@html icon("map")}<span class="sb-l">Map</span><span class="sb-end"><kbd>⌘⇧M</kbd></span>
      </a>
    </div>
  {/if}
{/snippet}

<div class="sb-brand"><a class="sb-logo" href="/" aria-label="Displacer"><Wordmark /></a></div>
<a
  class="sb-search"
  href="/search"
  onclick={(e) => {
    e.preventDefault();
    onsearch();
  }}
>
  {@html icon("search")}<span>Search</span><kbd>⌘K</kbd>
</a>
<div class="sb-scroll">
  <a
    class="sb-row"
    class:on={here.view === "overview"}
    href={paths.overview}
    aria-current={current(here.view === "overview")}
  >
    {@html icon("overview", "", true)}<span class="sb-l">Overview</span>
    <span class="sb-end">
      {#if d.attention}{@render ko(d.attention, "need attention")}{/if}<kbd>⌘1</kbd>
    </span>
  </a>
  <a
    class="sb-row"
    class:on={machOn()}
    class:sb-par={here.view === "machine"}
    href={paths.machines}
    aria-current={current(machOn())}
  >
    {@html icon("machines", "", true)}<span class="sb-l">Machines</span>
    <span class="sb-end">
      {#if d.machinesDown}{@render ko(d.machinesDown, "machine down")}{/if}<kbd>⌘2</kbd>
    </span>
  </a>
  {#if d.machines.length}
    <div class="sb-kids sb-mk">
      {#each d.machines as m (m.id)}
        {@const on = here.view === "machine" && here.machine === m.id}
        <a class="sb-row sb-kid" class:on href={paths.machine(m.id)} aria-current={current(on)}>
          {@html hostglyph(m.host)}<span class="sb-l">{m.name}</span>
          <span class="sb-end">
            {#if m.down}{@render ko(0, "unreachable")}{:else if m.live}{@html trail()}{/if}
          </span>
        </a>
      {/each}
    </div>
  {/if}
  {#if d.pinned.length}
    <div class="sb-h">
      <span>Pinned</span><a
        class="sb-add"
        href="/search"
        aria-label="Add a project"
        onclick={(e) => {
          e.preventDefault();
          onsearch();
        }}
      >
        {@html icon("new")}
      </a>
    </div>
    {#each d.pinned as p (p.name)}{@render project(p)}{/each}
  {/if}
  {#if d.active.length}
    <div class="sb-h sb-h2"><span>Active</span></div>
    {#each d.active as p (p.name)}{@render project(p)}{/each}
  {/if}
  <a
    class="sb-row sb-all"
    class:on={here.view === "projects"}
    href={paths.projects}
    aria-current={current(here.view === "projects")}
  >
    {@html icon("all-projects", "", true)}<span class="sb-l">All projects</span><span class="sb-end">
      <span class="sb-c">{d.all}</span><kbd>⌘3</kbd>
    </span>
  </a>
</div>
<div class="sb-foot">
  {#if up}
    <a
      class="sb-row sb-up"
      class:on={here.view === "whats-new"}
      href={paths.whatsNew}
      aria-current={current(here.view === "whats-new")}
      data-testid="update-row"
    >
      {#if up.failed}{@html icon("alert")}{:else}{@html crescent("")}{/if}<span class="sb-l">{up.label}</span>
      <span class="sb-end">
        {#if up.end}<span class="sb-c">{up.end}</span>{/if}{#if up.ready}<i class="sb-unseen" aria-hidden="true"
          ></i>{/if}
      </span>
    </a>
  {/if}
  <a
    class="sb-row sb-set"
    class:on={here.view === "settings"}
    href={paths.settings}
    aria-current={current(here.view === "settings")}
  >
    {@html icon("settings")}<span class="sb-l">Settings</span><span class="sb-end">
      {#if patch}<i class="sb-unseen" aria-label="An update is available"></i>{/if}<kbd>⌘,</kbd>
    </span>
  </a>
  <div class="sb-tw">
    <button
      class="sb-team"
      popovertarget="who-menu"
      aria-haspopup="menu"
      aria-expanded="false"
      aria-label={`${d.team.personal ? "Personal" : `Team ${d.team.name}`}, ${d.user || "your account"}`}
      data-testid="who"
    >
      <span class="sb-tt" aria-hidden="true">{@html icon(d.team.personal ? "person" : "team")}</span><span
        class="sb-tn"
      >
        <b>{d.team.personal ? "Personal" : d.team.name}</b>
        <span class="sb-who">
          <span class="sb-un">{d.user || "Account"}</span>
          {#if !d.team.personal}{@render hub(d.team)}{/if}
        </span>
      </span>
      {@html icon("switcher", "sb-ud")}
    </button>
    <div
      class="pop menu sb-tmenu"
      id="who-menu"
      popover
      role="menu"
      aria-label="Team and account"
      {@attach placed("top-start")}
    >
      <div class="sb-mh">Teams</div>
      {#if !d.team.personal}
        <a class="mi" role="menuitemradio" aria-checked="true" href={paths.team}>
          <span class="sb-tt" aria-hidden="true">{@html icon("team")}</span><span class="ml">
            <b>{d.team.name}</b>{@render hub(d.team)}
          </span>{@html icon("check")}
        </a>
      {/if}
      <a class="mi" role="menuitemradio" aria-checked={d.team.personal} href={paths.team}>
        <span class="sb-tt" aria-hidden="true">{@html icon("person")}</span><span class="ml">
          <b>Personal</b>
        </span>{#if d.team.personal}{@html icon("check")}{/if}
      </a>
      {#if d.team.teams}
        <a class="mi x" role="menuitem" href="{paths.team}#join">Join a team…</a>
        <a class="mi x" role="menuitem" href="{paths.team}#share">New team…</a>
      {/if}
      <hr />
      {#if !d.team.personal}
        <a class="mi x" role="menuitem" href={paths.team}>Team settings</a>
      {/if}
      <a class="mi sb-me" role="menuitem" href={paths.account}>
        <span class="sb-av" aria-hidden="true">{@html icon("person")}</span><span class="ml">
          <b>{d.user || "Account"}</b><span class="sb-hub">Account</span>
        </span>
      </a>
    </div>
  </div>
</div>
