import type { ProxyOptions } from "vite";
import { defineConfig } from "vitest/config";
import { svelte } from "@sveltejs/vite-plugin-svelte";

/**
 * api is the dev server's proxy for the daemon's API. In development the page
 * runs in a browser rather than the app, so its API calls go to a daemon's
 * control socket when DISPLACER_SOCKET names one, such as a scratch daemon's
 * ctl.sock. Otherwise they go to `displacer ui-demo --app ui/dist` at
 * DISPLACER_UI_DEMO, 127.0.0.1:7599 by default.
 *
 * http-proxy takes `{ socketPath }` as a target, but Vite's type only says
 * string, hence the cast.
 */
function api(): ProxyOptions {
  const socket = process.env.DISPLACER_SOCKET;
  if (socket) return { target: { socketPath: socket } as unknown as string, changeOrigin: true };
  return { target: "http://" + (process.env.DISPLACER_UI_DEMO ?? "127.0.0.1:7599"), changeOrigin: true };
}

export default defineConfig({
  plugins: [svelte()],
  test: { include: ["src/**/*.test.ts"] },
  build: {
    outDir: "dist",
    // `npm run build` puts dist/.keep back, so the directory stays in git.
    emptyOutDir: true,
    // WKWebView on the macOS versions the app supports.
    target: "safari17",
    // The app's CSP allows scripts from 'self' only, so no data: URLs.
    assetsInlineLimit: 0,
  },
  server: {
    port: 5173,
    strictPort: true,
    // shared/ holds the brand and drawing code the website uses too.
    fs: { allow: [".", "../shared"] },
    proxy: { "/v1": api(), "/app/v1": api() },
  },
});
