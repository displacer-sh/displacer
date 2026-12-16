<script lang="ts">
  // A machine's Update button, on its page while its channel offers a
  // newer release, or the hub's on the Team page (hub). It first asks what the update would do; a sheet says
  // so, and while the update runs it waits there until the machine is
  // back on the new build. What came of it is a toast.
  import type { MachineUpdate } from "../api/gen/daemon";
  import { icon, trail } from "../icons/icons";
  import { toast } from "../shell/toast.svelte";
  import { askUpdate, update, updated } from "./actions";
  import type { Update } from "./model";

  let { name, shown, u, hub = false }: { name: string; shown: string; u: Update; hub?: boolean } = $props();

  let sheet = $state<HTMLDialogElement>();
  let plan = $state<MachineUpdate>();
  let phase = $state<"" | "checking" | "updating">("");

  async function check() {
    phase = "checking";
    try {
      const r = await askUpdate(name, true, hub);
      if (r.outcome === "available") {
        plan = r;
        sheet?.showModal();
      } else {
        const d = updated(r, shown);
        toast(d.ok ? "ok" : "bad", d.text, d.notes);
      }
    } catch (e) {
      toast("bad", e instanceof Error ? e.message : String(e));
    }
    phase = "";
  }

  async function run() {
    phase = "updating";
    const d = await update(name, shown, hub);
    phase = "";
    sheet?.close();
    toast(d.ok ? "ok" : "bad", d.text, d.notes);
  }
</script>

<button
  class="btn"
  type="button"
  disabled={!!u.why || phase !== ""}
  title={u.why || `Update ${shown} to displacer ${u.to}`}
  onclick={check}
  data-testid="update"
>
  {@html icon("up")}Update to {u.to}
</button>

<dialog
  class="sheet md-confirm"
  bind:this={sheet}
  aria-labelledby="md-up-t"
  oncancel={(e) => {
    if (phase === "updating") e.preventDefault();
  }}
>
  <h2 id="md-up-t">Update {shown} to {plan?.offered ?? u.to}?</h2>
  {#if phase === "updating"}
    <p class="md-wait">
      {@html trail(true)}<span>Installing {plan?.offered ?? u.to} and waiting for {shown} to come back on it.</span>
    </p>
  {:else}
    {#if hub}
      <p>
        It runs {plan?.from}. The hub installs {plan?.offered ?? u.to} and restarts. Links relayed through it pause until
        it is back.
      </p>
    {:else}
      <p>
        It runs {plan?.from}. Its agent installs {plan?.offered ?? u.to} and restarts. Its containers keep running, and connections
        through it pause until it is back.
      </p>
    {/if}
  {/if}
  <div class="sheet-acts">
    <button class="btn" type="button" disabled={phase === "updating"} onclick={() => sheet?.close()}>Cancel</button>
    <button class="btn pri" type="button" disabled={phase === "updating"} onclick={run}>Update</button>
  </div>
</dialog>
