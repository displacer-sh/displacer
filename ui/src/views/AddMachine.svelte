<!--
  @component
  Add a machine: a sheet over Machines, which stays inert behind it. The
  agent on the machine prints a one-time code and six words; here the
  person names the machine, says where it is, pastes the code, compares
  the words this side is shown with the agent's, tags it and adds it
  (/v1/machines/offer, /confirm, /cancel). Steps: name, connecting,
  words, added.
-->
<script lang="ts">
  import "../styles/machines.css";
  import "../styles/add-machine.css";
  import { onMount } from "svelte";
  import { icon, trail } from "../icons/icons";
  import { cancel, confirm, offer, tagsOf } from "../machines/actions";
  import { emptyGlyph } from "../machines/glyph";
  import { isHub } from "../machines/model";
  import { go } from "../shell/router.svelte";
  import { paths, type Place } from "../shell/views";
  import { fleet } from "../stores/fleet.svelte";
  import Machines from "./Machines.svelte";

  let { place }: { place: Place } = $props();

  type Step = "name" | "connecting" | "words" | "added";
  let step = $state<Step>("name");
  let sheet = $state<HTMLDialogElement>();
  let name = $state("lab");
  let addr = $state("");
  let code = $state("");
  let tags = $state("");
  let words = $state<string[]>([]);
  let err = $state("");
  let wordsErr = $state("");
  let offered = $state("");
  let copied = $state(false);
  let tagField = $state<HTMLInputElement>();
  let codeField = $state<HTMLInputElement>();
  let done = $state<HTMLAnchorElement>();

  const hub = $derived((fleet.info.value?.agents ?? []).find((a) => isHub(a.name))?.addr ?? "");
  const shown = $derived(name.trim() || "lab");
  const command = $derived(
    hub
      ? `DISPLACER_HUB_TOKEN=… displacer agent --listen "" --hub ${hub} --name ${shown}`
      : `displacer agent --listen :7443 --name ${shown}`,
  );

  onMount(() => {
    sheet?.showModal();
    codeField?.focus();
  });

  function drop() {
    if (!offered) return;
    void cancel(offered);
    offered = "";
  }

  function leave() {
    drop();
    go(paths.machines);
  }

  async function connect(ev: SubmitEvent) {
    ev.preventDefault();
    err = "";
    const n = name.trim();
    const c = code.trim();
    let a = addr.trim();
    if (!n || !c) {
      err = "Give the machine a name, and the code its agent printed.";
      return;
    }
    if (!a) {
      if (!hub) {
        err = "Say where it is: host:port.";
        return;
      }
      a = `hub:${n}`;
    }
    step = "connecting";
    try {
      const o = await offer(n, a, c);
      offered = o.name || n;
      words = o.words ?? [];
      wordsErr = "";
      step = "words";
      queueMicrotask(() => tagField?.focus());
    } catch (e) {
      step = "name";
      err = e instanceof Error ? e.message : String(e);
    }
  }

  async function add(ev: SubmitEvent) {
    ev.preventDefault();
    wordsErr = "";
    try {
      await confirm(offered, tagsOf(tags));
      offered = "";
      step = "added";
      queueMicrotask(() => done?.focus());
    } catch (e) {
      wordsErr = e instanceof Error ? e.message : String(e);
    }
  }

  function mismatch() {
    drop();
    step = "name";
    err = "Not added: the words didn't match. Check the machine and its code.";
  }

  async function copy() {
    await navigator.clipboard?.writeText(command).catch(() => {});
    copied = true;
    setTimeout(() => (copied = false), 1600);
  }
</script>

<div class="behind" inert><Machines {place} inert /></div>

<dialog
  class="sheet add"
  bind:this={sheet}
  aria-labelledby="add-t"
  data-step={step}
  data-testid="add-machine"
  oncancel={(e) => {
    e.preventDefault();
    leave();
  }}
>
  {#if step === "name" || step === "connecting"}
    <form class="st st-name" onsubmit={connect}>
      <div class="sh"><h2 id="add-t">Add a machine</h2></div>
      <p class="lead">On the machine, start displacer's agent. It prints a one-time code and six words.</p>
      <div class="cmd">
        <code class="mono">{command}</code>
        <button class="btn sm" type="button" onclick={copy}>{copied ? "Copied" : "Copy"}</button>
      </div>
      <div class="flds">
        <label class="field">
          <span>Name</span><input
            class="fld"
            name="name"
            bind:value={name}
            required
            pattern="[A-Za-z0-9][A-Za-z0-9._\-]{'{'}0,62{'}'}"
            maxlength="63"
            spellcheck="false"
            autocomplete="off"
            autocapitalize="off"
          />
        </label>
        <label class="field">
          <span>Address</span><input
            class="fld"
            name="addr"
            bind:value={addr}
            placeholder={hub ? `hub:${shown}` : `${shown}.local:7443`}
            spellcheck="false"
            autocomplete="off"
            autocapitalize="off"
          />
        </label>
        <label class="field">
          <span>Code</span><input
            class="fld"
            name="code"
            bind:this={codeField}
            bind:value={code}
            required
            placeholder="the code it printed"
            spellcheck="false"
            autocomplete="off"
            autocapitalize="off"
          />
        </label>
      </div>
      {#if hub}<p class="hint secondary">Leave the address empty to reach it through the hub.</p>{/if}
      <div class="land">
        <svg class="ph" viewBox="-92 -80 184 160" aria-hidden="true">
          <path d="M90 0L45 77.94L-45 77.94L-90 0L-45 -77.94L45 -77.94Z" />
        </svg>
        <span class="w">{@html trail(true)}waiting for {shown}</span>
      </div>
      {#if err}<p class="err" role="alert">{err}</p>{/if}
      <div class="sf">
        <button class="btn" type="button" onclick={leave}>Cancel</button>
        <button class="btn pri" type="submit">Connect</button>
      </div>
    </form>
  {:else if step === "words"}
    <form class="st st-words" onsubmit={add}>
      <div class="sh">
        <button
          class="bk ib"
          type="button"
          aria-label="Back"
          onclick={() => {
            drop();
            step = "name";
          }}
        >
          {@html icon("chevron-left")}
        </button>
        <h2 id="add-t">{offered} shows these words</h2>
      </div>
      <ol class="words mono" aria-label="Its six words" data-testid="words">
        {#each words as w, i (i)}<li>{w}</li>{/each}
      </ol>
      <p class="lead">Add it only if they match the six words its agent printed.</p>
      <label class="field">
        <span>Tags</span><input
          class="fld"
          name="tags"
          bind:this={tagField}
          bind:value={tags}
          placeholder="e.g. hetzner, env:dev"
          spellcheck="false"
          autocomplete="off"
          autocapitalize="off"
        />
      </label>
      {#if wordsErr}<p class="err" role="alert">{wordsErr}</p>{/if}
      <div class="sf">
        <button class="btn" type="button" onclick={mismatch}>They don't match</button>
        <button class="btn pri" type="submit">They match, add {offered}</button>
      </div>
    </form>
  {:else}
    <div class="st st-added">
      <div class="sh"><h2 id="add-t">{shown} is in the team</h2></div>
      <div class="land arrived">{@html emptyGlyph(8)}</div>
      <div class="who">
        <b>{shown}</b><span class="secondary">Linking now. It shows on Machines when it answers.</span>
      </div>
      <div class="sf"><a class="btn pri" href={paths.machine(shown)} bind:this={done}>Done</a></div>
    </div>
  {/if}
</dialog>
