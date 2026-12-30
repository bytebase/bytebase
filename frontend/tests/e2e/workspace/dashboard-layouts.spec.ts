import { expect, type Locator, test } from "@playwright/test";
import { loadTestEnv } from "../framework/env";
import { seedDraftPlan } from "../plan-detail/plan-helpers";

async function edges(locator: Locator) {
  await expect(locator).toBeVisible();
  return locator.evaluate((el) => {
    const rect = el.getBoundingClientRect();
    const style = getComputedStyle(el);
    const left = rect.left + parseFloat(style.paddingLeft);
    const right = rect.right - parseFloat(style.paddingRight);
    return { left, right, width: right - left };
  });
}

test("Workspace Home fills the pane at both sidebar and inset breakpoints", async ({
  page,
}) => {
  const env = loadTestEnv();
  await page.goto(env.baseURL + "/landing");
  const main = page.locator("#bb-layout-main");
  const workspace = main.locator('[data-slot="workspace-page-layout"]');
  for (const width of [320, 390, 767, 768, 1023, 1024, 1440, 1920]) {
    await page.setViewportSize({ width, height: 844 });
    const sidebar = width >= 768 ? 208 : 0;
    const inset = width >= 1024 ? 24 : 16;
    await expect
      .poll(async () => {
        const frame = await edges(workspace);
        const pane = await edges(main);
        return [frame.width, frame.left + frame.right, pane.left];
      })
      .toEqual([width - sidebar - 2 * inset, width + sidebar, sidebar]);
  }
});

test("environment role removal identifies its target and works by keyboard", async ({
  page,
}) => {
  const env = loadTestEnv();
  await page.goto(env.baseURL + "/environments");
  const main = page.locator("#bb-layout-main");
  await main.getByRole("button", { name: "Add", exact: true }).click();
  const role = page.getByRole("menuitem").first();
  const name = await role.innerText();
  await role.click();
  const remove = main.getByRole("button", {
    name: `Remove ${name}`,
    exact: true,
  });
  await remove.hover();
  await expect(page.getByRole("tooltip")).toHaveText(`Remove ${name}`);
  await remove.press("Enter");
  await expect(remove).toHaveCount(0);
});

for (const scope of ["workspace", "project"]) {
  test(`${scope} database creation stays at the end of the toolbar when filters wrap`, async ({
    page,
  }) => {
    const env = loadTestEnv();
    const prefix = scope === "project" ? `/${env.project}` : "";
    await page.goto(`${env.baseURL}${prefix}/databases`);
    const toolbar = page.locator(`[data-slot="${scope}-page-toolbar"]`);
    const create = toolbar.getByRole("button", { name: /^Create/ });
    const search = toolbar.getByRole("textbox");
    await expect(create).toBeVisible();
    for (const width of [1440, 390, 320]) {
      await page.setViewportSize({ width, height: 900 });
      await expect
        .poll(async () => {
          const frame = await edges(toolbar);
          const button = (await create.boundingBox())!;
          const input = (await search.boundingBox())!;
          return {
            aligned: Math.abs(button.x + button.width - frame.right) < 1,
            stacked: button.y >= input.y + input.height,
          };
        })
        .toEqual({ aligned: true, stacked: width < 640 });
    }
  });
}

test("both Issues lists and their pagers reclaim the full sidebar width", async ({
  page,
}) => {
  const env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  const title = `Layout pager ${Date.now()}`;
  const sheet = await env.api.createSheet(env.project, "SELECT 1;");
  const plan = await env.api.createPlan(env.project, title, [
    { id: "pager", targets: [env.database], sheet },
  ]);
  await env.api.createIssue(env.project, title, plan.name);
  const main = page.locator("#bb-layout-main");
  await page.setViewportSize({ width: 1440, height: 900 });
  for (const route of ["/issues", `/${env.project}/issues`]) {
    await page.goto(`${env.baseURL}${route}?q=${encodeURIComponent(title)}`);
    await page.getByRole("tab", { name: "All", exact: true }).click();
    await expect(main.getByTestId("issue-list-item").first()).toBeVisible();
    const layout = main.locator('[data-slot$="-page-layout"]');
    const pager = main.locator('[data-slot$="-page-footer"]');
    await expect.poll(async () => (await edges(layout)).width).toBe(1184);
    await page.getByRole("button", { name: "Hide sidebar" }).click();
    await expect.poll(async () => (await edges(layout)).width).toBe(1392);
    expect(await edges(pager)).toEqual(await edges(layout));
    await page.getByRole("button", { name: "Show sidebar" }).click();
    await expect.poll(async () => (await edges(layout)).width).toBe(1184);
    expect(await edges(pager)).toEqual(await edges(layout));
  }
});

test("plan metadata and phase rail follow the sticky title on wide and narrow screens", async ({
  page,
}) => {
  const env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  const plan = await seedDraftPlan(env.api, env.project, env.database, {
    prefix: "Dashboard layout",
    sql: "CREATE TABLE layout_example (id integer PRIMARY KEY);",
  });
  await page.goto(env.baseURL + "/" + plan.planName);
  const title = page.locator("[data-plan-sticky-header] > div").first();
  const metadata = page.locator("[data-plan-sticky-header] + div");
  const phase = page.locator("#plan-phase-changes");
  for (const width of [1920, 390]) {
    await page.setViewportSize({ width, height: 844 });
    await expect
      .poll(async () => (await edges(title)).width)
      .toBe(width === 390 ? 358 : 1920 - 208 - 2 * 24);
    const expected = await edges(title);
    expect(await edges(metadata)).toEqual(expected);
    expect(await edges(phase)).toEqual(expected);
    await expect
      .poll(async () =>
        phase.evaluate((el) => parseFloat(getComputedStyle(el).scrollMarginTop))
      )
      .toEqual(
        await page
          .locator("[data-plan-sticky-header]")
          .evaluate((el) => el.offsetHeight)
      );
  }
});

test("a failed instance sort clears bulk actions for rows no longer shown", async ({
  page,
}) => {
  const env = loadTestEnv();
  await page.goto(`${env.baseURL}/${env.project}/instances`);
  const area = page.locator('[data-slot="project-page-content"]');
  await area.locator("tbody").getByRole("checkbox").first().click();
  const selected = page.getByText("1 selected", { exact: true });
  await expect(selected).toBeVisible();
  await page.route("**/bytebase.v1.InstanceService/ListInstances*", (route) =>
    route.fulfill({
      status: 503,
      json: { code: "unavailable", message: "Unavailable" },
    })
  );
  await area.getByRole("columnheader", { name: "Name" }).click();
  await expect(page.getByRole("alert").getByRole("button", { name: "Retry" })).toBeVisible();
  await expect(area).toHaveCount(0);
  await expect(selected).toHaveCount(0);
});

test("an invalid external URL shows a single actionable error until the draft is restored", async ({
  page,
}) => {
  await page.goto(loadTestEnv().baseURL + "/setting/general");
  const main = page.locator("#bb-layout-main");
  const field = main.locator("#external-url").getByRole("textbox");
  const original = await field.inputValue();
  await field.fill("console.example.com");
  const update = main.getByRole("button", { name: "Update", exact: true });
  await update.click();
  const alert = main.getByRole("alert").filter({ hasText: "Failed to update" });
  await expect(alert).toContainText("must start with http:// or https://");
  await expect(alert).not.toContainText("console.example.com");
  await expect(page.getByRole("alertdialog")).toHaveCount(0);
  await field.fill(original);
  await expect(update).toHaveCount(0);
  await expect(alert).toHaveCount(0);
});

for (const width of [390, 1440]) {
  test.describe(`Dashboard layouts at ${width}px`, () => {
    test.use({ viewport: { width, height: 844 } });

    test("Project Home keeps both sections visible and stacks only on narrow panes", async ({
      page,
    }) => {
      const env = loadTestEnv();
      await page.goto(env.baseURL + "/" + env.project);
      const issues = page.locator(
        'section[aria-labelledby="project-home-active-issues"]'
      );
      const databases = page.locator(
        'section[aria-labelledby="project-home-databases"]'
      );
      await expect(issues).toBeVisible();
      await expect(databases).toBeVisible();
      const first = (await issues.boundingBox())!;
      const second = (await databases.boundingBox())!;
      if (width === 390) {
        expect(second.x).toEqual(first.x);
        expect(second.y).toBeGreaterThan(first.y + first.height);
      } else {
        expect(second.y).toEqual(first.y);
        expect(second.x).toBeGreaterThan(first.x + first.width);
        expect(second.x + second.width).toBeCloseTo(width - 24, 1);
      }
    });

    test("instance recovery aligns with the toolbar and empty results stay centered in the viewport", async ({
      page,
    }) => {
      let failed = true;
      await page.route(
        "**/bytebase.v1.InstanceService/ListInstances*",
        (route) =>
          failed
            ? route.fulfill({
                status: 503,
                json: { code: "unavailable", message: "Unavailable" },
              })
            : route
                  .request()
                  .headers()
                  ["content-type"]?.includes("application/proto")
              ? route.fulfill({
                  contentType: "application/proto",
                  body: Buffer.alloc(0),
                })
              : route.fulfill({ json: {} })
      );
      await page.goto(loadTestEnv().baseURL + "/instances");
      const area = page.locator('[data-slot="workspace-page-content"]');
      const alert = page.locator("#bb-layout-main").getByRole("alert");
      const retry = alert.getByRole("button", { name: "Retry" });
      await expect(retry).toBeInViewport({ ratio: 1 });
      const toolbar = await page.locator('[data-slot="workspace-page-toolbar"]').boundingBox();
      expect(await alert.boundingBox()).toMatchObject({ x: toolbar!.x, width: toolbar!.width });
      await expect(area).toHaveCount(0);
      await expect(page.locator('[data-slot="workspace-page-footer"]')).toHaveCount(0);
      failed = false;
      await retry.click();
      await expect(area.getByText("No instances found.", { exact: true })).toBeVisible();
      await area.evaluate((element) => {
        element.scrollLeft = element.scrollWidth;
      });
      const empty = await edges(area.getByText("No instances found.", { exact: true }));
      const frame = await edges(area);
      expect(
        Math.abs(empty.left + empty.right - frame.left - frame.right)
      ).toBeLessThan(2);
      const footer = page.locator('[data-slot="workspace-page-footer"]');
      const box = await area.boundingBox();
      expect(
        (await footer.boundingBox())!.y - box!.y - box!.height
      ).toBeCloseTo(16, 0);
    });

    test("Add instance keeps the engine grid readable and aligns fields with actions", async ({
      page,
    }) => {
      await page.goto(loadTestEnv().baseURL + "/instances/new");
      await page.getByRole("button", { name: /^Engine:/ }).click();
      const engines = page.getByRole("radiogroup", { name: "Engine" });
      const body = page.locator("#bb-layout-main .overflow-auto > div").filter({
        has: engines,
      });
      const actions = page.locator('[data-slot="instance-card-footer"]');
      await actions.scrollIntoViewIfNeeded();
      await expect(actions).toBeInViewport({ ratio: 1 });
      const longLabel = engines.getByText("OceanBase (MySQL)", { exact: true });
      await expect(longLabel).toBeVisible();
      await page.evaluate(() => document.fonts.ready);
      const firstRow = () =>
        engines.getByRole("radio").evaluateAll((radios) => {
          const top = radios[0].getBoundingClientRect().top;
          return radios.filter((radio) => radio.getBoundingClientRect().top === top)
            .length;
        });
      const columns = width === 390 ? 1 : 3;
      expect(await firstRow()).toBe(columns);
      expect(
        await longLabel.evaluate((el) => {
          const range = document.createRange();
          range.selectNodeContents(el);
          return range.getClientRects().length;
        })
      ).toBe(1);
      const form = await edges(body);
      expect(form.width).toBe(width === 390 ? 358 : 976);
      if (width === 390) expect(form.left).toBe(16);
      for (const engine of ["BigQuery", "DynamoDB", "Hive", "Spanner"]) {
        await engines.getByText(engine, { exact: true }).click();
        await page.getByRole("button", { name: `Engine: ${engine}` }).click();
        await expect(engines).toBeVisible();
        expect(await firstRow()).toBe(columns);
      }
    });

    test("Snowflake setup SQL scrolls independently while Copy stays in place", async ({
      page,
    }) => {
      await page.goto(loadTestEnv().baseURL + "/instances/new");
      await page.getByRole("button", { name: /^Engine:/ }).click();
      await page
        .getByRole("radiogroup", { name: "Engine" })
        .getByText("Snowflake", { exact: true })
        .click();
      if (width < 960) {
        await page.getByRole("button", { name: "Setup guide" }).click();
      }
      const guideContainer =
        width < 960
          ? page.getByTestId("instance-inline-guide")
          : page.getByRole("complementary", { name: "Before you connect" });
      const preview = guideContainer
        .locator("pre")
        .filter({ hasText: "ACCOUNTADMIN" });
      const copy = guideContainer.getByRole("button", {
        name: "Copy SQL",
        exact: true,
      });
      await expect(preview).toBeVisible();
      await copy.scrollIntoViewIfNeeded();
      const top = (await copy.boundingBox())!.y;
      const box = (await preview.boundingBox())!;
      expect(await preview.evaluate((el) => el.clientHeight)).toBeLessThanOrEqual(
        384
      );
      await preview.focus();
      await expect(preview).toBeFocused();
      await preview.press("PageDown");
      await expect
        .poll(() => preview.evaluate((el) => el.scrollTop))
        .toBeGreaterThan(0);
      await expect(copy).toBeInViewport();
      await expect
        .poll(async () =>
          (await copy.boundingBox())!.y - (await preview.boundingBox())!.y
        )
        .toBeCloseTo(top - box.y, 0);
    });

    test("a save failure leaves the draft, scroll position and actions accessible", async ({
      page,
    }) => {
      await page.route(
        "**/bytebase.v1.SettingService/UpdateSetting*",
        (route) =>
          route.fulfill({
            status: 503,
            json: { code: "unavailable", message: "Unavailable" },
          })
      );
      await page.goto(loadTestEnv().baseURL + "/setting/general");
      const main = page.locator("#bb-layout-main");
      const field = main.locator("#external-url").getByRole("textbox");
      const update = main.getByRole("button", { name: "Update", exact: true });
      const cancel = main.getByRole("button", { name: "Cancel", exact: true });
      await expect(update).toHaveCount(0);
      await field.fill("https://console.example.com");
      const before = await main.evaluate((el) => el.scrollTop);
      await update.click();
      const alert = main
        .getByRole("alert")
        .filter({ hasText: "Check the saved settings" });
      await expect(alert).toBeInViewport({ ratio: 1 });
      await expect(field).toHaveValue("https://console.example.com");
      expect(await main.evaluate((el) => el.scrollTop)).toBe(before);
      await expect(page.getByRole("alertdialog")).toHaveCount(0);
      const error = (await alert.boundingBox())!;
      expect(error.y + error.height).toBeLessThanOrEqual(
        (await update.boundingBox())!.y
      );
      await expect(update).toBeEnabled();
      await page.setViewportSize({ width, height: 320 });
      await expect(update).toBeInViewport({ ratio: 1 });
      await expect(cancel).toBeInViewport({ ratio: 1 });
      await cancel.click();
      await expect(alert).toHaveCount(0);
      await expect(update).toHaveCount(0);
    });
  });
}
