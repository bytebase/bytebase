import { fromBinary, fromJsonString, toBinary, toJsonString } from "@bufbuild/protobuf";
import { expect, test, type Locator } from "@playwright/test";
import { ListProjectsResponseSchema, SearchProjectsResponseSchema } from "../../../src/types/proto-es/v1/project_service_pb";
import { WorkspaceSchema } from "../../../src/types/proto-es/v1/workspace_service_pb";
import {
  storageKeyIntroState,
  storageKeyWorkspaceSetupGuideScenario,
  storageKeyWorkspaceSetupGuideWorkspaceUsage,
} from "../../../src/utils/storage-keys";
import { loadTestEnv } from "../framework/env";

test.setTimeout(120_000);

let env: ReturnType<typeof loadTestEnv>;
let projectName = "";
const commandReaders: { email: string; role: string; query: boolean; change: boolean }[] = [];
const projectTitle =
  "Landing navigation verification with a deliberately long project name";

test.beforeAll(async () => {
  env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  const project = await env.api.createProject(
    `landing-navigation-${Date.now()}`,
    projectTitle
  );
  projectName = project.name;
  for (const [kind, permissions] of [
    ["query", ["bb.projects.get", "bb.projects.getIamPolicy", "bb.databases.list", "bb.databases.get"]],
    ["change", ["bb.projects.get", "bb.projects.getIamPolicy", "bb.plans.create", "bb.issues.create", "bb.sheets.create", "bb.plans.get", "bb.planCheckRuns.get", "bb.taskRuns.list"]],
  ] as const) {
    const stamp = Date.now();
    const email = `landing-${kind}-${stamp}@example.com`;
    const role = await env.api.createRole(`landing${kind}${stamp}`, `Landing ${kind} reader`, [...permissions]);
    commandReaders.push({ email, role: role.name, query: kind === "query", change: kind === "change" });
    await env.api.createUser(email, "12345678", `Landing ${kind} reader`);
    await env.api.appendProjectBinding(projectName, role.name, [`user:${email}`]);
  }
});

test.afterAll(async () => {
  if (projectName && commandReaders.length) {
    const policy = await env.api.getProjectIamPolicy(projectName);
    policy.bindings = policy.bindings.filter((binding) => !commandReaders.some((reader) => reader.role === binding.role));
    await env.api.setProjectIamPolicy(projectName, policy);
  }
  if (projectName) await env.api.deleteProject(projectName);
  for (const reader of commandReaders) {
    await env.api.deleteUser(reader.email);
    await env.api.deleteRole(reader.role);
  }
});

const surfaces = ["workspace", "project", "sql-editor", "issues"] as const;

function pathFor(surface: (typeof surfaces)[number]) {
  if (surface === "workspace") return "/landing";
  if (surface === "issues") return "/issues";
  if (surface === "project") return `/${projectName}`;
  return `/sql-editor/${projectName}`;
}

for (const width of [320, 390, 768, 1280]) {
  test(`project Home keeps commands and work ahead of optional setup at ${width}px`, async ({ page }, testInfo) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto(`${env.baseURL}/${projectName}`);
    const heading = page.getByRole("heading", { name: projectTitle, exact: true });
    await expect(heading).toBeVisible();
    const header = page.locator("header").filter({ has: heading });
    const query = header.getByRole("link", { name: "Query a database", exact: true });
    const change = header.getByRole("link", { name: "Change a database", exact: true });
    await expect(query).toHaveAttribute("href", `/sql-editor/${projectName}`);
    await expect(change).toHaveAttribute("href", `/${projectName}/plans/create`);
    await expectHeaderToFit(header, width);

    const work = page.getByRole("region", { name: "Your active issues", exact: true });
    const databases = page.getByRole("region", { name: "Databases", exact: true });
    const setup = page.getByRole("region", { name: "Next step", exact: true });
    await expect(setup.getByRole("link", { name: "Connect an instance", exact: true })).toBeVisible();
    const setupBox = await setup.boundingBox();
    const workBox = await work.boundingBox();
    const databasesBox = await databases.boundingBox();
    expect(workBox!.y + workBox!.height).toBeLessThanOrEqual(setupBox!.y);
    expect(databasesBox!.y + databasesBox!.height).toBeLessThanOrEqual(setupBox!.y);
    await page.screenshot({ path: testInfo.outputPath(`project-home-${width}.png`), fullPage: true });

    const editorTab = page.waitForEvent("popup");
    await query.click();
    const editor = await editorTab;
    await expect(editor).toHaveURL(`${env.baseURL}/sql-editor/${projectName}`);
    await editor.close();
    await expect(page).toHaveURL(`${env.baseURL}/${projectName}`);
    await page.getByRole("link", { name: "Change a database", exact: true }).click();
    await expect(page).toHaveURL((url) =>
      url.origin === new URL(env.baseURL).origin &&
      url.pathname === `/${projectName}/plans/create` &&
      Array.from(url.searchParams).length <= 1 &&
      Array.from(url.searchParams).every(([key, value]) => key === "agentDatabaseName" && value === "")
    );
  });
}

for (const width of [390, 1280]) {
  for (const kind of ["query", "change"] as const) {
    test(`project Home independently gates ${kind} commands at ${width}px`, async ({ page }) => {
      const reader = commandReaders.find((item) => item[kind])!;
      await page.setViewportSize({ width, height: 844 });
      await page.context().clearCookies();
      await page.goto(`${env.baseURL}/auth/signin`);
      await page.getByRole("textbox", { name: /email/i }).fill(reader.email);
      await page.getByRole("textbox", { name: /password/i }).fill("12345678");
      await page.getByRole("button", { name: "Sign in", exact: true }).click();
      await expect(page).not.toHaveURL(/\/auth/);
      await page.goto(`${env.baseURL}/${projectName}`);
      const heading = page.getByRole("heading", { name: projectTitle, exact: true });
      await expect(heading).toBeVisible();
      const header = page.locator("header").filter({ has: heading });
      await expect(header.getByRole("link", { name: "Query a database", exact: true })).toHaveCount(reader.query ? 1 : 0);
      await expect(header.getByRole("link", { name: "Change a database", exact: true })).toHaveCount(reader.change ? 1 : 0);
      await page.getByRole("button", { name: "Select project", exact: true }).click();
      await expect(page.getByRole("link", { name: "All projects" })).toBeVisible();
      await expect(page.getByRole("button", { name: "New Project" })).toHaveCount(0);
    });
  }
}

async function sidebarRowGeometry(row: Locator) {
  return row.evaluate((element) => {
    const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
    let label = walker.nextNode();
    while (label && (!label.textContent?.trim() || label.parentElement?.closest("svg"))) {
      label = walker.nextNode();
    }
    if (!label) throw new Error("Sidebar row has no label");
    const range = document.createRange();
    range.selectNodeContents(label);
    const icon = element.querySelector("svg")?.getBoundingClientRect();
    const navigationX = element.closest("nav")!.getBoundingClientRect().x;
    return {
      labelX: range.getBoundingClientRect().x - navigationX,
      iconX: icon ? icon.x - navigationX : undefined,
      iconWidth: icon?.width,
      height: element.getBoundingClientRect().height,
    };
  });
}

for (const width of [390, 1280]) {
  test(`project sidebar keeps icon and label rails aligned at ${width}px`, async ({ page }, testInfo) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto(`${env.baseURL}/${projectName}`);
    await expect(page.getByRole("heading", { name: projectTitle, exact: true })).toBeVisible();
    if (width < 768) {
      await page.getByRole("button", { name: "Open mobile sidebar", exact: true }).click();
    }
    const navigation = page.getByRole("navigation", { name: "Navigation", exact: true });
    const groups = ["CI/CD", "Database", "Data Access", "Manage"];
    const cicd = navigation.getByRole("button", { name: "CI/CD", exact: true });
    await expect(cicd).toBeVisible();
    const reference = await sidebarRowGeometry(navigation.getByRole("link", { name: "Home", exact: true }));
    const groupReference = await sidebarRowGeometry(cicd);
    expect(reference.height).toBe(width < 768 ? 44 : 30);
    expect(reference.iconX).toBeDefined();
    expect(reference.iconWidth).toBeGreaterThan(0);
    for (const name of ["Home", "Issues", "SQL Editor"]) {
      const row = navigation.getByRole("link", { name, exact: true });
      await expect(row).toBeVisible();
      const geometry = await sidebarRowGeometry(row);
      expect(Math.abs(geometry.labelX - reference.labelX), `${name} label rail`).toBeLessThanOrEqual(1);
      expect(Math.abs(geometry.iconX! - reference.iconX!), `${name} icon rail`).toBeLessThanOrEqual(1);
      expect(geometry.iconWidth, `${name} icon width`).toBe(reference.iconWidth);
      expect(geometry.height, `${name} row height`).toBe(reference.height);
    }
    for (const name of groups) {
      const group = navigation.getByRole("button", { name, exact: true });
      const childLinks = group.locator("..").getByRole("link");
      await expect(group).toHaveAttribute("aria-expanded", "true");
      const geometry = await sidebarRowGeometry(group);
      expect(Math.abs(geometry.labelX - groupReference.labelX), `${name} label rail`).toBeLessThanOrEqual(1);
      expect(Math.abs(geometry.iconX! - groupReference.iconX!), `${name} disclosure`).toBeLessThanOrEqual(1);
      expect(geometry.height, `${name} row height`).toBe(reference.height);
      await expect(childLinks.first()).toBeVisible();
      for (const child of await childLinks.all()) {
        const childGeometry = await sidebarRowGeometry(child);
        expect(childGeometry.iconX).toBeUndefined();
        expect(Math.abs(childGeometry.labelX - reference.labelX), `${await child.innerText()} label rail`).toBeLessThanOrEqual(1);
      }
      if (name === "Data Access" || name === "Manage") await group.click();
    }
    await navigation.getByRole("link", { name: "Home", exact: true }).scrollIntoViewIfNeeded();
    await page.screenshot({ path: testInfo.outputPath(`project-sidebar-alignment-${width}.png`), fullPage: true, animations: "disabled" });
  });
}

async function expectHeaderToFit(header: Locator, width: number, minimum = 2) {
  await expect(header).toBeVisible();
  const controls = await header.locator("a,button").evaluateAll((elements) =>
    elements
      .map((element) => {
        const { left, right, top, bottom, width, height } =
          element.getBoundingClientRect();
        return {
          name: element.getAttribute("aria-label") || element.textContent,
          left,
          right,
          top,
          bottom,
          width,
          height,
        };
      })
      .filter((rect) => rect.width > 0 && rect.height > 0)
  );
  expect(controls.length).toBeGreaterThanOrEqual(minimum);
  for (const [index, control] of controls.entries()) {
    expect(control.left, `${control.name} left edge`).toBeGreaterThanOrEqual(0);
    expect(control.right, `${control.name} right edge`).toBeLessThanOrEqual(width);
    for (const other of controls.slice(index + 1)) {
      const overlapWidth =
        Math.min(control.right, other.right) - Math.max(control.left, other.left);
      const overlapHeight =
        Math.min(control.bottom, other.bottom) - Math.max(control.top, other.top);
      expect(
        overlapWidth > 1 && overlapHeight > 1,
        `${control.name} overlaps ${other.name}`
      ).toBe(false);
    }
  }
}

for (const width of [320, 390, 768, 1280]) {
  test(`landing headers keep controls reachable without overlap at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    for (const surface of surfaces) {
      const bootstrap = page.waitForResponse(/\/bytebase\.v1\.ActuatorService\/GetActuatorInfo(?:\?|$)/);
      await page.goto(`${env.baseURL}${pathFor(surface)}`);
      await (await bootstrap).finished();
      const header = surface === "sql-editor"
        ? page.getByRole("banner")
        : page.locator('[data-label="bb-dashboard-header"]');
      if (surface === "project") {
        await expect(page.getByRole("heading", { name: projectTitle, exact: true })).toBeVisible();
      }
      if (surface === "project" && width >= 768) {
        await expect(page.getByRole("complementary").getByTitle(projectTitle, { exact: true })).toBeVisible();
      } else if (surface === "project" || surface === "sql-editor") {
        await expect(header.getByTitle(projectTitle, { exact: true })).toBeVisible();
      }
      if (surface === "sql-editor") {
        await expect(page.getByRole("button", { name: "Home", exact: true })).toHaveCount(0);
        await expect(page.getByRole("button", { name: "Add", exact: true })).toHaveCount(0);
        await expect(page.locator("[data-tab-id]")).toHaveCount(0);
        await expect(page.getByRole("button", { name: "Open mobile sidebar", exact: true })).toHaveCount(0);
      }
      await expectHeaderToFit(header, width, width >= 768 && surface !== "sql-editor" ? 1 : 2);
    }
  });
}

test("the mobile header keeps touch targets and preserves a project draft across breakpoints", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${env.baseURL}/${env.project}/issues`);
  const bar = page.locator('[data-label="bb-dashboard-header"]');
  const picker = bar.getByRole("button", { name: "Select project" });
  for (const target of [
    bar.getByRole("button", { name: "Open mobile sidebar" }),
    picker,
    bar.getByRole("link", { name: "SQL Editor" }),
    bar.getByRole("button", { name: "Agent" }),
  ]) {
    await expectPhoneTarget(target);
  }
  await picker.click();
  await page.getByRole("button", { name: "New Project" }).click();
  const title = page.locator("#create-project-title");
  await title.fill("Draft project");
  for (const width of [1024, 390]) {
    await page.setViewportSize({ width, height: 844 });
    await expect(
      bar.getByRole("button", { name: "Select project", includeHidden: true })
    ).toHaveCount(width < 768 ? 1 : 0);
    await expect(title).toBeVisible();
    await expect(title).toHaveValue("Draft project");
  }
});

for (const [path, group, child] of [
  ["/setting/general", "Settings", "General"],
  ["/:project/settings", "Manage", "Settings"],
] as const) {
  test(`mobile navigation respects a closed ${group} group on ${child} after reload`, async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 450 });
    await page.goto(env.baseURL + path.replace(":project", env.project));
    const opener = page.getByRole("button", { name: "Open mobile sidebar" });
    const drawer = page.getByRole("dialog", { name: "Navigation" });
    const toggle = drawer.getByRole("button", { name: group, exact: true });
    const current = drawer.getByRole("link", { name: child, exact: true });
    await opener.click();
    await expect(current).toBeInViewport({ ratio: 1 });
    await toggle.click();
    await expect(toggle).toHaveAttribute("aria-expanded", "false");
    await page.keyboard.press("Escape");
    await expect(opener).toBeFocused();
    await page.reload();
    await opener.click();
    await expect(toggle).toHaveAttribute("aria-expanded", "false");
    await expect(toggle).toHaveAccessibleDescription(child);
    await expect(toggle).toBeInViewport({ ratio: 1 });
    await expect(current).toHaveCount(0);
    await toggle.click();
    await expect(current).toHaveAttribute("aria-current", "page");
    await expect(current).toBeInViewport({ ratio: 1 });
  });
}

test("closing mobile navigation on desktop resize also closes its project picker", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${env.baseURL}/landing`);
  await page.getByRole("button", { name: "Open mobile sidebar", exact: true }).click();
  const navigation = page.getByRole("dialog", { name: "Navigation", exact: true });
  await navigation.getByRole("button", { name: "Select project", exact: true }).click();
  const allProjects = page.getByRole("tab", { name: "All", exact: true });
  await expect(allProjects).toBeVisible();
  await page.setViewportSize({ width: 1280, height: 844 });
  await expect(navigation).not.toBeVisible();
  await expect(allProjects).not.toBeVisible();
});

for (const surface of surfaces) {
  test(`${surface} mobile navigation contains and restores keyboard focus`, async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`${env.baseURL}${pathFor(surface)}`);
    const opener = page.getByRole("button", {
      name: surface === "sql-editor" ? "Open saved query" : "Open mobile sidebar",
      exact: true,
    });
    const navigation = page.getByRole("dialog", { name: "Navigation", exact: true });
    await expect(opener).toBeVisible();
    await expect(navigation).not.toBeVisible();
    await opener.click();
    await expect(navigation).toBeVisible();
    await expect.poll(() => navigation.evaluate((node) => node.contains(document.activeElement))).toBe(true);
    for (let step = 0; step < 25; step++) {
      await page.keyboard.press("Tab");
      await expect.poll(() => navigation.evaluate((node) => node.contains(document.activeElement))).toBe(true);
    }
    await page.keyboard.press("Escape");
    await expect(navigation).not.toBeVisible();
    await expect(opener).toBeFocused();
    await page.keyboard.press("Tab");
    const hiddenFocus = await page.evaluate(() => {
      const element = document.activeElement;
      if (!element || element === document.body) return false;
      const rect = element.getBoundingClientRect();
      return rect.right <= 0 || rect.left >= innerWidth || element.closest("[inert]") !== null;
    });
    expect(hiddenFocus).toBe(false);
  });
}

test("project and workspace Issues share the desktop preference without changing the phone drawer", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`${env.baseURL}/${projectName}/issues`);
  const sidebar = page.getByRole("complementary");
  const hide = page.getByRole("button", { name: "Hide sidebar" });
  const show = page.getByRole("button", { name: "Show sidebar" });
  await expect(
    sidebar.getByRole("link", { name: "Issues", exact: true })
  ).toHaveAttribute("aria-current", "page");
  await expect(sidebar.getByRole("link", { name: "My Issues" })).toBeVisible();
  await hide.press("Enter");
  await expect(show).toBeFocused();
  await expect(sidebar).not.toBeVisible();
  await page.reload();
  await expect(show).toBeVisible();
  await page.setViewportSize({ width: 390, height: 600 });
  await page.getByRole("button", { name: "Open mobile sidebar" }).click();
  const drawer = page.getByRole("dialog", { name: "Navigation" });
  await expect(drawer).toHaveCSS("width", "304px");
  const switcher = drawer.getByRole("button", { name: "Select project" });
  await switcher.click();
  await expect(
    page.getByRole("tab", { name: "All", exact: true })
  ).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(switcher).toBeFocused();
  await drawer.getByRole("link", { name: "My Issues" }).click();
  await expect(drawer).not.toBeVisible();
  await page.setViewportSize({ width: 1440, height: 900 });
  await show.press("Enter");
  await expect(hide).toBeFocused();
  await expect(
    sidebar.getByRole("link", { name: "My Issues" })
  ).toHaveAttribute("aria-current", "page");
  const resources = await sidebarRowGeometry(
    sidebar.getByRole("button", { name: "Resources" })
  );
  const admin = await sidebarRowGeometry(
    sidebar.getByRole("button", { name: "IAM & Admin" })
  );
  expect(admin).toEqual(resources);
});

test("canceling navigation preserves unsaved settings and the active workspace destination", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 720 });
  await page.goto(`${env.baseURL}/setting/general`);
  const field = page.locator("#external-url").getByRole("textbox");
  await field.fill("https://console.example.com");
  const navigation = page.getByRole("navigation", {
    name: "Navigation",
    exact: true,
  });
  const dialog = page.waitForEvent("dialog").then(async (prompt) => {
    const message = prompt.message();
    await prompt.dismiss();
    return message;
  });
  await navigation.getByRole("link", { name: "Projects", exact: true }).click();
  expect(await dialog).toMatch(/leave without saving/i);
  await expect(page).toHaveURL(`${env.baseURL}/setting/general`);
  await expect(field).toHaveValue("https://console.example.com");
  await expect(
    navigation.getByRole("link", { name: "General" })
  ).toHaveAttribute("aria-current", "page");
});

test("manual group choices survive deep links and desktop to drawer changes", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(env.baseURL + "/setting/general");
  const nav = page.getByRole("navigation", { name: "Navigation", exact: true });
  const settings = nav.getByRole("button", { name: "Settings", exact: true });
  await expect(nav.locator("button[aria-expanded=true]")).toHaveCount(6);
  await settings.click();
  await expect(settings).toHaveAccessibleDescription("General");
  await page.goto(env.baseURL + "/projects");
  await expect(settings).toHaveAttribute("aria-expanded", "false");
  await expect(settings).not.toHaveAttribute("aria-description");
  await page.goto(env.baseURL + "/setting/general");
  await expect(settings).toHaveAttribute("aria-expanded", "false");
  await page.setViewportSize({ width: 390, height: 600 });
  await page.getByRole("button", { name: "Open mobile sidebar" }).click();
  await expect(settings).toHaveAccessibleDescription("General");
  await settings.click();
  await page.keyboard.press("Escape");
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(nav.getByRole("link", { name: "General", exact: true })).toHaveAttribute("aria-current", "page");
});

for (const width of [390, 1440]) {
  test(`dashboard and editor share a scoped picker at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    for (const editor of [false, true]) {
      await page.goto(env.baseURL + (editor ? "/sql-editor/" : "/") + env.project);
      const picker = page.getByRole("button", { name: "Select project", exact: true });
      await expect(picker).toHaveCount(1);
      await picker.press("Enter");
      const dialog = page.getByRole("dialog").filter({ has: page.getByRole("tab", { name: "All", exact: true }) });
      await expect(dialog.getByRole("textbox", { name: "Search" })).toBeVisible();
      await expect(dialog.getByRole("button", { name: "Switch workspace" })).toHaveCount(0);
      await page.keyboard.press("Escape");
      await expect(picker).toBeFocused();
      await picker.press("Space");
      await dialog.getByRole(editor ? "button" : "link", { name: "All projects", exact: true }).click();
      await expect(page).toHaveURL(env.baseURL + (editor ? "/sql-editor" : "/projects"));
    }
  });
}

for (const [width, height] of [[320, 568], [390, 410], [667, 375], [767, 600], [768, 600], [1440, 900]]) {
  test(`scope picker keeps the plan and paging visible at ${width}x${height}`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    const title = "Development environments and database administration workspace";
    await page.route("**/bytebase.v1.WorkspaceService/GetWorkspace*", async (route) => {
      const response = await route.fetch();
      const binary = response.headers()["content-type"]?.includes("application/proto");
      const workspace = binary
        ? fromBinary(WorkspaceSchema, await response.body())
        : fromJsonString(WorkspaceSchema, await response.text());
      workspace.title = title;
      await route.fulfill({
        response,
        body: binary ? Buffer.from(toBinary(WorkspaceSchema, workspace)) : toJsonString(WorkspaceSchema, workspace),
      });
    });
    const projects = JSON.stringify({
      projects: Array.from({ length: 50 }, (_, i) => ({ name: `projects/team-${i}`, title: `Team ${i}`, state: "ACTIVE" })),
      nextPageToken: "more",
    });
    await page.route("**/bytebase.v1.ProjectService/SearchProjects*", (route) => {
      const binary = route.request().headers()["content-type"]?.includes("application/proto");
      return route.fulfill({
        contentType: binary ? "application/proto" : "application/json",
        body: binary ? Buffer.from(toBinary(SearchProjectsResponseSchema, fromJsonString(SearchProjectsResponseSchema, projects))) : projects,
      });
    });
    for (const editor of [false, true]) {
      await page.goto(env.baseURL + (editor ? "/sql-editor/" : "/") + env.project);
      if (!editor && width < 768) await page.getByRole("button", { name: "Open mobile sidebar" }).click();
      await page.getByRole("button", { name: "Select project", exact: true }).click();
      const picker = page.getByRole("dialog").filter({ has: page.getByRole("tab", { name: "All", exact: true }) }).last();
      await picker.getByRole("tab", { name: "All", exact: true }).click();
      const results = picker.getByRole("tabpanel", { name: "All", exact: true });
      const more = results.getByRole("button", { name: "Load more" });
      await expect(more).toBeVisible();
      await expect(picker.getByText(title, { exact: true })).toBeVisible();
      const badge = picker.getByText("Enterprise", { exact: true });
      await expect(badge).toBeVisible();
      await page.evaluate(() => document.fonts.ready);
      expect.soft(await badge.evaluate((node) => {
        const range = document.createRange();
        range.selectNodeContents(node);
        return range.getClientRects().length;
      })).toBe(1);
      await expect.soft(results.getByRole("columnheader", { name: "ID", exact: true })).toHaveCount(width < 768 ? 0 : 1);
      await expect.soft(results.getByText("team-0", { exact: true }).filter({ visible: true })).toBeInViewport({ ratio: 1 });
      await expect.soft(more).toBeInViewport({ ratio: 1 });
      expect.soft(await picker.evaluate((node) => node.scrollHeight - node.clientHeight)).toBeLessThanOrEqual(1);
    }
  });
}

async function expectPhoneTarget(target: Locator) {
  await expect(target).toBeVisible();
  const box = await target.boundingBox();
  expect(box!.height).toBeGreaterThanOrEqual(44);
  expect(box!.width).toBeGreaterThanOrEqual(44);
}

test("phone project search preserves the filter on retry and sizes both recovery actions", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${env.baseURL}/${projectName}/issues`);
  await page.getByRole("button", { name: "Select project", exact: true }).click();
  const picker = page.getByRole("dialog").filter({ has: page.getByRole("tab", { name: "All", exact: true }) });
  await picker.getByRole("tab", { name: "All", exact: true }).click();
  const results = picker.getByRole("tabpanel", { name: "All", exact: true });
  const project = results.getByRole("button", { name: projectTitle, exact: true });
  await expect(project).toBeVisible();
  const search = picker.getByRole("textbox", { name: "Search" });
  let fail = true;
  await page.route("**/bytebase.v1.ProjectService/SearchProjects*", (route) =>
    fail ? route.fulfill({ status: 503, json: { code: "unavailable", message: "Unavailable" } }) : route.continue()
  );
  await search.fill("Landing navigation");
  const retry = results.getByRole("button", { name: "Retry" });
  await expectPhoneTarget(retry);
  fail = false;
  await retry.click();
  await expect(retry).toBeHidden();
  await expect(search).toHaveValue("Landing navigation");
  await expect(project).toBeVisible();
  await search.fill("no-matching-project-for-navigation");
  const clear = results.getByRole("button", { name: "Clear", exact: true });
  await expectPhoneTarget(clear);
  await clear.click();
  await expect(search).toHaveValue("");
  await expect(project).toBeVisible();
});

test("phone account menus have touch-sized actions in both shells", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 600 });
  for (const editor of [false, true]) {
    await page.goto(`${env.baseURL}${editor ? "/sql-editor" : "/landing"}`);
    if (!editor) await page.getByRole("button", { name: "Open mobile sidebar" }).click();
    const shell = editor ? page.getByRole("banner") : page.getByRole("dialog", { name: "Navigation" });
    const account = shell.locator('button[aria-haspopup="menu"]');
    await expectPhoneTarget(account);
    await account.click();
    const menu = page.getByRole("menu");
    await expect(menu.getByRole("menuitem", { name: "Logout" })).toBeVisible();
    for (const item of await menu.getByRole("menuitem").all()) await expectPhoneTarget(item);
    await page.keyboard.press("Escape");
    await expect(account).toBeFocused();
  }
});

test("the phone setup step and its SQL Editor action both open the same database in a new tab", async ({ page }) => {
  const { workspace } = await env.api.getActuatorInfo();
  // The guide uses the first project, which may otherwise belong to a concurrent test.
  const projects = JSON.stringify({ projects: [await env.api.getProject(env.project)] });
  await page.route("**/bytebase.v1.ProjectService/ListProjects*", (route) => {
    const binary = route.request().headers()["content-type"]?.includes("application/proto");
    return route.fulfill({
      contentType: binary ? "application/proto" : "application/json",
      body: binary
        ? Buffer.from(toBinary(ListProjectsResponseSchema, fromJsonString(ListProjectsResponseSchema, projects)))
        : projects,
    });
  });
  await page.addInitScript(({ scenario, usage, progress }) => {
    localStorage.setItem(scenario, JSON.stringify("query-data"));
    localStorage.setItem(usage, JSON.stringify("team"));
    localStorage.removeItem(progress);
  }, {
    scenario: storageKeyWorkspaceSetupGuideScenario(workspace, env.adminEmail),
    usage: storageKeyWorkspaceSetupGuideWorkspaceUsage(workspace, env.adminEmail),
    progress: storageKeyIntroState(workspace, env.adminEmail),
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${env.baseURL}/${env.project}/databases`);
  const guide = page.getByTestId("workspace-setup-guide");
  const action = guide.getByTestId("active-action");
  await expect(action).toHaveAttribute("href", /\/sql-editor\/projects\/.+\/instances\/.+\/databases\//);
  const destination = new URL((await action.getAttribute("href"))!, env.baseURL);
  for (const control of [guide.getByTestId("compact-active-step"), action]) {
    await expectPhoneTarget(control);
    await expect(control).toHaveAccessibleDescription("Open in new tab");
    const tab = page.context().waitForEvent("page");
    const request = page.context().waitForEvent("request", (r) =>
      r.isNavigationRequest() && r.url().startsWith(env.baseURL + "/sql-editor/")
    );
    await control.click();
    const editor = await tab;
    expect((await request).url()).toBe(destination.href);
    await editor.close();
    await expect(page).toHaveURL(`${env.baseURL}/${env.project}/databases`);
  }
});
