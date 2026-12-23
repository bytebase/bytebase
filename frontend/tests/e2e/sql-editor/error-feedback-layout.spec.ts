import { writeFileSync } from "node:fs";
import { create, toBinary, toJsonString } from "@bufbuild/protobuf";
import { expect, test } from "@playwright/test";
import { QueryResponseSchema } from "../../../src/types/proto-es/v1/sql_service_pb";
import { loadTestEnv } from "../framework/env";

for (const width of [390, 1440]) {
  test(`SQL Editor query errors retain one shared error frame at ${width}px`, async ({ page }, testInfo) => {
    const env = loadTestEnv();
    const failure = "Synthetic query error for alert layout verification.";
    const statement = "SELECT 1;";
    let queries = 0;
    await page.setViewportSize({ width, height: 1000 });
    await page.addInitScript(() => {
      localStorage.setItem("bb.language", "en-US");
      localStorage.setItem("bb.release", JSON.stringify({ ignoreRemindModalTillNextRelease: true, nextCheckTs: Date.now() + 86_400_000 }));
    });
    await page.route("**/bytebase.v1.SQLService/Query", async (route) => {
      queries++;
      const response = create(QueryResponseSchema, {
        results: [{
          statement,
          error: failure,
        }],
      });
      const binary = route.request().headers()["content-type"]?.includes("proto");
      await route.fulfill({
        contentType: binary ? "application/proto" : "application/json",
        body: binary ? Buffer.from(toBinary(QueryResponseSchema, response)) : toJsonString(QueryResponseSchema, response),
      });
    });
    await page.goto(`${env.baseURL}/sql-editor/${env.project}`);
    await page.getByRole("region", { name: "Databases", exact: true })
      .getByRole("button", { name: env.database, exact: true }).click();
    const editor = page.getByRole("code").first();
    await expect(editor).toBeVisible();
    await editor.click();
    await page.keyboard.press("Control+a");
    await page.keyboard.insertText(statement);
    const run = page.locator("button").filter({ has: page.locator("svg.lucide-play") }).first();
    await expect(run).toBeEnabled();
    await run.click();
    const alert = page.getByRole("alert").filter({ hasText: failure });
    await expect(alert).toHaveCount(1);
    await expect(alert).toBeVisible();
    await expect(alert.locator('[role="alert"]')).toHaveCount(0);
    await expect(alert.locator("svg.lucide-circle-alert")).toHaveCount(1);
    expect(queries).toBe(1);
    const bounds = (await alert.boundingBox())!;
    expect(bounds.x).toBeGreaterThanOrEqual(0);
    expect(bounds.x + bounds.width).toBeLessThanOrEqual(width + 1);
    const files = [
      { file: `sql-result-error-alert-${width}.png`, label: "Regression reference: normal SQL query errors keep one shared error alert" },
      { file: `sql-result-error-context-${width}.png`, label: "Regression reference: existing SQL Editor error presentation remains unchanged" },
    ];
    await alert.screenshot({ path: testInfo.outputPath(files[0].file) });
    await page.screenshot({ path: testInfo.outputPath(files[1].file) });
    writeFileSync(testInfo.outputPath("screenshots.json"), JSON.stringify({ title: testInfo.title, width, regressionOnly: true, screenshots: files }, null, 2));
  });
}
