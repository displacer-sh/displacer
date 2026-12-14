<!--
  @component
  A section's settings as groups: a heading over a card of rows. A group's
  own rows can be followed by more (extra), as Files adds the paths that
  are not variables.
-->
<script lang="ts">
  import type { Snippet } from "svelte";
  import Row from "./Row.svelte";
  import { settings } from "./store.svelte";

  let { section, extra }: { section: string; extra?: Snippet<[string]> } = $props();

  const groups = $derived.by(() => {
    const out: { name: string; rows: ReturnType<typeof settings.vars> }[] = [];
    for (const v of settings.vars(section)) {
      let g = out.find((x) => x.name === v.group);
      if (!g) out.push((g = { name: v.group, rows: [] }));
      g.rows.push(v);
    }
    return out;
  });
</script>

{#each groups as g (g.name)}
  <section class="grp" aria-label={g.name}>
    <h2>{g.name}</h2>
    <div class="box">
      {#each g.rows as v (v.env)}<Row {v} />{/each}
      {@render extra?.(g.name)}
    </div>
  </section>
{/each}
