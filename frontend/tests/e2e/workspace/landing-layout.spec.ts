import { create, fromBinary, fromJsonString, toBinary, toJsonString } from "@bufbuild/protobuf";
import { expect, test, type Locator, type Page } from "@playwright/test";
import { ActuatorInfoSchema } from "../../../src/types/proto-es/v1/actuator_service_pb";
import { ListProjectsResponseSchema, SearchProjectsResponseSchema } from "../../../src/types/proto-es/v1/project_service_pb";
import { ListWorkspacesResponseSchema, WorkspaceSchema } from "../../../src/types/proto-es/v1/workspace_service_pb";
import {
  storageKeyIntroState,
  storageKeyRecentVisit,
  storageKeyRecentProjects,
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
    const actions = page.getByRole("main").getByRole("group", { name: "Actions", exact: true });
    const bar = page.locator('[data-label="bb-dashboard-header"]');
    await expect(bar.getByText(projectName, { exact: true })).toBeVisible();
    await expect(page.getByRole("main").getByText(projectName, { exact: true })).toHaveCount(0);
    const query = actions.getByRole("link", { name: "Query a database", exact: true });
    const change = actions.getByRole("link", { name: "Change a database", exact: true });
    await expect(query).toHaveAttribute("href", `/sql-editor/${projectName}`);
    await expect(change).toHaveAttribute("href", `/${projectName}/plans/create`);
    await expectHeaderToFit(actions, width);

    const work = page.getByRole("region", { name: "Your active issues", exact: true });
    const databases = page.getByRole("region", { name: "Databases", exact: true });
    const setup = page.getByRole("region", { name: "Next step", exact: true });
    const connect = setup.getByRole("link", { name: "Connect an instance", exact: true });
    await expect(connect).toBeVisible();
    if (width < 768) {
      const title = setup.getByRole("heading", { name: "Connect an instance", exact: true });
      expect((await connect.boundingBox())!.y).toBeGreaterThan((await title.boundingBox())!.y);
      await expectCompactTarget(connect, 28);
      await expectCompactTarget(query, 32);
      await expectCompactTarget(change, 32);
    }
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
      const actions = page.getByRole("main").getByRole("group", { name: "Actions", exact: true });
      await expect(actions.getByRole("link", { name: "Query a database", exact: true })).toHaveCount(reader.query ? 1 : 0);
      await expect(actions.getByRole("link", { name: "Change a database", exact: true })).toHaveCount(reader.change ? 1 : 0);
      await page.getByRole("button", { name: "Select project", exact: true }).click();
      await expect(page.getByRole("dialog", { name: "Select project" }).getByRole("textbox", { name: "Search" })).toBeFocused();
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
    await expect(navigation.getByRole("link", { name: "SQL Editor" })).toHaveCount(0);
    for (const name of ["Home", "Issues"]) {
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

async function expectHeaderToFit(header: Locator, width: number) {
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
  expect(controls.length).toBeGreaterThanOrEqual(2);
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
      } else {
        const editor = header.getByRole("link", { name: "SQL Editor", exact: true });
        await expect(editor).toHaveAttribute("target", "_blank");
        await expect(editor.locator("svg")).toHaveCount(1);
        await expect(editor).toHaveText(width < 1024 ? "" : "SQL Editor");
        await expect(header.getByRole("button", { name: "Agent", exact: true })).toBeVisible();
        if (width < 1024) {
          await header.getByRole("button", { name: "Agent", exact: true }).press("Shift+Tab");
          await expect(editor).toBeFocused();
          await expect(page.getByRole("tooltip")).toContainText("Open in new tab");
          await page.keyboard.press("Escape");
        }
        if (surface === "project" || surface === "workspace") {
          await expect(header.getByRole("heading", { level: 1 })).toHaveAccessibleName(
            surface === "project" ? projectTitle : "Default workspace"
          );
          await expect(page.getByRole("main").getByRole("heading", {level: 1})).toHaveCount(0);
        }
      }
      await expectHeaderToFit(header, width);
    }
  });
}

for (const width of [390, 1440]) {
  test(`dashboard titles appear once above the page content at ${width}px`, async ({page}) => {
    await page.setViewportSize({width, height: 844});
    const bar = page.locator('[data-label="bb-dashboard-header"]');
    const main = page.getByRole("main");
    await page.goto(`${env.baseURL}/integration/mcp`);
    await expect(bar.getByRole("heading", { level: 1 })).toHaveText("MCP");
    await expect(main.getByRole("heading", { name: "Access policy", level: 2 })).toBeVisible();
    await expect(main.getByText(/Connect AI tools to Bytebase/)).toBeVisible();
    await expect(main.getByText("MCP Integration", { exact: true })).toHaveCount(0);

    await page.goto(`${env.baseURL}/${projectName}/gitops`);
    await expect(bar.getByRole("link", {name: "Releases"})).toHaveAttribute("href", `/${projectName}/releases`);
    await expect(bar.getByRole("heading", {level: 1})).toContainText("GitOps setup");
    await expect(main.getByRole("heading", {level: 1})).toHaveCount(0);
    await expect(main.getByRole("link", {name: "Back to Releases"})).toHaveCount(0);
    await expectHeaderToFit(bar, width);
  });
}

async function expectCompactTarget(target: Locator, height: number) {
  await target.scrollIntoViewIfNeeded();
  await expect(target).toHaveCSS("height", `${height}px`);
  // The visible outline is smaller than the hit area. Test the actual recipient.
  expect(await target.evaluate((element) => {
    const { x, y, width, height } = element.getBoundingClientRect();
    const edges = [-22, 0, 21];
    return edges.every(dx => edges.every(dy => element.contains(document.elementFromPoint(
      Math.round(x + width / 2) + dx,
      Math.round(y + height / 2) + dy
    ))));
  })).toBe(true);
}

for (const width of [390, 1440]) {
  test(`Workspace Home keeps alert actions below the copy and shortcuts separate at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.addInitScript(({ key, path }) => {
      localStorage.setItem(key, JSON.stringify([path]));
    }, { key: storageKeyRecentVisit("", env.adminEmail), path: `/${projectName}` });
    await page.goto(`${env.baseURL}/landing`);
    const main = page.getByRole("main");
    const alert = main.getByRole("region", { name: "Set up AI Assistant" });
    const configure = alert.getByRole("link", { name: "Configure AI" });
    await expect(configure).toBeVisible();
    const copy = (await alert.locator("p").boundingBox())!;
    const action = (await configure.boundingBox())!;
    expect(action.x).toBeCloseTo(copy.x, 0);
    expect(action.y).toBeGreaterThanOrEqual(copy.y + copy.height);

    const title = main.getByRole("heading", { name: "Your quick links" });
    const section = main.locator("section").filter({ has: page.getByRole("heading", { name: "Your quick links" }) });
    const last = main.getByRole("link", { name: `Last visit: ${projectTitle}` });
    await expect(last).toBeVisible();
    const shortcuts = section.getByRole("group", { name: "Your quick links" });
    await expect(shortcuts).toHaveCSS("gap", "12px");
    const tiles = shortcuts.getByRole("link").or(shortcuts.getByRole("button"));
    await expect(tiles.first()).toHaveCSS("border-top-width", "1px");
    if (width < 768) {
      expect((await last.boundingBox())!.y).toBeGreaterThan((await title.boundingBox())!.y);
      await expectCompactTarget(configure, 28);
      await expectCompactTarget(section.getByRole("button", { name: "Customize" }), 28);
    }
  });
}

async function mockHomeActuator(page: Page, overrides: { aiEnabled?: boolean; saas?: boolean; userCountInIam?: number }) {
  await page.route("**/bytebase.v1.ActuatorService/GetActuatorInfo*", async route => {
    const response = await route.fetch();
    const json = response.headers()["content-type"]?.includes("json");
    const info = json
      ? fromJsonString(ActuatorInfoSchema, await response.text())
      : fromBinary(ActuatorInfoSchema, await response.body());
    Object.assign(info, overrides);
    await route.fulfill({
      response,
      body: json ? toJsonString(ActuatorInfoSchema, info) : Buffer.from(toBinary(ActuatorInfoSchema, info)),
    });
  });
}

test("phone Home keeps the prompt and Send targets clear of the editor", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await mockHomeActuator(page, { aiEnabled: true, saas: true });
  await page.goto(`${env.baseURL}/landing`);
  const composer = page.getByRole("main").locator("[data-agent-composer]");
  const input = composer.getByRole("textbox");
  await input.fill("Show my open issues");
  const starter = composer.getByTestId("landing-starter-primary");
  const send = composer.getByRole("button", { name: "Send" });
  await expectCompactTarget(starter, 28);
  await expectCompactTarget(send, 28);
  const field = (await input.boundingBox())!;
  const action = (await send.boundingBox())!;
  const scope = (await composer.locator("[data-agent-composer-footer] span[title]").first().boundingBox())!;
  expect(scope.y + scope.height / 2).toBeCloseTo(action.y + action.height / 2, 0);
  expect((await starter.boundingBox())!.y + 28 + 8).toBeLessThanOrEqual(field.y);
  expect(action.y - 8).toBeGreaterThanOrEqual(field.y + field.height);
});

test("Project Home fits the Spanish placeholder without expanding typed drafts", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("bb.language", JSON.stringify("es-ES")));
  await mockHomeActuator(page, { aiEnabled: true, saas: true });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${env.baseURL}/${projectName}`);
  const input = page.getByRole("main").locator("[data-agent-composer] textarea");
  await expect(input).toHaveAttribute("placeholder", /Pregunta sobre este proyecto/);
  await page.evaluate(() => document.fonts.ready);
  for (const width of [390, 320, 1440, 390]) {
    await page.setViewportSize({ width, height: 900 });
    await expect.poll(() => input.evaluate(el => el.scrollHeight - el.clientHeight)).toBe(0);
    if (width === 1440) await expect(input).toHaveCSS("height", "48px");
  }
  await input.fill("Draft\n".repeat(10));
  await expect(input).toHaveCSS("height", "48px");
  await input.clear();
  await expect.poll(() => input.evaluate(el => el.scrollHeight - el.clientHeight)).toBe(0);
});

test("the mobile header keeps touch targets and preserves a project draft across breakpoints", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${env.baseURL}/${env.project}/issues`);
  const bar = page.locator('[data-label="bb-dashboard-header"]');
  const picker = bar.getByRole("button", { name: "Select project" });
  for (const target of [
    bar.getByRole("button", { name: "Open mobile sidebar" }),
    picker,
  ]) {
    await expectPhoneTarget(target);
  }
  for (const target of [
    bar.getByRole("link", { name: "SQL Editor" }),
    bar.getByRole("button", { name: "Agent" }),
  ]) {
    await expect(target).toHaveCSS("width", "28px");
    await expectCompactTarget(target, 28);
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
  const allProjects = page.getByRole("dialog", { name: "Select project", exact: true });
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
  const editor = page.locator('[data-label="bb-dashboard-header"]').getByRole("link", { name: "SQL Editor" });
  await expect(editor).toHaveAttribute("href", `/sql-editor/${projectName}`);
  await hide.press("Enter");
  await expect(show).toBeFocused();
  await expect(editor).toHaveAttribute("href", `/sql-editor/${projectName}`);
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
    page.getByRole("dialog", { name: "Select project", exact: true })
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
      const lines = picker.locator("span[title]");
      await expect(lines).toHaveText(editor || width >= 768
        ? ["Default workspace", "Sample Project"] : ["Sample Project"]);
      const projectHeight = (await picker.boundingBox())!.height;
      await picker.press("Enter");
      const dialog = page.getByRole("dialog", { name: "Select project", exact: true });
      const search = dialog.getByRole("textbox", { name: "Search" });
      await expect(search).toBeFocused();
      const focusStyle = () => search.evaluate((input) => {
        const row = getComputedStyle(input.closest(".field-group")!);
        return [row.outlineStyle, row.borderBottomWidth, row.boxShadow.includes("inset")];
      });
      await expect.poll(focusStyle).toEqual(["none", "1px", true]);
      await search.click();
      await expect.poll(focusStyle).toEqual(["none", "1px", false]);
      await expect(dialog.getByRole("button", { name: "Switch workspace" })).toHaveCount(0);
      await page.keyboard.press("Escape");
      await expect(picker).toBeFocused();
      await picker.press("Space");
      await expect(search).toBeFocused();
      await expect.poll(focusStyle).toEqual(["none", "1px", true]);
      await expect(dialog.getByRole("link")).toHaveCount(0);
      if (editor) {
        await dialog.getByRole("button", { name: "SQL Editor home", exact: true }).click();
        await expect(page).toHaveURL(env.baseURL + "/sql-editor");
      } else {
        await expect(dialog.getByRole("button", { name: "SQL Editor home" })).toHaveCount(0);
        await page.goto(env.baseURL + "/landing");
        if (width < 768) {
          await expect(picker).toHaveText("Default workspace");
          await page.getByRole("button", { name: "Open mobile sidebar" }).click();
        }
      }
      await expect(lines).toHaveText(["Workspace", "Default workspace"]);
      if (editor || width >= 768) {
        expect((await picker.boundingBox())!.height).toBe(projectHeight);
      }
    }
  });
}

async function addWorkspaceChoice(page: Page) {
  await page.route("**/bytebase.v1.WorkspaceService/ListWorkspaces*", async (route) => {
    const response = await route.fetch();
    const binary = response.headers()["content-type"]?.includes("application/proto");
    const schema = ListWorkspacesResponseSchema;
    const list = binary ? fromBinary(schema, await response.body()) : fromJsonString(schema, await response.text());
    list.workspaces.push(create(WorkspaceSchema, { name: "workspaces/second", title: "Second workspace" }));
    await route.fulfill({ response, body: binary ? Buffer.from(toBinary(schema, list)) : toJsonString(schema, list) });
  });
}

for (const [width, height] of [[320, 568], [390, 410], [667, 375], [767, 600], [768, 600], [1440, 900]]) {
  test(`scope picker keeps search and actions pinned while loading more at ${width}x${height}`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await addWorkspaceChoice(page);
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
    let nextPage = false;
    const firstPage = JSON.stringify({
      projects: Array.from({ length: 50 }, (_, i) => ({ name: `projects/team-${i}`, title: `Team ${i}`, state: "ACTIVE" })),
      nextPageToken: "more",
    });
    await page.route("**/bytebase.v1.ProjectService/SearchProjects*", (route) => {
      const projects = nextPage
        ? JSON.stringify({ projects: [{ name: "projects/team-50", title: "Team 50", state: "ACTIVE" }] })
        : firstPage;
      const binary = route.request().headers()["content-type"]?.includes("application/proto");
      return route.fulfill({
        contentType: binary ? "application/proto" : "application/json",
        body: binary ? Buffer.from(toBinary(SearchProjectsResponseSchema, fromJsonString(SearchProjectsResponseSchema, projects))) : projects,
      });
    });
    for (const editor of [false, true]) {
      nextPage = false;
      await page.goto(env.baseURL + (editor ? "/sql-editor/" : "/") + env.project);
      if (!editor && width < 768) await page.getByRole("button", { name: "Open mobile sidebar" }).click();
      await page.getByRole("button", { name: "Select project", exact: true }).click();
      const picker = page.getByRole("dialog", { name: "Select project", exact: true });

      const results = picker.getByRole("group", { name: "All projects", exact: true });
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
      const action = picker.getByRole("button", { name: editor ? "SQL Editor home" : "Switch workspace" });
      const search = picker.getByRole("textbox", { name: "Search" });
      await expect(action).toBeInViewport({ ratio: 1 });
      await expect(results.getByText("team-0", { exact: true })).toBeInViewport({ ratio: 1 });
      nextPage = true;
      await more.scrollIntoViewIfNeeded();
      await expect(results.getByRole("button", { name: "Team 50", exact: true })).toBeVisible();
      await expect(more).toHaveCount(0);
      const last = results.getByRole("button", { name: "Team 50", exact: true });
      await last.scrollIntoViewIfNeeded();
      await expect(last).toBeInViewport({ ratio: 1 });
      const change = picker.getByRole("button", { name: "Switch workspace" });
      await change.click();
      await page.keyboard.press("Escape");
      await expect(change).toBeFocused();
      await expect(last).toBeInViewport({ ratio: 1 });
      await expect(results.getByText("team-0", { exact: true })).not.toBeInViewport();
      await expect(search).toBeInViewport({ ratio: 1 });
      await expect(action).toBeInViewport({ ratio: 1 });
      expect.soft(await picker.evaluate((node) => node.scrollHeight - node.clientHeight)).toBeLessThanOrEqual(1);
    }
  });
}

for (const width of [390, 1440]) {
  test(`workspace view returns to the filtered picker at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await addWorkspaceChoice(page);
    for (const editor of [false, true]) {
      await page.goto(env.baseURL + (editor ? "/sql-editor/" : "/") + env.project);
      if (!editor && width < 768) await page.getByRole("button", { name: "Open mobile sidebar" }).click();
      const trigger = page.getByRole("button", { name: "Select project", exact: true });
      await trigger.press("Enter");
      const picker = page.getByRole("dialog", { name: "Select project", exact: true });
      const search = picker.getByRole("textbox", { name: "Search" });
      await expect(search).toBeFocused();
      const change = picker.getByRole("button", {name:"Switch workspace"});
      expect((await change.boundingBox())!.y).toBeLessThan((await search.boundingBox())!.y);
      await search.fill("landing-navigation");
      await expect(picker.getByRole("button", { name: projectTitle })).toBeVisible();
      await expect(picker.getByRole("radiogroup")).toHaveCount(0);
      for (const escape of [false, true]) {
        await change.click();
        const choices = page.getByRole("dialog", { name: "Switch workspace" });
        const back = choices.getByRole("button", { name: "Back", exact: true });
        await expect(back).toBeFocused();
        await expect(choices.getByRole("button", { name: /Second workspace/ })).toBeInViewport({ ratio: 1 });
        await expect(choices.getByRole("button", { name: /Enterprise/ })).toHaveCount(1);
        await expect(choices.getByRole("button", { name: /Second workspace/ })).not.toContainText("Enterprise");
        await expect(picker).toBeHidden();
        if (escape) await page.keyboard.press("Escape");
        else await back.click();
        await expect(change).toBeFocused();
        await expect(search).toHaveValue("landing-navigation");
      }
      await page.keyboard.press("Escape");
      await expect(trigger).toBeFocused();
    }
  });
}

async function expectPhoneTarget(target: Locator) {
  await expect(target).toBeVisible();
  const box = await target.boundingBox();
  expect(box!.height).toBeGreaterThanOrEqual(44);
  expect(box!.width).toBeGreaterThanOrEqual(44);
}

test.describe("project picker segments", () => {
  test.use({ hasTouch: true });

  for (const surface of ["dashboard", "sql-editor"]) {
    test(`${surface} uses touch targets on phones and compact segments on desktop`, async ({ page }) => {
      await page.addInitScript(({ key, project }) => {
        localStorage.setItem(key, JSON.stringify([project]));
      }, { key: storageKeyRecentProjects("", env.adminEmail), project: projectName });

      const path = surface === "dashboard" ? `/${projectName}` : `/sql-editor/${projectName}`;
      for (const width of [390, 767, 768]) {
        await page.setViewportSize({ width, height: 600 });
        await page.goto(env.baseURL + path);
        await page.getByRole("button", { name: "Select project", exact: true }).tap();
        const picker = page.getByRole("dialog", { name: "Select project", exact: true });
        const segments = picker.getByRole("radiogroup");
        if (width >= 768) await expect(segments).toHaveCSS("height", "32px");

        // The visible label is the hit area; the radio itself is visually hidden.
        for (const name of [/^All projects/, /^Recent$/]) {
          const radio = segments.getByRole("radio", { name });
          const target = segments.locator("label").filter({ hasText: name });
          if (width < 768) await expectPhoneTarget(target);
          await target.tap();
          await expect(radio).toBeChecked();
          await expect(picker.getByRole("group", { name })).toBeVisible();
        }
      }
    });
  }
});

test("phone project search preserves the filter on retry and sizes both recovery actions", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${env.baseURL}/${projectName}/issues`);
  await page.getByRole("button", { name: "Select project", exact: true }).click();
  const picker = page.getByRole("dialog", { name: "Select project", exact: true });

  const results = picker.getByRole("group", { name: "All projects", exact: true });
  const project = picker.getByRole("button", { name: projectTitle, exact: true });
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

async function useGuideProject(page: Page) {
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
}

test("completed phone onboarding keeps Dismiss beside the message", async ({ page }) => {
  const { workspace } = await env.api.getActuatorInfo();
  await useGuideProject(page);
  await mockHomeActuator(page, { userCountInIam: 1 });
  await page.addInitScript(({ scenario, usage, progress }) => {
    localStorage.removeItem(scenario);
    localStorage.removeItem(usage);
    localStorage.setItem(progress, JSON.stringify({ "workspace-setup-guide.database-explored": true }));
  }, {
    scenario: storageKeyWorkspaceSetupGuideScenario(workspace, env.adminEmail),
    usage: storageKeyWorkspaceSetupGuideWorkspaceUsage(workspace, env.adminEmail),
    progress: storageKeyIntroState(workspace, env.adminEmail),
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${env.baseURL}/landing`);
  const guide = page.getByTestId("workspace-home-getting-started");
  const message = guide.getByText("All steps completed", { exact: true });
  const dismiss = guide.getByRole("button", { name: "Dismiss guide" });
  await expect(message).toBeVisible();
  for (const width of [390, 320]) {
    await page.setViewportSize({ width, height: 844 });
    await expectCompactTarget(dismiss, 28);
    const box = (await dismiss.boundingBox())!;
    const label = (await message.boundingBox())!;
    expect(box.width).toBe(28);
    expect(box.x).toBeGreaterThan(label.x + label.width);
    expect(box.y + box.height / 2).toBeCloseTo(label.y + label.height / 2, 0);
  }
  await dismiss.focus();
  await page.keyboard.press("Enter");
  await expect(guide).toBeHidden();
});

test("the phone setup step and its SQL Editor action both open the same database in a new tab", async ({ page }) => {
  const { workspace } = await env.api.getActuatorInfo();
  await useGuideProject(page);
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
