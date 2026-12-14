/**
 * The path end to end: the page reads the daemon's live state and
 * attention through the API, follows the stream, and keeps client-side
 * routes on reload. The demo world's "problem" scenario has a machine down.
 *
 * @module
 */
import { expect, test } from "@playwright/test";

test("shows what needs attention and the work in progress", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByTestId("attention")).toContainText("hetzner-2");
  await expect(page.getByTestId("work")).toContainText("moving");
});

test("a client-side route survives a reload", async ({ page }) => {
  await page.goto("/machines/hetzner-2");
  await expect(page.getByRole("heading", { level: 1 })).toContainText("hetzner-2");
  await expect(page.getByRole("link", { name: "hetzner-2" })).toHaveAttribute("aria-current", "page");
});

test("follows the stream", async ({ page }) => {
  const first = page.waitForResponse((r) => r.url().endsWith("/app/v1/stream"));
  await page.goto("/");
  expect((await first).status()).toBe(200);
});

test("an action the demo refuses is an error, not a crash", async ({ request }) => {
  const res = await request.post("/v1/projects/shop/sync");
  expect(res.status()).toBe(400);
  expect(await res.json()).toEqual({ error: "the demo changes nothing" });
});
