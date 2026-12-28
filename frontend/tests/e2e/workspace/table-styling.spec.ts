import { expect, type Locator, test } from "@playwright/test";
import { loadTestEnv } from "../framework/env";

async function background(row: Locator) {
  return row.evaluate(async (element) => {
    await Promise.all(element.getAnimations().map((animation) => animation.finished));
    return getComputedStyle(element).backgroundColor;
  });
}

test("Projects: odd and even rows share the same resting and hover fills", async ({
  page,
}) => {
  const env = loadTestEnv();
  const suffix = Date.now().toString(36);
  const projects: string[] = [];
  try {
    for (const name of ["Billing", "Catalog"]) {
      const project = await env.api.createProject(
        `${name.toLowerCase()}-${suffix}`,
        `${name} ${suffix}`
      );
      projects.push(project.name);
    }
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(`${env.baseURL}/projects?q=${suffix}`);
    const rows = page.locator("#bb-layout-main tbody tr");
    await expect(rows).toHaveCount(2);
    const odd = rows.first();
    const even = rows.last();
    const idle = await background(odd);
    await expect(even).toHaveCSS("background-color", idle);
    await odd.hover();
    const hover = await background(odd);
    expect(hover).not.toBe(idle);
    await even.hover();
    await expect(even).toHaveCSS("background-color", hover);
    await expect(odd).toHaveCSS("background-color", idle);
  } finally {
    for (const project of projects) await env.api.deleteProject(project);
  }
});
