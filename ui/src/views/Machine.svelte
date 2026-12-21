<!--
  @component
  A machine's page: what it is and how it's reached, its build, CPU,
  memory and disk, what of yours runs there by project and worktree,
  the link and what happened there lately; and the actions on it:
  updating it, moving everything of yours off and taking it out of the
  team.
-->
<script lang="ts">
  import "../styles/machines.css";
  import "../styles/machine.css";
  import { agentmark, crescent, hostglyph, hostmark, icon, svcmark, trail } from "../icons/icons";
  import { drain, moveHere, remove } from "../machines/actions";
  import { detail } from "../machines/detail";
  import { emptyGlyph, spark } from "../machines/glyph";
  import Health from "../machines/Health.svelte";
  import Update from "../machines/Update.svelte";
  import { cards } from "../machines/model";
  import { machineData } from "../machines/store.svelte";
  import type { Done } from "../map/actions";
  import { plural } from "../overview/format";
  import { placed as placedAt } from "../shell/popover";
  import { go } from "../shell/router.svelte";
  import { toast } from "../shell/toast.svelte";
  import { paths, type Place } from "../shell/views";
  import { fleet, link } from "../stores/fleet.svelte";
  import { coresText } from "../machines/model";

  let { place }: { place: Place } = $props();
  const name = $derived(place.machine);

  $effect(() => machineData.start());

  const d = $derived.by(() => {
    const x = machineData.input;
    if (!x) return undefined;
    return detail(x, cards(x), name, machineData.events.value ?? [], link.now) ?? null;
  });
  const error = $derived(fleet.info.error ?? fleet.statuses.error);

  let q = $state("");
  const query = $derived(q.trim().toLowerCase());
  let folded = $state<Record<string, boolean>>({});
  const anyOpen = $derived((d?.projects ?? []).some((b) => !folded[b.project]));
  let busy = $state(false);
  let confirmRemove = $state<HTMLDialogElement>();

  function foldAll() {
    const close = anyOpen;
    folded = Object.fromEntries((d?.projects ?? []).map((b) => [b.project, close]));
  }

  async function act(run: () => Promise<Done>, after?: () => void) {
    for (const p of document.querySelectorAll(":popover-open")) (p as HTMLElement).hidePopover();
    busy = true;
    const r = await run();
    busy = false;
    toast(r.ok ? "ok" : "bad", r.text, r.notes);
    if (r.ok) after?.();
  }

  const shown = (search: string) => !query || search.includes(query);
</script>

{#snippet keycap(a: { slug: string; name: string })}<span class="ag" title={a.name}>
    {@html agentmark(a.slug, a.name)}
  </span>{/snippet}

<header class="band">
  <h1 class="crumbs">
    <a href={paths.machines}>{@html icon("machines")}<span>Machines</span></a>{@html icon("chevron-right")}<span
      class="mono ellip"
    >
      {d?.card.name ?? name}
    </span>
  </h1>
  {#if d}
    <div class="band-end">
      {#if d.card.update}<Update {name} shown={d.card.name} u={d.card.update} />{/if}
      {#if d.card.containers && d.moveTo.length}
        <button
          class="btn"
          type="button"
          popovertarget="md-move"
          aria-haspopup="menu"
          aria-expanded="false"
          disabled={busy}
        >
          {@html icon("move")}{d.card.down ? "Start elsewhere" : "Move off"}{@html icon("chevron-down")}
        </button>
        <div
          class="pop menu"
          id="md-move"
          popover
          role="menu"
          aria-label="Move everything of yours to"
          {@attach placedAt("bottom-end")}
        >
          <p class="mh">Move {plural(d.card.containers, "container")} to</p>
          {#each d.moveTo as m (m.node)}
            <button
              class="mi"
              role="menuitem"
              onclick={() => act(() => drain(name, m.node, { from: d!.card.name, to: m.name }))}
            >
              {m.name}
            </button>
          {/each}
        </div>
      {/if}
      {#if d.canRemove}
        <button
          class="btn ib-btn"
          type="button"
          popovertarget="md-more"
          aria-haspopup="menu"
          aria-expanded="false"
          aria-label="More"
        >
          <svg class="i" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
            <circle cx="3" cy="8" r="1.5" /><circle cx="8" cy="8" r="1.5" /><circle cx="13" cy="8" r="1.5" />
          </svg>
        </button>
        <div class="pop menu" id="md-more" popover role="menu" aria-label="More" {@attach placedAt("bottom-end")}>
          <button
            class="mi ko"
            role="menuitem"
            onclick={() => {
              document.getElementById("md-more")?.hidePopover();
              confirmRemove?.showModal();
            }}
          >
            {@html icon("remove")}Remove from team…
          </button>
        </div>
      {/if}
    </div>
  {/if}
</header>

{#if d === undefined}
  {#if error}<p class="card-empty" data-testid="error">{error}</p>{/if}
{:else if d === null}
  <div class="md-none" data-testid="no-machine">
    <h3>No machine named {name}</h3>
    <p class="secondary">It may have been removed from the team.</p>
  </div>
{:else}
  {@const c = d.card}
  <div class="md" data-m={c.id} data-testid="machine">
    <div class="md-head">
      <span class="md-mark">
        <span class="hm">{@html hostmark(c.host)}</span>{#if c.cluster && c.host !== "kubernetes"}<span
            class="k8s"
            title="Kubernetes"
          >
            {@html hostglyph("kubernetes")}
          </span>{/if}
      </span>
      <div class="md-id">
        <div class="md-t">
          <span class="md-n mono">{c.name}</span>
          {#if c.version.text}<span class="ver {c.version.state}" title="displacer build" data-testid="version">
              {c.version.text}
            </span>{/if}
          {#if d.kind}<span class="md-k mono ellip">{d.kind}</span>{/if}
        </div>
        <div class="md-s">
          <Health down={c.down} wait={c.wait} refused={c.refused} anim />
          {#if c.down}
            {#if d.unreach?.since}<span class="secondary">since {d.unreach.since}</span>{/if}
            <i class="vr"></i><span class="ko-t">no link</span>
          {:else if !c.wait}
            <i class="vr"></i><span class="lkw">
              {#if c.relayed}{@html crescent("relay-cm")}{/if}{c.link}
            </span>
            {#if d.person}<i class="vr"></i><span class="who">{@html icon("person")}{d.person}</span>{/if}
          {/if}
        </div>
      </div>
    </div>
    {#if c.version.note && !c.refused}<p class="md-compat" data-testid="compat">{c.version.note}</p>{/if}

    {#if c.refused}
      <section class="card ko md-down" aria-label="Incompatible">
        <h2>{@html icon("alert")}Its build is outside this one's protocol window</h2>
        <p class="md-why">{c.version.note}</p>
        <div class="md-fix"><span class="secondary">Fix</span><span>update displacer on one of the two</span></div>
      </section>
    {:else if d.unreach}
      {@const u = d.unreach}
      <section class="card ko md-down" aria-label="Unreachable">
        <h2>
          {@html icon("alert")}Unreachable{#if u.since}{" "}since {u.since}{/if}{#if u.for}<span class="n mono">
              {u.for}
            </span>{/if}
        </h2>
        {#if u.attempts.length}
          <div class="md-att">
            {#each u.attempts as a, i (i)}<span>{a.way}</span><span class="mono">{a.addr}</span><span>
                {a.err}
              </span>{/each}
          </div>
        {:else if u.why}<p class="md-why">{u.why}</p>{/if}
        {#if u.fix}<div class="md-fix"><span class="secondary">Fix</span><span>{u.fix}</span></div>{/if}
      </section>
    {/if}

    <div class="md-stats">
      {#each d.stats as s (s.label)}
        <section class="card md-stat" class:unk={!s.known} aria-label={s.label}>
          <div class="sl">
            <span class="secondary">{s.label}</span>
            <span class="sv">
              <b>{s.free}</b><span class="of">{s.of ? ` / ${s.of} ${s.unit}` : ` ${s.unit}`}</span>
            </span>
          </div>
          <span class="meter"><i style:width="{Math.max(0, Math.min(100, s.fill))}%"></i></span>
          {#if s.cap}<span class="cap secondary">{s.cap}</span>{/if}
          {#if s.label !== "Disk"}{@html spark(s.trace)}{/if}
        </section>
      {/each}
    </div>

    {#if d.projects.length}
      <section class="md-run" aria-label={d.label} data-testid="running">
        <div class="md-rh">
          <h2 class="sec">{d.label}<span class="n mono">{c.containers}</span></h2>
          <label class="find sm">
            {@html icon("search")}<input
              type="search"
              bind:value={q}
              placeholder="Filter {c.containers}"
              aria-label="Filter containers"
            />
          </label>
          <button class="more" type="button" onclick={foldAll}>{anyOpen ? "Fold all" : "Unfold all"}</button>
        </div>
        <div class="md-th" aria-hidden="true">
          <span></span><span>Service</span><span></span><span>Port</span><span></span>
        </div>
        <div>
          {#each d.projects as b (b.project)}
            <details
              class="pb"
              open={!folded[b.project] || !!query}
              ontoggle={(e) => (folded[b.project] = !(e.currentTarget as HTMLDetailsElement).open)}
            >
              <summary class="pb-h">
                <span class="chev">{@html icon("chevron-right")}</span>{@html icon("project", "", true)}<b>
                  {b.project}
                </b>
                <span class="mono secondary">{plural(b.worktrees, "worktree")}</span>
                <span class="ags">
                  {#each b.agents as a, i (i)}{@render keycap(a)}{/each}{#if b.live}{@html trail()}{/if}
                </span>
                <span class="pb-mk">{@html b.marks.map(svcmark).join("")}</span><b class="pb-n mono">{b.n}</b>
              </summary>
              {#each b.instances as ib (ib.id)}
                {#if ib.rows.some((r) => shown(r.search))}
                  <div class="ib-h">
                    <a class="mono" href={paths.map(ib.id)}>{ib.label}</a>
                    {#if ib.agent}{@render keycap(ib.agent)}{/if}
                    {#if ib.own}<span class="secondary">{ib.own} own</span>{/if}
                  </div>
                  {#each ib.rows as r (r.name)}
                    {#if shown(r.search)}
                      <div class="svr" class:busy={r.busy}>
                        <span class="sm">{@html svcmark(r.mark)}</span><span class="mono">{r.name}</span>
                        <span class="own">
                          {#if r.own}{@html icon("own-copy")}{/if}
                        </span>
                        <span class="mono">{r.port || "—"}</span>
                        {#if r.busy}<span class="live">{@html trail(true)}<span>{r.busy}</span></span>{/if}
                      </div>
                    {/if}
                  {/each}
                {/if}
              {/each}
            </details>
          {/each}
        </div>
      </section>
    {:else if !c.down}
      <section class="md-run" aria-label="Running" data-testid="running">
        <h2 class="sec">Running<span class="n mono">0</span></h2>
        <div class="md-empty">
          <span class="thw lg">{@html emptyGlyph(d.slots)}</span>
          <div>
            <h3>Nothing on {c.name} yet</h3>
            {#if d.slots}<p class="mono secondary">
                {d.slots} slots{#if d.cores}{" · "}{coresText(d.cores)}{/if}
              </p>{/if}
            {#if d.moveHere.length}
              <button
                class="btn pri"
                type="button"
                popovertarget="md-here"
                aria-haspopup="menu"
                aria-expanded="false"
                disabled={busy}
              >
                {@html icon("move")}Move a service here{@html icon("chevron-down")}
              </button>
              <div
                class="pop menu"
                id="md-here"
                popover
                role="menu"
                aria-label="Move a service here"
                {@attach placedAt()}
              >
                {#each d.moveHere as m (m.id + m.service)}
                  <button class="mi" role="menuitem" onclick={() => act(() => moveHere(m.id, m.service, name))}>
                    <span class="ml"><b class="mono">{m.service}</b><span class="secondary">{m.where}</span></span>
                  </button>
                {/each}
              </div>
            {/if}
          </div>
        </div>
      </section>
    {/if}

    {#if d.link || d.recent.length}
      <div class="md-foot">
        {#if d.link}
          <section class="card md-link" aria-label="Link">
            <div class="card-h"><h2>Link</h2></div>
            <div class="lk-big">
              {#if c.relayed}{@html crescent("relay-cm")}{/if}<b>{d.link.path}</b>
            </div>
            <dl class="kv">
              {#if d.link.addr}<dt>Address</dt>
                <dd class="mono">{d.link.addr}</dd>{/if}
              {#if d.link.via}<dt>Via</dt>
                <dd class="mono">{d.link.via}</dd>{/if}
              {#if d.link.print}<dt>Certificate</dt>
                <dd class="mono">{d.link.print}</dd>{/if}
            </dl>
            {#if d.link.why}<p class="md-why">{d.link.why}</p>{/if}
            {#if d.link.fix}<div class="md-fix"><span class="secondary">Fix</span><span>{d.link.fix}</span></div>{/if}
          </section>
        {/if}
        {#if d.recent.length}
          <section class="card md-recent" aria-label="Recent">
            <div class="card-h">
              <h2>Recent</h2>
              <a class="more" href={paths.activity()}>Activity{@html icon("chevron-right")}</a>
            </div>
            <div class="rows">
              {#each d.recent as e, i (i)}
                <div class="row tight">
                  <span class="mono secondary">{e.time}</span>
                  <span class="ellip">
                    {e.message}{#if e.project}{" "}<span class="secondary">· {e.project}</span>{/if}
                  </span>
                </div>
              {/each}
            </div>
          </section>
        {/if}
      </div>
    {/if}
  </div>

  {#if d.canRemove}
    <dialog class="sheet md-confirm" bind:this={confirmRemove} aria-labelledby="md-rm-t">
      <h2 id="md-rm-t">Take {c.name} out of the team?</h2>
      <p>
        Its agent stops taking anyone's certificate, and its identity can't join again. To add the server back, start
        its agent with a new state directory.
      </p>
      <div class="sheet-acts">
        <button class="btn" type="button" onclick={() => confirmRemove?.close()}>Cancel</button>
        <button
          class="btn danger"
          type="button"
          onclick={() => {
            confirmRemove?.close();
            void act(
              () => remove(name),
              () => go(paths.machines),
            );
          }}
        >
          Remove
        </button>
      </div>
    </dialog>
  {/if}
{/if}
