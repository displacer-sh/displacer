<!--
  @component
  The two sheets that start a team: join one with an invite, or move a
  team of one's control plane to a `displacer control` so others can join.
  Each posts to the daemon and closes when it is accepted; a refusal stays
  in the sheet.
-->
<script lang="ts">
  import { post } from "../api/client";
  import { toast } from "../shell/toast.svelte";

  let { done }: { done: () => void } = $props();

  let join: HTMLDialogElement;
  let move: HTMLDialogElement;
  let code = $state("");
  let control = $state("");
  let fp = $state("");
  let err = $state("");
  let busy = $state(false);

  /** open shows one of the sheets: "join" or "share". */
  export function open(which: "join" | "share"): void {
    err = "";
    (which === "join" ? join : move).showModal();
  }

  interface Joined {
    words?: string[];
    left?: string;
    control?: { fingerprint?: string };
  }

  async function submit(ev: SubmitEvent, dlg: HTMLDialogElement, send: () => Promise<void>) {
    ev.preventDefault();
    busy = true;
    err = "";
    try {
      await send();
      dlg.close();
      done();
    } catch (e) {
      err = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }

  const doJoin = async () => {
    const r = await post<Joined>("/v1/team/join", {
      Code: code.trim(),
      ControlAddr: control.trim(),
      ControlFP: fp.trim(),
    });
    const notes: string[] = [];
    if (r.left) notes.push(`Left your unused team of one, ${r.left}`);
    if (!fp.trim() && r.control?.fingerprint)
      notes.push(`Control plane certificate ${r.control.fingerprint}: check it with your admin`);
    toast("ok", `Asked to join. Read these words to your admin: ${(r.words ?? []).join(" ")}`, notes);
  };

  const doMove = async () => {
    await post("/v1/team/move", { ControlAddr: control.trim(), ControlFP: fp.trim() });
    toast("ok", `The team's control plane is now ${control.trim()}`);
  };
</script>

<dialog class="sheet st-sheet" id="join-sheet" bind:this={join} aria-labelledby="join-t">
  <h2 id="join-t">Join a team</h2>
  <p class="secondary">
    Paste the invite your admin made with <code>displacer invite</code>. You then read six words to them.
  </p>
  <form onsubmit={(e) => submit(e, join, doJoin)}>
    <label class="sf">
      <span>Invite code</span>
      <input
        class="fld"
        name="code"
        placeholder="TEAM:CODE"
        spellcheck="false"
        autocomplete="off"
        required
        bind:value={code}
      />
    </label>
    <label class="sf">
      <span>Control plane</span>
      <input
        class="fld"
        name="control"
        placeholder="HOST:PORT or hub:NAME"
        spellcheck="false"
        autocomplete="off"
        required
        bind:value={control}
      />
    </label>
    <label class="sf">
      <span>
        Fingerprint <span class="s">{control.startsWith("hub:") ? "required through a hub" : "recommended"}</span>
      </span>
      <input
        class="fld"
        name="fp"
        spellcheck="false"
        autocomplete="off"
        required={control.startsWith("hub:")}
        bind:value={fp}
      />
    </label>
    {#if err}<p class="err" role="alert">{err}</p>{/if}
    <div class="sheet-acts">
      <button class="btn" type="button" onclick={() => join.close()}>Cancel</button>
      <button class="btn pri" type="submit" disabled={busy}>Ask to join</button>
    </div>
  </form>
</dialog>

<dialog class="sheet st-sheet" id="move-sheet" bind:this={move} aria-labelledby="move-t">
  <h2 id="move-t">Share your team</h2>
  <p class="secondary">
    Move your team of one's control plane to a <code>displacer control</code> server, so others can join it.
  </p>
  <form onsubmit={(e) => submit(e, move, doMove)}>
    <label class="sf">
      <span>Control plane</span>
      <input
        class="fld"
        name="control"
        placeholder="HOST:PORT or hub:NAME"
        spellcheck="false"
        autocomplete="off"
        required
        bind:value={control}
      />
    </label>
    <label class="sf">
      <span>
        Fingerprint <span class="s">{control.startsWith("hub:") ? "required through a hub" : "recommended"}</span>
      </span>
      <input
        class="fld"
        name="fp"
        spellcheck="false"
        autocomplete="off"
        required={control.startsWith("hub:")}
        bind:value={fp}
      />
    </label>
    {#if err}<p class="err" role="alert">{err}</p>{/if}
    <div class="sheet-acts">
      <button class="btn" type="button" onclick={() => move.close()}>Cancel</button>
      <button class="btn pri" type="submit" disabled={busy}>Move</button>
    </div>
  </form>
</dialog>
