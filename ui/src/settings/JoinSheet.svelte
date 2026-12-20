<!--
  @component
  The sheet that joins a team with an invite. It posts to the daemon and
  closes when the join is asked for; a refusal stays in the sheet. Starting
  a team isn't done here: a team is made on its control plane.
-->
<script lang="ts">
  import { post } from "../api/client";
  import { toast } from "../shell/toast.svelte";

  let { done }: { done: () => void } = $props();

  let dlg: HTMLDialogElement;
  let invite = $state("");
  let err = $state("");
  let busy = $state(false);

  /** open shows the sheet. */
  export function open(): void {
    err = "";
    dlg.showModal();
  }

  async function submit(ev: SubmitEvent) {
    ev.preventDefault();
    busy = true;
    err = "";
    try {
      const r = await post<{ words?: string[] }>("/v1/team/join", { Invite: invite.trim() });
      toast("ok", `Asked to join. Read these words to your admin: ${(r.words ?? []).join(" ")}`);
      dlg.close();
      done();
    } catch (e) {
      err = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }
</script>

<dialog class="sheet st-sheet" id="join-sheet" bind:this={dlg} aria-labelledby="join-t">
  <h2 id="join-t">Join a team</h2>
  <p class="secondary">Paste the invite your admin sent you, the whole line. You then read six words to them.</p>
  <form onsubmit={submit}>
    <label class="sf">
      <span>Invite</span>
      <textarea
        class="fld mono"
        name="invite"
        rows="4"
        placeholder="displacer join dxi1.…"
        spellcheck="false"
        autocomplete="off"
        required
        bind:value={invite}></textarea>
    </label>
    {#if err}<p class="err" role="alert">{err}</p>{/if}
    <div class="sheet-acts">
      <button class="btn" type="button" onclick={() => dlg.close()}>Cancel</button>
      <button class="btn pri" type="submit" disabled={busy}>Ask to join</button>
    </div>
  </form>
</dialog>
