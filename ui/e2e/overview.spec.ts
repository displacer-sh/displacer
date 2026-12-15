/**
 * Overview over the demo's worlds: the tiles and cards of the default one,
 * what needs attention first in "problem", This Mac alone in "solo", and
 * the empty state in "noproject".
 *
 * @module
 */
import { expect, test } from "@playwright/test";
import { errors } from "./errors";
import { world } from "./worlds";

test.use({ viewport: { width: 1440, height: 900 } });

test("the default world's tiles and cards", async ({ page }) => {
  const seen = errors(page);
  await page.goto(world("default"));
  const tiles = page.getByTestId("tiles");
  await expect(tiles.locator(".tile")).toHaveCount(4);
  await expect(tiles.getByRole("link", { name: "Machines" })).toContainText("5/5");
  await expect(tiles.getByRole("link", { name: "Machines" })).toContainText("all up");
  await expect(tiles.getByRole("region", { name: "Containers" })).toContainText("changing");
  await expect(tiles.getByRole("link", { name: "Links" })).toContainText("1 relayed");
  await expect(page.getByTestId("attention")).toHaveCount(0);
  await expect(page.getByTestId("work")).toContainText("moving qdrant → hetzner-1");
  await expect(page.getByTestId("work").locator(".lv.anim")).toHaveCount(1);
  await expect(page.getByTestId("projects").locator(".tr")).toHaveCount(7);
  await expect(page.getByRole("region", { name: "Quiet" })).toContainText("13");
  await expect(page.getByTestId("machines")).toContainText("This Mac");
  await expect(page.getByRole("region", { name: "Capacity" })).toContainText("cores free");
  expect(seen).toEqual([]);
});

test("Capacity opens its machines on hover", async ({ page }) => {
  await page.goto(world("default"));
  await page.getByRole("button", { name: /^CPU:/ }).hover();
  const pop = page.getByRole("dialog", { name: "CPU by machine" });
  await expect(pop).toBeVisible();
  await expect(pop.locator(".cap-r")).toHaveCount(5);
  await page.mouse.move(5, 600);
  await expect(pop).toBeHidden();
});

test("a project row opens its map", async ({ page }) => {
  const seen = errors(page);
  await page.goto(world("default"));
  await page.getByTestId("projects").getByRole("link", { name: "shop", exact: true }).click();
  await expect(page).toHaveURL(/\/p\/shop\/map$/);
  await expect(page.getByTestId("map")).toBeVisible();
  expect(seen).toEqual([]);
});

test("a project's star pins it", async ({ page }) => {
  await page.route("**/v1/prefs", (r) =>
    r.request().method() === "POST"
      ? r.fulfill({ json: { pinned: ["shop", "atlas", "pantry", "ingest"] } })
      : r.fallback(),
  );
  await page.goto(world("default"));
  const row = page.getByTestId("projects").locator(".tr", { hasText: "ingest" });
  await row.hover();
  const posted = page.waitForRequest((r) => r.url().endsWith("/v1/prefs") && r.method() === "POST");
  await row.getByRole("button", { name: "Pin ingest" }).click();
  expect((await posted).postDataJSON()).toEqual({ pin: "ingest" });
  await expect(row.getByRole("button", { name: "Unpin ingest" })).toHaveAttribute("aria-pressed", "true");
});

test("what needs attention comes first", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/");
  const atn = page.getByTestId("attention");
  await expect(atn.locator(".row")).toHaveCount(2);
  await expect(atn.locator(".row").first()).toContainText("hetzner-2");
  await expect(atn.locator(".row").first()).toContainText("unreachable · 4 services");
  await expect(atn.locator(".row").nth(1)).toContainText("main · web, api, db, cache down");
  await expect(page.locator(".ov-grid > *").first()).toHaveAttribute("aria-label", "Needs attention");
  await expect(page.getByTestId("tiles").getByRole("link", { name: "Links" })).toContainText("1 no link");
  await atn.locator(".row").first().click();
  await expect(page).toHaveURL(/\/machines\/hetzner-2$/);
  expect(seen).toEqual([]);
});

test("this Mac alone: named, no Links, More room", async ({ page }) => {
  const seen = errors(page);
  await page.goto(world("solo"));
  const tiles = page.getByTestId("tiles");
  await expect(tiles.locator(".tile")).toHaveCount(3);
  await expect(tiles.getByRole("link", { name: "Machines" })).toContainText("This Mac");
  await expect(page.getByRole("region", { name: "More room" })).toBeVisible();
  await expect(page.getByTestId("machines")).toHaveCount(0);
  await expect(page.getByTestId("work")).toContainText("No agent working");
  expect(seen).toEqual([]);
});

test("no project: the empty state", async ({ page }) => {
  const seen = errors(page);
  await page.goto(world("noproject"));
  const none = page.getByTestId("no-project");
  await expect(none.getByRole("heading", { name: "No projects" })).toBeVisible();
  await expect(page.getByTestId("tiles")).toHaveCount(0);
  await page.keyboard.press("Meta+o");
  await expect(page.getByText("Run displacer up in a folder with a compose file.")).toBeVisible();
  expect(seen).toEqual([]);
});

test("before the daemon answers: the page's shape, then its content", async ({ page }) => {
  const seen = errors(page);
  let answer = () => {};
  const held = new Promise<void>((r) => (answer = r));
  await page.route("**/app/v1/statuses", async (route) => {
    await held;
    await route.continue();
  });
  await page.goto(world("default"));
  const skeleton = page.getByTestId("overview-skeleton");
  await expect(skeleton).toBeVisible();
  await expect(skeleton.locator(".tile")).toHaveCount(4);
  await expect(skeleton.locator(".ov-work h2")).toHaveText("Working now");
  answer();
  await expect(page.getByTestId("tiles").locator(".tile")).toHaveCount(4);
  await expect(skeleton).toHaveCount(0);
  expect(seen).toEqual([]);
});
