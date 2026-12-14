import { defineConfig, devices } from "@playwright/test";
import { worlds } from "./e2e/worlds";

/**
 * End-to-end tests run the built UI against `displacer ui-demo --app`, which
 * serves the daemon's real handlers over a demo world's state. Build both
 * first with `make ui build`, or run `make e2e`, which does.
 *
 * WebKit matters most because the app's window is WebKit. Chromium catches
 * what WebKit forgives. Each demo scenario gets its own server: the default
 * "problem" world on DISPLACER_E2E_PORT and the others below it (e2e/worlds.ts).
 *
 * @module
 */
const port = Number(process.env.DISPLACER_E2E_PORT ?? 7597);

export default defineConfig({
  testDir: "e2e",
  fullyParallel: true,
  reporter: process.env.CI ? "line" : "list",
  use: { baseURL: `http://127.0.0.1:${port}`, trace: "retain-on-failure" },
  projects: [
    { name: "webkit", use: { ...devices["Desktop Safari"] } },
    { name: "chromium", use: { ...devices["Desktop Chrome"] } },
  ],
  webServer: [["problem", port], ...Object.entries(worlds)].map(([scenario, p]) => ({
    command: `../bin/displacer ui-demo --app dist --scenario ${scenario} --listen 127.0.0.1:${p}`,
    url: `http://127.0.0.1:${p}/app/v1/live`,
    reuseExistingServer: false,
    timeout: 15_000,
  })),
});
