import { expect, type Locator } from "@playwright/test";

export async function expectAgentResponseActionAlignment(control: Locator) {
  await expect(control).toBeVisible();
  const geometry = await control.evaluate((node) => {
    const response = node.closest("[data-agent-answer]");
    const row = node.closest(
      "[data-agent-action-group], [data-slot='alert-actions']"
    );
    if (!response || !row) return undefined;
    const owner = row.closest("[role='alert']") ?? response;
    const bounds = owner.getBoundingClientRect();
    const style = getComputedStyle(owner);
    const actions = row.getBoundingClientRect();
    return {
      contentLeft:
        bounds.left +
        Number.parseFloat(style.borderLeftWidth) +
        Number.parseFloat(style.paddingLeft),
      contentRight:
        bounds.right -
        Number.parseFloat(style.borderRightWidth) -
        Number.parseFloat(style.paddingRight),
      left: actions.left,
      right: actions.right,
      controls: Array.from(row.querySelectorAll("button, a"), (action) => {
        const rect = action.getBoundingClientRect();
        return {
          left: rect.left,
          right: rect.right,
          center: Math.round((rect.top + rect.bottom) / 2),
          width: rect.width,
          height: rect.height,
          overflow: action.scrollWidth - action.clientWidth,
        };
      }).filter((action) => action.width > 0 && action.height > 0),
    };
  });
  expect(geometry, "Agent actions must align with their response or alert owner").toBeDefined();
  if (!geometry) return;
  expect(Math.abs(geometry.left - geometry.contentLeft)).toBeLessThanOrEqual(1);
  expect(geometry.right).toBeLessThanOrEqual(geometry.contentRight + 1);
  const rows = new Map<number, number>();
  for (const action of geometry.controls) {
    expect(action.left).toBeGreaterThanOrEqual(geometry.contentLeft - 1);
    expect(action.right).toBeLessThanOrEqual(geometry.contentRight + 1);
    expect(action.overflow).toBeLessThanOrEqual(1);
    rows.set(action.center, Math.min(rows.get(action.center) ?? Infinity, action.left));
  }
  for (const left of rows.values()) {
    expect(Math.abs(left - geometry.contentLeft)).toBeLessThanOrEqual(1);
  }
}

export async function expectAgentActionAppearance(
  control: Locator,
  tone: "primary" | "secondary" | "secondary-outline"
) {
  await expect(control).toBeVisible();
  await control.scrollIntoViewIfNeeded();
  await control.page().mouse.move(0, 0);
  await expectAgentResponseActionAlignment(control);
  await expect
    .poll(async () => control.evaluate((node, tone) => {
      const sample = document.createElement("span");
      sample.className = tone === "primary"
        ? "bg-accent/10 text-accent"
        : tone === "secondary-outline"
          ? "bg-transparent text-control"
          : "bg-control-bg text-control";
      node.appendChild(sample);
      const expected = getComputedStyle(sample);
      const actual = getComputedStyle(node);
      const appearance = {
        tinted: expected.backgroundColor !== "rgba(0, 0, 0, 0)",
        background: actual.backgroundColor === expected.backgroundColor,
        foreground: actual.color === expected.color,
      };
      sample.remove();
      return appearance;
    }, tone))
    .toEqual({ tinted: tone !== "secondary-outline", background: true, foreground: true });
  for (const side of ["left", "right", "top", "bottom"])
    await expect(control).toHaveCSS(`border-${side}-width`, tone === "secondary-outline" ? "1px" : "0px");
  await expect(control).toHaveCSS("box-shadow", "none");
}

export async function expectCompactAgentResponseAction(control: Locator) {
  await expect(control).toHaveCSS("font-size", "12px");
  await expect(control).toHaveCSS("line-height", "16px");
  await expect(control).toHaveCSS("min-height", "28px");
  await expect(control).toHaveCSS("padding-left", "8px");
  await expect(control).toHaveCSS("padding-right", "8px");
  await expect(control).toHaveCSS("column-gap", "6px");
  for (const icon of await control.locator(":scope > svg").all()) {
    await expect(icon).toHaveCSS("width", "16px");
    await expect(icon).toHaveCSS("height", "16px");
  }
}

export async function expectTrailingAgentViewIcon(control: Locator) {
  const icon = control.locator("svg.lucide-eye");
  await expect(icon).toHaveCount(1);
  await expect(icon).toHaveCSS("width", "16px");
  await expect(icon).toHaveCSS("height", "16px");
  const geometry = await icon.evaluate((icon) => {
    const control = icon.parentElement!;
    const text = document.createRange();
    text.setStart(control, 0);
    text.setEndBefore(icon);
    const textBounds = text.getBoundingClientRect();
    const bounds = icon.getBoundingClientRect();
    return {
      finalElement: control.lastElementChild === icon,
      finalNode: control.lastChild === icon,
      width: bounds.width,
      height: bounds.height,
      left: bounds.left,
      textRight: textBounds.right,
    };
  });
  expect(geometry.finalElement).toBe(true);
  expect(geometry.finalNode).toBe(true);
  expect(geometry.width).toBe(16);
  expect(geometry.height).toBe(16);
  expect(geometry.left).toBeGreaterThanOrEqual(geometry.textRight - 1);
}
