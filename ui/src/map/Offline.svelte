<!-- @component
The project's offline switch, beside the map's controls. Going offline
brings the project in view to this machine: when its worktrees run forks of
their own, a dialog asks what comes (the base only, the base and the
worktree shown, or every worktree), each choice with what it would bring
here, as the daemon works it out. Going online sends back what came. Which
way it goes, and the choices, are the daemon's (MapView.home, HomePlan).
-->
<script lang="ts">
  import type { HomeChoice, HomePlan } from "../api/gen/daemon";
  import { icon } from "../icons/icons";
  import { toast } from "../shell/toast.svelte";
  import { home, homePlan, online } from "./actions";
  import type { MapCanvas } from "./canvas";

  let { canvas }: { canvas: MapCanvas } = $props();

  const view = $derived.by(() => {
    void canvas.S.ui.rev;
    const D = canvas.S.D;
    if (!D?.home) return null;
    const sel = canvas.S.ui.sel ?? "main";
    const shown = D.worktrees?.find((w) => w.key === sel && !w.main);
    return { id: D.id, project: D.project, way: D.home, from: shown?.instance ?? D.id };
  });

  let dlg: HTMLDialogElement;
  let busy = $state(false);
  let plan = $state<HomePlan | null>(null);
  let scope = $state("");
  let going = $state<"offline" | "online">("offline");

  async function open() {
    if (!view || busy) return;
    going = view.way === "online" ? "online" : "offline";
    plan = null;
    if (going === "offline") {
      busy = true;
      try {
        plan = await homePlan(view.from);
      } catch (e) {
        busy = false;
        toast("bad", "Offline: " + (e instanceof Error ? e.message : String(e)));
        return;
      }
      busy = false;
      scope = plan.choices[0]?.scope ?? "";
    }
    dlg.showModal();
  }

  async function go() {
    if (!view) return;
    dlg.close();
    busy = true;
    const r = going === "online" ? await online(view.id) : await home(view.from, plan?.ask ? scope : "");
    busy = false;
    toast(r.ok ? "ok" : "bad", r.ok ? r.text : (going === "online" ? "Online: " : "Offline: ") + r.text, r.notes);
  }

  const only = $derived<HomeChoice | null>(plan && !plan.ask ? (plan.choices[0] ?? null) : null);
</script>

{#if view}
  <button
    class="offsw"
    type="button"
    disabled={busy}
    title={view.way === "online" ? "Send what came here back to its servers" : "Bring this project to this machine"}
    onclick={open}
  >
    {@html icon(view.way === "online" ? "servers" : "this-mac")}<span>
      {view.way === "online" ? "Go online" : "Go offline"}
    </span>
  </button>
{/if}

<dialog class="sheet offsheet" bind:this={dlg} aria-labelledby="off-t">
  {#if going === "online"}
    <h2 id="off-t">Go online?</h2>
    <p class="secondary">
      What came to this machine from {view?.project}'s servers goes back, with its data from here. A server that still
      doesn't answer keeps its services here.
    </p>
  {:else if plan?.ask}
    <h2 id="off-t">Take {plan.project} offline</h2>
    <p class="secondary">Its worktrees run forks of their own. What should come to this machine?</p>
    <div class="offch" role="radiogroup" aria-label="What comes here">
      {#each plan.choices as c (c.scope)}
        <label class="offc">
          <input type="radio" name="off-scope" value={c.scope} bind:group={scope} />
          <span class="offl">{c.label}</span>
          <span class="offk">{c.cost}</span>
        </label>
      {/each}
    </div>
  {:else}
    <h2 id="off-t">Take {plan?.project} offline?</h2>
    <p class="secondary">
      Its services come to this machine, with their data from the servers that answer.
      {#if only}This brings {only.cost}.{/if}
    </p>
  {/if}
  <div class="sheet-acts">
    <button class="btn" type="button" onclick={() => dlg.close()}>Cancel</button>
    <button class="btn pri" type="button" onclick={go}>{going === "online" ? "Go Online" : "Go Offline"}</button>
  </div>
</dialog>
