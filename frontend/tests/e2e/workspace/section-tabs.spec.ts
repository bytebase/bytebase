import { expect, test } from "@playwright/test";
import { loadTestEnv } from "../framework/env";

test("MCP keeps the current tool visible and returns focus after More", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 960 });
  await page.goto(`${loadTestEnv().baseURL}/integration/mcp`);
  const list = page.getByRole("tablist");
  const other = list.getByRole("tab", { name: "Other", exact: true });
  const more = page.getByRole("button", { name: /^More \(\d+\)$/ });
  await other.click();
  const labels = await list.getByRole("tab").allTextContents();
  await expect(more).toBeHidden();

  await page.setViewportSize({ width: 390, height: 960 });
  await expect(more).toBeVisible();
  await expect(other).toBeInViewport({ ratio: 1 });
  await expect(other).toHaveAttribute("aria-selected", "true");
  await more.press("ArrowDown");
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  const visible = await list.getByRole("tab").allTextContents();
  const hidden = labels.filter((name) => !visible.includes(name));
  await expect(menu.getByRole("menuitem")).toHaveText(hidden);
  await expect(more).toHaveAccessibleName(`More (${hidden.length})`);
  await page.keyboard.press("Escape");
  await expect(more).toBeFocused();

  await more.press("ArrowDown");
  await expect(menu).toBeVisible();
  await page.keyboard.press("End");
  await page.keyboard.press("Enter");
  const chosen = list.getByRole("tab", { name: hidden.at(-1)!, exact: true });
  await expect(chosen).toBeFocused();
  await expect(chosen).toHaveAttribute("aria-selected", "true");
  await expect(chosen).toBeInViewport({ ratio: 1 });
  await page.setViewportSize({ width: 1440, height: 960 });
  await expect(more).toBeHidden();
  await expect(list.getByRole("tab")).toHaveText(labels);
  await expect(chosen).toHaveAttribute("aria-selected", "true");
});
