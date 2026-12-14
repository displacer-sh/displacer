<!--
  @component
  A session's calls: time, tool and key arguments, result and duration.
  A run of read-only calls folds into one row; a call opens to its
  details, one at a time (a folded run opens beside it). A failed call
  opens with the panel. The panel keys this by its session, so the first
  failed call is read once a session.
-->
<script lang="ts">
  import { untrack } from "svelte";
  import { icon } from "../icons/icons";
  import { isFold, type CallRow, type Fold } from "./view";

  let { rows }: { rows: (CallRow | Fold)[] } = $props();

  const firstFailed = (rs: (CallRow | Fold)[]) => rs.find((r): r is CallRow => !isFold(r) && !!r.err)?.id ?? "";
  let opened = $state(untrack(() => firstFailed(rows)));
  let folds = $state<Record<string, boolean>>({});
</script>

{#snippet call(c: CallRow)}
  <div class="av-cl" class:ko={!!c.err} aria-expanded={opened === c.id} data-testid="call">
    <button class="av-g crow" type="button" onclick={() => (opened = opened === c.id ? "" : c.id)}>
      <span class="g1 ctm">{c.time}</span>
      <span class="g2 ctool"><span class="tn">{c.tool}</span><span class="ka">{c.key}</span></span>
      <span class="g3 rs">
        {#if c.err}<span class="x">{@html icon("alert")}</span>error{:else}{c.result}{/if}
      </span>
      <span class="g4 du">{c.dur}</span>
    </button>
    <div class="av-g cdet">
      <span class="g1"></span>
      <dl class="g2 dt">
        {#if c.args.length}
          <div>
            <dt>Arguments</dt>
            <dd class="kvs">
              {#each c.args as [k, v] (k)}<span class="kv"><i>{k}</i>{v}</span>{/each}
            </dd>
          </div>
        {/if}
        {#if c.result}<div>
            <dt>Result</dt>
            <dd>{c.result}</dd>
          </div>{/if}
        {#if c.err}<div>
            <dt>Error</dt>
            <dd><code>{c.err}</code></dd>
          </div>{/if}
      </dl>
    </div>
  </div>
{/snippet}

<div class="av-cls">
  {#each rows as r (r.id)}
    {#if isFold(r)}
      <div class="av-cl fold" aria-expanded={!!folds[r.id]}>
        <button class="av-g crow" type="button" onclick={() => (folds = { ...folds, [r.id]: !folds[r.id] })}>
          <span class="g1 ctm">{r.time}</span>
          <span class="g2 ctool">
            <span class="cv">{@html icon("chevron-right")}</span><span class="ty">{r.tally}</span>
          </span>
          <span class="g3 rs">until {r.until}</span>
          <span class="g4 du"></span>
        </button>
        <div class="kids">
          {#each r.kids as k (k.id)}
            <div class="av-g kid">
              <span class="g1 ctm">{k.time}</span>
              <span class="g2 ctool"><span class="tn">{k.tool}</span><span class="ka">{k.key}</span></span>
              <span class="g3 rs">{k.result}</span>
              <span class="g4 du">{k.dur}</span>
            </div>
          {/each}
        </div>
      </div>
    {:else}
      {@render call(r)}
    {/if}
  {/each}
</div>
