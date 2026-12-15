<!--
  @component
  What's new: a poster page, built like the empty Machines page. One
  headline says the news, the halftone afterimage is its one shape and the
  content's edge crops it, then one sentence and the one action. While the
  update downloads the disc prints from its dense side. Under it every
  minor since this app's version is a ledger, newest first: the minor in
  display type, then each feature's headline and a sentence or two.
  update/model.ts says what each part reads.
-->
<script lang="ts">
  import "../styles/machines-empty.css";
  import "../styles/whats-new.css";
  import { icon } from "../icons/icons";
  import type { Place } from "../shell/views";
  import { paths } from "../shell/views";
  import { disc, paragraphs, poster } from "../update/model";
  import { updates } from "../update/store.svelte";

  let { place: _place }: { place: Place } = $props();

  const o = $derived(updates.offer);
  const p = $derived(o?.version ? poster(o, updates.install, updates.canInstall) : undefined);
  const d = $derived(disc(16, p?.done ?? 1));
</script>

<header class="band"><h1>What's new</h1></header>
{#if o && p}
  <section class="wn-hero" aria-labelledby="wn-poster" data-testid="whats-new">
    <svg class="after" viewBox={d.box.join(" ")} aria-hidden="true">
      {#if d.trace}<path class="wn-trace" d={d.trace} />{/if}<path d={d.on} />
    </svg>
    <div class="copy">
      <h2 class="poster" id="wn-poster">{p.headline}</h2>
      <p>{p.sentence}</p>
      {#if p.act !== "none"}
        <div class="wn-acts">
          {#if p.act === "update"}
            <button class="btn pri" type="button" onclick={() => updates.update()}>Update to {o.version}</button>
          {:else if p.act === "restart"}
            <button class="btn pri" type="button" onclick={() => updates.restart()}>Restart to finish</button>
          {:else}
            <button class="btn pri" type="button" onclick={() => updates.update()}>Try again</button>
          {/if}
        </div>
      {/if}
      {#if p.status}<p class="status" role="status">{p.status}</p>{/if}
    </div>
  </section>
  {#if o.notes?.length}
    <div class="wn-notes">
      {#each o.notes as n, i (n.version)}
        <section class="minor" class:older={i > 0} aria-label="Displacer {n.version}">
          <h3 class="poster">{n.version}</h3>
          <dl class="ledger">
            {#each n.items as f (f.title)}
              <div class="wn-lr">
                <dt>{f.title}</dt>
                <dd>
                  {#each paragraphs(f.body) as t, k (k)}<p>{t}</p>{/each}
                </dd>
              </div>
            {/each}
          </dl>
        </section>
      {/each}
    </div>
  {/if}
{:else}
  <p class="wn-none">
    {@html icon("check")}<span>
      You're on the newest version{o?.current ? `, ${o.current}` : ""}.
      <a href={paths.settings}>Settings</a> shows when Displacer last checked.
    </span>
  </p>
{/if}
