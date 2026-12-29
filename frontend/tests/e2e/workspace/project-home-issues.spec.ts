import { create, toBinary, toJsonString } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { expect, test } from "@playwright/test";
import { IssueStatus } from "../../../src/types/proto-es/v1/common_pb";
import { SearchIssuesResponseSchema } from "../../../src/types/proto-es/v1/issue_service_pb";
import { loadTestEnv } from "../framework/env";

for (const width of [1440, 390]) {
  test(`Project Home aligns issue status with the title at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    const env = loadTestEnv();
    const title = "Review pending migration";
    const response = create(SearchIssuesResponseSchema, {
      issues: [{
        name: `${env.project}/issues/42`,
        creator: env.adminEmail,
        status: IssueStatus.OPEN,
        updateTime: timestampFromDate(new Date()),
        title,
      }],
    });
    await page.route("**/bytebase.v1.IssueService/SearchIssues*", (route) => {
      const binary = route.request().headers()["content-type"]?.includes("application/proto");
      return route.fulfill({
        contentType: binary ? "application/proto" : "application/json",
        body: binary ? Buffer.from(toBinary(SearchIssuesResponseSchema, response)) : toJsonString(SearchIssuesResponseSchema, response),
      });
    });
    await page.goto(`${env.baseURL}/${env.project}`);
    const row = page.getByRole("link").filter({ hasText: title });
    await expect(row).toBeVisible();
    const updated = row.getByText(/^Updated /);
    await expect(updated).toBeVisible();
    const status = row.getByText("Open", { exact: true });
    const wrapped = (await updated.boundingBox())!.y > (await status.boundingBox())!.y;
    expect(wrapped).toBe(width === 390);
    await expect(row.getByText("·", { exact: true }).filter({ visible: true })).toHaveCount(width === 390 ? 1 : 2);
    const icon = await row.locator('[data-slot="issue-status-icon"]').boundingBox();
    const label = await row.getByText(title, { exact: true }).boundingBox();
    expect(icon!.y + icon!.height / 2).toBeCloseTo(label!.y + label!.height / 2, 0);
    const chevron = await row.locator(".lucide-chevron-right").boundingBox();
    const bounds = await row.boundingBox();
    expect(chevron!.y + chevron!.height / 2).toBeCloseTo(
      bounds!.y + bounds!.height / 2,
      0
    );
  });
}
