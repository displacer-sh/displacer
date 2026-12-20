<!--
  @component
  Settings: the daemon's DISPLACER_* variables in sections, each saved as
  it changes and applied when the daemon restarts, and what the Mac app
  keeps for itself (open at login, the daemon's LaunchAgent). Team and
  Account are pages of their own beside it.
-->
<script lang="ts">
  import { icon } from "../icons/icons";
  import { app } from "../host/app.svelte";
  import { route } from "../shell/router.svelte";
  import { theme, type Pick } from "../shell/theme.svelte";
  import type { Place } from "../shell/views";
  import { paths } from "../shell/views";
  import { fleet, link } from "../stores/fleet.svelte";
  import Agents from "../settings/Agents.svelte";
  import Confirm from "../settings/Confirm.svelte";
  import Frame from "../settings/Frame.svelte";
  import Groups from "../settings/Groups.svelte";
  import HubBox from "../settings/HubBox.svelte";
  import { settings, tilde, upFor } from "../settings/store.svelte";
  import Updates from "../update/Updates.svelte";

  let { place }: { place: Place } = $props();

  const sections: Record<string, string> = {
    general: "General",
    machines: "Machines",
    agents: "Coding agents",
    projects: "Projects",
    network: "Network",
    advanced: "Advanced",
  };
  const section = $derived.by(() => {
    const s = new URLSearchParams(route.path.split("?")[1] ?? "").get("section") ?? "general";
    return s in sections ? s : "general";
  });
  const title = $derived(sections[section] ?? place.title);

  $effect(() => {
    void settings.read();
    void app.load();
  });

  const a = $derived(settings.answer);
  const facts = $derived(a?.daemon);
  const pending = $derived(settings.pending(section));
  const picks: { id: Pick; label: string }[] = [
    { id: "system", label: "System" },
    { id: "dark", label: "Dark" },
    { id: "light", label: "Light" },
  ];

  // A service's name under the host router, to show what its names look like.
  const example = $derived.by(() => {
    const urls = Object.values(fleet.statuses.value?.statuses ?? {}).flatMap((s) =>
      (s.services ?? []).map((v) => v.url ?? "").filter(Boolean),
    );
    return urls.find((u) => u.includes(".localhost")) ?? urls[0] ?? "";
  });

  let confirm: Confirm;
  const askStop = () =>
    confirm.ask(
      "Stop the daemon?",
      "Every project keeps running. Routes and this window stop until it starts again.",
      "Stop",
      () => app.run("stopDaemon"),
    );
  const askReset = () =>
    confirm.ask(
      "Reset settings?",
      "The env file's settings are removed and the defaults apply at the next restart. Your machines stay.",
      "Reset",
      async () => void (await settings.reset()),
    );
</script>

<Frame {title} active={section}>
  {#if pending}
    <div class="rb" role="status">
      {@html icon("alert")}
      <span>{pending} {pending === 1 ? "change applies" : "changes apply"} at restart</span>
      {#if app.can("restartDaemon")}
        <button class="btn sm pri" type="button" onclick={() => app.run("restartDaemon")}>Restart daemon</button>
      {:else if !app.here}
        <code>displacer daemon stop &amp;&amp; displacer daemon start</code>
      {/if}
    </div>
  {/if}
  {#if settings.error}<div class="rb ko" role="alert">{@html icon("alert")}<span>{settings.error}</span></div>{/if}
  {#if a?.fileError}<div class="rb ko" role="alert">{@html icon("alert")}<span>{a.fileError}</span></div>{/if}

  {#if section === "general"}
    {#if app.here}<Updates />{/if}
    {#if app.here && app.prefs && typeof app.prefs.startAtLogin === "boolean"}
      <section class="grp" aria-label="Startup">
        <h2>Startup</h2>
        <div class="box">
          <div class="r">
            <span class="l">Open Displacer at login</span>
            <span class="v">
              <input
                class="sw"
                type="checkbox"
                role="switch"
                aria-label="Open Displacer at login"
                checked={app.prefs.startAtLogin}
                onchange={(e) => app.set("startAtLogin", e.currentTarget.checked)}
              />
            </span>
          </div>
          {#if typeof app.prefs.daemonAtLogin === "boolean"}
            <div class="r">
              <span class="l">Start the daemon at login</span>
              <span class="v">
                <input
                  class="sw"
                  type="checkbox"
                  role="switch"
                  aria-label="Start the daemon at login"
                  checked={app.prefs.daemonAtLogin}
                  onchange={(e) => app.set("daemonAtLogin", e.currentTarget.checked)}
                />
              </span>
            </div>
          {/if}
          {#if app.prefs.error}<p class="r ko-t">{app.prefs.error}</p>{/if}
        </div>
      </section>
    {/if}
    <section class="grp" aria-label="Appearance">
      <h2>Appearance</h2>
      <div class="box">
        <div class="r">
          <span class="l">Theme</span>
          <span class="v">
            <span class="seg" role="group" aria-label="Appearance">
              {#each picks as p (p.id)}
                <button type="button" aria-pressed={theme.pick === p.id} onclick={() => theme.set(p.id)}>
                  {p.label}
                </button>
              {/each}
            </span>
          </span>
        </div>
      </div>
    </section>
    <section class="grp" aria-label="Daemon">
      <h2>Daemon</h2>
      <div class="box">
        <div class="r">
          <span class="l"><span class="ok-t"><i class="dot"></i>Running</span></span>
          <span class="v">
            {#if facts}
              <span class="mono s">pid {facts.pid}</span>
              <span class="s">up {upFor(link.now - Date.parse(facts.started ?? ""))}</span>
            {/if}
            {#if app.can("restartDaemon")}
              <button class="btn sm" type="button" onclick={() => app.run("restartDaemon")}>Restart</button>
            {/if}
            {#if app.can("stopDaemon")}<button class="btn sm" type="button" onclick={askStop}>Stop</button>{/if}
          </span>
        </div>
      </div>
    </section>
    <Groups section="general">
      {#snippet extra()}
        <div class="r">
          <span class="l">Docker</span>
          <span class="v">
            <a class="s lnk" href="{paths.settings}?section=network">{facts?.docker || "found automatically"}</a>
          </span>
        </div>
      {/snippet}
    </Groups>
  {:else if section === "agents"}
    <Agents info={fleet.info.value} />
  {:else if section === "network"}
    <!-- Working solo the hub is here; in a team it's on the Team page. -->
    {#if fleet.team.value?.personal}<HubBox t={fleet.team.value} />{/if}
    <Groups section="network">
      {#snippet extra(group)}
        {#if group === "Listen" && example}
          <div class="r">
            <span class="l"><span class="mono ellip">{example}</span></span>
            <span class="v"><a class="btn sm" href={example} target="_blank" rel="noopener">Open</a></span>
          </div>
        {/if}
      {/snippet}
    </Groups>
  {:else if section === "advanced"}
    <Groups section="advanced">
      {#snippet extra(group)}
        {#if group === "Files" && facts}
          <div class="r">
            <span class="l">Env file</span>
            <span class="v">
              <span class="mono s ellip">{tilde(a?.envFile) || "—"}</span>
              {#if app.can("reveal") && a?.envFile}
                <button class="btn sm" type="button" onclick={() => app.run("reveal", a?.envFile)}>Reveal</button>
              {/if}
            </span>
          </div>
          <div class="r">
            <span class="l">Daemon log</span>
            <span class="v">
              <span class="mono s ellip">{tilde(facts.log) || "—"}</span>
              {#if app.can("reveal")}<button class="btn sm" type="button" onclick={() => app.run("reveal", facts.log)}>
                  Show
                </button>{/if}
            </span>
          </div>
        {/if}
      {/snippet}
    </Groups>
    {#if facts}
      <section class="grp" aria-label="Version">
        <h2>Version</h2>
        <div class="box">
          <div class="r">
            <span class="l">Displacer</span>
            <span class="v">
              <span class="mono">{facts.version}</span>
              <span class="s mono">{facts.commit}</span>
            </span>
          </div>
        </div>
      </section>
    {/if}
    <section class="grp" aria-label="Reset">
      <div class="box">
        <div class="r">
          <span class="l">Reset settings</span>
          <span class="v"><button class="btn sm" type="button" onclick={askReset}>Reset…</button></span>
        </div>
      </div>
    </section>
  {:else}
    <Groups {section} />
  {/if}
</Frame>
<Confirm bind:this={confirm} />
