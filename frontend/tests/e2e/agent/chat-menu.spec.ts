import { expect, test, type Page } from "@playwright/test";
import { loadTestEnv } from "../framework/env";

const chatId = "agent-chat-menu-e2e";
const chatTitle = "Chat menu visibility";

async function openChatMenuFixture(page: Page) {
  const env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  const { workspace } = await env.api.getActuatorInfo();
  const workspaceId = workspace.split("/").at(-1)!;
  await page.addInitScript(
    ({ key, workspace, project, chatId, chatTitle }) => {
      const now = Date.now();
      localStorage.setItem(
        key,
        JSON.stringify({
          currentChatId: chatId,
          chats: [{
            id: chatId,
            title: chatTitle,
            context: project,
            workspaceName: workspace,
            createdTs: now,
            updatedTs: now,
            status: "idle",
            totalTokensUsed: 0,
            archived: false,
          }],
          messagesByChatId: {
            [chatId]: [{
              id: `${chatId}-answer`,
              chatId,
              role: "assistant",
              content: "Saved discussion for menu visibility checks.",
              createdTs: now,
            }],
          },
          pendingAskByChatId: {},
          draftsByChatId: {},
          queuedUserMessagesByChatId: {},
        })
      );
    },
    {
      key: `bb-agent-state-v3.${workspaceId.length}:${workspaceId}.${env.adminEmail}`,
      workspace,
      project: env.project,
      chatId,
      chatTitle,
    }
  );
  await page.goto(`${env.baseURL}/landing`);
  await page.getByRole("button", { name: "Agent", exact: true }).click();
  await expect(page.locator("[data-agent-window]")).toBeVisible();
  const title = page.getByRole("button", { name: chatTitle, exact: true });
  if ((await title.count()) === 0) {
    await page.getByRole("button", { name: "Chats", exact: true }).click();
  }
  await expect(title).toBeVisible();
  return {
    title,
    more: page.getByRole("button", { name: `More: ${chatTitle}`, exact: true }),
    menu: page.locator("[data-agent-dropdown-menu-content]"),
  };
}

test("restoring Agent by keyboard highlights controls, not the window", async ({
  page,
}) => {
  await openChatMenuFixture(page);
  const frame = page.getByRole("region", { name: "AI Assistant" });
  await frame.getByRole("button", { name: "Minimize" }).click();
  await expect(page.locator("button[data-agent-window]")).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(frame).toBeFocused();
  await expect(frame).toHaveCSS("outline-style", "none");

  const chats = frame.getByRole("button", { name: "Chats", exact: true });
  await page.keyboard.press("Tab");
  await expect(chats).toBeFocused();
  await expect(chats).not.toHaveCSS("box-shadow", "none");
});

test("Agent history hints keep the page stable and the archive button reachable", async ({
  page,
}) => {
  await openChatMenuFixture(page);
  const frame = page.getByRole("region", { name: "AI Assistant" });
  const archive = frame.getByRole("button", { name: "View archived chats" });
  const info = frame.getByRole("button", { name: "Chat history retention" });
  const geometry = () => archive.evaluate((button) => {
    const { x, y, bottom } = button.getBoundingClientRect();
    return { x, y, bottom, pageHeight: document.documentElement.scrollHeight };
  });
  const before = await geometry();

  await archive.hover();
  await expect(page.getByRole("tooltip", { name: "View archived chats" })).toBeVisible();
  expect(await geometry()).toEqual(before);

  await info.hover();
  const hint = page.getByRole("tooltip", { name: "Chat history retention" });
  await expect(hint).toBeVisible();
  expect(await geometry()).toEqual(before);
  const tooltip = await hint.boundingBox();
  const firstGroup = frame.locator("[data-agent-chat-group-header]").first();
  expect(tooltip!.y).toBeGreaterThanOrEqual(before.bottom);
  expect(tooltip!.y + tooltip!.height).toBeLessThanOrEqual(
    (await firstGroup.boundingBox())!.y
  );

  await archive.click();
  await expect(archive).toHaveAttribute("aria-expanded", "true");

  await info.click();
  await expect(page.getByRole("dialog", { name: "Chat history retention" })).toBeVisible();
  expect(await geometry()).toEqual(before);
});

test("desktop history survives a reload and a temporary mobile layout", async ({ page }) => {
  await page.setViewportSize({width:1440,height:900});
  await openChatMenuFixture(page);
  const sidebar = page.locator("[data-agent-chat-sidebar]");
  const chats = page.getByRole("button", { name:"Chats", exact:true });
  await expect(sidebar).toBeVisible();
  await page.reload();
  await page.getByRole("button", {name:"Agent",exact:true}).click();
  await expect(sidebar).toBeVisible();
  await page.setViewportSize({width:390,height:844});
  await expect(sidebar).toBeHidden();
  await chats.click();
  await page.getByRole("button", {name:"Back",exact:true}).click();
  await page.setViewportSize({width:1440,height:900});
  await expect(sidebar).toBeVisible();
  await chats.click();
  await expect(sidebar).toBeHidden();
  await page.reload();
  await page.getByRole("button", {name:"Agent",exact:true}).click();
  await expect(chats).toHaveAttribute("aria-expanded","false");
});

test("More hides after pointer dismissal outside its row without losing restored focus", async ({
  page,
}) => {
  const { title, more, menu } = await openChatMenuFixture(page);
  expect(await page.evaluate(() => matchMedia("(pointer: fine)").matches)).toBe(true);
  await title.hover();
  await expect(more).toHaveCSS("opacity", "1");
  await expect(more).toHaveCSS("pointer-events", "auto");
  await more.click();
  await expect(menu).toBeVisible();
  await page.mouse.move(0, 0);
  await expect(more).toHaveCSS("opacity", "1");
  await expect(more).toHaveCSS("pointer-events", "auto");

  await page.locator("[data-agent-window-header]").click({
    position: { x: 10, y: 10 },
  });
  await expect(menu).toBeHidden();
  await expect(more).toBeFocused();
  await expect(more).toHaveCSS("opacity", "0");
  await expect(more).toHaveCSS("pointer-events", "none");
});

test("keyboard focus reveals More and Escape preserves its visible focus target", async ({
  page,
}) => {
  const { title, more, menu } = await openChatMenuFixture(page);
  await page.mouse.move(0, 0);
  await title.focus();
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Tab");
  await expect(title).toBeFocused();
  await expect(more).toHaveCSS("opacity", "1");
  await expect(more).toHaveCSS("pointer-events", "auto");

  await page.keyboard.press("Tab");
  await expect(more).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(menu).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
  await expect(more).toBeFocused();
  await expect(more).toHaveCSS("opacity", "1");
  await expect(more).toHaveCSS("pointer-events", "auto");
});

test.describe("coarse pointer", () => {
  test.use({
    hasTouch: true,
    isMobile: true,
    viewport: { width: 390, height: 844 },
  });

  test("More is visible without hover on touch screens", async ({ page }) => {
    const { more } = await openChatMenuFixture(page);
    expect(
      await page.evaluate(() => matchMedia("(pointer: coarse)").matches)
    ).toBe(true);
    await expect(more).toHaveCSS("opacity", "1");
    await expect(more).toHaveCSS("pointer-events", "auto");
  });
});
