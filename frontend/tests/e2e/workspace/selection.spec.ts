import { expect, test } from "@playwright/test";
import enUS from "../../../src/locales/en-US.json";
import { loadTestEnv } from "../framework/env";
import { execSql, getInstancePgPort } from "../framework/psql";

const common = enUS.common;

test("GitOps keeps selected targets across remote searches and wraps chips on mobile", async ({
  page,
}) => {
  const env = loadTestEnv();
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${env.baseURL}/${env.project}/gitops`);
  await page.getByRole("tab", { name: "Databases" }).click();
  const trigger = page.getByLabel("Select databases", { exact: true }).first();
  await trigger.click();
  const search = page.getByRole("combobox", { name: common["type-to-search"] });
  const rows = page.getByRole("option");
  const first = rows.filter({ hasText: env.databaseId });
  await first.click();
  await expect(first).toHaveAttribute("aria-selected", "true");
  await rows.filter({ hasText: "hr_prod" }).click();
  await search.fill(env.databaseId);
  await expect(rows).toHaveCount(1);
  await expect(first).toHaveAttribute("aria-selected", "true");
  await search.fill("not-a-database-match");
  await expect(page.getByText(common["search-no-result"])).toBeVisible();
  await expect(rows).toHaveCount(0);
  await search.press("Escape");
  await expect(trigger).toBeFocused();
  const remove = trigger.getByRole("button", { name: /^Remove .+ \/ hr_/ });
  await expect(remove).toHaveCount(2);
  await expect(remove.first()).toHaveCSS("width", "16px");
  const boxes = await remove.evaluateAll((nodes) =>
    nodes.map((node) => node.getBoundingClientRect().top)
  );
  expect(boxes[1]).toBeGreaterThan(boxes[0]);
  expect(await trigger.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(
    true
  );
  await remove.first().click();
  await expect(trigger).toBeFocused();
  await expect(page.getByRole("listbox")).toBeHidden();
  await expect(remove).toHaveCount(1);
  await expect(trigger).toHaveText(/hr_prod/);
  await trigger.getByRole("button", { name: common["clear-all"] }).click();
  await expect(trigger).toHaveText("Select databases");
  await expect(trigger).toBeFocused();
});

test.describe("Catalog column picker", () => {
  const schema = `selection_${Date.now().toString(36)}`;
  test.beforeAll(async () => {
    const env = loadTestEnv();
    const port = await getInstancePgPort(env);
    execSql(env.databaseId, port, `CREATE SCHEMA ${schema}`);
    execSql(
      env.databaseId,
      port,
      `CREATE TABLE ${schema}.records (id INT PRIMARY KEY, email TEXT, phone TEXT)`
    );
    await env.api.syncDatabase(env.database);
  });

  test.afterAll(async () => {
    const env = loadTestEnv();
    execSql(
      env.databaseId,
      await getInstancePgPort(env),
      `DROP SCHEMA IF EXISTS ${schema} CASCADE`
    );
    await env.api.syncDatabase(env.database);
  });

  test("single selection closes; multiple choices survive navigation, Escape and chip removal", async ({
    page,
  }) => {
    const env = loadTestEnv();
    await page.goto(
      `${env.baseURL}/${env.database}?parent=${encodeURIComponent(env.instance)}#catalog`
    );
    await page.getByRole("button", { name: "Mark sensitive data" }).click();
    const option = (name: string) =>
      page.getByRole("option", { name, exact: true });
    await page.getByRole("combobox", { name: "Schema" }).click();
    await option(schema).click();
    await expect(page.getByRole("listbox")).toBeHidden();
    await page.getByRole("combobox", { name: "Table" }).click();
    await option("records").click();
    const field = page.getByRole("combobox", { name: "Columns to mark" });
    await field.click();
    const email = option("email");
    await email.click();
    await expect(email).toHaveAttribute("aria-selected", "true");
    await expect(
      email.locator('[data-slot="multi-select-indicator"] svg')
    ).toBeVisible();
    await expect(
      option("phone").locator('[data-slot="multi-select-indicator"] svg')
    ).toBeHidden();
    await expect(email.getByRole("checkbox")).toHaveCount(0);
    await page.keyboard.press("End");
    await expect(option("phone")).toHaveAttribute("data-highlighted", "");
    await expect(option("phone")).toHaveAttribute("aria-selected", "false");
    await page.keyboard.press("Enter");
    await expect(option("phone")).toHaveAttribute("aria-selected", "true");
    await page.keyboard.press("Escape");
    await expect(field).toBeFocused();
    await field.getByRole("button", { name: "Remove email" }).press("Enter");
    await expect(field).toBeFocused();
    await expect(field).toHaveText("phone");
    await expect(page.getByRole("listbox")).toBeHidden();
  });
});
