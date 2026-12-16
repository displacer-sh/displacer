/**
 * Settings, Team and Account over the demo's "problem" world. The demo
 * keeps what's saved in memory, and both browsers share one server, so
 * each browser's tests change a variable of their own.
 *
 * @module
 */
import { expect, test, type Page } from "@playwright/test";
import { errors } from "./errors";

test.use({ viewport: { width: 1440, height: 900 } });

const row = (page: Page, env: string) => page.locator(`.r[data-env="${env}"]`);

test("settings list each variable with where its value comes from", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/settings");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("General");
  await expect(row(page, "DISPLACER_NODE")).toHaveCount(0); // identity, not a setting
  await expect(page.getByRole("button", { name: "System" })).toBeVisible();

  await page.getByRole("link", { name: "Advanced" }).click();
  await expect(page).toHaveURL(/section=advanced$/);
  await expect(row(page, "DISPLACER_LOG_LEVEL").locator(".src")).toHaveText("environment");
  await expect(row(page, "DISPLACER_LOG_LEVEL")).toContainText("INFO");
  await expect(row(page, "DISPLACER_EVENTS_MAX_AGE").locator(".src")).toHaveText("default");
  await expect(row(page, "DISPLACER_EVENTS_MAX_AGE").getByRole("textbox")).toHaveAttribute("placeholder", "720h");
  await expect(page.getByText("0.9.3")).toBeVisible();

  await page.goto("/settings?section=machines");
  await expect(row(page, "DISPLACER_STATS_EVERY")).toContainText("after restart");
  // another test may have added a change to the shared demo first
  await expect(page.getByRole("status")).toContainText(/\d+ changes? appl(y|ies) at restart/);
  expect(seen).toEqual([]);
});

test("a bad value is refused by name and a good one waits for a restart", async ({ page }, info) => {
  const seen = errors(page);
  const env = info.project.name === "webkit" ? "DISPLACER_CONNECT_TIMEOUT" : "DISPLACER_READY_TIMEOUT";
  await page.goto(info.project.name === "webkit" ? "/settings?section=machines" : "/settings?section=network");
  const field = row(page, env).getByRole("textbox");
  await field.fill("soon");
  await field.press("Enter");
  await expect(page.locator(`[data-env-error="${env}"]`)).toContainText("want a duration");
  await expect(row(page, env)).not.toContainText("after restart");

  await field.fill("45s");
  await field.press("Enter");
  await expect(page.locator(`[data-env-error="${env}"]`)).toHaveCount(0);
  await expect(row(page, env)).toContainText("after restart");
  await expect(row(page, env).locator(".src")).toHaveText("env file");

  await field.fill("");
  await field.press("Enter");
  await expect(row(page, env)).not.toContainText("after restart");
  await expect(row(page, env).locator(".src")).toHaveText("default");
  expect(seen.filter((e) => !e.includes("400"))).toEqual([]);
});

test("a variable the environment sets can't be changed", async ({ page }) => {
  await page.goto("/settings?section=advanced");
  await expect(row(page, "DISPLACER_LOG_LEVEL").getByRole("combobox")).toHaveCount(0);
  await expect(row(page, "DISPLACER_CONFIG_DIR")).toHaveCount(0); // where the daemon lives, not a setting
});

test("the team page shows its people, the hub and the team's bases", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/settings/team");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Team");
  await expect(page.getByTestId("me")).toContainText("riley@acme.dev");
  const members = page.getByRole("region", { name: "Members" });
  await expect(members.locator("[data-person=ana]")).toContainText("admin");
  await expect(members.locator("[data-person=riley]")).toContainText("you");
  const hub = page.getByRole("region", { name: "Hub" });
  await expect(hub).toContainText("hub.acme.dev:7600");
  await expect(hub.getByText("hetzner-2")).toBeVisible();
  await expect(hub.getByText("unreachable")).toBeVisible();
  await expect(page.getByRole("region", { name: "Bases on main" }).locator("[data-base=atlas]")).toContainText(
    "main @",
  );

  await page.getByRole("button", { name: "Join a team…" }).click();
  const dlg = page.getByRole("dialog", { name: "Join a team" });
  await dlg.getByLabel("Invite code").fill("acme:abc");
  await dlg.getByLabel("Control plane").fill("control.acme.dev:7444");
  await dlg.getByRole("button", { name: "Ask to join" }).click();
  await expect(dlg.getByRole("alert")).toContainText("the demo changes nothing");
  await dlg.getByRole("button", { name: "Cancel" }).click();
  await expect(dlg).toBeHidden();
  expect(seen.filter((e) => !e.includes("400"))).toEqual([]);
});

test("the account page says who this Mac is and its place in the team", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/settings/account");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Account");
  await expect(page.getByTestId("me")).toContainText("riley");
  await expect(page.getByText("dx_1a2b3c4d5e6f").first()).toBeVisible();
  await page.getByRole("link", { name: "acme" }).click();
  await expect(page).toHaveURL(/\/settings\/team$/);
  expect(seen).toEqual([]);
});

test("coding agents: who is connected, and setting a project up", async ({ page }, info) => {
  const seen = errors(page);
  const project = info.project.name === "webkit" ? "ledger" : "pantry";
  await page.goto("/settings?section=agents");
  const connected = page.getByRole("region", { name: "Connected" });
  await expect(connected).toContainText("Claude Code");
  await expect(connected).toContainText("feat/rerank");
  const r = page.locator(`[data-project="${project}"]`);
  await r.getByRole("button", { name: /Set up|Repair/ }).click();
  await expect(page.getByText(/Wrote \d files?\./)).toBeVisible();
  await expect(r.getByRole("button")).toHaveCount(0);
  expect(seen).toEqual([]);
});
