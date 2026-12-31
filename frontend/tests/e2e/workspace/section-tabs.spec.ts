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
  await expect(menu.getByRole("menuitem").first()).toBeFocused();
  await page.keyboard.press("End");
  await expect(menu.getByRole("menuitem").last()).toBeFocused();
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

test("MCP reflow preserves keyboard position without activating a different tool", async ({ page }) => {
  const desktop = { width: 1440, height: 960 };
  const mobile = { width: 390, height: 960 };
  await page.setViewportSize(desktop);
  await page.goto(`${loadTestEnv().baseURL}/integration/mcp`);
  const list = page.getByRole("tablist");
  const selected = list.getByRole("tab", { name: "Claude Code", exact: true });
  const other = list.getByRole("tab", { name: "Other", exact: true });
  const more = page.getByRole("button", { name: /^More \(\d+\)$/ });
  await selected.press("End");
  await expect(other).toBeFocused();
  await page.setViewportSize(mobile);
  await expect(more).toBeVisible();
  await expect(other).toBeFocused();
  await expect(other).toBeInViewport({ ratio: 1 });
  await expect(selected).toHaveAttribute("aria-selected", "true");

  await page.setViewportSize({ width: 240, height: 960 });
  await expect(more).toBeFocused();
  await page.setViewportSize(desktop);
  await expect(selected).toBeFocused();
  await page.setViewportSize(mobile);
  await more.press("ArrowDown");
  const item = page.getByRole("menuitem").first();
  await expect(item).toBeFocused();
  const label = await item.innerText();
  await page.setViewportSize(desktop);
  await expect(list.getByRole("tab", { name: label, exact: true })).toBeFocused();
  await expect(selected).toHaveAttribute("aria-selected", "true");
});

test("MCP accepts End immediately when opening More", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 960 });
  await page.goto(`${loadTestEnv().baseURL}/integration/mcp`);
  const more = page.getByRole("button", { name: /^More \(\d+\)$/ });
  await more.press("ArrowDown");
  await page.keyboard.press("End");
  await page.keyboard.press("Enter");
  const other = page.getByRole("tab", { name: "Other", exact: true });
  await expect(other).toBeFocused();
  await expect(other).toHaveAttribute("aria-selected", "true");
});
