<!--
  @component
  A question before something that is hard to take back: a title, a
  sentence and the verb for the one that goes ahead. Ask with
  `confirm.ask(title, body, verb, run)`.
-->
<script lang="ts">
  let dlg: HTMLDialogElement;
  let title = $state("");
  let body = $state("");
  let verb = $state("OK");
  let act: (() => void | Promise<void>) | undefined;

  /** ask shows the question; `run` goes ahead if the person confirms. */
  export function ask(t: string, b: string, v: string, run: () => void | Promise<void>): void {
    [title, body, verb, act] = [t, b, v, run];
    dlg.showModal();
  }

  async function go() {
    dlg.close();
    await act?.();
  }
</script>

<dialog class="sheet st-sheet" bind:this={dlg} aria-labelledby="confirm-t">
  <h2 id="confirm-t">{title}</h2>
  <p class="secondary">{body}</p>
  <div class="sheet-acts">
    <button class="btn" type="button" onclick={() => dlg.close()}>Cancel</button>
    <button class="btn pri" type="button" onclick={go}>{verb}</button>
  </div>
</dialog>
