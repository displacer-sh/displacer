/**
 * The app's places: a path names a view, and for some a project or a
 * machine. Every link and shortcut goes through these, so a path is
 * written in one place.
 *
 * @module
 */

/** ViewName is every view a path can name. */
export type ViewName =
  | "overview"
  | "projects"
  | "machines"
  | "machine"
  | "add-machine"
  | "project"
  | "activity"
  | "map"
  | "logs"
  | "settings"
  | "team"
  | "account"
  | "whats-new"
  | "missing";

/** Place is what a path names: a view, its subject and its title. */
export interface Place {
  view: ViewName;
  /** The instance ID a project view shows ("shop" or "shop.feat-x"); for activity, "" is every project. */
  project: string;
  machine: string;
  title: string;
}

const seg = (s: string | undefined) => (s === undefined ? "" : decodeURIComponent(s));

/** place reads a path. */
export function place(path: string): Place {
  const p = path.split("?")[0]!.replace(/\/+$/, "") || "/";
  const parts = p.split("/").slice(1);
  const at = (view: ViewName, title: string, project = "", machine = ""): Place => ({ view, project, machine, title });
  if (p === "/") return at("overview", "Overview");
  switch (parts[0]) {
    case "projects":
      if (parts.length === 1) return at("projects", "Projects");
      break;
    case "machines":
      if (parts.length === 1) return at("machines", "Machines");
      if (parts[1] === "add") return at("add-machine", "Add a machine");
      return at("machine", seg(parts[1]), "", seg(parts[1]));
    case "p": {
      const id = seg(parts[1]);
      if (!id) break;
      if (parts[2] === "activity") return at("activity", "Activity", id);
      if (parts[2] === "map") return at("map", "Map", id);
      if (parts[2] === "logs") return at("logs", "Logs", id);
      if (parts.length === 2) return at("project", projectOf(id), id);
      break;
    }
    case "whats-new":
      if (parts.length === 1) return at("whats-new", "What's new");
      break;
    case "activity":
      if (parts.length === 1) return at("activity", "Activity");
      break;
    case "settings":
      if (parts.length === 1) return at("settings", "Settings");
      if (parts[1] === "team") return at("team", "Team");
      if (parts[1] === "account") return at("account", "Account");
      break;
  }
  return at("missing", "Not found");
}

/** projectOf is an instance ID's project: "shop.feat-x" is shop. */
export function projectOf(id: string): string {
  const i = id.indexOf(".");
  return i < 0 ? id : id.slice(0, i);
}

const enc = encodeURIComponent;

/** paths builds the path of each place. */
export const paths = {
  overview: "/",
  projects: "/projects",
  machines: "/machines",
  machine: (name: string) => `/machines/${enc(name)}`,
  addMachine: "/machines/add",
  project: (id: string) => `/p/${enc(id)}`,
  activity: (id = "") => (id ? `/p/${enc(id)}/activity` : "/activity"),
  map: (id: string, service = "") => `/p/${enc(id)}/map${service ? "?service=" + enc(service) : ""}`,
  logs: (id: string, service: string) => `/p/${enc(id)}/logs?service=${enc(service)}`,
  settings: "/settings",
  team: "/settings/team",
  account: "/settings/account",
  whatsNew: "/whats-new",
};
