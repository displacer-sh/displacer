/**
 * The update the daemon offers this app, and where the app's install of it
 * is. The offer comes from `GET /app/v1/update?app=`, with the app's full
 * build version, read at start and every hour (the daemon reads its
 * channel at most every few hours). The install's steps come from the app
 * as `appUpdate` messages.
 *
 * @module
 */
import type { AppUpdate } from "../api/gen/daemon";
import { get } from "../api/client";
import { app } from "../host/app.svelte";
import { listen } from "../host/host";
import { idle, type Install } from "./model";

const hour = 60 * 60 * 1000;

class Updates {
  offer = $state<AppUpdate | undefined>(undefined);
  install = $state<Install>(idle);

  /** canInstall says this app can install what's offered. */
  get canInstall(): boolean {
    return app.can("installUpdate") && !!this.offer?.appcast;
  }

  /** start reads the offer now and hourly, and follows the app's install, until the answer is called. */
  start(): () => void {
    void this.first();
    const tick = setInterval(() => void this.read(), hour);
    const stop = listen((m) => {
      const x = m as unknown as { type: string } & Partial<Install>;
      if (x.type !== "appUpdate" || !x.phase) return;
      this.install = { phase: x.phase, progress: x.progress ?? 0, error: x.error };
    });
    return () => {
      clearInterval(tick);
      stop();
    };
  }

  private async first(): Promise<void> {
    if (app.here && !app.prefs) await app.load();
    const i = app.prefs?.update;
    if (i?.phase) this.install = { phase: i.phase, progress: i.progress ?? 0, error: i.error };
    await this.read();
  }

  /** read asks the daemon again; check has it read the channel now. */
  async read(check = false): Promise<void> {
    const build = app.prefs?.build ?? "";
    try {
      this.offer = await get<AppUpdate>(`/app/v1/update?app=${encodeURIComponent(build)}${check ? "&check=1" : ""}`);
    } catch {
      // An older daemon without the route offers nothing.
    }
  }

  /** update starts the app's install of the offer. */
  update(): void {
    if (this.offer?.appcast) void app.install(this.offer.appcast);
  }

  /** restart finishes a downloaded install. */
  restart(): void {
    void app.restartToUpdate();
  }
}

/** updates is the page's one view of the app's updates. */
export const updates = new Updates();
