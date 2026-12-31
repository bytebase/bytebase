import { expect, test } from "@playwright/test";
import enUS from "../../../src/locales/en-US.json";
import { loadTestEnv } from "../framework/env";

test("Projects header toggles mixed, all and none with Space", async ({
  page,
}) => {
  const env = loadTestEnv();
  const suffix = Date.now().toString(36);
  const project = await env.api.createProject(
    `choice-${suffix}`,
    `A choice ${suffix}`
  );
  try {
    await page.goto(`${env.baseURL}/projects`);
    const table = page
      .getByRole("table")
      .filter({ hasText: project.name.split("/")[1] });
    const row = table
      .getByRole("row")
      .filter({ hasText: `A choice ${suffix}` });
    const header = table.getByRole("checkbox", {
      name: enUS.common["select-all"],
    });
    await row.getByRole("checkbox").click();
    await expect(header).toHaveAttribute("aria-checked", "mixed");
    await header.press("Space");
    await expect(header).toBeChecked();
    await expect(row.getByRole("checkbox")).toBeChecked();
    await header.press("Space");
    await expect(header).toHaveAttribute("aria-checked", "false");
    await expect(row.getByRole("checkbox")).not.toBeChecked();
  } finally {
    await env.api.deleteProject(project.name);
  }
});

test("password requirements toggle independently and align with wrapped text", async ({
  page,
}) => {
  const labels = enUS.settings.general.workspace["password-restriction"];
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${loadTestEnv().baseURL}/setting/general`);
  const group = page.getByRole("group", { name: labels.self });
  const letter = group.getByRole("checkbox", {
    name: labels["require-letter"],
  });
  const number = group.getByRole("checkbox", {
    name: labels["require-number"],
  });
  await expect(letter).toBeVisible();
  await page.evaluate(() => document.fonts.ready);
  const text = group.getByText(labels["require-letter"], { exact: true });
  const box = await letter.boundingBox();
  const label = await text.boundingBox();
  expect(label!.height).toBeGreaterThan(24);
  expect(label!.x - box!.x - box!.width).toBe(8);
  expect(Math.abs(box!.y + box!.height / 2 - label!.y - 10)).toBeLessThan(1);
  const initiallyChecked = await letter.isChecked();
  const otherChecked = await number.isChecked();
  await text.click();
  await expect(letter).toBeChecked({ checked: !initiallyChecked });
  await expect(number).toBeChecked({ checked: otherChecked });
  await letter.press("Space");
  await expect(letter).toBeChecked({ checked: initiallyChecked });
  const rotation = group.getByRole("checkbox", { name: labels.rotate });
  if (!(await rotation.isChecked())) await rotation.click();
  await group.getByRole("spinbutton").last().fill("14");
  await expect(rotation).toBeChecked();
});

test("landing page radios separate their description from the name", async ({
  page,
}) => {
  const labels = enUS.settings.general.workspace["default-landing-page"];
  await page.goto(`${loadTestEnv().baseURL}/setting/general`);
  const group = page.getByRole("radiogroup", { name: labels.self });
  const workspace = group.getByRole("radio", {
    name: labels.workspace.self,
    exact: true,
  });
  await expect(workspace).toHaveAccessibleDescription(
    labels.workspace.description
  );
  await group.getByText(labels.workspace.description).click();
  await expect(workspace).toBeChecked();
  await workspace.press("ArrowDown");
  const editor = group.getByRole("radio", {
    name: labels["sql-editor"].self,
    exact: true,
  });
  await expect(editor).toBeChecked();
  await expect(editor).toBeFocused();
  await editor.press("Space");
  await expect(editor).toBeChecked();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Shift+Tab");
  await expect(editor).toBeFocused();
});

test("MCP policy cards keep visible radios, focus and selection when stacked", async ({
  page,
}) => {
  const policy = enUS.settings.mcp.policy;
  await page.setViewportSize({ width: 1440, height: 960 });
  await page.goto(`${loadTestEnv().baseURL}/integration/mcp`);
  await page.getByRole("button", { name: "Edit policy" }).click();
  const group = page.getByRole("radiogroup", { name: policy.title });
  const read = group.getByRole("radio", {
    name: policy.mode["read-only"].title,
    exact: true,
  });
  const write = group.getByRole("radio", {
    name: policy.mode["read-write"].title,
    exact: true,
  });
  await expect(read).toHaveCSS("width", "16px");
  await expect(read).toHaveAccessibleDescription(
    policy.mode["read-only"].caption
  );
  const cards = group.locator("label");
  await expect(cards).toHaveCount(3);
  await expect(cards.nth(1)).toHaveCSS("padding", "12px");
  await expect(cards.nth(1)).toHaveCSS("border-width", "1px");
  await expect(cards.nth(1)).toHaveCSS("box-shadow", "none");
  await group.getByText(policy.mode["read-only"].caption).click();
  await expect(read).toBeChecked();
  const before = await cards.evaluateAll((nodes) =>
    nodes.map((node) => node.getBoundingClientRect().top)
  );
  expect(new Set(before).size).toBe(1);
  await read.press("ArrowRight");
  await expect(write).toBeChecked();
  await expect(write).toBeFocused();
  await expect(cards.nth(2)).toHaveCSS("outline-style", "solid");
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(write).toBeChecked();
  await expect(write).toBeFocused();
  const positions = await cards.evaluateAll((nodes) =>
    nodes.map((node) => node.getBoundingClientRect().toJSON())
  );
  for (const [i, position] of positions.entries()) {
    expect(position.right).toBeLessThanOrEqual(390);
    if (i) expect(position.top - positions[i - 1].bottom).toBe(8);
  }
});
