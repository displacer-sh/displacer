<!--
  @component
  The sessions as aligned rows, grouped by day (with where the person
  last looked), by worktree, or not at all.
-->
<script lang="ts">
  import { icon } from "../icons/icons";
  import { fitted } from "./fit";
  import { agentHTML, svcHTML } from "./marks";
  import type { Item } from "./model";
  import Outcome from "./Outcome.svelte";
  import type { Group } from "./filter";
  import { hm, dur } from "./view";

  let {
    items,
    group,
    look,
    global,
    sel,
    anim,
    onselect,
    more,
    loading,
    onolder,
  }: {
    items: Item[];
    group: Group;
    look: number;
    global: boolean;
    sel: string | null;
    anim: string;
    onselect: (id: string) => void;
    more: boolean;
    loading: boolean;
    onolder: () => void;
  } = $props();

  type Entry =
    | { k: "gh"; key: string; l: string; r: string; mono: boolean }
    | { k: "lk"; key: string }
    | { k: "row"; key: string; it: Item };

  const entries = $derived.by(() => {
    const out: Entry[] = [];
    if (group === "day") {
      let d = "";
      let lookDone = !look;
      for (const it of items) {
        if (it.day.key !== d) {
          d = it.day.key;
          out.push({ k: "gh", key: "d" + d, l: it.day.name, r: it.day.date, mono: false });
        }
        if (!lookDone && it.s.t0 < look) {
          lookDone = true;
          out.push({ k: "lk", key: "look" });
        }
        out.push({ k: "row", key: it.id, it });
      }
    } else if (group === "wt") {
      const groups = new Map<string, Item[]>();
      for (const it of items) {
        const k = it.project + "\u0000" + it.wt;
        groups.set(k, [...(groups.get(k) ?? []), it]);
      }
      const many = new Set(items.map((it) => it.project)).size > 1;
      for (const [k, g] of groups) {
        out.push({
          k: "gh",
          key: "w" + k,
          l: (many ? g[0]!.project + " · " : "") + g[0]!.wt,
          r: String(g.length),
          mono: true,
        });
        for (const it of g) out.push({ k: "row", key: it.id, it });
      }
    } else for (const it of items) out.push({ k: "row", key: it.id, it });
    return out;
  });
</script>

<div class="av-lst" data-testid="sessions">
  {#each entries as e (e.key)}
    {#if e.k === "gh"}
      <div class="gh">
        <span class:mono={e.mono}>{e.l}</span>{#if e.r}<span class="gd2">{e.r}</span>{/if}
      </div>
    {:else if e.k === "lk"}
      <div class="lk" data-testid="looked"><span>Last looked {hm(look)}</span></div>
    {:else}
      {@const it = e.it}
      <div
        class="av-r"
        role="row"
        tabindex="-1"
        data-id={it.id}
        data-testid="session"
        aria-selected={sel === it.id}
        data-live={it.out === "live" ? "1" : undefined}
        onclick={() => onselect(it.id)}
        onkeydown={(ev) => {
          if (ev.key === "Enter") onselect(it.id);
        }}
      >
        <span class="c-wt">
          <span class="av-ag" title={it.agent}>{@html agentHTML(it.agentMark)}</span>
          <span class="br">{it.wt}</span>
          {#if global}<span class="pj">{it.project}</span>{/if}
        </span>
        <span class="c-ch" {@attach fitted(it.chips.map((c) => c.svc + c.word).join())}>
          {#each it.chips as c, i (i)}
            <span class="av-chip" class:st-live={c.state === "live"} class:st-ko={c.state === "ko"}>
              <span class="cm">{@html svcHTML(c.mark)}</span><b>{c.svc}</b>
              {#if c.kind === "move" && c.state !== "live"}
                <span class="kw">
                  {#if c.from}{c.from}{:else}{@html icon("move")}{/if}<span class="to">→</span>{c.to}
                </span>
              {:else}
                <span class="kw">{@html icon(c.glyph)}<span>{c.word}</span></span>
              {/if}
              {#if c.state === "ko"}<span class="x" role="img" aria-label="failed">{@html icon("alert")}</span>{/if}
            </span>
          {/each}
          <span class="av-more" hidden></span>
        </span>
        <span class="c-n">{it.n}</span>
        <span class="c-o"><Outcome out={it.out} anim={anim === it.id} /></span>
        <span class="c-d">{dur(it.s.t1 - it.s.t0)}</span>
        <span class="c-t">{it.start}</span>
      </div>
    {/if}
  {/each}
  {#if more}
    <div class="av-older">
      <button class="btn sm" type="button" disabled={loading} onclick={onolder} data-testid="older">
        {loading ? "Reading older events…" : "Show older events"}
      </button>
    </div>
  {/if}
</div>
