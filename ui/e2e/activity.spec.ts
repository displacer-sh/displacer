/**
 * Activity over the demo's "problem" world: every project's sessions and
 * one project's, grouped from the daemon's events. Also the failed
 * session's panel with its calls, and paging back through older events.
 *
 * @module
 */
import { expect, test } from "@playwright/test";
import { errors } from "./errors";

test.use({ viewport: { width: 1440, height: 900 } });

test("every project's activity groups sessions and opens the failed one", async ({ page }) => {
  const seen = errors(page);
  const looked = page.waitForRequest((r) => r.url().endsWith("/v1/prefs") && r.method() === "POST");
  await page.goto("/activity");
  const list = page.getByTestId("sessions");
  await expect(list.getByTestId("session").first()).toBeVisible();
  expect(await list.getByTestId("session").count()).toBeGreaterThan(10);
  await expect(list.locator(".pj", { hasText: "atlas" }).first()).toBeVisible();
  expect(Object.keys((await looked).postDataJSON().looked)).toEqual([""]);

  // sessions that changed nothing wait behind a line that shows them
  const shown = await list.getByTestId("session").count();
  const quiet = page.getByTestId("quiet");
  await expect(quiet).toContainText("changed nothing");
  await quiet.getByRole("button", { name: "Show them" }).click();
  await expect.poll(() => list.getByTestId("session").count()).toBeGreaterThan(shown);
  await quiet.getByRole("button", { name: "Hide them" }).click();
  await expect(list.getByTestId("session")).toHaveCount(shown);

  // the newest failure opens beside the list, with its calls
  const failed = list.locator('[data-testid="session"][aria-selected="true"]');
  await expect(failed).toContainText("feat/billing");
  const panel = page.getByTestId("panel");
  await expect(panel.getByTestId("failure")).toContainText("STRIPE_WEBHOOK_SECRET");
  const calls = panel.getByTestId("calls");
  await expect(calls).toContainText("Calls8");
  await expect(calls.getByTestId("call").filter({ hasText: "displacer_redeploy" })).toHaveAttribute(
    "aria-expanded",
    "true",
  );

  await failed.click();
  await expect(failed).toHaveCount(0);
  await list.getByTestId("session").first().click();
  await page.keyboard.press("ArrowDown");
  await expect(list.getByTestId("session").nth(1)).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("Escape");
  await expect(list.locator('[aria-selected="true"]')).toHaveCount(0);
  expect(seen).toEqual([]);
});

test("filters narrow the sessions and clear", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/activity");
  const list = page.getByTestId("sessions");
  await expect(list.getByTestId("session").first()).toBeVisible();
  await page.getByPlaceholder("Search or filter").fill("no-such-thing");
  await expect(list.getByTestId("session")).toHaveCount(0);
  await page.getByRole("button", { name: "Clear filters" }).click();
  await expect(list.getByTestId("session").first()).toBeVisible();
  await page.getByRole("button", { name: "Day" }).click();
  await page.getByRole("menuitemradio", { name: "Worktree" }).click();
  await expect(list.locator(".gh", { hasText: "feat/billing" }).first()).toBeVisible();
  expect(seen).toEqual([]);
});

test("one project's activity shows only its sessions", async ({ page }) => {
  const seen = errors(page);
  const looked = page.waitForRequest((r) => r.url().endsWith("/v1/prefs") && r.method() === "POST");
  await page.goto("/p/shop/activity");
  const list = page.getByTestId("sessions");
  await expect(list.getByTestId("session").first()).toBeVisible();
  await expect(list.locator(".pj")).toHaveCount(0);
  await expect(list.getByTestId("session").filter({ hasText: "feat/rerank" })).toHaveCount(0);
  await expect(list.getByTestId("session").filter({ hasText: "feat/billing" }).first()).toBeVisible();
  expect(Object.keys((await looked).postDataJSON().looked)).toEqual(["shop"]);
  expect(seen).toEqual([]);
});

test("older events page in", async ({ page }) => {
  const seen = errors(page);
  // small pages, so the demo's history spans several
  await page.route("**/v1/events/history?*", (r) => {
    const u = new URL(r.request().url());
    u.searchParams.set("limit", "12");
    return r.continue({ url: u.toString() });
  });
  await page.goto("/activity");
  const rows = page.getByTestId("sessions").getByTestId("session");
  await expect(rows.first()).toBeVisible();
  await page.getByRole("button", { name: "Last 24 hours" }).click();
  await page.getByRole("menuitemradio", { name: "Last 7 days" }).click();
  const before = await rows.count();
  const older = page.getByTestId("older");
  await expect(older).toBeVisible();
  const paged = page.waitForRequest((r) => r.url().includes("/v1/events/history") && r.url().includes("before="));
  await older.click();
  await paged;
  await expect.poll(() => rows.count()).toBeGreaterThan(before);
  expect(seen).toEqual([]);
});
