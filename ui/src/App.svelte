<!--
  @component
  The app's shell: the window frame with the sidebar toggle, back and
  forward, then the sidebar, search, toasts and the keyboard, around the view
  the path names. A project's own path shows its Map. A view this UI doesn't
  have yet shows NotYet.

  On each path change it sets the title and closes any open popover. A link
  to /search opens search over the page with the `q` it carries.

  In the Mac app the chrome row is the window's title bar. The app can't start
  a window drag from an async message, so as the pointer moves the page tells
  it whether it's over the band's empty part. The web view then drags, or
  zooms on a double click, on mouse down itself.
-->
<script lang="ts">
  import { inApp, install } from "./host/host";
  import { icon } from "./icons/icons";
  import Search from "./search/Search.svelte";
  import { command } from "./shell/keys";
  import NotYet from "./shell/NotYet.svelte";
  import { follow, go, internal, nav, route } from "./shell/router.svelte";
  import Sidebar from "./shell/Sidebar.svelte";
  import { sidebar, theme } from "./shell/theme.svelte";
  import { toasts } from "./shell/toast.svelte";
  import { place } from "./shell/views";
  import { ago, fleet, link } from "./stores/fleet.svelte";
  import Account from "./views/Account.svelte";
  import Activity from "./views/Activity.svelte";
  import AddMachine from "./views/AddMachine.svelte";
  import Logs from "./views/Logs.svelte";
  import Machine from "./views/Machine.svelte";
  import Machines from "./views/Machines.svelte";
  import MapView from "./views/Map.svelte";
  import Overview from "./views/Overview.svelte";
  import Projects from "./views/Projects.svelte";
  import Settings from "./views/Settings.svelte";
  import Team from "./views/Team.svelte";
  import WhatsNew from "./views/WhatsNew.svelte";
  import { updates } from "./update/store.svelte";

  let search: Search;
  const here = $derived(place(route.path));

  $effect(() => {
    const undo = [install(nav), follow(), fleet.start(), link.start(), theme.start(), updates.start()];
    return () => undo.forEach((f) => f());
  });

  $effect(() => {
    document.title = here.view === "overview" ? "Displacer" : `${here.title} · Displacer`;
    document.body.dataset.view = here.view;
    for (const p of document.querySelectorAll<HTMLElement>(":popover-open")) p.hidePopover();
  });

  $effect(() => {
    if (route.path.split("?")[0] === "/search") {
      go("/", true);
      search.open(new URLSearchParams(location.search).get("q") ?? "");
    }
  });

  function keydown(ev: KeyboardEvent) {
    const c = command(ev, here.project);
    if (!c) return;
    ev.preventDefault();
    if ("go" in c) go(c.go);
    else if (c.do === "search") search.open("");
    else if (c.do === "sidebar") sidebar.toggle();
    else if (c.do === "back") nav.back();
    else nav.forward();
  }

  let overDrag = false;
  function pointer(ev: MouseEvent) {
    const bridge = window.webkit?.messageHandlers?.displacerApp;
    if (!bridge || !inApp()) return;
    const t = ev.target;
    const on =
      t instanceof Element &&
      !!t.closest(".band, .chrome, .sb-brand") &&
      !t.closest("a, button, input, select, textarea, [role=button], [tabindex], .seg");
    if (on === overDrag) return;
    overDrag = on;
    bridge.postMessage({ op: "dragRegion", on }).catch(() => {});
  }

  $effect(() => {
    document.documentElement.classList.toggle("sb-off", sidebar.off);
  });
</script>

<svelte:window onkeydown={keydown} />
<svelte:document onclick={internal} onmousemove={pointer} />

<div class="window" id="win">
  <div class="chrome">
    <div class="lights" aria-hidden="true"><span></span><span></span><span></span></div>
    <button
      class="chrome-btn tog"
      aria-expanded={!sidebar.off}
      aria-label="Sidebar"
      aria-keyshortcuts="Control+Meta+S"
      onclick={() => sidebar.toggle()}
    >
      {@html icon("sidebar")}
    </button>
    <button
      class="chrome-btn back"
      aria-label="Back"
      aria-disabled={route.depth === 0}
      aria-keyshortcuts="Meta+["
      onclick={nav.back}
    >
      {@html icon("chevron-left")}
    </button>
    <button
      class="chrome-btn fwd"
      aria-label="Forward"
      aria-disabled={route.ahead === 0}
      aria-keyshortcuts="Meta+]"
      onclick={nav.forward}
    >
      {@html icon("chevron-right")}
    </button>
    {#if !link.up || link.stale}
      <span class="chrome-link" class:off={!link.up} role="status" data-testid="link">
        {!link.up ? "reconnecting" : `updated ${ago(link.stale)} ago`}
      </span>
    {/if}
  </div>
  <nav class="sb" id="sidebar" aria-label="Places"><Sidebar onsearch={() => search.open("")} /></nav>
  <main class="content">
    <div class="scroll" id="main">
      {#if here.view === "overview"}
        <Overview />
      {:else if here.view === "map" || here.view === "project"}
        {#key here.project}<MapView id={here.project} />{/key}
      {:else if here.view === "projects"}
        <Projects place={here} />
      {:else if here.view === "machines"}
        <Machines place={here} />
      {:else if here.view === "machine"}
        {#key here.machine}<Machine place={here} />{/key}
      {:else if here.view === "add-machine"}
        <AddMachine place={here} />
      {:else if here.view === "activity"}
        {#key here.project}<Activity place={here} />{/key}
      {:else if here.view === "logs"}
        {#key here.project}<Logs place={here} />{/key}
      {:else if here.view === "settings"}
        <Settings place={here} />
      {:else if here.view === "team"}
        <Team place={here} />
      {:else if here.view === "account"}
        <Account place={here} />
      {:else if here.view === "whats-new"}
        <WhatsNew place={here} />
      {:else}
        <NotYet place={here} />
      {/if}
    </div>
  </main>
</div>
<div class="toasts" aria-live="polite">
  {#each toasts.list as t (t.id)}
    <div class="toast {t.kind}">
      {t.text}
      {#if t.notes.length}<ul>
          {#each t.notes as n (n)}<li>{n}</li>{/each}
        </ul>{/if}
      {#if t.action}<button type="button" class="toast-act" onclick={() => toasts.act(t)}>{t.action.label}</button>{/if}
    </div>
  {/each}
</div>
<Search bind:this={search} />
