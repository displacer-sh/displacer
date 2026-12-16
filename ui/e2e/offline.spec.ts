/**
 * The Map's offline switch over the demo's "problem" world: shop's
 * worktrees run forks on servers, so going offline asks what comes, each
 * choice with what it brings, and sends the chosen scope for the worktree
 * shown.
 *
 * @module
 */
import { expect, test } from "@playwright/test";
import { errors } from "./errors";

test.use({ viewport: { width: 1440, height: 900 } });

test("going offline with worktrees in flight asks what comes", async ({ page }) => {
  const seen = errors(page);
  // the demo changes nothing: answer as a daemon does
  await page.route("**/v1/home", (r) =>
    r.fulfill({ json: [{ instance: "shop", moved: [{ service: "db", from: "hetzner-1", to: "this-mac" }] }] }),
  );
  await page.goto("/p/shop.fix-cart-total/map");
  await page.getByRole("button", { name: "Go offline" }).click();

  const dlg = page.getByRole("dialog", { name: "Take shop offline" });
  await expect(dlg).toBeVisible();
  const choices = dlg.getByRole("radiogroup", { name: "What comes here" }).getByRole("radio");
  await expect(choices).toHaveCount(3);
  await expect(dlg).toContainText("the base only");
  await expect(dlg).toContainText("the base and worktree fix-cart-total");
  await expect(dlg).toContainText(/the base and every worktree \(\d+\)/);
  await expect(dlg).toContainText(/\d+ containers?, [\d.]+ (MiB|GiB) of memory limits/);
  await expect(choices.first()).toBeChecked();

  await dlg.getByText("the base and worktree fix-cart-total").click();
  const posted = page.waitForRequest((r) => r.url().endsWith("/v1/home") && r.method() === "POST");
  await dlg.getByRole("button", { name: "Go Offline" }).click();
  expect((await posted).postDataJSON()).toEqual({ project: "shop.fix-cart-total", scope: "worktree" });
  await expect(page.getByText("1 service brought to this machine")).toBeVisible();
  expect(seen).toEqual([]);
});
