/**
 * The demo world's channel offers 0.4.1 to an app on 0.2.3: a new minor,
 * so the sidebar carries its row and What's new shows the poster and the
 * notes of 0.4 and 0.3. A plain browser has no app to install with, so the
 * poster says where to update from instead of offering a button.
 *
 * @module
 */
import { expect, test } from "@playwright/test";
import { errors } from "./errors";

test.use({ viewport: { width: 1440, height: 900 } });

test("a new minor shows in the sidebar and opens What's new", async ({ page }) => {
  const seen = errors(page);
  await page.goto("/");
  const row = page.getByTestId("update-row");
  await expect(row).toHaveText(/0\.4 is out/);
  await row.click();
  await expect(page).toHaveURL(/\/whats-new$/);
  const poster = page.getByTestId("whats-new");
  await expect(poster.getByRole("heading", { level: 2 })).toHaveText("0.4 is out");
  await expect(poster).toContainText("You have 0.2.3. This update brings everything from 0.3 and 0.4.");
  await expect(poster.getByRole("button")).toHaveCount(0);
  await expect(page.getByRole("region", { name: "Displacer 0.4" })).toContainText("Machines move with you");
  await expect(page.getByRole("region", { name: "Displacer 0.3" })).toContainText("Worktree databases");
  expect(seen).toEqual([]);
});
