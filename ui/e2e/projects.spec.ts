/**
 * The Projects page over the demo's "problem" world: hetzner-2 is down,
 * so ledger's services are stopped.
 *
 * @module
 */
import { expect, test, type Page } from "@playwright/test";
import { errors } from "./errors";

const rows = (page: Page) => page.locator(".pj-tbl .tr");

test.use({ viewport: { width: 1440, height: 900 } });

test("a row per project, the one that needs a look first, then the most recent", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/projects");
  await expect(rows(page)).toHaveCount(20);
  const names = await rows(page).evaluateAll((els) =>
    els.map((e) => (e instanceof HTMLElement ? e.dataset.project : undefined)),
  );
  expect(names[0]).toBe("ledger");
  // shop and atlas had events lately; mailer had none and sorts by name among the quiet
  expect(names.indexOf("shop")).toBeLessThan(names.indexOf("ingest"));
  expect(names.indexOf("ingest")).toBeLessThan(names.indexOf("mailer"));

  const ledger = rows(page).first();
  await expect(ledger.getByRole("img", { name: /needs a look/ })).toBeVisible();
  const shop = page.locator('.tr[data-project="shop"]');
  await expect(shop).toContainText("4/9");
  await expect(shop).toContainText("18/18");
  await expect(shop).toContainText("main");
  await expect(shop.locator(".hm")).toHaveCount(4);
  await expect(shop).toContainText("GB");
  await expect(page.getByTestId("totals")).toContainText("Running");
  expect(seen).toEqual([]);
});

test("a total filters the list", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/projects");
  await expect(rows(page)).toHaveCount(20);
  const failed = page.locator('button[data-filter="failed"]');
  await failed.click();
  await expect(failed).toHaveAttribute("aria-pressed", "true");
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page).first()).toHaveAttribute("data-project", "ledger");
  await expect(page.locator(".pj-card .card-h")).toContainText("1 of 20");

  await page.locator('button[data-filter="advice"]').click();
  await expect(page.locator(".card-empty")).toHaveText("No advice is waiting");

  await page.locator('button[data-filter="worktrees"]').click();
  expect(await rows(page).count()).toBeLessThan(20);
  await page.getByRole("button", { name: "Show all" }).click();
  await expect(rows(page)).toHaveCount(20);
  expect(seen).toEqual([]);
});

test("a star pins a project, and the sidebar shows it", async ({ page }) => {
  const seen = errors(page);
  // the demo keeps no prefs and refuses the change: answer as a daemon does
  await page.route("**/v1/prefs", (r) =>
    r.request().method() === "POST"
      ? r.fulfill({ json: { pinned: ["shop", "atlas", "pantry", "ingest"] } })
      : r.fallback(),
  );
  await page.goto("/projects");
  const star = page.getByRole("button", { name: "Pin ingest" });
  await expect(page.getByRole("button", { name: "Unpin shop" }).first()).toHaveAttribute("aria-pressed", "true");
  await star.click();
  await expect(page.locator('.tr[data-project="ingest"] .pj-pin .ib')).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("navigation", { name: "Places" }).getByRole("link", { name: "ingest" })).toBeVisible();
  expect(seen).toEqual([]);
});

test("a row opens the project's map", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/projects");
  // anywhere on the row: the name's link covers it
  await page.locator('.tr[data-project="auth"]').click({ position: { x: 700, y: 20 } });
  await expect(page).toHaveURL(/\/p\/auth\/map$/);
  await expect(page.getByTestId("map")).toBeVisible();
  expect(seen).toEqual([]);
});

test("the sidebar's All projects and search's Go to open the page", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/");
  await page
    .getByRole("navigation", { name: "Places" })
    .getByRole("link", { name: /All projects/ })
    .click();
  await expect(page).toHaveURL(/\/projects$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Projects");

  await page.goto("/machines");
  await page.keyboard.press("Meta+k");
  const dlg = page.getByRole("dialog", { name: "Search" });
  await dlg.getByRole("combobox").fill("projects");
  await dlg
    .getByRole("option", { name: /^Projects/ })
    .first()
    .click();
  await expect(page).toHaveURL(/\/projects$/);
  expect(seen).toEqual([]);
});
