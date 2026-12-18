<!--
  @component
  One setting as a row: its label, where its value comes from, and the
  control for its kind. A change saves as it is made (on leaving a field,
  pressing Enter, or choosing); the daemon's answer for a bad value shows
  under the row and the field keeps what was typed.
-->
<script lang="ts">
  import type { Setting } from "../api/gen/daemon";
  import { settings, shown } from "./store.svelte";

  let { v }: { v: Setting } = $props();

  let text = $state("");
  $effect(() => {
    text = v.file ?? "";
  });

  const bad = $derived(settings.errors[v.env]);
  const now = $derived(shown(v));
  const on = $derived(v.kind === "listen" ? !(now === "none" || now === "") : now === "true");
  const sourceText = $derived(
    v.source === "environment" ? "environment" : v.source === "file" ? "env file" : "default",
  );

  const commit = (value: string) => settings.save({ [v.env]: value.trim() });
  const flip = (checked: boolean) => settings.save({ [v.env]: checked ? "true" : "false" });
  const listen = (checked: boolean) => settings.save({ [v.env]: checked ? "" : "none" });
  const enter = (ev: KeyboardEvent) => {
    if (ev.key === "Enter" && ev.currentTarget instanceof HTMLElement) ev.currentTarget.blur();
  };
</script>

<div class="r" class:pend={v.pending} data-env={v.env}>
  <span class="l">
    <span class="l1">
      {v.label}{#if v.pending}<span class="chg">after restart</span>{/if}
    </span>
    {#if v.desc}<span class="s">{v.desc}</span>{/if}
  </span>
  <span class="v setv">
    {#if v.pending}<span class="mono s was">was {v.value || "not set"}</span>{/if}
    <span class="src" data-source={v.source} title={v.env}>{sourceText}</span>
    {#if v.readOnly}
      <span class="mono" title="{v.why} ({v.env})">{v.value || "not set"}</span>
    {:else if v.kind === "switch"}
      <input
        class="sw"
        type="checkbox"
        role="switch"
        aria-label={v.label}
        checked={on}
        onchange={(e) => flip(e.currentTarget.checked)}
      />
    {:else if v.kind === "select"}
      <select class="fld sel" aria-label={v.label} value={now} onchange={(e) => commit(e.currentTarget.value)}>
        {#each v.options ?? [] as o (o)}<option>{o}</option>{/each}
      </select>
    {:else if v.kind === "segmented"}
      <span class="seg" role="radiogroup" aria-label={v.label}>
        {#each v.options ?? [] as o (o)}
          <label>
            <input type="radio" name={v.env} value={o} checked={o === now} onchange={() => commit(o)} />{o}
          </label>
        {/each}
      </span>
    {:else if v.kind === "listen"}
      <input
        class="fld"
        aria-label={v.label}
        placeholder={v.value || v.default || "off"}
        spellcheck="false"
        autocomplete="off"
        disabled={!on}
        bind:value={text}
        onchange={(e) => commit(e.currentTarget.value)}
        onkeydown={enter}
      />
      <input
        class="sw"
        type="checkbox"
        role="switch"
        aria-label="{v.label} on"
        checked={on}
        onchange={(e) => listen(e.currentTarget.checked)}
      />
    {:else}
      <input
        class="fld {v.kind === 'short' ? 'sh' : v.kind === 'long' ? 'lg' : ''}"
        aria-label={v.label}
        placeholder={v.value || "not set"}
        spellcheck="false"
        autocomplete="off"
        bind:value={text}
        onchange={(e) => commit(e.currentTarget.value)}
        onkeydown={enter}
      />
      {#if v.unit}<span class="unit">{v.unit}</span>{/if}
    {/if}
  </span>
</div>
{#if bad}<p class="r ko-t" role="alert" data-env-error={v.env}>{bad}</p>{/if}
