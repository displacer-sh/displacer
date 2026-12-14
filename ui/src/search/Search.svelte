<!--
  @component
  Search, ⌘K: a dialog over the page. Its candidates come from what the
  shell already reads (items.ts), and typing ranks them (rank.ts). A
  service can be moved from here: "move db to …" lists the machines with
  room, Enter reviews the move and ⌘Enter makes it.
-->
<script lang="ts">
  import { post } from "../api/client";
  import type { PlaceResult } from "../api/gen/controller";
  import { hostmark, icon, trail } from "../icons/icons";
  import { go } from "../shell/router.svelte";
  import { toast } from "../shell/toast.svelte";
  import { paths } from "../shell/views";
  import { fleet } from "../stores/fleet.svelte";
  import { items, type Item, type MachineItem, type ServiceItem } from "./items";
  import { find, recent, remember, type Row } from "./rank";

  let dlg: HTMLDialogElement;
  let input = $state<HTMLInputElement>();
  let q = $state("");
  let sel = $state(0);
  let confirming = $state(false);
  let target = $state<MachineItem>();
  let keys = $state<string[]>([]);

  const all = $derived(
    fleet.info.value
      ? items({
          info: fleet.info.value,
          statuses: fleet.statuses.value?.statuses ?? {},
          stats: fleet.stats.value,
          pins: fleet.prefs.value?.pinned ?? [],
        })
      : undefined,
  );
  const res = $derived(all ? find(q, all, keys) : undefined);
  const rows = $derived(res?.groups.flatMap((g) => g.rows) ?? []);
  const mode = $derived(confirming ? "confirm" : (res?.mode ?? "find"));
  const cur = $derived(rows[sel]);

  $effect(() => {
    // Reading q makes every new query start at the top.
    void q;
    sel = 0;
  });
  $effect(() => {
    if (res?.mode === "move") target = cur?.item?.kind === "machine" ? cur.item : undefined;
  });

  /** open shows the search with q typed. */
  export function open(text = ""): void {
    keys = recent();
    q = text;
    confirming = false;
    if (!dlg.open) dlg.showModal();
    input?.focus();
    input?.select();
  }

  const close = () => dlg.open && dlg.close();

  let goBtn = $state<HTMLButtonElement>();
  $effect(() => {
    if (confirming) goBtn?.focus();
  });

  function escape(): void {
    if (confirming) {
      confirming = false;
      queueMicrotask(() => input?.focus());
      return;
    }
    close();
  }

  const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

  async function move(fresh: boolean): Promise<void> {
    const s = res?.service;
    if (!s || !target) return;
    const to = target;
    remember(s.key);
    close();
    toast("", `${s.name} → ${to.name}: started`);
    try {
      const r = await post<PlaceResult>(`/v1/projects/${encodeURIComponent(s.id)}/place`, {
        service: s.name,
        placement: to.node,
        fresh,
      });
      toast("ok", `${s.name} moved to ${to.name}${fresh ? " with a fresh volume" : ""}`, r.notes ?? []);
    } catch (e) {
      toast("bad", `${s.name} → ${to.name}: ${message(e)}`);
    }
  }

  async function act(what: "fork" | "unfork", id: string, service: string, key: string): Promise<void> {
    remember(key);
    close();
    toast("", `${what} ${service}: started`);
    try {
      await post(
        `/v1/projects/${encodeURIComponent(id)}/${what}`,
        what === "fork" ? { service, placement: "" } : { service },
      );
      toast("ok", what === "fork" ? `${service}: own copy made` : `${service}: own copy dropped`);
    } catch (e) {
      toast("bad", `${what} ${service}: ${message(e)}`);
    }
  }

  function open_(href: string, key?: string): void {
    if (key) remember(key);
    close();
    go(href);
  }

  function activate(row: Row | undefined, alt: boolean): void {
    if (!row) return;
    if (mode === "move") {
      if (alt) void move(false);
      else if (target) confirming = true;
      return;
    }
    if (row.act === "look") return open_(`${paths.activity()}?q=${encodeURIComponent(row.query ?? "")}`);
    if (row.act && row.item) {
      const s = row.item;
      if (row.act === "move") q = `move ${s.name} to `;
      else if (row.act === "logs") open_(paths.logs(s.id, s.name), s.key);
      else void act("unfork", s.id, s.name, s.key);
      return;
    }
    const it = row.item;
    if (!it) return;
    if (it.kind === "service" && alt) {
      q = `move ${it.name} to `;
      return;
    }
    if (it.kind === "suggest" && it.fork) return void act("fork", it.fork.id, it.fork.service, it.key);
    if (it.href) open_(it.href, it.key);
  }

  function key(ev: KeyboardEvent): void {
    if (confirming) {
      if (ev.key === "Enter") {
        ev.preventDefault();
        void move(ev.metaKey);
      }
      return;
    }
    const n = rows.length;
    if (ev.key === "ArrowDown" || (ev.ctrlKey && ev.key === "n")) {
      ev.preventDefault();
      if (n) sel = (sel + 1) % n;
    } else if (ev.key === "ArrowUp" || (ev.ctrlKey && ev.key === "p")) {
      ev.preventDefault();
      if (n) sel = (sel - 1 + n) % n;
    } else if (ev.key === "Enter") {
      ev.preventDefault();
      activate(cur, ev.metaKey);
    }
  }

  const scrolled = (on: boolean) => (el: HTMLElement) => {
    if (on) el.scrollIntoView({ block: "nearest" });
  };

  const hints = $derived.by((): string[] => {
    if (mode === "move") return target ? ["review", "now"] : [];
    if (mode === "none") return ["look"];
    const it = cur?.item;
    if (cur?.act && cur.act !== "look") return ["act"];
    if (it?.kind === "service" && !cur?.act) return ["map", "move"];
    if (it?.kind === "suggest" && it.fork) return ["act"];
    return cur ? ["open"] : [];
  });

  const from = $derived(res?.service ? all?.machines.find((m) => m.node === res.service?.node) : undefined);
  const GB = (n: number) => (Math.round(n * 10) / 10).toString();

  function marked(name: string, w: string): [string, string, string] {
    const i = w ? name.toLowerCase().indexOf(w) : -1;
    return i < 0 ? [name, "", ""] : [name.slice(0, i), name.slice(i, i + w.length), name.slice(i + w.length)];
  }
</script>

{#snippet hm(name: string, host: string)}<span class="hm" title={name}>{@html hostmark(host)}</span>{/snippet}

{#snippet svcIcon(s: ServiceItem)}<span class="svcmark glyph">{@html icon("container")}</span>{/snippet}

{#snippet machineName(m: MachineItem)}<span class="sx-ic">{@render hm(m.name, m.host)}</span><span class="sx-mn">
    {m.name}
  </span>{/snippet}

{#snippet name(text: string, mono = false)}
  {@const [a, b, c] = marked(text, res?.mark ?? "")}
  <span class="sx-n" class:mono>
    {a}{#if b}<u>{b}</u>{/if}{c}
  </span>
{/snippet}

{#snippet item(it: Item)}
  {#if it.kind === "project"}
    <span class="sx-ic">{@html icon("project", "sb-pj", true)}</span>{@render name(it.name)}<span class="sx-s"></span>
    <span class="sx-e hms">
      {#each it.hosts as h (h.name)}{@render hm(h.name, h.host)}{/each}
    </span>
    <span class="sx-d">
      <span><b class="mono">{it.running}</b> running</span><span>
        <b class="mono">{it.active}</b> of <b class="mono">{it.total}</b> worktrees
      </span>{#if it.live}<span class="go">
          {@html trail()}<span class="mono">{it.liveBranch}</span>
          {it.live}
        </span>{/if}
    </span>
  {:else if it.kind === "service"}
    <span class="sx-ic">{@render svcIcon(it)}</span>{@render name(it.name)}<span class="sx-s">
      {it.project} · <span class="mono">{it.branch}</span>
    </span>
    <span class="sx-e">
      {#if it.forked}{@html icon("own-copy")}{/if}{@render hm(it.nodeName, it.host)}<span>{it.nodeName}</span>
    </span>
    <span class="sx-d">
      {#if it.image}<span>{it.image}</span>{/if}{#if it.addr}<span class="mono">{it.addr}</span>{/if}<span>
        <i class="dot" class:ko={!(it.svc.state === "running" || it.svc.state === "done")}></i>{it.svc.status ||
          it.svc.state}
      </span>{#each it.owners as o (o)}<span><span class="mono">{o}</span> own copy</span>{/each}
    </span>
  {:else if it.kind === "machine"}
    <span class="sx-ic">{@render hm(it.name, it.host)}</span>{@render name(it.name, !it.local)}<span class="sx-s">
      {#if it.team}{@html icon("team")}{/if}
    </span>
    <span class="sx-e">
      {#if it.down}<span class="ko">{@html icon("alert")}unreachable</span>{:else}<span>
          {it.link}
        </span>{#if it.memTotal}<span class="mono sx-free" class:ko={it.low}>
            {#if it.low}{@html icon("alert")}{/if}<b>{GB(it.memFree)}</b> GB free
          </span>{/if}{/if}
    </span>
    {#if it.memTotal}
      <span class="sx-d sx-meters">
        <span class="meter" aria-hidden="true">
          <i style:width="{(100 * (it.memTotal - it.memFree)) / it.memTotal}%"></i>
        </span><span class="mono">{GB(it.memTotal - it.memFree)} / {GB(it.memTotal)} GB</span><span
          class="meter"
          aria-hidden="true"
        >
          <i style:width="{it.cpuTotal ? (100 * (it.cpuTotal - it.cpuFree)) / it.cpuTotal : 0}%"></i>
        </span><span class="mono">{GB(it.cpuTotal - it.cpuFree)} of {it.cpuTotal} cores</span>
      </span>
    {/if}
  {:else if it.kind === "worktree"}
    <span class="sx-ic">{@html icon("worktree")}</span>{@render name(it.name, true)}<span class="sx-s">
      {it.project}{#each it.agents as a (a)}
        · {a}{/each}
    </span>
    <span class="sx-e">
      {#if it.live}{@html trail()}{:else if !it.up}<span>stopped</span>{/if}
    </span>
    <span class="sx-d">
      {#if it.live}<span class="go">{it.live}</span>{:else if it.up}<span>running</span>{:else}<span>stopped</span>{/if}
    </span>
  {:else if it.kind === "suggest"}
    <span class="sx-ic">{@html icon(it.icon)}</span>{@render name(it.name)}<span class="sx-s">{it.sub}</span>
    <span class="sx-e">
      {#if it.hint.startsWith("⌘")}<kbd>{it.hint}</kbd>{:else if it.hint}<span>{it.hint}</span>{/if}
    </span>
  {:else}
    <span class="sx-ic">{@html icon(it.icon, "", it.iso)}</span>{@render name(it.name)}<span class="sx-s"></span><span
      class="sx-e"
    >
      <kbd>{it.keys}</kbd>
    </span>
  {/if}
{/snippet}

{#snippet action(r: Row)}
  {#if r.act === "look"}
    <span class="sx-ic">{@html icon("activity")}</span><span class="sx-n">
      <span class="mono sx-v">{r.query}</span> in Activity
    </span><span class="sx-s">all projects</span><span class="sx-e"></span>
  {:else if r.act && r.item}
    {@const s = r.item}
    <span class="sx-ic">{@html icon(r.act === "move" ? "move" : r.act === "unfork" ? "remove" : "logs")}</span>
    <span class="sx-n">
      {#if r.act === "move"}Move <b class="sx-v">{s.name}</b> to…{:else if r.act === "unfork"}Drop the own copy of <b
          class="sx-v"
        >
          {s.name}
        </b>{:else}Logs of
        <b class="sx-v">{s.name}</b>{/if}
    </span>
    <span class="sx-s">{s.project} · <span class="mono">{s.branch}</span></span>
    <span class="sx-e">
      {#if r.act === "move"}<kbd>⌘↵</kbd>{/if}
    </span>
  {/if}
{/snippet}

<dialog
  class="sx"
  aria-label="Search"
  data-mode={mode}
  bind:this={dlg}
  oncancel={(e) => {
    e.preventDefault();
    escape();
  }}
  onclick={(e) => {
    if (e.target === dlg) close();
  }}
  onkeydown={key}
>
  <div class="sx-top">
    <label class="sx-q" data-sx-mode="find">
      {@html icon("search")}<input
        class="sx-in"
        type="text"
        placeholder="Search or type a command"
        autocomplete="off"
        spellcheck="false"
        role="combobox"
        aria-autocomplete="list"
        aria-controls="sx-list"
        aria-expanded="true"
        aria-label="Search"
        aria-activedescendant={cur ? `sx-o-${sel}` : undefined}
        bind:this={input}
        bind:value={q}
      /><kbd>esc</kbd>
    </label>
    <div class="sx-ch" data-sx-mode="confirm">
      <button class="ib sx-back" type="button" aria-label="Back" onclick={escape}>{@html icon("chevron-left")}</button>
      <span class="sx-title">
        {#if res?.service}{@html icon("move")}<b>Move</b><span class="sx-ic">{@render svcIcon(res.service)}</span><b>
            {res.service.name}
          </b><span class="sx-s">{res.service.project} · <span class="mono">{res.service.branch}</span></span>{/if}
      </span><kbd>esc</kbd>
    </div>
  </div>
  <div class="sx-mv" data-sx-mode="move">
    {#if res?.service}
      {@html icon("move")}<b>Move</b><span class="sx-ic">{@render svcIcon(res.service)}</span><b>
        {res.service.name}
      </b><span class="sx-s">{res.service.project} · <span class="mono">{res.service.branch}</span></span><span
        class="sx-sp"
      ></span>{#if from}{@render machineName(from)}{/if}{#if target}{@html icon("arrow-right")}{@render machineName(
          target,
        )}{/if}
    {/if}
  </div>
  <div class="sx-body">
    <div class="sx-list" id="sx-list" role="listbox" aria-label="Results">
      {#if res}
        {@const offsets = res.groups.map((_, gi) => res.groups.slice(0, gi).reduce((n, g) => n + g.rows.length, 0))}
        {#each res.groups as g, gi (g.title)}
          <div class="sx-g" role="presentation">
            {g.title}{#if g.count}<span class="n mono">{g.count}</span>{/if}
          </div>
          {#each g.rows as r, ri (ri)}
            {@const i = offsets[gi]! + ri}
            <div
              class="sx-i"
              class:on={i === sel}
              id="sx-o-{i}"
              role="option"
              tabindex="-1"
              aria-selected={i === sel}
              data-kind={r.act ? (r.act === "look" ? "look" : "action") : r.item?.kind}
              {@attach scrolled(i === sel)}
              onmousemove={() => (sel = i)}
              onclick={(e) => activate(r, e.metaKey)}
              onkeydown={() => {}}
            >
              {#if r.act}{@render action(r)}{:else if r.item}{@render item(r.item)}{/if}
            </div>
          {/each}
        {/each}
      {/if}
    </div>
    <div class="sx-none" data-sx-mode="none"><p>No results for <q class="mono">{q.trim()}</q></p></div>
    <div class="sx-cf" data-sx-mode="confirm">
      {#if confirming && res?.service && target}
        {@const s = res.service}
        <div class="sx-fromto">
          <span class="sx-end sx-from">
            {#if from}<span class="sx-en">{@render machineName(from)}</span><span class="sx-el">{from.link}</span>{/if}
          </span>{@html icon("arrow-right")}<span class="sx-end sx-to">
            <span class="sx-en">{@render machineName(target)}</span><span class="sx-el">{target.link}</span>
          </span>
        </div>
        <dl class="sx-facts">
          {#if s.addr}<div class="sx-addr">
              <dt>Address</dt>
              <dd><span class="mono sx-v">{s.addr}</span><span class="ok">{@html icon("check")}kept</span></dd>
            </div>{/if}
          <div class="sx-usedby">
            <dt>Used by</dt>
            <dd class="sx-v">
              {#each s.usedBy as u (u)}<span class="mono">{u}</span>{/each}
            </dd>
          </div>
          {#if s.notMoved.length}
            <div class="sx-notmoved">
              <dt>Not moved</dt>
              <dd class="sx-v">
                {#each s.notMoved as c (c.branch)}<span>
                    <span class="mono">{c.branch}</span>{@html icon("own-copy")}own copy{@render hm(
                      c.nodeName,
                      c.host,
                    )}{c.nodeName}
                  </span>{/each}
              </dd>
            </div>
          {/if}
          {#if target.memTotal}
            <div class="sx-room">
              <dt class="sx-v">{target.name}</dt>
              <dd>
                <span class="meter">
                  <i style:width="{(100 * (target.memTotal - target.memFree)) / target.memTotal}%"></i>
                </span><span class="mono sx-roomt">
                  {GB(target.memTotal - target.memFree)} / {GB(target.memTotal)} GB
                </span>
              </dd>
            </div>
          {/if}
        </dl>
      {/if}
    </div>
  </div>
  <footer class="sx-foot">
    <span class="sx-ar" aria-hidden="true">
      <kbd>{@html icon("chevron-up")}</kbd><kbd>{@html icon("chevron-down")}</kbd>
    </span>
    <span class="sx-hints">
      <span hidden={!hints.includes("open")}>Open<kbd>↵</kbd></span>
      <span hidden={!hints.includes("map")}>Open on Map<kbd>↵</kbd></span><span hidden={!hints.includes("move")}>
        Move…<kbd>⌘↵</kbd>
      </span>
      <span hidden={!hints.includes("act")}>Do it<kbd>↵</kbd></span>
      <span hidden={!hints.includes("review")}>Review<kbd>↵</kbd></span><span hidden={!hints.includes("now")}>
        Move now<kbd>⌘↵</kbd>
      </span>
      <span hidden={!hints.includes("look")}>Search<kbd>↵</kbd></span>
    </span>
    <span class="sx-cfb" data-sx-mode="confirm">
      <button class="btn" type="button" onclick={escape}>Back<kbd>esc</kbd></button><span class="sx-sp"></span><button
        class="btn"
        type="button"
        onclick={() => move(true)}
      >
        Move, fresh volume<kbd>⌘↵</kbd>
      </button><button class="btn pri" type="button" bind:this={goBtn} onclick={() => move(false)}>
        Move<kbd>↵</kbd>
      </button>
    </span>
  </footer>
</dialog>
