/**
 * Machines over the demo's worlds: the list with its versions, one machine
 * (up, and unreachable in "problem"), Add a machine up to the words, and
 * This Mac alone in "solo".
 *
 * @module
 */
import { expect, test, type Page } from "@playwright/test";
import { errors } from "./errors";
import { world } from "./worlds";

const card = (page: Page, name: string) => page.locator(`[data-testid="machine-card"][data-m="${name}"]`);

test.use({ viewport: { width: 1440, height: 900 } });

test("the list shows each machine, its version and how it fits", async ({ page }) => {
  const seen = errors(page);
  await page.goto(world("default", "/machines"));
  await expect(page.getByTestId("machine-card")).toHaveCount(5);
  await expect(page.getByRole("region", { name: "hub" })).toContainText("hub.acme.dev");
  await expect(page.getByTestId("machine-tiles")).toContainText("Machines up");
  await expect(card(page, "edge-fra").locator(".ver")).toHaveText("0.8.4");
  await expect(card(page, "edge-fra").locator(".upd")).toHaveText("update");
  await expect(card(page, "hetzner-1").locator(".upd")).toHaveCount(0);
  await expect(card(page, "edge-fra").getByTestId("compat")).toContainText("0.8.4");
  await expect(card(page, "hetzner-2").locator(".ver")).toHaveText("legacy");
  await expect(card(page, "hetzner-1").locator(".ver")).toHaveText(/^\d+\.\d+\.\d+/);
  await expect(card(page, "hetzner-1").getByTestId("compat")).toHaveCount(0);
  await expect(page.getByTestId("machines-empty")).toHaveCount(0);
  expect(seen).toEqual([]);
});

test("a machine with a newer release offers its update, to admins only", async ({ page }) => {
  await page.goto(world("default", "/machines/edge-fra"));
  const b = page.getByTestId("update");
  await expect(b).toHaveText("Update to 0.9.3");
  await expect(b).toBeDisabled();
  await expect(b).toHaveAttribute("title", "Only the team's owners and admins update machines");
  await page.goto(world("default", "/machines/hetzner-1"));
  await expect(page.getByTestId("machine")).toBeVisible();
  await expect(page.getByTestId("update")).toHaveCount(0);
});

test("the search narrows the cards", async ({ page }) => {
  await page.goto(world("default", "/machines"));
  await page.getByRole("searchbox", { name: "Search machines" }).fill("hetzner");
  await expect(page.locator('[data-testid="machine-card"]:visible')).toHaveCount(2);
  await expect(page.getByTestId("machine-tiles")).toHaveCount(0);
});

test("an unreachable machine shows why, and a card opens its page", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/machines");
  await expect(card(page, "hetzner-2")).toContainText("unreachable");
  await card(page, "hetzner-2").click();
  await expect(page).toHaveURL(/\/machines\/hetzner-2$/);
  const m = page.getByTestId("machine");
  await expect(m.getByRole("region", { name: "Unreachable" })).toBeVisible();
  await expect(m.getByRole("region", { name: "Unreachable" })).toContainText("Fix");
  await expect(m.getByTestId("version")).toHaveText("legacy");
  await expect(m.getByRole("region", { name: "Stranded" })).toBeVisible();
  await expect(page.getByRole("button", { name: /Start elsewhere/ })).toBeVisible();
  expect(seen).toEqual([]);
});

test("a machine's page shows what runs there by project", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/machines/hetzner-1");
  const m = page.getByTestId("machine");
  await expect(m.getByTestId("version")).toBeVisible();
  for (const s of ["CPU", "Memory", "Disk"]) await expect(m.getByRole("region", { name: s })).toBeVisible();
  const running = m.getByTestId("running");
  await expect(running.locator("details.pb").first()).toBeVisible();
  const rows = running.locator(".svr");
  const all = await rows.count();
  expect(all).toBeGreaterThan(5);
  await running.getByRole("searchbox", { name: "Filter containers" }).fill("qdrant");
  await expect(rows).not.toHaveCount(all);
  await page.getByRole("button", { name: /Move off/ }).click();
  await expect(page.getByRole("menu", { name: "Move everything of yours to" })).toBeVisible();
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "More" }).click();
  await page.getByRole("menuitem", { name: /Remove from team/ }).click();
  await expect(page.getByRole("dialog", { name: /out of the team/ })).toBeVisible();
  await page.getByRole("button", { name: "Cancel" }).click();
  expect(seen).toEqual([]);
});

test("an unknown machine says so", async ({ page }) => {
  await page.goto("/machines/nowhere");
  await expect(page.getByTestId("no-machine")).toContainText("No machine named nowhere");
});

test("Add a machine connects with the code and shows the words", async ({ page }) => {
  const seen = errors(page);
  await page.goto(world("default", "/machines"));
  await page.getByRole("link", { name: "Add a machine" }).click();
  await expect(page).toHaveURL(/\/machines\/add$/);
  const sheet = page.getByTestId("add-machine");
  await expect(sheet).toBeVisible();
  await expect(sheet.locator(".cmd code")).toContainText("displacer agent");
  await sheet.getByRole("textbox", { name: "Name" }).fill("lab");
  await sheet.getByRole("textbox", { name: "Code" }).fill("ABCD-1234");
  await sheet.getByRole("button", { name: "Connect" }).click();
  await expect(sheet).toHaveAttribute("data-step", "words");
  await expect(sheet.getByTestId("words").locator("li")).toHaveCount(6);
  await expect(sheet.getByRole("button", { name: "They match, add lab" })).toBeVisible();
  await sheet.getByRole("button", { name: "They don't match" }).click();
  await expect(sheet).toHaveAttribute("data-step", "name");
  await expect(sheet.getByRole("alert")).toContainText("didn't match");
  await sheet.getByRole("button", { name: "Cancel" }).click();
  await expect(page).toHaveURL(/\/machines$/);
  expect(seen).toEqual([]);
});

test("This Mac alone is the empty state", async ({ page }) => {
  const seen = errors(page);
  await page.goto(world("solo", "/machines"));
  const hero = page.getByTestId("machines-empty");
  await expect(hero.getByRole("heading", { name: /One machine\s*so far/i })).toBeVisible();
  await expect(hero).toContainText("Run displacer agent on a server or another Mac");
  await expect(hero.getByRole("link", { name: "Add a machine" })).toBeVisible();
  await expect(page.getByRole("link", { name: /Join a team/ })).toHaveCount(0);
  await expect(page.getByRole("link", { name: "Add a machine" })).toHaveCount(1);
  await expect(page.getByTestId("machine-card")).toHaveCount(1);
  const font = await hero.locator(".poster").evaluate((e) => getComputedStyle(e).fontFamily);
  expect(font).toContain("Big Shoulders");
  await expect.poll(() => page.evaluate(() => document.fonts.check('800 76px "Big Shoulders Display"'))).toBe(true);
  expect(seen).toEqual([]);
});
