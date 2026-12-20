/**
 * The shell over the demo's "problem" world: the sidebar, the keyboard,
 * back and forward, and search.
 *
 * @module
 */
import { expect, test, type Page } from "@playwright/test";
import { errors } from "./errors";
import { world } from "./worlds";

const sidebar = (page: Page) => page.getByRole("navigation", { name: "Places" });

test("the sidebar shows what needs a look", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/");
  const sb = sidebar(page);
  await expect(sb.getByRole("link", { name: /Overview/ })).toHaveAttribute("aria-current", "page");
  await expect(sb.getByRole("img", { name: "2 need attention" })).toBeVisible();
  await expect(sb.getByRole("img", { name: "1 machine down" })).toBeVisible();
  await expect(sb.getByRole("link", { name: /hetzner-2/ })).toBeVisible();
  await expect(sb.getByRole("button", { name: "Unpin shop", includeHidden: true })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await expect(sb.getByRole("link", { name: /ledger/ })).toBeVisible();
  await expect(sb.getByRole("button", { name: "Team acme, riley" })).toBeVisible();
  expect(seen).toEqual([]);
});

test("one control at the sidebar's foot holds the team and the account", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/");
  const who = sidebar(page).getByTestId("who");
  await expect(who).toContainText("acme");
  await expect(who).toContainText("riley");
  await who.click();
  const menu = page.getByRole("menu", { name: "Team and account" });
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitemradio", { name: /acme/ })).toHaveAttribute("aria-checked", "true");
  await expect(menu.getByRole("menuitem", { name: "Join a team…" })).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: "Team settings" })).toBeVisible();
  await menu.getByRole("menuitem", { name: /riley/ }).click();
  await expect(page).toHaveURL(/\/settings\/account$/);
  expect(seen).toEqual([]);
});

test("working solo, the foot is the account and nothing says team", async ({ page }) => {
  const seen = errors(page);
  await page.goto(world("solo", "/"));
  const who = sidebar(page).getByTestId("who");
  await expect(who).toContainText("riley");
  await expect(who).not.toContainText("Personal");
  await who.click();
  const menu = page.getByRole("menu", { name: "Account" });
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitemradio")).toHaveCount(0);
  await expect(menu.getByRole("menuitem", { name: "Team settings" })).toHaveCount(0);
  await expect(menu.getByRole("menuitem", { name: "Join a team…" })).toBeVisible();

  await page.goto(world("solo", "/settings?section=network"));
  await expect(page.getByRole("navigation", { name: "Settings" }).getByRole("link", { name: "Team" })).toHaveCount(0);
  await expect(page.getByRole("region", { name: "Hub" })).toBeVisible();
  await page.goto(world("solo", "/settings/account"));
  await expect(page.getByRole("region", { name: "In the team" })).toHaveCount(0);
  await expect(page.getByText(/team of one/i)).toHaveCount(0);
  expect(seen).toEqual([]);
});

test("the menu's Join a team opens the Team page's join sheet", async ({ page }) => {
  await page.goto("/");
  await sidebar(page).getByTestId("who").click();
  await page.getByRole("menuitem", { name: "Join a team…" }).click();
  await expect(page).toHaveURL(/\/settings\/team#join$/);
  await expect(page.getByRole("dialog")).toBeVisible();
});

test("the keyboard goes places, and back and forward follow", async ({ page }) => {
  await page.goto("/");
  await page.keyboard.press(`Meta+2`);
  await expect(page).toHaveURL(/\/machines$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Machines");
  await page.keyboard.press(`Meta+Comma`);
  await expect(page).toHaveURL(/\/settings$/);
  await page.getByRole("button", { name: "Back" }).click();
  await expect(page).toHaveURL(/\/machines$/);
  await expect(page.getByRole("button", { name: "Forward" })).toHaveAttribute("aria-disabled", "false");
  await page.getByRole("button", { name: "Forward" }).click();
  await expect(page).toHaveURL(/\/settings$/);
  await expect(page.getByRole("button", { name: "Forward" })).toHaveAttribute("aria-disabled", "true");
  await page.keyboard.press(`Meta+3`);
  await expect(page).toHaveURL(/\/projects$/);
});

test("a project opens with its Activity and Map, and ⌘⇧M goes to its map", async ({ page }) => {
  await page.goto("/p/shop");
  await expect(sidebar(page).getByRole("link", { name: /Map/ })).toBeVisible();
  await page.keyboard.press(`Meta+Shift+M`);
  await expect(page).toHaveURL(/\/p\/shop\/map$/);
  await expect(sidebar(page).getByRole("link", { name: /Map/ })).toHaveAttribute("aria-current", "page");
  await expect(sidebar(page).getByRole("link", { name: /Activity/ })).toBeVisible();
});

test("the sidebar folds away and stays folded", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "Sidebar" }).click();
  await expect(page.locator("html")).toHaveClass(/sb-off/);
  await page.reload();
  await expect(page.locator("html")).toHaveClass(/sb-off/);
});

test("search finds a service and reviews a move", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/");
  await page.keyboard.press(`Meta+k`);
  const dlg = page.getByRole("dialog", { name: "Search" });
  await expect(dlg).toBeVisible();
  await expect(dlg.getByText("Suggested")).toBeVisible();
  await dlg.getByRole("combobox").fill("qdrant");
  await expect(dlg.getByRole("option").first()).toContainText("shop");
  await page.keyboard.press(`Meta+Enter`);
  await expect(dlg.getByRole("combobox")).toHaveValue("move qdrant to ");
  await expect(dlg.getByText("Your machines")).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(dlg.getByText("Used by")).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(dlg).toBeHidden();
  await expect(page.getByText("the demo changes nothing")).toBeVisible();
  expect(seen.filter((e) => !e.includes("400"))).toEqual([]);
});

test("search with nothing found offers Activity", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: /Search/ }).click();
  const dlg = page.getByRole("dialog", { name: "Search" });
  await dlg.getByRole("combobox").fill("zzzz");
  await expect(dlg.getByText("No results for")).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/activity\?q=zzzz$/);
});
