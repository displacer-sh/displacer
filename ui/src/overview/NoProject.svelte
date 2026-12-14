<!--
  @component
  No project yet: one empty place and one way in. "Add folder…" (and ⌘O)
  asks the Mac app for a folder through the bridge, and the app adds it;
  in a browser no folder picker can hand the daemon a path, so it says how.
-->
<script lang="ts">
  import { inApp } from "../host/host";
  import { icon } from "../icons/icons";
  import { toast } from "../shell/toast.svelte";
  import Hex from "./Hex.svelte";

  async function addFolder() {
    const bridge = window.webkit?.messageHandlers?.displacerApp;
    if (!bridge || !inApp()) {
      toast("", "Run displacer up in a folder with a compose file.");
      return;
    }
    try {
      const r = (await bridge.postMessage({ op: "addFolder" })) as { project?: string } | null;
      if (r?.project) toast("ok", `Added ${r.project}`);
    } catch (e) {
      toast("bad", e instanceof Error ? e.message : String(e));
    }
  }

  function keydown(ev: KeyboardEvent) {
    if (!ev.metaKey || ev.shiftKey || ev.altKey || ev.ctrlKey || ev.key.toLowerCase() !== "o") return;
    ev.preventDefault();
    void addFolder();
  }
</script>

<svelte:window onkeydown={keydown} />

<section class="ov-none" aria-label="No projects" data-testid="no-project">
  <div class="ov-nx"><Hex />{@html icon("project", "ov-nxi", true)}</div>
  <h2>No projects</h2>
  <p>Add a Compose project folder, or run <code class="mono">displacer up</code> in one.</p>
  <button class="btn ov-add" type="button" aria-keyshortcuts="Meta+O" onclick={addFolder}>
    Add folder…<kbd>⌘O</kbd>
  </button>
</section>
