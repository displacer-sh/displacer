/**
 * The hub as the Team page shows it. The daemon knows the hub it joined,
 * whether it's linked, its build and the release its channel offers, and
 * how each machine is reached. The hub's own figures, such as its uptime,
 * STUN and relay traffic, aren't carried to the daemon, so none is shown.
 *
 * @module
 */
import type { AgentInfo } from "../api/gen/daemon";
import { updateOf, versionOf, type Update, type Version } from "../machines/model";
import { isHub } from "../shell/side";

/** HubLink is how one machine is reached: directly, peer to peer or through the hub's relay. */
export interface HubLink {
  name: string;
  host: string;
  down: boolean;
  path: string;
}

/** HubView is the joined hub and every machine's link. */
export interface HubView {
  name: string;
  addr: string;
  host: string;
  up: boolean;
  runsOn: string;
  fingerprint: string;
  version: Version;
  /** A newer release its channel offers, if it would take one. */
  update?: Update;
  links: HubLink[];
}

/** shortFP is a certificate fingerprint as the pages show it: its first and last four. */
export function shortFP(fp: string | undefined): string {
  const s = (fp ?? "").replace(/^SHA256:/, "");
  return s.length <= 10 ? s : `${s.slice(0, 4)}…${s.slice(-4)}`;
}

const rank = (l: HubLink) => (l.down ? 0 : l.path === "p2p" ? 1 : l.path.startsWith("relay") ? 2 : 3);

/**
 * hubOf is the hub among the daemon's agents, or undefined when none was
 * joined. Its links list unreachable machines first, then peer to peer,
 * relayed and direct ones, each by name. admin says this person may update
 * it.
 */
export function hubOf(agents: AgentInfo[], admin = false): HubView | undefined {
  const h = agents.find((a) => isHub(a.name));
  if (!h) return undefined;
  const name = h.name.replace(/ \(hub\)$/, "");
  const links = agents
    .filter((a) => !isHub(a.name))
    .map((a): HubLink => {
      const down = !a.connected && !a.connecting;
      const path = down ? "unreachable" : a.via ? `relay through ${name}` : a.path || "connecting";
      return { name: a.name, host: a.host ?? "", down, path };
    })
    .sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name));
  return {
    name,
    addr: h.addr,
    host: h.host ?? "",
    up: h.connected,
    runsOn: h.on ?? "",
    fingerprint: shortFP(h.fingerprint),
    version: versionOf(h),
    update: updateOf(h, admin, !h.connected && !h.connecting, !h.connected && !!h.connecting),
    links,
  };
}
