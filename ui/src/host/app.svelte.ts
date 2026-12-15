/**
 * What the Mac app keeps for itself, over its bridge: opening at login, the
 * daemon's LaunchAgent, restarting and stopping the daemon, showing a file
 * in the Finder, its version and installing its updates. The host contract in this directory's README lists the
 * messages.
 *
 * Outside the app there's no bridge, and every control that needs one stays
 * hidden. Each answer lists the ops the app has, so an older app shows only
 * what it can do.
 *
 * @module
 */
import type { Phase } from "../update/model";

/** AppPrefs is the app's answer to every bridge message. */
export interface AppPrefs {
  /** startAtLogin is whether the app opens at login. */
  startAtLogin?: boolean;
  /** daemonAtLogin is whether the daemon's LaunchAgent starts it at login. */
  daemonAtLogin?: boolean;
  /** ops lists the operations this app understands. */
  ops?: string[];
  /** error is why the last message failed. */
  error?: string;
  /** version is the app's own, plain X.Y.Z. */
  version?: string;
  /** build is the version the app was built as, which the daemon weighs for updates. */
  build?: string;
  /** update is where an install of an update is (update/model.ts's Install). */
  update?: { phase?: Phase; progress?: number; error?: string };
}

const bridge = () => window.webkit?.messageHandlers?.displacerApp;

/** AppBridge holds the app's last answer and sends it messages. */
class AppBridge {
  prefs = $state<AppPrefs | undefined>(undefined);

  /** here says the page is in the app, so there's a bridge to ask. */
  get here(): boolean {
    return bridge() !== undefined;
  }

  /** can says the app has answered and has this op. */
  can(op: string): boolean {
    return this.prefs?.ops?.includes(op) ?? false;
  }

  private async ask(msg: Record<string, unknown>): Promise<void> {
    const b = bridge();
    if (!b) return;
    try {
      this.prefs = (await b.postMessage(msg)) as AppPrefs;
    } catch (e) {
      this.prefs = { ...this.prefs, error: e instanceof Error ? e.message : String(e) };
    }
  }

  /** load reads the app's preferences. */
  load = () => this.ask({ op: "get" });

  /** set changes a preference: "startAtLogin" or "daemonAtLogin". */
  set = (op: "startAtLogin" | "daemonAtLogin", on: boolean) => this.ask({ op, on });

  /** install downloads the newest release in the Sparkle feed the daemon named. */
  install = (appcast: string) => this.ask({ op: "installUpdate", appcast });

  /** restartToUpdate quits, installs the downloaded release and relaunches. */
  restartToUpdate = () => this.ask({ op: "restartToUpdate" });

  /** run does an op: "restartDaemon", "stopDaemon", or "reveal" a path. */
  run = (op: string, path?: string) => this.ask(path === undefined ? { op } : { op, path });
}

/** app is the page's one bridge to the Mac app. */
export const app = new AppBridge();
