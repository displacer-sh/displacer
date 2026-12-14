/**
 * The demo's other scenarios, each served on its own port beside the
 * default ("problem") one. playwright.config.ts starts them.
 *
 * @module
 */
const base = Number(process.env.DISPLACER_E2E_PORT ?? 7597);

/** worlds is each scenario's port, below the default world's. */
export const worlds = {
  default: base - 1,
  solo: base - 2,
  noproject: base - 3,
} as const;

/** world is the URL of path in a scenario's world. */
export const world = (scenario: keyof typeof worlds, path = "/") => `http://127.0.0.1:${worlds[scenario]}${path}`;
