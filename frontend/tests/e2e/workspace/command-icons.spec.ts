import { expect, test } from "@playwright/test";
import { loadTestEnv } from "../framework/env";

test.use({ viewport: { width: 1440, height: 900 } });

test("page commands share icon geometry and preserve the new-tab indicator", async ({
  page,
}) => {
  const { baseURL, project } = loadTestEnv();
  const main = page.locator("#bb-layout-main");
  const commands = [
    ["/projects", "Create", "plus"],
    ["/users", "Create", "plus"],
    ["/service-accounts", "Create", "plus"],
    ["/members", "Grant Access", "plus"],
    [`/${project}/members`, "Grant Access", "plus"],
    ["/semantic-types", "Create", "plus"],
    ["/audit-log", "Export", "download"],
    ["/data-classification", "Edit", "pencil"],
    [`/${project}/plans`, "New Plan", "plus"],
    [`/${project}`, "Change a database", "workflow"],
  ] as const;

  for (const [path, label, glyph] of commands) {
    await test.step(path, async () => {
      await page.goto(baseURL + path);
      const action = main
        .locator("button,a")
        .filter({ hasText: new RegExp(`^${label}$`, "i") })
        .first();
      const icon = action.locator(`svg.lucide-${glyph}`);
      await expect(icon).toHaveCSS("width", "16px");
      await expect(icon).toHaveCSS("height", "16px");
      await expect(icon).toHaveCSS("margin-inline-end", "0px");
      await expect(action).toHaveCSS("column-gap", "6px");
    });
  }

  const query = main.getByRole("link", { name: /Query a database/i });
  await expect(query.locator("svg")).toHaveCount(1);
  await expect(query.locator(".lucide-arrow-up-right")).toHaveCSS("width", "14px");
});

test("quick-link reorder controls use square buttons with centered icons", async ({
  page,
}) => {
  await page.goto(loadTestEnv().baseURL);
  await page.getByRole("button", { name: "Customize", exact: true }).click();
  for (const direction of ["up", "down"]) {
    const button = page.locator(`button:has(.lucide-arrow-${direction})`).first();
    await expect(button).toHaveAccessibleName(/move/i);
    await expect(button).toHaveCSS("width", "32px");
    await expect(button).toHaveCSS("height", "32px");
    await expect(button.locator("svg")).toHaveCSS("width", "16px");
  }
});
