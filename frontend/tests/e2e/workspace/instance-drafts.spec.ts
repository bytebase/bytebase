import { expect, test, type Page } from "@playwright/test";
import { loadTestEnv } from "../framework/env";

function trackWarnings(page: Page) {
  const warnings: string[] = [];
  page.on("dialog", async (dialog) => {
    warnings.push(dialog.type());
    if (warnings.length === 1) await dialog.dismiss();
    else await dialog.accept();
  });
  return warnings;
}

for (const scope of ["workspace", "project"]) {
  test(`Add instance in a ${scope}: defaults are clean and the first edit is protected`, async ({ page }) => {
    const env = loadTestEnv();
    const list = env.baseURL + (scope === "project" ? "/" + env.project : "") + "/instances";
    const warnings = trackWarnings(page);
    const cancel = page.getByRole("button", { name: "Cancel", exact: true }).last();
    const name = page.getByRole("textbox", { name: "Instance Name *" });

    await page.goto(list + "/new");
    await expect(name).toBeVisible();
    await cancel.click();
    await expect(page).toHaveURL(list);
    expect(warnings).toEqual([]);

    await page.goto(list + "/new");
    await name.fill("Immediate draft");
    await cancel.click();
    await expect.poll(() => warnings).toEqual(["confirm"]);
    await expect(page).toHaveURL(list + "/new");
    await expect(name).toHaveValue("Immediate draft");
    await cancel.click();
    await expect(page).toHaveURL(list);
    expect(warnings).toEqual(["confirm", "confirm"]);
  });
}

test("Neon import protects the hidden manual connection with one warning", async ({ page }) => {
  const env = loadTestEnv();
  await page.goto(env.baseURL + "/instances/new");
  await page.getByRole("button", { name: /^Engine:/ }).click();
  await page.getByRole("radiogroup", { name: "Engine", exact: true })
    .getByText("PostgreSQL", { exact: true }).click();
  await page.getByRole("radiogroup", { name: "Hosted on" })
    .getByText("Neon", { exact: true }).click();
  const setup = page.getByRole("radiogroup", { name: "Setup method" });
  const manual = setup.getByText("Enter connection details", { exact: true });
  const host = page.getByRole("textbox", { name: "Hostname *" });
  await manual.click();
  await host.fill("pending.example.com");
  await setup.getByText("Import projects from Neon", { exact: true }).click();
  await expect(host).toBeHidden();

  const warnings = trackWarnings(page);
  await page.getByRole("button", { name: "Cancel", exact: true }).last().click();
  await expect.poll(() => warnings).toEqual(["confirm"]);
  await manual.click();
  await expect(host).toHaveValue("pending.example.com");
  await page.getByRole("button", { name: "Cancel", exact: true }).last().click();
  await expect(page).toHaveURL(env.baseURL + "/instances");
  expect(warnings).toEqual(["confirm", "confirm"]);
});
