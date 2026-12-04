import { join } from "node:path";
import { expect, type Locator, type Page, type TestInfo } from "@playwright/test";
import { expectAgentResponseActionSize } from "./agent-action-appearance";

async function actionColors(control: Locator) {
  return control.evaluate((node) => {
    const sample = document.createElement("span");
    node.appendChild(sample);
    const color = (token: string) => {
      sample.style.color = `rgb(var(${token}) / 1)`;
      return getComputedStyle(sample).color;
    };
    const rest = color("--color-background");
    const hover = color("--color-control-bg-hover");
    const foreground = color("--color-control");
    const hoverForeground = color("--color-control-hover");
    const border = color("--color-control-border");
    sample.remove();
    const computed = getComputedStyle(node);
    return {
      actual: computed.backgroundColor,
      color: computed.color,
      rest,
      hover,
      foreground,
      hoverForeground,
      border,
      actualBorder: computed.borderColor,
      className: node.className,
    };
  });
}

export async function expectAlertSoftAction(control: Locator, hover = false) {
  await expect(control).toBeVisible();
  expect(await control.evaluate((node) => Boolean(node.closest('[data-slot="alert-actions"]')))).toBe(true);
  await expect.poll(async () => {
    const colors = await actionColors(control);
    return colors.actual === (hover ? colors.hover : colors.rest)
      && colors.color === (hover ? colors.hoverForeground : colors.foreground)
      && colors.actualBorder === colors.border;
  }, { message: JSON.stringify(await actionColors(control)) }).toBe(true);
  const responseCommand = (await control.getAttribute("data-agent-primary-action")) !== null;
  const labelBearing = await control.evaluate((node) => Boolean(node.textContent?.trim()));
  const regularCommand = responseCommand || labelBearing;
  const iconOnly = !labelBearing && (await control.locator(":scope > svg").count()) > 0;
  if (regularCommand) await expectAgentResponseActionSize(control);
  for (const side of ["left", "right"]) {
    await expect(control).toHaveCSS(`padding-${side}`, regularCommand ? "12px" : iconOnly ? "0px" : "8px");
    await expect(control).toHaveCSS(`margin-${side}`, "0px");
  }
  for (const side of ["left", "right", "top", "bottom"])
    await expect(control).toHaveCSS(`border-${side}-width`, "1px");
}

export async function expectUntintedAction(control: Locator) {
  await expect(control).toBeVisible();
  const appearance = await control.evaluate((node) => {
    const classes = node.classList;
    return {
      alertOverride: classes.contains("bg-background") && classes.contains("hover:text-control-hover"),
      defaultAppearance: classes.contains("bg-transparent") || classes.contains("bg-accent") || classes.contains("hover:bg-control-bg"),
    };
  });
  expect(appearance).toEqual({ alertOverride: false, defaultAppearance: true });
}

export async function expectUntintedHeaderAgent(page: Page) {
  const header = page.locator("#app").getByRole("button", { name: "Agent", exact: true, includeHidden: true });
  expect(await header.evaluate((node) => Boolean(node.closest('[data-slot="alert-actions"]')))).toBe(false);
  expect(await header.evaluate((node) => node.classList.contains("bg-transparent"))).toBe(true);
  expect(await header.evaluate((node) => node.classList.contains("bg-background"))).toBe(false);
  await expect(header).toHaveCSS("border-left-width", "1px");
}

export async function captureSoftActionStates(
  page: Page,
  control: Locator,
  surface: Locator,
  name: string,
  testInfo: TestInfo
) {
  const directory = process.env.BYTEBASE_E2E_SCREENSHOT_DIR;
  let initialSize: { width: number; height: number } | undefined;
  const capture = async (state: string) => {
    const bounds = (await control.boundingBox())!;
    const size = { width: bounds.width, height: bounds.height };
    initialSize ??= size;
    expect(size).toEqual(initialSize);
    const file = `neutral-alert-${name}-${state}.png`;
    await surface.screenshot({ animations: "disabled", path: directory ? join(directory, file) : testInfo.outputPath(file) });
  };
  await control.scrollIntoViewIfNeeded();
  await control.evaluate((node) => (node as HTMLElement).blur());
  await page.mouse.move(0, 0);
  await expectAlertSoftAction(control);
  await capture("rest");
  await control.hover();
  await expectAlertSoftAction(control, true);
  await capture("hover");
  await page.mouse.move(0, 0);
  await control.focus();
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Tab");
  await expect(control).toBeFocused();
  await expect.poll(() => control.evaluate((node) => node.matches(":focus-visible"))).toBe(true);
  await expectAlertSoftAction(control);
  await capture("keyboard-focus");
}
