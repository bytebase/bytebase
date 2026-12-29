import { create, toBinary, toJsonString } from "@bufbuild/protobuf";
import { expect, type Page, test } from "@playwright/test";
import { IssueStatus } from "../../../src/types/proto-es/v1/common_pb";
import { SearchIssuesResponseSchema } from "../../../src/types/proto-es/v1/issue_service_pb";
import { loadTestEnv } from "../framework/env";
import { loginBrowserContext } from "../framework/sign-in";

async function showIssues(page: Page, primary: string, other?: string) {
  const {adminEmail} = loadTestEnv();
  const response = create(SearchIssuesResponseSchema, {
    issues: [
      { name: `${primary}/issues/1`, title: "First change", status: IssueStatus.OPEN },
      { name: `${primary}/issues/2`, title: "Completed change", status: IssueStatus.DONE },
      ...(other ? [{ name: `${other}/issues/1`, title: "Other project", status: IssueStatus.OPEN }] : []),
    ].map((issue) => ({ ...issue, creator: adminEmail })),
  });
  await page.route("**/bytebase.v1.IssueService/SearchIssues*", (route) => {
    const binary = route.request().headers()["content-type"]?.includes("application/proto");
    return route.fulfill({
      contentType: binary ? "application/proto" : "application/json",
      body: binary ? Buffer.from(toBinary(SearchIssuesResponseSchema, response)) : toJsonString(SearchIssuesResponseSchema, response),
    });
  });
}

async function expectSelectionClearance(page: Page) {
  const main = page.locator("#bb-layout-main");
  const bar = page.getByRole("group", { name: /selected$/ });
  const pager = main.getByLabel("Rows per page", { exact: true });
  await expect(bar).toBeInViewport({ ratio: 1 });
  await main.evaluate((element) => {
    element.scrollTop = element.scrollHeight;
  });
  await expect(pager).toBeInViewport({ ratio: 1 });
  const barTop = await bar.evaluate((el) => el.getBoundingClientRect().top);
  for (const element of [main, pager]) {
    expect(await element.evaluate((el) => el.getBoundingClientRect().bottom))
      .toBeLessThanOrEqual(barTop);
  }
}

for (const width of [1440, 390]) {
  test(`Projects: keyboard sorting and filtered selection at ${width}px`, async ({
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
      await page.setViewportSize({ width, height: 844 });
      await page.goto(`${env.baseURL}/projects?q=${suffix}`);
      const main = page.locator("#bb-layout-main");
      const header = main.getByRole("columnheader", { name: "Name" });
      const sort = header.getByRole("button");
      const all = main.getByRole("checkbox", { name: /Select all/ });
      const billing = main.getByRole("checkbox", { name: /Billing/ });
      const catalog = main.getByRole("checkbox", { name: /Catalog/ });
      const first = main.locator("tbody").getByRole("checkbox").first();
      await expect(all).toHaveAccessibleName(/loaded rows \(2\)/);
      const actionLabel = `More actions for Billing ${suffix} (billing-${suffix})`;
      const moreActions = main.getByRole("button", { name: actionLabel });
      await moreActions.focus();
      await expect(moreActions).toHaveCSS("width", "28px");
      await moreActions.hover();
      await expect(page.getByRole("tooltip")).toHaveText(actionLabel);
      await moreActions.press("Enter");
      await expect(
        page.getByRole("menuitem", { name: "Archive" })
      ).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(moreActions).toBeFocused();
      await expect(billing).not.toBeChecked();
      await all.focus();
      await page.keyboard.press("Tab");
      await expect(sort).toBeFocused();
      await sort.press("Enter");
      await expect(header).toHaveAttribute("aria-sort", "ascending");
      await expect(first).toHaveAccessibleName(/Billing/);
      await sort.press("Space");
      await expect(page).toHaveURL(/order=title\+desc/);
      await expect(header).toHaveAttribute("aria-sort", "descending");
      await expect(first).toHaveAccessibleName(/Catalog/);
      const fullHeight = await main.evaluate((el) => el.clientHeight);
      await billing.press("Space");
      const bar = page.getByRole("group", { name: /selected$/ });
      const toggle = bar.getByRole("checkbox");
      await expectSelectionClearance(page);
      await toggle.press("Space");
      await expect(all).toBeChecked();
      await expect(bar.getByRole("status")).toHaveText("2 selected");
      await expect(toggle).toHaveAccessibleName(/loaded rows \(2\)/);
      await toggle.press("Space");
      await expect(bar).toHaveCount(0);
      await expect(all).toBeFocused();
      expect(await main.evaluate((el) => el.clientHeight)).toBe(fullHeight);
      await billing.press("Space");
      await expect(bar).toContainText("2 loaded");
      for (const control of [all, toggle]) {
        await expect(control).toHaveAttribute("aria-checked", "mixed");
      }
      const search = main.getByRole("textbox");
      await search.fill(`catalog-${suffix}`);
      await search.press("Enter");
      await expect(billing).toHaveCount(0);
      await expect(catalog).toBeVisible();
      await expect(catalog).not.toBeChecked();
      await expect(bar).toContainText("1 outside these results");
      for (const text of ["1 selected", "1 outside these results"]) {
        const line = bar.getByText(text, { exact: true });
        await expect(line).toBeInViewport();
        expect(await line.evaluate((element) => {
          const range = document.createRange();
          range.selectNodeContents(element);
          return range.getClientRects().length;
        })).toBe(1);
      }
      for (const control of [all, toggle]) {
        await expect(control).toHaveAccessibleName(/loaded rows \(1\)/);
        await expect(control).not.toBeChecked();
      }
      await toggle.press("Space");
      await expect(all).toBeChecked();
      await expect(bar).toHaveAccessibleName("2 selected");
      await expect(bar).toContainText("1 outside these results");
      if (width === 390) {
        const more = bar.getByRole("button", { name: "More" });
        await more.press("Enter");
        await expect(page.getByRole("menuitem", { name: "Delete" })).toBeDisabled();
        await page.keyboard.press("Escape");
        await expect(more).toBeFocused();
      }
      await bar.getByRole("button", { name: "Archive" }).press("Enter");
      const dialog = page.getByRole("dialog", { name: "Archive 2 Projects?" });
      await expect(dialog).toContainText(`Billing ${suffix}`);
      await expect(dialog).toContainText(`Catalog ${suffix}`);
      await dialog.getByRole("button", { name: "Cancel" }).click();
      await expect(search).toHaveValue(`catalog-${suffix}`);
      await expect(catalog).toBeChecked();
      await expect(bar).toContainText("1 outside these results");
      await all.press("Space");
      await expect(bar).toHaveAccessibleName("1 selected");
      await expect(catalog).not.toBeChecked();
    } finally {
      for (const project of projects) await env.api.deleteProject(project);
    }
  });

  test(`My Issues: select eligible rows across projects at ${width}px`, async ({ page }) => {
    const env = loadTestEnv();
    const project = await env.api.createProject(`selection-${Date.now()}`, "Selection demo");
    try {
      await showIssues(page, env.project, project.name);
      await page.setViewportSize({ width, height: 844 });
      await page.goto(`${env.baseURL}/issues?q=`);
      const first = page.getByRole("checkbox", { name: /First change/ });
      const completed = page.getByRole("checkbox", { name: /Completed change/ });
      await expect(completed).toBeDisabled();
      await first.press("Space");
      const bar = page.getByRole("group", { name: /selected$/ });
      const toggle = bar.getByRole("checkbox");
      await expect(bar).toContainText("2 of 3 eligible");
      await expect(bar).toHaveCSS("border-radius", "8px");
      const scope = bar.getByText("2 of 3 eligible", { exact: true });
      const initialScope = await scope.boundingBox();
      const initialCount = await bar.getByText("1 selected", { exact: true }).boundingBox();
      expect(initialScope!.x).toBeGreaterThan(initialCount!.x + initialCount!.width);
      expect(initialScope!.y).toBe(initialCount!.y);
      await expect(toggle).toHaveAccessibleName(/loaded rows \(2\)/);
      await toggle.press("Space");
      await expect(completed).not.toBeChecked();
      await expect(bar).toHaveAccessibleName("2 selected");
      const reason = "Bulk actions are unavailable across projects.";
      const restriction = bar.getByRole("status").filter({ hasText: reason });
      await expect(restriction).toBeInViewport({ ratio: 1 });
      await expect(restriction.locator("svg")).toBeVisible();
      const count = await bar.getByText("2 selected", { exact: true }).boundingBox();
      const scopeBox = await scope.boundingBox();
      const warning = await restriction.boundingBox();
      const frame = await bar.boundingBox();
      const icon = await restriction.locator("svg").boundingBox();
      const text = await restriction.getByText(reason, { exact: true }).boundingBox();
      expect(scopeBox!.y).toBe(count!.y);
      expect(warning!.y).toBeGreaterThanOrEqual(scopeBox!.y + scopeBox!.height);
      expect(warning!.x).toBe(frame!.x + 1);
      expect(warning!.width).toBe(frame!.width - 2);
      expect(icon!.x).toBe((await toggle.boundingBox())!.x);
      expect(text!.x).toBe(count!.x);
      await expect(restriction).toHaveCSS("border-top-width", "1px");
      await expect(restriction).not.toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
      await expectSelectionClearance(page);
      const close = bar.getByRole("button", { name: "Close" });
      await expect(close).toBeDisabled();
      await expect(close).toHaveAccessibleDescription(reason);
      if (width === 390) {
        const more = bar.getByRole("button", { name: "More" });
        await expect(more).toHaveAccessibleDescription(reason);
        await more.press("Enter");
        await expect(page.getByRole("menuitem", { name: "Reopen" })).toHaveAccessibleDescription(reason);
        await page.keyboard.press("Escape");
      } else {
        await expect(bar.getByRole("button", { name: "Reopen" })).toHaveAccessibleDescription(reason);
      }
      await page.getByRole("checkbox", { name: /Other project/ }).press("Space");
      await expect(restriction).toHaveCount(0);
      await expect(close).not.toHaveAttribute("aria-describedby");
      await close.press("Enter");
      const dialog = page.getByRole("dialog", { name: "Close (1)" });
      await expect(dialog).toContainText("First change");
      await expect(dialog).not.toContainText("Other project");
      await page.keyboard.press("Escape");
      await expect(close).toBeFocused();
      await toggle.press("Space");
      await toggle.press("Space");
      await expect(first).toBeFocused();
    } finally {
      await env.api.deleteProject(project.name);
    }
  });
}

for (const [route, label] of [
  ["instances", "Only sync new databases"],
  ["databases", "Change Database"],
]) {
  test(`${route}: mobile selection keeps the complete action and restores focus`, async ({ page }) => {
    const env = loadTestEnv();
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`${env.baseURL}/${env.project}/${route}`);
    const all = page.locator("#bb-layout-main").getByRole("checkbox", { name: /Select all/ });
    await expect(all).toBeEnabled();
    await all.press("Space");
    const bar = page.getByRole("group", { name: /selected$/ });
    const text = bar.getByText(label, { exact: true });
    await expectSelectionClearance(page);
    await expect(text).toBeInViewport({ ratio: 1 });
    expect(await text.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
    await expect(bar.getByRole("button", { name: "More" })).toBeInViewport({ ratio: 1 });
    await bar.getByRole("checkbox").press("Space");
    await expect(bar).toHaveCount(0);
    await expect(all).toBeFocused();
  });
}

test("Instances: explain why a read-only user cannot run bulk actions", async ({ page, context }) => {
  const env = loadTestEnv();
  const { workspace } = await env.api.getActuatorInfo();
  const stamp = Date.now();
  const email = `instance-reader-${stamp}@example.com`;
  const password = "Selection-fixture-1!";
  const role = await env.api.createRole(`instancereader${stamp}`, "Instance reader", [
    "bb.instances.get", "bb.instances.list", "bb.projects.get", "bb.projects.getIamPolicy",
  ]);
  try {
    await env.api.createUser(email, password, "Instance reader");
    await env.api.addWorkspaceRoleMember(workspace, email, "roles/workspaceMember");
    await env.api.appendProjectBinding(env.project, role.name, [`user:${email}`]);
    await loginBrowserContext(context, env.baseURL, email, password);
    await page.goto(`${env.baseURL}/${env.project}/instances`);
    await page.locator("#bb-layout-main").getByRole("checkbox", { name: /Select all/ }).click();
    const bar = page.getByRole("group", { name: /selected$/ });
    const reason = "You don't have permission to perform bulk actions.";
    await expect(bar).not.toContainText(/\d+ loaded/);
    await expect(bar.getByText(reason)).toBeVisible();
    const sync = bar.getByRole("button", { name: "Only sync new databases" });
    await expect(sync).toBeDisabled();
    await expect(sync).toHaveAccessibleDescription(reason);
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(bar.getByText(reason)).toBeInViewport({ ratio: 1 });
    await expect(bar.getByRole("button", { name: "More" })).toBeInViewport({ ratio: 1 });
  } finally {
    const policy = await env.api.getProjectIamPolicy(env.project);
    policy.bindings = policy.bindings.filter((binding) => binding.role !== role.name);
    await env.api.setProjectIamPolicy(env.project, policy);
    await env.api.removeWorkspaceRoleMember(workspace, email, "roles/workspaceMember");
    await env.api.deleteUser(email);
    await env.api.deleteRole(role.name);
  }
});

test("Issues: check update permission separately for each project", async ({ page, context }) => {
  const env = loadTestEnv();
  const { workspace } = await env.api.getActuatorInfo();
  const email = `selection-${Date.now()}@example.com`;
  const password = "Selection-fixture-1!";
  const project = await env.api.createProject(`review-${Date.now()}`, "Release review");
  const writable = await env.api.createProject(`develop-${Date.now()}`, "Development");
  try {
    await env.api.createUser(email, password, "Release reviewer");
    await env.api.addWorkspaceRoleMember(workspace, email, "roles/workspaceMember");
    await env.api.appendProjectBinding(project.name, "roles/projectReleaser", [`user:${email}`]);
    await env.api.appendProjectBinding(writable.name, "roles/projectDeveloper", [`user:${email}`]);
    await loginBrowserContext(context, env.baseURL, email, password);
    await showIssues(page, project.name, writable.name);
    await page.goto(`${env.baseURL}/issues?q=`);
    const allowed = page.getByRole("checkbox", { name: /Other project/ });
    await expect(allowed).toBeEnabled();
    const checkbox = page.getByRole("checkbox", { name: /First change/ });
    await expect(checkbox).toBeDisabled();
    await allowed.press("Space");
    const bar = page.getByRole("group", { name: "1 selected" });
    await expect(bar).toContainText("1 of 3 eligible");
    await expect(bar.getByRole("checkbox")).toBeChecked();
    await showIssues(page, project.name);
    await page.goto(`${env.baseURL}/${project.name}/issues?q=`);
    await expect(checkbox).toBeDisabled();
  } finally {
    await env.api.deleteProject(project.name);
    await env.api.deleteProject(writable.name);
    await env.api.removeWorkspaceRoleMember(workspace, email, "roles/workspaceMember");
    await env.api.deleteUser(email);
  }
});
