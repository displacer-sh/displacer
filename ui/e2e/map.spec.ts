/**
 * The Map over the demo's "problem" world: shop's machines and containers
 * draw, the strip says which rows are worktrees, its explanation goes when
 * dismissed, inactive worktrees fold behind a count, the narrow window's
 * panel stays open through a click on the map, and a worktree's map shows
 * that worktree.
 *
 * @module
 */
import { expect, test } from "@playwright/test";
import { errors } from "./errors";

test.use({ viewport: { width: 1440, height: 900 } });

test("a project's map draws its machines and containers", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/p/shop/map");
  const map = page.getByTestId("map");
  await expect(map.locator(".tl")).toHaveCount(5);
  await expect(map.locator(".tl", { hasText: "This Mac" })).toBeVisible();
  await expect(map.locator(".tl.down", { hasText: "hetzner-2" })).toContainText("unreachable");
  expect(await map.locator(".hx").count()).toBeGreaterThan(10);
  await expect(map.locator(".hub")).toBeVisible();
  // the bands are roads of dots, spaced by their kind
  const gap = (k: string) =>
    map
      .locator(`.bands .band.k-${k} .lk`)
      .first()
      .evaluate((e) => getComputedStyle(e).strokeDasharray);
  expect(await gap("p2p")).not.toEqual(await gap("direct"));
  // the dotted ground: one rect round the view with each machine's territory
  // cut out of it, so at least as many subpaths as labels (the hub's label
  // has no territory, and the rect takes its place in the count)
  const ground = (await map.locator("path.grid").getAttribute("d")) ?? "";
  expect(ground.split("M").length - 1).toBeGreaterThanOrEqual(await map.locator(".tl").count());
  await expect(map.locator(".mcard.wcard")).toContainText("15 services");

  await map
    .getByRole("button", { name: /^api, / })
    .first()
    .click();
  await expect(map.locator(".mcard.cc")).toContainText("api");
  await page.keyboard.press("Escape");
  await expect(map.locator(".mcard.cc")).toHaveCount(0);
  expect(seen).toEqual([]);
});

test("the strip says which rows are worktrees", async ({ page }) => {
  const seen = errors(page);
  // the demo keeps no prefs and refuses the change: answer as a daemon does
  await page.route("**/v1/prefs", (r) =>
    r.request().method() === "POST" ? r.fulfill({ json: { pinned: [], dismissed: ["map-worktrees"] } }) : r.fallback(),
  );
  await page.goto("/p/shop/map");
  const strip = page.getByRole("navigation", { name: "Worktrees" });
  await expect(strip.getByText("Base", { exact: true })).toBeVisible();
  await expect(strip.locator(".wsec", { hasText: "Worktrees" })).toContainText("9");
  const row = strip.locator('.wt[data-key="fix-cart-total"]');
  await expect(row).toContainText("worktree · branch fix/cart-total");
  await expect(row.getByRole("img", { name: "2 own copies" })).toBeVisible();
  await expect(row.getByRole("img", { name: "15 containers" })).toBeVisible();

  const why = strip.getByText("Each worktree runs its own copy of what it changed. The rest comes from main.");
  await expect(why).toBeVisible();
  const posted = page.waitForRequest((r) => r.url().endsWith("/v1/prefs") && r.method() === "POST");
  await strip.getByRole("button", { name: "Dismiss" }).click();
  expect((await posted).postDataJSON()).toEqual({ dismiss: "map-worktrees" });
  await expect(why).toHaveCount(0);

  await row.click();
  await expect(page.locator(".mcard.wcard")).toContainText("fix/cart-total");
  expect(seen).toEqual([]);
});

test("inactive worktrees hide until shown, and the filter finds them", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/p/shop/map");
  const strip = page.getByRole("navigation", { name: "Worktrees" });
  const stale = strip.locator('.wt[data-key="chore-deps-bump"]');
  await expect(strip.locator('.wt[data-key="fix-cart-total"]')).toBeVisible();
  await expect(stale).toBeHidden();
  await expect(strip.locator(".wsec", { hasText: "Worktrees" })).toContainText("9");

  const show = strip.getByRole("button", { name: "1 inactive worktree" });
  await show.click();
  await expect(stale).toBeVisible();
  await expect(stale).toHaveAttribute("title", /^Nothing main lacks, untouched for 5 days$/);
  await strip.getByRole("button", { name: "Hide inactive" }).click();
  await expect(stale).toBeHidden();

  await strip.getByRole("searchbox", { name: "Filter worktrees" }).fill("deps");
  await expect(stale).toBeVisible();
  await expect(strip.getByRole("button", { name: /inactive/ })).toHaveCount(0);

  // the choice outlasts the page
  await strip.getByRole("searchbox", { name: "Filter worktrees" }).fill("");
  await strip.getByRole("button", { name: "1 inactive worktree" }).click();
  await page.reload();
  await expect(page.locator('.wt[data-key="chore-deps-bump"]')).toBeVisible();
  expect(seen).toEqual([]);
});

test("the narrow window's worktree panel stays open until closed", async ({ page }) => {
  const seen = errors(page);
  await page.setViewportSize({ width: 1000, height: 800 });
  await page.goto("/p/shop/map");
  const map = page.getByTestId("map");
  const tog = page.getByRole("navigation", { name: "Worktrees" }).getByRole("button", { name: "Worktrees" });
  await tog.click();
  await expect(map).toHaveClass(/wt-pop/);
  await map.locator(".canvas").click({ position: { x: 600, y: 400 } });
  await expect(map).toHaveClass(/wt-pop/);
  await page.locator('.wt[data-key="fix-cart-total"]').click();
  await expect(map).toHaveClass(/wt-pop/);
  // Escape closes the worktree's card first, then the panel
  await page.keyboard.press("Escape");
  await page.keyboard.press("Escape");
  await expect(map).not.toHaveClass(/wt-pop/);
  await tog.click();
  await expect(map).toHaveClass(/wt-pop/);
  await tog.click();
  await expect(map).not.toHaveClass(/wt-pop/);
  expect(seen).toEqual([]);
});

test("a worktree's map shows that worktree", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/p/shop.fix-cart-total/map");
  await expect(page.getByRole("radio", { name: /fix-cart-total/ })).toBeChecked();
  await expect(page.locator(".mcard.wcard")).toContainText("2 own · 13 from main");
  expect(seen).toEqual([]);
});

test("a container dropped on another machine holds its slot there until it lands", async ({ page }) => {
  const seen = errors(page);
  // the demo refuses a move: answer as a daemon does
  await page.route("**/v1/projects/*/place", (r) => r.fulfill({ json: { service: "api", to: "elsewhere" } }));
  await page.goto("/p/shop/map");
  const map = page.getByTestId("map");
  const api = map.getByRole("button", { name: /^api, / }).first();
  await expect(api).toBeVisible();
  const from = (await api.boundingBox())!;
  const home = (await api.getAttribute("aria-label"))!.split(", ")[1]!;
  const other = map.locator(".tl").filter({ hasNotText: home }).filter({ hasNotText: "unreachable" }).first();
  const to = (await other.boundingBox())!;
  await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2);
  await page.mouse.down();
  // a territory's name sits on its top edge: its slots are below it
  const [tx, ty] = [to.x + to.width / 2, to.y + 90];
  for (let i = 1; i <= 12; i++)
    await page.mouse.move(from.x + ((tx - from.x) * i) / 12, from.y + ((ty - from.y) * i) / 12);
  await expect(map.locator(".hx.resv")).toHaveCount(1);
  await page.mouse.up();
  // the dropped copy settles into the slot and stays there, faint, while the container crosses
  await page.waitForTimeout(400);
  await expect(map.locator(".hx.resv")).toHaveCount(1);
  await expect(map.locator(".hx.moving")).toHaveCount(1);
  expect(seen).toEqual([]);
});
