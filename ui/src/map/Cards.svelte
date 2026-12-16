<!-- @component
The Map's floating cards: the picked container (with Move to, Restart, Logs
and its own copy), a route or a link, the hub, a machine that stopped
answering, and, with nothing picked, the shown worktree. Everything they show
is read again on each render (`ui.rev`).
-->
<script lang="ts">
  import type { MapContainer, MapHost } from "../api/gen/daemon";
  import { crescent, hostglyph, icon, svcmark } from "../icons/icons";
  import { toast } from "../shell/toast.svelte";
  import { paths } from "../shell/views";
  import { fork, home, logs, place, sync } from "./actions";
  import type { MapCanvas } from "./canvas";
  import { render } from "./focus";
  import { count, downFor, elsewhere } from "./format";
  import type { Box, Scene, Step } from "./scene.svelte";

  let { canvas }: { canvas: MapCanvas } = $props();

  const S: Scene = $derived(canvas.S);
  const STEP: Record<Step, string> = {
    move: "moving",
    hold: "starting",
    serve: "serving",
    fail: "failed",
    restart: "restarting",
  };
  const PATHW: Record<string, string> = {
    local: "local",
    p2p: "p2p",
    direct: "direct",
    relayed: "relayed via the hub",
  };
  const MAXMARKS = 8;

  const v = $derived.by(() => {
    void S.ui.rev;
    const D = S.D;
    if (!D) return null;
    const picked = S.ui.picked;
    const sel = S.ui.sel;
    const wt = S.wtOf(sel);
    return { D, picked, sel, wt, c: picked ? S.C[picked] : undefined };
  });

  const markOf = (c: MapContainer | undefined) => svcmark(c?.mark);
  /** glyphOf is a machine's cloud mark, else its glyph; This Mac keeps its own. */
  const glyphOf = (h: MapHost) => (h.mark && !h.local ? hostglyph(h.mark) : icon(h.icon || "servers"));
  const hostIcon = (h: string) => icon(S.H[h]?.icon ?? S.D?.hosts?.[h]?.icon ?? "servers");

  /** box is the picked container's card. */
  const box = $derived.by(() => {
    if (!v?.c) return null;
    const c = v.c;
    const mv = S.move && S.move.id === c.id ? S.move : null;
    const rec = S.recent[c.id] && S.recent[c.id]!.until > S.clock ? S.recent[c.id]! : null;
    const roaming = !!mv && mv.step !== "fail";
    const word: Step | null = roaming ? null : mv ? mv.step : rec ? rec.word : null;
    const lost = S.hostDown(c.host);
    const ok = c.ok && !lost;
    const wt = S.wtOf(c.wt);
    const branch = wt?.branch;
    const dbs = (c.dbs ?? []).slice().sort((a, b) => Number(b.branch === branch) - Number(a.branch === branch));
    return {
      c,
      wt,
      mv,
      rec,
      roaming,
      lost,
      ok,
      dbs,
      step: word ? STEP[word] : (c.busy ?? ""),
      stepCls: word === "fail" ? "bad" : word || c.busy ? "go" : "",
      inWt: v.sel !== "main" && S.uses().has(c.id),
      sv: roaming
        ? `moving → ${S.hostName(mv!.to)}`
        : ok
          ? c.state === "done"
            ? "done"
            : "running"
          : lost
            ? "unreachable"
            : c.state || "stopped",
      dim: roaming
        ? STEP[mv!.step]
        : rec?.word === "fail"
          ? (rec.why ?? "")
          : lost
            ? downFor(S.H[c.host]?.since)
            : (c.status ?? "").replace(/^Up /, ""),
    };
  });

  let menu = $state(false);
  let menuEl = $state<HTMLElement>();
  $effect(() => {
    void v?.picked;
    if (S.move) menu = false;
  });

  /** The machines a container can go to: those linked to every machine its peers run on, then the rest. */
  const targets = $derived.by(() => {
    const c = box?.c;
    if (!c || !menu) return { on: [], off: [] };
    const peers = new Set<string>();
    for (const [a, b] of Object.values(v!.D.lines ?? {}).flat()) {
      if (a === c.id && b && S.C[b]) peers.add(S.C[b]!.host);
      if (b === c.id && a && S.C[a]) peers.add(S.C[a]!.host);
    }
    const away = elsewhere(v!.D);
    const linked = (h: string, p: string) =>
      h === p || !!S.bandBetween(h, p) || (!!away.find((e) => e.id === h)?.link && !!S.H[p]?.local);
    type T = MapHost & { away?: boolean; free: number };
    const cands: T[] = [
      ...Object.values(S.H)
        .filter((h) => h.id !== c.host)
        .map((h) => ({ ...h, free: S.freeSlots(h.id).length })),
      ...away.map((e) => ({ ...e, away: true, free: 0 })),
    ];
    const on: T[] = [];
    const off: T[] = [];
    for (const h of cands) ([...peers].every((p) => linked(h.id, p)) ? on : off).push(h);
    return { on, off };
  });
  const room = (h: { down?: boolean; away?: boolean; free: number }) =>
    h.down ? "unreachable" : h.away ? "joins the map" : h.free ? count(h.free, "free slot") : "room to grow";

  function openMenu() {
    menu = !menu;
    if (menu) queueMicrotask(() => menuEl?.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus());
  }
  function menuKey(e: KeyboardEvent) {
    const items = [...(menuEl?.querySelectorAll<HTMLButtonElement>("button:not(:disabled)") ?? [])];
    const i = items.indexOf(document.activeElement as HTMLButtonElement);
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      items[(i + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length]?.focus();
    }
    if (e.key === "Escape") {
      e.stopPropagation();
      menu = false;
    }
  }
  function moveTo(c: Box, to: string) {
    menu = false;
    canvas.moveTo(c.id, to);
  }

  async function restart(c: Box) {
    S.recent[c.id] = { word: "restart", until: Infinity };
    render(S);
    const r = await place(c.instance, c.service, c.host, "restarted");
    S.recent[c.id] = r.ok ? { word: "serve", until: S.clock + 2.5 } : { word: "fail", until: Infinity, why: r.text };
    toast(r.ok ? "ok" : "bad", r.ok ? c.service + ": restarted" : r.text);
    render(S);
  }

  let busy = $state(false);
  /** shownInstance is the worktree shown, or the base: Run here brings the base and it, not every worktree. */
  const shownInstance = () => v!.D.worktrees?.find((w) => w.key === S.sel && !w.main)?.instance ?? v!.D.id;
  async function act(f: () => Promise<{ ok: boolean; text: string; notes?: string[] }>, prefix = "") {
    busy = true;
    const r = await f();
    busy = false;
    toast(r.ok ? "ok" : "bad", r.ok ? r.text : prefix + r.text, r.notes);
  }

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast("ok", "Copied " + text);
    } catch {
      toast("bad", "Couldn't copy");
    }
  }

  /** dlg is the logs dialog, showing logsOf's logs. */
  let dlg = $state<HTMLDialogElement>();
  let logsOf = $state<Box | null>(null);
  let text = $state("");
  async function loadLogs() {
    if (!logsOf) return;
    text = "loading…";
    try {
      text = (await logs(logsOf.instance, logsOf.service)) || "(no output)";
    } catch (e) {
      text = e instanceof Error ? e.message : String(e);
    }
    queueMicrotask(() => {
      const pre = dlg?.querySelector("pre");
      if (pre) pre.scrollTop = pre.scrollHeight;
    });
  }
  function openLogs(c: Box) {
    logsOf = c;
    dlg?.showModal();
    void loadLogs();
  }

  /** link is the card of a picked route or link between machines. */
  const link = $derived.by(() => {
    const p = v?.picked;
    if (!p || !/^l[nk]:/.test(p)) return null;
    const key = p.slice(3);
    if (p.startsWith("ln:")) {
      const [a = "", b = ""] = key.split(">");
      const A = S.C[a];
      const B = S.C[b];
      if (!A || !B) return null;
      const band = A.host === B.host ? undefined : S.bandBetween(A.host, B.host);
      const kind = A.host === B.host ? "local" : (band?.kind ?? "none");
      return {
        title: `${A.service} → ${B.service}`,
        sub: v!.wt?.branch ?? "",
        ends: [A, B].map((X) => ({
          g: markOf(X),
          name: X.service + (X.port ? " " + X.port : ""),
          sub: S.hostName(X.host),
        })),
        kind,
        lat: band?.lat ?? 0,
      };
    }
    const l = S.bands.find((b) => b.id === key);
    if (!l) return null;
    return {
      title: `${S.hostName(l.a)} ↔ ${S.hostName(l.b)}`,
      sub: "",
      ends: [l.a, l.b].map((h) => ({ g: hostIcon(h), name: S.hostName(h), sub: "" })),
      kind: l.kind,
      lat: l.lat,
    };
  });
  const relayDown = $derived(link?.kind === "relayed" && !!v?.D.hub && !v.D.hub.up);

  /** down is the card of a picked machine that stopped answering. */
  const down = $derived.by(() => {
    const p = v?.picked;
    if (!p?.startsWith("m:") || !S.hostDown(p.slice(2))) return null;
    const h = S.H[p.slice(2)]!;
    const rows = (v!.D.worktrees ?? [])
      .map((w) => ({ w, cs: Object.values(S.C).filter((c) => c.host === h.id && w.uses.includes(c.id)) }))
      .filter((r) => r.cs.length);
    return { h, since: downFor(h.since), rows };
  });

  /** shown is the shown worktree's card, when nothing is picked. */
  const shown = $derived.by(() => {
    const w = v?.wt;
    if (!w || v?.picked) return null;
    const hosts = Object.values(S.H)
      .map((h) => {
        const ids = w.uses.filter((id) => S.C[id]?.host === h.id);
        const marks = ids.length > MAXMARKS ? ids.slice(0, MAXMARKS - 1) : ids;
        return { h, n: ids.length, marks: marks.map((id) => S.C[id]!), more: ids.length - marks.length };
      })
      .filter((x) => x.n);
    return { w, hosts };
  });
</script>

{#if box}
  {@const c = box.c}
  <aside class="mcard cc" aria-label={c.service}>
    <div class="hd">
      <span class="g">{@html markOf(c)}</span>
      <span class="nm"><b>{c.service}</b><span class="step {box.stepCls}">{box.step}</span></span>
      <button class="ib close" type="button" aria-label="Close" onclick={() => canvas.pick(null)}>
        {@html icon("x")}
      </button>
    </div>
    <ul>
      <li class="r-wt">
        <span class="bar hue-{box.wt?.hue ?? 'wt-off'}"></span><span class="br">{box.wt?.branch ?? c.wt}</span>
        {#if box.inWt && !c.fixed}
          <button
            class="lnk"
            type="button"
            disabled={busy}
            onclick={() => act(() => fork(v!.wt!.instance, c.service, c.wt === v!.sel))}
          >
            {c.wt === v?.sel ? "Back to main's" : "Own copy"}
          </button>
        {/if}
      </li>
      <li class="r-st">
        <span class="dot" class:go={box.roaming} class:ko={!box.roaming && !box.ok}></span>
        <span class="sv" class:go={box.roaming} class:ok={!box.roaming && box.ok} class:ko={!box.roaming && !box.ok}>
          {box.sv}
        </span>
        <span class="dim" class:go={box.roaming}>{box.dim}</span>
      </li>
      {#if c.image}<li class="r-img">{@html icon("box")}<code>{c.image}</code></li>{/if}
      {#if c.url}
        <li class="r-url">
          {@html icon("link")}<a class="url" href={c.url} target="_blank" rel="noopener">
            {c.url.replace(/^https?:\/\//, "")}
          </a>
          <button class="ib cp" type="button" aria-label="Copy address" onclick={() => copy(c.url!)}>
            {@html icon("copy")}
          </button>
        </li>
      {/if}
      {#if c.addrs?.length || c.port}
        <li class="r-port">
          {@html icon("net")}<span class="addrs">
            {#each c.addrs ?? [] as a (a.addr)}
              <span class="ad">
                <button class="adc" type="button" title="Copy {a.addr}" onclick={() => copy(a.addr)}>
                  <code>{a.addr}</code>
                </button><span class="dim">→ {a.port}</span>
              </span>
            {:else}
              <span class="ad"><code>{(c.port ?? "").slice(1)}</code><span class="dim">not published</span></span>
            {/each}
          </span>
        </li>
      {/if}
      {#if box.dbs.length}
        <li class="r-db">
          {@html icon("database")}<span class="dbs">
            {#each box.dbs as db (db.branch + db.name)}
              <span class="db">
                <code>{db.name}</code><span class="dim">
                  {db.branch}{db.team ? ` · team ${db.team}'s server` : db.mode ? " · " + db.mode : ""}{db.state &&
                  db.state !== "created"
                    ? " · " + db.state
                    : ""}
                </span>
              </span>
            {/each}
          </span>
        </li>
      {/if}
      <li class="r-m">
        <span class="mic">{@html hostIcon(c.host)}</span><span class="mn">{S.hostName(c.host)}</span>
        {#if box.roaming}<span class="to">→ {S.hostName(box.mv!.to)}</span>{/if}
      </li>
    </ul>
    <div class="mc-acts">
      <button class="btn" class:pri={box.rec?.word === "fail"} type="button" onclick={() => openLogs(c)}>Logs</button>
      <button
        class="btn"
        class:pri={!box.ok && !box.lost}
        type="button"
        disabled={box.lost || !!S.move || !!c.fixed}
        onclick={() => restart(c)}
      >
        Restart
      </button>
      <button
        class="btn"
        class:pri={box.ok}
        type="button"
        aria-haspopup="menu"
        aria-expanded={menu}
        disabled={!!S.move || box.lost || !!c.fixed}
        title={c.fixed ? `${c.service} is ${c.fixed}: it doesn't move` : ""}
        onclick={openMenu}
      >
        Move to{@html icon("chevron-down")}
      </button>
    </div>
    {#if menu}
      <div class="mmenu" role="menu" tabindex="-1" bind:this={menuEl} onkeydown={menuKey}>
        {#snippet item(h: MapHost & { away?: boolean; free: number })}
          <button class="mi" type="button" role="menuitem" disabled={!!h.down} onclick={() => moveTo(c, h.id)}>
            {@html glyphOf(h)}<span class="ml">{h.name}</span><span class="fr">{room(h)}</span>
          </button>
        {/snippet}
        {#each targets.on as h (h.id)}{@render item(h)}{/each}
        {#if targets.off.length}
          <div class="mh" title="No link to the machines it talks to: its routes can't be drawn there">No link</div>
          {#each targets.off as h (h.id)}{@render item(h)}{/each}
        {/if}
        {#if !targets.on.length && !targets.off.length}<div class="mh">No other machines</div>{/if}
      </div>
    {/if}
  </aside>
{/if}

{#if link}
  <aside class="mcard lc" aria-label="Route">
    <div class="hd">
      <span class="g">{@html icon("net")}</span>
      <span class="nm"><b>{link.title}</b><span class="step sub">{link.sub}</span></span>
      <button class="ib close" type="button" aria-label="Close" onclick={() => canvas.pick(null)}>
        {@html icon("x")}
      </button>
    </div>
    <ul>
      {#each link.ends as e, i (i)}
        <li class={i ? "r-b" : "r-a"}>{@html e.g}<span>{e.name}</span><span class="dim">{e.sub}</span></li>
      {/each}
      <li class="r-path">
        {@html icon("fork")}<span class="pv" class:ko={relayDown || link.kind === "none"}>
          {relayDown ? "relay down" : link.kind === "none" ? "no link" : (PATHW[link.kind] ?? link.kind)}
        </span>
      </li>
      {#if link.lat}<li class="r-lat">{@html icon("clock")}<code>{Math.round(link.lat)} ms</code></li>{/if}
    </ul>
  </aside>
{/if}

{#if v?.picked === "hub" && v.D.hub}
  {@const h = v.D.hub}
  {@const n = S.bands.filter((b) => b.kind === "relayed").length}
  <aside class="mcard hc" aria-label="Hub">
    <div class="hd">
      <span class="g">{@html crescent("hub-cm sm")}</span>
      <span class="nm"><b>{h.name || "hub"}</b><span class="step sub">{h.addr ?? ""}</span></span>
      <button class="ib close" type="button" aria-label="Close" onclick={() => canvas.pick(null)}>
        {@html icon("x")}
      </button>
    </div>
    <ul>
      <li class="r-st">
        <span class="dot" class:ko={!h.up}></span><span class="sv {h.up ? 'ok' : 'ko'}">
          {h.up ? "up" : "unreachable"}
        </span>
      </li>
      <li class="r-relay">
        {@html icon("net")}<span class="rl">{count(n, "link")}</span><span class="dim">relayed</span>
      </li>
      {#if h.on}<li class="r-on">
          {@html icon("servers")}<span class="on">{S.hostName(h.on)}</span><span class="dim">runs on</span>
        </li>{/if}
    </ul>
  </aside>
{/if}

{#if down}
  <aside class="mcard mc" aria-label="Machine">
    <div class="hd">
      <span class="g">{@html glyphOf(down.h)}</span>
      <span class="nm">
        <b>{down.h.name}</b><span class="step bad">unreachable{down.since ? " · " + down.since : ""}</span>
      </span>
      <button class="ib close" type="button" aria-label="Close" onclick={() => canvas.pick(null)}>
        {@html icon("x")}
      </button>
    </div>
    {#if down.h.why}<p class="why">{down.h.why}</p>{/if}
    <ul class="wl">
      {#each down.rows as r (r.w.key)}
        <li>
          <span class="bar hue-{r.w.hue}"></span><span class="br">{r.w.branch}</span><span class="marks">
            {@html r.cs.map(markOf).join("")}
          </span>
        </li>
      {/each}
    </ul>
    <div class="mc-acts">
      <a class="btn" href={paths.machine(down.h.id)}>Machine</a>
      <button
        class="btn pri"
        type="button"
        disabled={busy}
        onclick={() => act(() => home(shownInstance(), "worktree"))}
      >
        Run here
      </button>
    </div>
  </aside>
{/if}

{#if shown}
  {@const w = shown.w}
  <aside class="mcard wcard hue-{w.hue}" aria-label="Worktree">
    <div class="hd">
      <span class="bar"></span>
      <span class="nm">
        <b>{w.branch}</b><span class="step sub" class:bad={!!w.problem}>
          {w.problem || (w.main ? count(w.own, "service") : `${w.own} own · ${w.borrowed} from main`)}
        </span>
      </span>
    </div>
    <ul>
      {#each shown.hosts as x (x.h.id)}
        <li>
          <span class="hrow">
            {@html glyphOf(x.h)}<span class="hn" title={x.h.name}>{x.h.name}</span><span class="nc mono">
              {x.n}
            </span>
          </span>
          <span class="marks">
            {#each x.marks as m (m.id)}<span
                class="mk"
                class:own={m.wt === w.key && !w.main}
                class:ko={!m.ok}
                title={m.service}
              >
                {@html markOf(m)}
              </span>{/each}{#if x.more}<span class="more mono">+{x.more}</span>{/if}
          </span>
        </li>
      {/each}
    </ul>
    <div class="mc-acts">
      <a class="btn" href={paths.activity(v!.D.id)}>{@html icon("activity")}Activity</a>
      {#if !w.main}
        <button
          class="btn"
          class:pri={!!w.sync}
          type="button"
          disabled={busy}
          onclick={() => act(() => sync(w.instance), "Sync: ")}
        >
          {@html icon("sync")}<span>{w.sync ? `Sync ${count(w.sync, "change")}` : "Sync"}</span>
        </button>
      {/if}
    </div>
  </aside>
{/if}

<dialog class="sheet mlogs" aria-label="Logs" bind:this={dlg} onclick={(e) => e.target === dlg && dlg?.close()}>
  <header>
    <h2>Logs · <span class="svc">{logsOf?.service ?? ""}</span></h2>
    <button class="btn sm" type="button" onclick={loadLogs}>Refresh</button>
    <button class="ib" type="button" aria-label="Close" onclick={() => dlg?.close()}>{@html icon("x")}</button>
  </header>
  <pre class="mono">{text}</pre>
</dialog>
