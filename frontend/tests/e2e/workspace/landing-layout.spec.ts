import { expect, test, type Locator } from "@playwright/test";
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

    await query.click();
    await expect(page).toHaveURL(`${env.baseURL}/sql-editor/${projectName}`);
    await page.goto(`${env.baseURL}/${projectName}`);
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
    const reference = await sidebarRowGeometry(cicd);
    expect(reference.iconX).toBeDefined();
    expect(reference.iconWidth).toBeGreaterThan(0);
    for (const name of ["Home", "Issues", "Settings"]) {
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
      expect(Math.abs(geometry.labelX - reference.labelX), `${name} label rail`).toBeLessThanOrEqual(1);
      expect(Math.abs(geometry.iconX! - reference.iconX!), `${name} icon rail`).toBeLessThanOrEqual(1);
      expect(geometry.height, `${name} row height`).toBe(reference.height);
      await expect(childLinks.first()).toBeVisible();
      for (const child of await childLinks.all()) {
        const childGeometry = await sidebarRowGeometry(child);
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
  expect(controls.length).toBeGreaterThan(1);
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
      if ((surface === "project" && width >= 768) || surface === "sql-editor") {
        await expect(header.getByTitle(projectTitle, { exact: true })).toBeVisible();
      }
      if (surface === "sql-editor") {
        await expect(page.getByRole("button", { name: "Home", exact: true })).toHaveCount(0);
        await expect(page.getByRole("button", { name: "Add", exact: true })).toHaveCount(0);
        await expect(page.locator("[data-tab-id]")).toHaveCount(0);
        await expect(page.getByRole("button", { name: "Open mobile sidebar", exact: true })).toHaveCount(0);
      }
      await expectHeaderToFit(header, width);
    }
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

for (const surface of surfaces.filter((surface) => surface !== "issues")) {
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
