import { expect, test } from "@playwright/test";
import { loadTestEnv } from "../framework/env";

let env: ReturnType<typeof loadTestEnv>;
let project = "";
let review = "";
const member = "dba1@example.com";

test.beforeAll(async () => {
  env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  const id = `layout-${Date.now()}`;
  project = (await env.api.createProject(id, "Layout verification")).name;
  await env.api.appendProjectBinding(project, "roles/projectDeveloper", [
    `user:${member}`,
  ]);
  review = (await env.api.upsertReviewConfig(id, "PostgreSQL standards", [
    { type: "COLUMN_NO_NULL", level: "ERROR", engine: "POSTGRES" },
  ])).name;
});

test.afterAll(async () => {
  if (review) await env.api.deleteReviewConfig(review);
  if (project) await env.api.deleteProject(project);
});

for (const width of [390, 1440]) {
  test.describe(`Workspace at ${width}px`, () => {
    test.use({ viewport: { width, height: 844 } });

    test("empty project results center in the visible area", async ({ page }) => {
      await page.goto(`${env.baseURL}/projects`);
      await page.getByRole("textbox").fill("unmatched-layout-filter");
      await page.keyboard.press("Escape");
      const empty = page.getByText("No results match your filters.", { exact: true });
      await expect(empty).toBeVisible();
      const area = page.locator('[data-slot="workspace-page-content"]');
      const bounds = await area.boundingBox();
      if (!bounds) throw new Error("Missing project table viewport");
      const center = await empty.evaluate((node) => {
        const text = document.createRange();
        text.selectNodeContents(node);
        const { left, width } = text.getBoundingClientRect();
        return left + width / 2;
      });
      expect(Math.abs(center - bounds.x - bounds.width / 2)).toBeLessThan(2);
      await area.getByRole("button", { name: "Clear filters" }).click();
      await expect(page.getByRole("textbox")).toHaveValue("");
      await expect(area.getByText("Layout verification", { exact: true })).toBeVisible();
    });

    test("member toolbar keeps all actions in view", async ({ page }) => {
      await page.goto(`${env.baseURL}/${project}/members`);
      const toolbar = page.locator('[data-slot="project-page-toolbar"]');
      for (const name of ["Revoke Access", "Grant Access", "Request role"]) {
        await expect(toolbar.getByRole("button", { name, exact: true })).toBeInViewport({ ratio: 1 });
      }
    });

    test("member row actions are reachable by horizontal scrolling", async ({ page }) => {
      await page.goto(`${env.baseURL}/${project}/members`);
      for (const name of ["View by members", "View by roles"]) {
        await page.getByRole("tab", { name }).click();
        const row = page
          .getByRole("tabpanel", { name })
          .getByRole("row")
          .filter({ hasText: member });
        await row.hover();
        await page.mouse.wheel(800, 0);
        for (const action of ["Edit", "Revoke Access"]) {
          await expect(row.getByRole("button", { name: action })).toBeInViewport({ ratio: 1 });
        }
      }
    });

    test("SQL review header actions fit without horizontal scrolling", async ({ page }) => {
      await page.goto(`${env.baseURL}/sql-review/${review.split("/").pop()}`);
      for (const name of ["Disable", "Change attached resources", "Change the template"]) {
        await expect(page.getByRole("button", { name, exact: true })).toBeInViewport({ ratio: 1 });
      }
    });
  });
}
