<!--
  @component
  The FilterBar: property: value tokens and a free-text tail in one
  field. Clicking it opens the property menu, a property its values;
  typing "agent:" goes straight to agent's values.
-->
<script lang="ts">
  import { agentmark, hostmark, icon, svcmark } from "../icons/icons";
  import { props as properties, valuesOf, type Prop, type Token } from "./filter";
  import type { Fleet, Item } from "./model";
  import { hostOf } from "./model";
  import { thisMac } from "../shell/side";

  let {
    items,
    fleet,
    tokens = $bindable(),
    text = $bindable(),
    global,
    onopen,
  }: {
    items: Item[];
    fleet: Fleet;
    tokens: Token[];
    text: string;
    global: boolean;
    onopen: () => void;
  } = $props();

  let open = $state(false);
  let prop = $state<Prop | null>(null);
  let input = $state("");
  let field: HTMLInputElement;

  const shown = $derived(properties.filter((p) => p.key !== "project" || global));
  const q = $derived(input.toLowerCase().replace(/:.*$/, ""));
  const counts = (p: Prop) => new Set(items.flatMap((it) => valuesOf(it, p))).size;
  const values = $derived.by(() => {
    if (!prop) return [];
    const n = new Map<string, number>();
    for (const it of items) for (const v of valuesOf(it, prop)) n.set(v, (n.get(v) ?? 0) + 1);
    return [...n].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]));
  });

  /** valueIcon is a value's mark: an agent's, a service's, a machine's, an outcome's glyph. */
  function valueIcon(p: Prop, v: string): string {
    switch (p) {
      case "agent": {
        if (v === "you") return `<span class="av-me">${icon("person")}</span>`;
        const m = Object.values(fleet.agents).find((m) => m.title === v);
        return agentmark(m?.slug, v);
      }
      case "service": {
        const k = Object.keys(fleet.services).find((k) => k.endsWith("/" + v));
        return (k && svcmark(fleet.services[k])) || icon("box");
      }
      case "machine": {
        const n = v === thisMac ? (fleet.info?.node ?? "") : v;
        const h = hostOf(fleet, n);
        return h ? `<span class="hm">${hostmark(h)}</span>` : icon("machines");
      }
      case "outcome":
        return icon(v === "failed" ? "alert" : v === "live" ? "activity" : "check");
      case "change":
        return icon(changeGlyph[v] ?? "rebuild");
      case "project":
        return icon("project");
      default:
        return icon("worktree");
    }
  }
  const changeGlyph: Record<string, string> = {
    "own copy": "own-copy",
    new: "new",
    built: "rebuild",
    rebuilt: "rebuild",
    removed: "remove",
    restarted: "restart",
    moved: "move",
    started: "play",
  };

  export function focus(): void {
    field.focus();
    openProps();
  }

  export function close(): void {
    open = false;
  }

  export function isOpen(): boolean {
    return open;
  }

  function openProps(): void {
    onopen();
    open = true;
    prop = null;
  }

  function toggle(p: Prop, v: string): void {
    const i = tokens.findIndex((t) => t.p === p && t.v === v);
    tokens = i >= 0 ? tokens.filter((_, k) => k !== i) : [...tokens, { p, v }];
    input = "";
    text = "";
    open = false;
    field.focus();
  }

  function oninput(): void {
    const m = input.match(/^(\w+):\s*$/);
    const named = m && properties.find((p) => p.key === m[1]);
    if (named) {
      input = "";
      prop = named.key;
      open = true;
      return;
    }
    text = input.includes(":") ? "" : input.trim();
    open = true;
    prop = null;
  }

  function onkeydown(ev: KeyboardEvent): void {
    if (ev.key === "Backspace" && !input && tokens.length) tokens = tokens.slice(0, -1);
    if (ev.key === "Enter") {
      open = false;
      field.blur();
    }
  }

  function arrows(ev: KeyboardEvent): void {
    if (ev.key !== "ArrowDown" && ev.key !== "ArrowUp") return;
    ev.preventDefault();
    ev.stopPropagation();
    const ms = [...(ev.currentTarget as HTMLElement).querySelectorAll<HTMLElement>(".mi:not([hidden])")];
    const i = ms.indexOf(document.activeElement as HTMLElement);
    ms[Math.max(0, Math.min(ms.length - 1, i + (ev.key === "ArrowDown" ? 1 : -1)))]?.focus();
  }
</script>

<svelte:document
  onclick={(ev) => {
    if (!(ev.target as Element).closest?.(".av-fb")) open = false;
  }}
/>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div
  class="av-fb av-busy"
  onclick={(ev) => {
    if ((ev.target as Element).closest(".pop")) return;
    field.focus();
    openProps();
  }}
>
  <span class="av-fbi">{@html icon("search")}</span>
  {#if tokens.length}
    <div class="av-fbt">
      {#each tokens as t, i (t.p + "\u0000" + t.v)}
        <span class="av-tok" data-testid="token">
          <span class="tp">{t.p}</span>
          <span class="tv" class:mono={t.p === "worktree"}>
            {#if t.p !== "worktree"}<span class="tvi">{@html valueIcon(t.p, t.v)}</span>{/if}{t.v}
          </span>
          <button
            class="tx"
            type="button"
            aria-label="Remove {t.p} filter"
            onclick={(ev) => {
              ev.stopPropagation();
              tokens = tokens.filter((_, k) => k !== i);
            }}
          >
            {@html icon("x")}
          </button>
        </span>
      {/each}
    </div>
  {/if}
  <input
    class="av-in"
    type="text"
    placeholder="Search or filter"
    autocomplete="off"
    spellcheck="false"
    aria-label="Search or filter"
    aria-keyshortcuts="Meta+F"
    bind:this={field}
    bind:value={input}
    {oninput}
    {onkeydown}
  />
  <kbd class="av-fbk">⌘F</kbd>
  <div
    class="pop menu av-fp"
    class:open
    class:vals={prop !== null}
    role="menu"
    aria-label="Filter by"
    tabindex="-1"
    onkeydown={arrows}
  >
    {#if prop === null}
      {#each shown as p (p.key)}
        <button
          class="mi"
          type="button"
          role="menuitem"
          hidden={!!q && !p.key.startsWith(q)}
          onclick={(ev) => {
            ev.stopPropagation();
            prop = p.key;
          }}
        >
          <span class="mii">{@html icon(p.icon)}</span><span>{p.label}</span><span class="mik">{counts(p.key)}</span>
        </button>
      {/each}
    {:else}
      {@const p = prop}
      <div class="av-fph">
        <button
          class="av-fpbk"
          type="button"
          aria-label="Back"
          onclick={(ev) => {
            ev.stopPropagation();
            prop = null;
          }}
        >
          {@html icon("chevron-up")}
        </button><span>{p}</span>
      </div>
      {#each values as [v, n] (v)}
        <button
          class="mi"
          type="button"
          role="menuitemcheckbox"
          aria-checked={tokens.some((t) => t.p === p && t.v === v)}
          onclick={(ev) => {
            ev.stopPropagation();
            toggle(p, v);
          }}
        >
          <span class="mii">{@html valueIcon(p, v)}</span><span class:mono={p === "worktree"}>{v}</span><span
            class="mik"
          >
            {n}
          </span>
        </button>
      {/each}
    {/if}
  </div>
</div>
