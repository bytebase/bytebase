import { expect, type Locator } from "@playwright/test";

export async function expectFullWidthResponse(answer: Locator) {
  await expect.poll(() => answer.evaluate((node) =>
    Math.abs(node.getBoundingClientRect().width - node.parentElement!.getBoundingClientRect().width)
  )).toBeLessThanOrEqual(1);
}

export async function expectAgentActionGroupHierarchy(scope: Locator) {
  await scope.page().mouse.move(0, 0);
  await expect.poll(() => scope.evaluate((node) => {
    return Array.from(node.querySelectorAll("button, a"))
      .filter((control) => {
        const bounds = control.getBoundingClientRect();
        return bounds.width > 0 && bounds.height > 0;
      })
      .filter((control) => {
        const color = getComputedStyle(control).backgroundColor;
        return !control.classList.contains("bg-background") && color !== "transparent" && color !== "rgba(0, 0, 0, 0)";
      }).length;
  }), { message: "An Agent command row has at most one filled action" }).toBeLessThanOrEqual(1);
}

export async function expectAgentResponseActionSize(
  control: Locator,
  size: "sm" | "md" = "sm"
) {
  await expect(control).toHaveCSS("font-size", size === "sm" ? "12px" : "13px");
  await expect(control).toHaveCSS("line-height", size === "sm" ? "16px" : "20px");
  await expect(control).toHaveCSS("min-height", size === "sm" ? "28px" : "32px");
  await expect(control).toHaveCSS("padding-left", size === "sm" ? "8px" : "12px");
  await expect(control).toHaveCSS("padding-right", size === "sm" ? "8px" : "12px");
  await expect(control).toHaveCSS("column-gap", "6px");
  for (const icon of await control.locator(":scope > svg").all()) {
    await expect(icon).toHaveCSS("width", size === "sm" ? "14px" : "16px");
    await expect(icon).toHaveCSS("height", size === "sm" ? "14px" : "16px");
    const offset = await icon.evaluate((node) => {
      const icon = node.getBoundingClientRect();
      const button = node.parentElement!.getBoundingClientRect();
      return Math.abs((icon.top + icon.bottom - button.top - button.bottom) / 2);
    });
    expect(offset, "Response action icons must remain vertically centered").toBeLessThanOrEqual(1);
  }
}

export async function expectAgentResponseActionAlignment(control: Locator) {
  await expect(control).toBeVisible();
  const geometry = await control.evaluate((node) => {
    const response = node.closest("[data-agent-answer]");
    const row = node.closest(
      "[data-agent-action-group], [data-slot='alert-actions']"
    );
    if (!response || !row) return undefined;
    const owner = row.closest("[data-slot='alert-footer']")?.parentElement ?? response;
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
  await expectAgentResponseActionSize(control);
  await expect
    .poll(async () => control.evaluate((node, tone) => {
      const sample = document.createElement("span");
      sample.className = tone === "primary"
        ? "bg-accent/10 text-accent"
        : tone === "secondary-outline" ? "bg-background text-control" : "bg-transparent text-control";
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
    .toEqual({ tinted: tone !== "secondary", background: true, foreground: true });
  for (const side of ["left", "right", "top", "bottom"])
    await expect(control).toHaveCSS(`border-${side}-width`, tone === "primary" ? "0px" : "1px");
  await expect(control).toHaveCSS("box-shadow", "none");
}

export async function expectCompactAgentResponseAction(control: Locator) {
  await expectAgentResponseActionSize(control, "sm");
}

export async function expectTrailingAgentViewIcon(control: Locator) {
  const icon = control.locator("svg.lucide-eye");
  await expect(icon).toHaveCount(1);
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
  expect(geometry.width).toBe(14);
  expect(geometry.height).toBe(14);
  expect(geometry.left).toBeGreaterThanOrEqual(geometry.textRight - 1);
}
