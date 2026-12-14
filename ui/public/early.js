// Runs in the head before anything is drawn, so a window doesn't flash the
// wrong theme or an open sidebar: the theme and the sidebar's state as kept
// in this web view (theme.svelte.ts keeps them after that).
"use strict";
(() => {
  const root = document.documentElement;
  try {
    const p = localStorage.getItem("displacer-theme") || "system";
    root.dataset.theme = p === "system" ? (matchMedia("(prefers-color-scheme: light)").matches ? "light" : "dark") : p;
    if (localStorage.getItem("displacer-sb-off") === "1") root.classList.add("sb-off");
  } catch {
    root.dataset.theme = "dark";
  }
})();
