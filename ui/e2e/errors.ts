import type { Page } from "@playwright/test";

/**
 * errors collects the page's uncaught errors and console errors from now
 * on. The page runs under the app's CSP, which ui-demo serves too, so a CSP
 * violation shows up here as a console error and fails the test that checks
 * the list is empty.
 */
export function errors(page: Page): string[] {
  const seen: string[] = [];
  page.on("pageerror", (e) => seen.push(e.message));
  page.on("console", (m) => {
    if (m.type() === "error") seen.push(m.text());
  });
  return seen;
}
