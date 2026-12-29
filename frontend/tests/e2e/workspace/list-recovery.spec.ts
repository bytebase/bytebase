import { create, toBinary, toJsonString } from "@bufbuild/protobuf";
import { expect, type Route, test } from "@playwright/test";
import { ChangelogSchema } from "../../../src/types/proto-es/v1/changelog_service_pb";
import { IssueStatus } from "../../../src/types/proto-es/v1/common_pb";
import { DiffSchemaResponseSchema } from "../../../src/types/proto-es/v1/database_service_pb";
import { SearchIssuesResponseSchema } from "../../../src/types/proto-es/v1/issue_service_pb";
import { loadTestEnv } from "../framework/env";

const unavailable = (route: Route) =>
  route.fulfill({
    status: 503,
    json: { code: "unavailable", message: "Unavailable" },
  });

const emptyResponse = (route: Route) =>
  route.request().headers()["content-type"]?.includes("application/proto")
    ? route.fulfill({ contentType: "application/proto", body: Buffer.alloc(0) })
    : route.fulfill({ json: {} });

for (const width of [390, 1440]) {
  test.describe(`List recovery at ${width}px`, () => {
    test.use({ viewport: { width, height: 844 } });

    test("Sync Schema keeps the preview readable and the target controls keyboard accessible", async ({
      page,
    }) => {
      const { baseURL, project, database, databaseId } = loadTestEnv();
      const name = database + "/changelogs/42";
      const changelog = create(ChangelogSchema, {
        name,
        schema: "CREATE TABLE sample (id integer);",
      });
      const diff = create(DiffSchemaResponseSchema, {
        diff: "CREATE TABLE sample (id integer);",
      });
      await page.route(
        "**/bytebase.v1.ChangelogService/GetChangelog*",
        (route) =>
          route
            .request()
            .headers()
            ["content-type"]?.includes("application/proto")
            ? route.fulfill({
                contentType: "application/proto",
                body: Buffer.from(toBinary(ChangelogSchema, changelog)),
              })
            : route.fulfill({
                contentType: "application/json",
                body: toJsonString(ChangelogSchema, changelog),
              })
      );
      await page.route("**/bytebase.v1.DatabaseService/DiffSchema*", (route) =>
        route.request().headers()["content-type"]?.includes("application/proto")
          ? route.fulfill({
              contentType: "application/proto",
              body: Buffer.from(toBinary(DiffSchemaResponseSchema, diff)),
            })
          : route.fulfill({
              contentType: "application/json",
              body: toJsonString(DiffSchemaResponseSchema, diff),
            })
      );
      await page.goto(
        `${baseURL}/${project}/sync-schema?changelog=${encodeURIComponent(name)}`
      );
      const main = page.locator("#bb-layout-main");
      const select = main.getByRole("button", {
        name: "Select target databases",
      });
      await select.press("Enter");
      const sheet = page.getByRole("dialog");
      const row = sheet.getByRole("checkbox", { name: database, exact: true });
      await row.press("Space");
      await expect(row).toBeChecked();
      await sheet.getByRole("button", { name: "Please Select" }).press("Enter");
      const remove = main
        .getByRole("button", { name: /^Remove / })
        .filter({ visible: true })
        .first();
      await expect(remove).toHaveAccessibleName(new RegExp(databaseId));
      const preview = main.getByRole("tablist", { name: "Sync Schema" });
      await expect(preview).toBeInViewport();
      const box = (await preview.boundingBox())!;
      const target = (await remove.boundingBox())!;
      if (width === 390) {
        expect(box.y).toBeGreaterThanOrEqual(target.y + target.height);
        expect(box.width).toBeGreaterThan(300);
      } else {
        expect(box.x).toBeGreaterThanOrEqual(target.x + target.width);
      }
      await expect(
        main.getByRole("button", { name: "Next change" })
      ).toBeVisible();
      await main
        .getByRole("tab", { name: "Generated DDL statement" })
        .press("Enter");
      await expect(
        main.getByRole("tab", { name: "Generated DDL statement" })
      ).toHaveAttribute("aria-selected", "true");
      await remove.press("Enter");
      await expect(main.getByText("No target databases")).toBeVisible();
    });

    test("Databases restores the project filter on Back and replaces stale results on failure", async ({
      page,
    }) => {
      const { baseURL, project, databaseId } = loadTestEnv();
      const url = `${baseURL}/${project}/databases`;
      await page.goto(url);
      const main = page.locator("#bb-layout-main");
      const search = main.getByRole("textbox").first();
      const row = main.getByRole("row").filter({ hasText: databaseId }).first();
      await search.fill(databaseId);
      await search.press("Enter");
      await expect(page).toHaveURL(/\?q=/);
      const title = row.getByRole("button", { name: databaseId, exact: true });
      await expect(title).toHaveCSS("font-size", "14px");
      await expect(title).toHaveCSS("line-height", "20px");
      await expect(title).toHaveCSS("font-weight", "500");
      await title.press("Enter");
      await expect(main.getByRole("tab", { name: "Changelog" })).toBeVisible();
      await page.goBack();
      await expect(search).toHaveValue(databaseId);
      await row.getByRole("checkbox").click();
      const selection = page.getByRole("group", { name: "1 selected" });
      await expect(selection).toBeVisible();
      const list = "**/bytebase.v1.DatabaseService/ListDatabases*";
      await page.route(list, unavailable);
      await search.fill("missing_database");
      await search.press("Enter");
      const alert = main
        .getByRole("alert")
        .filter({ hasText: "Could not load results" });
      await expect(alert).toBeInViewport();
      await expect(main.getByRole("table")).toHaveCount(0);
      await expect(main.getByLabel("Rows per page")).toHaveCount(0);
      await expect(selection).toHaveCount(0);
      await page.unroute(list);
      await alert.getByRole("button", { name: "Retry" }).click();
      await expect(search).toHaveValue("missing_database");
      await expect(
        main.getByText("No results match your filters.")
      ).toBeInViewport();
      await main.getByRole("button", { name: "Clear filters" }).click();
      await expect(page).toHaveURL(url);
      await expect(row).toBeVisible();
    });

    test("Database groups recover from an unavailable list without losing the search", async ({
      page,
    }) => {
      const { baseURL, project } = loadTestEnv();
      const list = "**/bytebase.v1.DatabaseGroupService/ListDatabaseGroups*";
      await page.route(list, unavailable);
      await page.goto(`${baseURL}/${project}/database-groups`);
      const main = page.locator("#bb-layout-main");
      const retry = main.getByRole("button", { name: "Retry" });
      await expect(retry).toBeInViewport();
      await expect(main.getByRole("table")).toHaveCount(0);
      await main.getByRole("textbox").fill("missing_group");
      await page.unroute(list);
      await retry.press("Enter");
      await expect(
        main.getByText("No results match your filters.")
      ).toBeVisible();
      await main.getByRole("button", { name: "Clear filters" }).click();
      await expect(main.getByRole("textbox")).toHaveValue("");
    });

    for (const resource of ["projects", "instances"]) {
      test(`${resource} treats archived links as filters and clears them to Active`, async ({
        page,
      }) => {
        const url = loadTestEnv().baseURL + "/" + resource;
        const list =
          resource === "projects"
            ? "**/bytebase.v1.ProjectService/ListProjects*"
            : "**/bytebase.v1.InstanceService/ListInstances*";
        await page.route(list, emptyResponse);
        await page.goto(url + "?state=archived");
        const main = page.locator("#bb-layout-main");
        await expect(
          main.getByText("No results match your filters.")
        ).toBeVisible();
        await main.getByRole("button", { name: "Clear filters" }).click();
        await expect(page).toHaveURL(url);
        await expect(main.getByText("Active", { exact: true })).toBeVisible();
        await expect(
          main.getByText(
            resource === "projects"
              ? "No accessible projects yet."
              : "No instances found."
          )
        ).toBeVisible();
      });
    }

    test("Back restores the sorted Projects snapshot without a page-one request", async ({
      page,
    }) => {
      const env = loadTestEnv();
      const id = env.project.split("/").pop()!;
      const main = page.locator("#bb-layout-main");
      const row = main
        .locator("tbody")
        .getByRole("row")
        .filter({ hasText: id });
      await page.goto(env.baseURL + "/projects?q=" + id);
      await expect(row).toBeVisible();
      await main.getByRole("columnheader", { name: "Name" }).click();
      await expect(page).toHaveURL(/order=title\+asc/);
      await row.getByText(id, { exact: true }).click();
      await expect(page).toHaveURL(env.baseURL + "/" + env.project);
      await page.route(
        "**/bytebase.v1.ProjectService/ListProjects*",
        unavailable
      );
      await page.goBack();
      await expect(main.getByRole("textbox")).toHaveValue(id);
      await expect(page).toHaveURL(/order=title\+asc/);
      await expect(row).toBeVisible();
    });

    test("Instances keeps the selection on failed refresh and retries only the read", async ({
      page,
    }) => {
      const env = loadTestEnv();
      await page.goto(env.baseURL + "/" + env.project + "/instances");
      const main = page.locator("#bb-layout-main");
      const checkbox = main.locator("tbody").getByRole("checkbox").first();
      await checkbox.click();
      let writes = 0;
      await page.route(
        "**/bytebase.v1.InstanceService/BatchUpdateInstances*",
        (route) => {
          writes++;
          return emptyResponse(route);
        }
      );
      const list = "**/bytebase.v1.InstanceService/ListInstances*";
      await page.route(list, unavailable);
      const edit = page.getByRole("button", { name: "Edit Environment" });
      if (await edit.isVisible()) {
        await edit.click();
      } else {
        await page
          .getByRole("group", { name: "1 selected", exact: true })
          .getByRole("button", { name: "More", exact: true })
          .click();
        await page.getByRole("menuitem", { name: "Edit Environment" }).click();
      }
      const sheet = page.getByRole("dialog");
      await sheet.getByRole("radio").first().click();
      await sheet.getByRole("button", { name: "Update" }).click();
      const alert = main.getByRole("alert").filter({ hasText: "Could not refresh instances. Showing previous results." });
      await expect(alert).toBeVisible();
      await expect(main.locator('[data-slot="project-page-content"]').getByRole("alert")).toHaveCount(0);
      const table = main.getByRole("table");
      const box = (await alert.boundingBox())!;
      expect(box.y + box.height).toBeLessThan((await table.boundingBox())!.y);
      await expect(checkbox).toBeChecked();
      await expect(page.getByText("1 selected", { exact: true })).toBeVisible();
      await page.unroute(list, unavailable);
      await main.getByRole("button", { name: "Retry" }).click();
      await expect(alert).toHaveCount(0);
      await expect(checkbox).toBeChecked();
      expect(writes).toBe(1);
    });

    for (const scope of ["workspace", "project"]) {
      test(`${scope} Issues keeps Load more and the current rows after a failed continuation`, async ({ page }) => {
        const env = loadTestEnv();
        const path = scope === "workspace" ? "/issues" : `/${env.project}/issues`;
        let reads = 0;
        await page.route("**/bytebase.v1.IssueService/SearchIssues*", (route) => {
          reads++;
          if (reads === 2) return unavailable(route);
          const first = reads === 1;
          const response = create(SearchIssuesResponseSchema, {
            issues: [{
              name: `${env.project}/issues/${first ? 101 : 102}`,
              title: first ? "First issue" : "Next issue",
              creator: env.adminEmail,
              status: IssueStatus.OPEN,
            }],
            nextPageToken: first ? "second" : "",
          });
          const binary = route.request().headers()["content-type"]?.includes("application/proto");
          return route.fulfill({
            contentType: binary ? "application/proto" : "application/json",
            body: binary ? Buffer.from(toBinary(SearchIssuesResponseSchema, response)) : toJsonString(SearchIssuesResponseSchema, response),
          });
        });
        await page.goto(env.baseURL + path + "?q=");
        const main = page.locator("#bb-layout-main");
        const more = main.getByRole("button", {name: "Load more"});
        const first = main.getByText("First issue", {exact:true});
        await expect(first).toBeVisible();
        const box = await more.boundingBox();
        await more.click();
        const notification = page.getByRole("region", { name: "Notifications" }).getByRole("alertdialog", { includeHidden: true });
        await expect(notification).toHaveCount(1);
        await expect(notification).toBeVisible();
        await expect(notification).toContainText("Could not load more issues.");
        await expect(main.getByRole("alert")).toHaveCount(0);
        await expect(first).toBeVisible();
        await expect(more).toBeEnabled();
        expect(await more.boundingBox()).toEqual(box);
        await more.click();
        await expect(main.getByText("Next issue", {exact:true})).toBeVisible();
        await expect(first).toHaveCount(1);
        await expect(more).toHaveCount(0);
        expect(reads).toBe(3);
      });

      test(`${scope} Issues retries the same search without showing an empty state or a toast`, async ({
        page,
      }) => {
        const env = loadTestEnv();
        const path =
          scope === "workspace" ? "/issues" : `/${env.project}/issues`;
        // Issue full-text search matches any token, including "issue" in other fixtures.
        const query = "zzlistrecoveryunmatched";
        const search = "**/bytebase.v1.IssueService/SearchIssues*";
        await page.route(search, unavailable);
        await page.goto(`${env.baseURL}${path}?q=${query}`);
        const main = page.locator("#bb-layout-main");
        const retry = main.getByRole("button", { name: "Retry" });
        await expect(retry).toBeInViewport({ ratio: 1 });
        await expect(main.getByRole("alert")).toHaveCount(1);
        await expect(page.getByRole("alertdialog", { includeHidden: true })).toHaveCount(0);
        await expect(main.getByText("No data", { exact: true })).toHaveCount(0);
        await expect(
          main.getByText("No results match your filters.")
        ).toHaveCount(0);
        await page.unroute(search, unavailable);
        await retry.click();
        await expect(
          main.getByText("No results match your filters.")
        ).toBeVisible();
        await expect(page).toHaveURL(`${env.baseURL}${path}?q=${query}`);
        await main.getByRole("button", { name: "Clear filters" }).click();
        await expect(page).toHaveURL(env.baseURL + path);
        await expect(
          main.getByRole("tab", { name: "Waiting for Approval" })
        ).toHaveAttribute("aria-selected", "true");
      });
    }

    test("Projects removes stale rows when a new search fails and retries the filter", async ({
      page,
    }) => {
      const env = loadTestEnv();
      await page.goto(env.baseURL + "/projects");
      const main = page.locator("#bb-layout-main");
      const rows = main.locator("tbody").getByRole("checkbox");
      await expect(rows.first()).toBeVisible();
      const list = /ProjectService\/(ListProjects|SearchProjects)/;
      await page.route(list, unavailable);
      const query = "zzlistrecoveryunmatched";
      const input = main.getByRole("textbox");
      await input.fill(query);
      await input.press("Enter");
      const retry = main.getByRole("button", { name: "Retry" });
      await expect(retry).toBeInViewport({ ratio: 1 });
      await expect(rows).toHaveCount(0);
      await expect(input).toHaveValue(query);
      await expect(main.getByRole("button", { name: "Load more" })).toHaveCount(
        0
      );
      await expect(main.getByRole("table")).toHaveCount(0);
      await expect(main.locator('[data-slot="workspace-page-footer"]')).toHaveCount(0);
      await expect(page.getByRole("alertdialog", { includeHidden: true })).toHaveCount(0);
      await page.unroute(list, unavailable);
      await retry.click();
      await expect(
        main.getByText("No results match your filters.")
      ).toBeVisible();
      await expect(input).toHaveValue(query);
      await main.getByRole("button", { name: "Clear filters" }).click();
      await expect(input).toHaveValue("");
      await expect(rows.first()).toBeVisible();
    });
  });
}

for (const resource of ["issues", "instances"]) {
  for (const scope of ["workspace", "project"]) {
    test(`${scope} ${resource} keeps the filtered list route on permission denial`, async ({ page }) => {
      const { baseURL, project } = loadTestEnv();
      const path = scope === "project" ? `/${project}` : "";
      const url = `${baseURL}${path}/${resource}?q=filtered`;
      const rpc = resource === "issues" ? "IssueService/SearchIssues" : "InstanceService/ListInstances";
      await page.route(`**/bytebase.v1.${rpc}*`, (route) =>
        route.fulfill({
          status: 403,
          json: { code: "permission_denied", message: "Denied" },
        })
      );
      await page.goto(url);
      const main = page.locator("#bb-layout-main");
      await expect(main.getByRole("alert")).toContainText("Access denied");
      await expect(page).toHaveURL(url);
      await expect(main.getByRole("button", { name: "Retry" })).toHaveCount(0);
      await expect(page.getByRole("alertdialog", { includeHidden: true })).toHaveCount(0);
    });
  }
}

test("Projects clears unavailable targets and does not offer Retry after access is denied", async ({
  page,
}) => {
  await page.goto(loadTestEnv().baseURL + "/projects");
  const main = page.locator("#bb-layout-main");
  await main.locator("tbody").getByRole("checkbox").first().click();
  const selection = page.getByText("1 selected", { exact: true });
  await expect(selection).toBeVisible();
  await page.route(/ProjectService\/(ListProjects|SearchProjects)/, (route) =>
    route.fulfill({
      status: 403,
      json: { code: "permission_denied", message: "Denied" },
    })
  );
  await main.getByRole("columnheader", { name: "Name" }).click();
  await expect(main.getByRole("alert")).toContainText("Access denied");
  await expect(main.getByRole("table")).toHaveCount(0);
  await expect(main.locator('[data-slot="workspace-page-footer"]')).toHaveCount(0);
  await expect(main.getByRole("button", { name: "Retry" })).toHaveCount(0);
  await expect(selection).toHaveCount(0);
});
