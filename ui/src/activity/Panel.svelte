<!--
  @component
  The selected session: who and where, its outcome and net change, what
  failed (with its logs), each change as before, the change, after; its
  calls; and its events in its own words.
-->
<script lang="ts">
  import { icon, trail } from "../icons/icons";
  import Calls from "./Calls.svelte";
  import { agentHTML, hostHTML, svcHTML } from "./marks";
  import type { Host, Item } from "./model";
  import Outcome from "./Outcome.svelte";
  import { dur } from "./view";

  let {
    it,
    global,
    anim,
    onprev,
    onnext,
    onclose,
  }: {
    it: Item | undefined;
    global: boolean;
    anim: boolean;
    onprev: () => void;
    onnext: () => void;
    onclose: () => void;
  } = $props();

  let body = $state<HTMLElement>();
  let shownId = "";
  $effect(() => {
    if (it && it.id !== shownId && body) body.scrollTop = 0;
    shownId = it?.id ?? "";
  });

  const word = (it: Item) => {
    if (it.out === "failed") return it.fail?.step ? `failed at ${it.fail.step}` : "failed";
    if (it.out === "live") return it.s.liveStep ? `live · ${it.s.liveStep}` : "live";
    return "done";
  };
  const plural = (n: number, w: string) => `${n} ${w}${n === 1 ? "" : "s"}`;
</script>

{#snippet host(h: Host)}
  <span class="av-hc" class:mn={h.mains} class:nil={h.nil}>
    {#if h.mains}<span class="mns">main’s</span>{/if}
    {#if h.host}<span class="hmk">{@html hostHTML(h.host)}</span>{/if}
    <span>{h.name}</span>
  </span>
{/snippet}

<aside class="av-pn" aria-label="Session" data-testid="panel">
  <div class="av-pnb">
    <button class="ib" type="button" aria-label="Previous session" onclick={onprev}>{@html icon("chevron-up")}</button>
    <button class="ib" type="button" aria-label="Next session" onclick={onnext}>{@html icon("chevron-down")}</button>
    <button class="ib" type="button" aria-label="Close" onclick={onclose}>{@html icon("x")}</button>
  </div>
  <div class="av-pnc" bind:this={body}>
    {#if it}
      <div class="av-ph">
        <div class="av-ph1">
          <span class="av-ag">{@html agentHTML(it.agentMark)}</span><span class="br">{it.wt}</span>
        </div>
        <div class="av-ph2">
          <span>{it.agentMark ? it.agent : "You"}{global ? ` · ${it.project}` : ""}</span><span>{it.when}</span>
        </div>
      </div>
      <div class="av-olin">
        <Outcome out={it.out} word={word(it)} {anim} />
        <span class="sf">{it.net}</span>
        <span class="sf mo">{dur(it.s.t1 - it.s.t0)}</span>
        <span class="sf mo">{it.ncalls ? plural(it.ncalls, "call") : plural(it.n, "event")}</span>
      </div>
      {#if it.fail}
        <div class="av-pf" data-testid="failure">
          {#if it.fail.svc || it.fail.step}
            <div class="pfl">
              {#if it.fail.svc}<span class="tn">{it.fail.svc}</span>{/if}{#if it.fail.step}<span>
                  {it.fail.step}
                </span>{/if}
            </div>
          {/if}
          <code>{it.fail.err}</code>
          {#if it.fail.logs}<div class="pfa">
              <a class="btn sm" href={it.fail.logs}>{@html icon("logs")}Logs</a>
            </div>{/if}
        </div>
      {/if}
      {#if it.chips.length}
        <section class="av-ps">
          <h3>Changes<span class="n">{it.chips.length}</span></h3>
          <div class="av-crs">
            {#each it.chips as c, i (i)}
              <div class="av-cr st-{c.state || 'done'}">
                <span class="cs"><span class="cm">{@html svcHTML(c.mark)}</span><b>{c.svc}</b></span>
                <span class="cflow">
                  {@render host(c.before)}
                  <span class="arw"><span class="aw">{@html icon(c.glyph)}{c.word}</span><i></i></span>
                  {@render host(c.after)}
                  <span class="tail">
                    {#if c.state === "ko"}<span class="x" role="img" aria-label="failed">{@html icon("alert")}</span>
                    {:else if c.state === "live"}{@html trail(false)}{/if}
                  </span>
                </span>
              </div>
            {/each}
          </div>
        </section>
      {/if}
      {#if it.calls.length}
        <section class="av-ps" data-testid="calls">
          <h3>Calls<span class="n">{it.ncalls}</span></h3>
          {#key it.id}<Calls rows={it.calls} />{/key}
        </section>
      {/if}
      {#if it.events.length}
        <section class="av-ps">
          <h3>Events<span class="n">{it.events.length}</span></h3>
          <div class="av-evs">
            {#each it.events as e (e.id)}
              <div class="av-ev" class:ko={e.ko}><span class="etm">{e.time}</span><span class="msg">{e.msg}</span></div>
            {/each}
          </div>
        </section>
      {/if}
    {/if}
  </div>
</aside>
