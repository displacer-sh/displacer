<!--
  @component
  The frame of Settings, Team and Account: the band, a column of sections
  beside the page, and the page's groups. General, Machines, Coding
  agents, Projects, Network and Advanced are sections of /settings; Team
  is a page of its own, listed only in a team (working solo has none), and
  so is Account (the sidebar opens it).
-->
<script lang="ts">
  import type { Snippet } from "svelte";
  import { icon } from "../icons/icons";
  import { paths } from "../shell/views";
  import { fleet } from "../stores/fleet.svelte";
  import "./settings.css";

  let { title, active, children }: { title: string; active: string; children: Snippet } = $props();

  interface Item {
    id: string;
    label: string;
    short?: string;
    icon: string;
    href: string;
  }
  const at = (id: string) => (id === "general" ? paths.settings : `${paths.settings}?section=${id}`);
  // Team shows once the daemon says this Mac is in one.
  const inTeam = $derived(!!fleet.team.value && !fleet.team.value.personal);
  const nav: (Item | null)[] = $derived([
    { id: "general", label: "General", icon: "settings", href: at("general") },
    ...(inTeam || active === "team" ? [{ id: "team", label: "Team", icon: "team", href: paths.team }] : []),
    null,
    { id: "machines", label: "Machines", icon: "machines", href: at("machines") },
    { id: "agents", label: "Coding agents", short: "Agents", icon: "agent", href: at("agents") },
    { id: "projects", label: "Projects", icon: "project", href: at("projects") },
    null,
    { id: "network", label: "Network", icon: "network", href: at("network") },
    { id: "advanced", label: "Advanced", icon: "logs", href: at("advanced") },
  ]);
</script>

<div class="st" data-section={active}>
  <header class="band"><h1>{title}</h1></header>
  <nav class="sn" aria-label="Settings">
    {#each nav as n, i (n?.id ?? `rule${i}`)}
      {#if n}
        <a
          href={n.href}
          class:on={n.id === active}
          aria-current={n.id === active ? "page" : undefined}
          aria-label={n.label}
        >
          {@html icon(n.icon)}
          {#if n.short}<span class="lf">{n.label}</span><span class="ls">{n.short}</span>{:else}<span>
              {n.label}
            </span>{/if}
        </a>
      {:else}
        <hr />
      {/if}
    {/each}
  </nav>
  <div class="sp">{@render children()}</div>
</div>
