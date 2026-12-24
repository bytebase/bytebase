import { expect, test } from "@playwright/test";
import enUS from "../../../src/locales/en-US.json";
import esES from "../../../src/locales/es-ES.json";
import viVN from "../../../src/locales/vi-VN.json";
import { loadTestEnv } from "../framework/env";
import { SqlEditorPage } from "../sql-editor/sql-editor.page";

const labels = enUS["sql-editor"];
const settings = enUS.settings.general.workspace;

for (const [language, locale] of [
  ["es-ES", esES],
  ["vi-VN", viVN],
] as const) {
  test(`long ${language} labels wrap without shrinking mobile switches`, async ({
    page,
  }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.addInitScript(
      (lang) => localStorage.setItem("bb.language", lang),
      language
    );
    await page.goto(`${loadTestEnv().baseURL}/setting/general`);
    const name =
      locale.settings.general.workspace["allow-admin-data-source"].self;
    const toggle = page.getByRole("switch", { name, exact: true });
    await expect(toggle).toBeVisible();
    await page.evaluate(() => document.fonts.ready);
    await toggle.scrollIntoViewIfNeeded();
    await expect(toggle).toBeInViewport({ ratio: 1 });
    await expect(toggle).toHaveCSS("width", "36px");
    const row = page
      .locator('[data-slot="switch-field"]')
      .filter({ has: toggle });
    const title = row.getByText(name, { exact: true });
    const box = await title.boundingBox();
    const track = await toggle.boundingBox();
    expect(box!.height).toBeGreaterThan(24);
    expect(track!.x - box!.x - box!.width).toBeGreaterThanOrEqual(16);
    expect(Math.abs(track!.y + track!.height / 2 - box!.y - 12)).toBeLessThan(
      1
    );
  });
}

test("domain restriction uses one named switch and respects disabled state", async ({
  page,
}) => {
  const env = loadTestEnv();
  await page.goto(`${env.baseURL}/setting/general`);
  const domain = settings["domain-restriction"];
  const label = domain["members-restriction"];
  const toggle = page.getByRole("switch", { name: label.self, exact: true });
  await expect(toggle).toHaveAccessibleDescription(label.description);
  await expect(toggle).toBeDisabled();
  await expect(toggle).not.toBeChecked();
  const input = page.getByPlaceholder(domain["domain-input-placeholder"]);
  await input.fill("example.com");
  await input.press("Enter");
  await expect(toggle).toBeEnabled();
  await page.getByText(label.description, { exact: true }).click();
  await expect(toggle).toBeChecked();
  await toggle.press("Space");
  await expect(toggle).not.toBeChecked();
});

for (const width of [390, 1440]) {
  test.describe(`Shared controls at ${width}px`, () => {
    test.use({ viewport: { width, height: 844 }, hasTouch: true });

    test("standalone switches lead their labels and align help with the label", async ({
      page,
    }) => {
      await page.goto(`${loadTestEnv().baseURL}/setting/general`);
      const toggle = page.getByRole("switch", {
        name: settings.watermark.enable,
      });
      await expect(toggle).toHaveAccessibleDescription(
        settings.watermark.description
      );
      const box = await toggle.boundingBox();
      const title = await page
        .getByText(settings.watermark.enable, { exact: true })
        .boundingBox();
      const help = await page
        .getByText(settings.watermark.description, { exact: true })
        .boundingBox();
      expect(title!.x - box!.x - box!.width).toBe(8);
      expect(help!.x).toBe(title!.x);
    });

    test("named setting switches keep their size through keyboard and label activation", async ({
      page,
    }) => {
      const env = loadTestEnv();
      await page.goto(`${env.baseURL}/setting/general`);
      const name = settings["data-copy"];
      const copy = page.getByRole("switch", { name, exact: true });
      const download = page.getByRole("switch", {
        name: settings["allow-download"].self,
      });
      await expect(copy).toBeEnabled();
      await expect(download).toHaveAccessibleDescription(
        settings["allow-download"].description
      );
      const list = page
        .locator('[data-slot="switch-list"]')
        .filter({ has: copy });
      const rows = list.locator('[data-slot="switch-field"]');
      await expect(rows).toHaveCount(3);
      await expect(rows.first()).toHaveCSS("padding-top", "16px");
      await expect(rows.first()).toHaveCSS("padding-bottom", "16px");
      await expect(list.locator(":scope > *").first()).toHaveCSS(
        "border-bottom-width",
        "1px"
      );
      const positions = await list
        .getByRole("switch")
        .evaluateAll((nodes) =>
          nodes.map((node) => node.getBoundingClientRect().right)
        );
      expect(new Set(positions).size).toBe(1);
      await download.focus();
      await page.keyboard.press("Tab");
      await expect(copy).toBeFocused();
      const initial = await copy.isChecked();
      const thumb = copy.locator("span").first();
      const start = (await thumb.boundingBox())!.x;
      await expect(copy).toHaveCSS("width", "36px");
      await page.keyboard.press("Space");
      await expect(copy).toBeChecked({ checked: !initial });
      await expect
        .poll(async () => Math.abs((await thumb.boundingBox())!.x - start))
        .toBe(16);
      await expect(copy).toHaveCSS("width", "36px");
      await page.getByText(name, { exact: true }).tap();
      await expect(copy).toBeChecked({ checked: initial });
      await expect(copy).toHaveCSS("height", "20px");
    });

    test("result modes retain keyboard focus and geometry after switching", async ({
      page,
    }) => {
      const env = loadTestEnv();
      const editor = new SqlEditorPage(page, env.baseURL);
      await editor.gotoWithDb(
        env.project.split("/").pop()!,
        env.instanceId,
        env.databaseId
      );
      await editor.runPreparedQuery("SELECT 1 AS result_mode_test;");
      const group = page.getByRole("radiogroup", {
        name: labels["result-view-mode"],
      });
      const table = group.getByRole("radio", { name: labels["table-view"] });
      const vertical = group.getByRole("radio", {
        name: labels["vertical-display"],
      });
      await expect(table).toBeChecked();
      await expect(table.locator("..")).toHaveClass(/\bbg-selected\b/);
      const size = () =>
        group.evaluate((node) => [node.clientWidth, node.offsetHeight]);
      const before = await size();
      await table.focus();
      await page.keyboard.press("ArrowRight");
      await expect(vertical).toBeFocused();
      await expect(vertical).toBeChecked();
      await expect(page.getByTestId("row-data-block").first()).toBeVisible();
      const segment = group
        .locator("label")
        .filter({ hasText: labels["vertical-display"] });
      await expect(segment).toHaveCSS("outline-style", "solid");
      await expect(segment).toHaveCSS("outline-width", "2px");
      await expect(segment).toHaveClass(/\bbg-selected\b/);
      expect(await size()).toEqual(before);
      await page.keyboard.press("ArrowLeft");
      await expect(table).toBeChecked();
      await expect(table).toBeFocused();

      await segment.tap();
      await expect(vertical).toBeChecked();
      await expect(segment).toHaveCSS("outline-style", "none");
      expect(await size()).toEqual(before);
    });
  });
}
