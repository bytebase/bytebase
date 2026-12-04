import { writeFileSync } from "node:fs";
import { fromBinary, fromJsonString } from "@bufbuild/protobuf";
import type { Locator, Page, TestInfo } from "@playwright/test";
import { GetPolicyRequestSchema } from "../../../src/types/proto-es/v1/org_policy_service_pb";
import { answer, expect, test } from "../agent-token-budget/token-budget.fixture";
import { loadTestEnv } from "../framework/env";
import { expectAgentResponseActionAlignment } from "./agent-action-appearance";

test.setTimeout(90_000);
test.use({ actionTimeout: 15_000 });

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem("bb.language", "en-US");
    localStorage.setItem("bb.release", JSON.stringify({
      ignoreRemindModalTillNextRelease: true,
      nextCheckTs: Date.now() + 86_400_000,
    }));
  });
});

function trackWrites(page: Page) {
  const writes: string[] = [];
  page.on("request", (request) => {
    const path = new URL(request.url()).pathname;
    if (["PATCH", "PUT", "DELETE"].includes(request.method()) ||
      (request.method() === "POST" && /\/(?:Create|Update|Delete|BatchRun|BatchCancel|Query|Export)[^/]*$/.test(path))) {
      writes.push(`${request.method()} ${path}`);
    }
  });
  return writes;
}

function screenshotCapture(testInfo: TestInfo, width: number) {
  const screenshots: { file: string; label: string }[] = [];
  return async (surface: Locator, file: string, label: string) => {
    await surface.page().mouse.move(0, 0);
    await surface.screenshot({ path: testInfo.outputPath(file) });
    screenshots.push({ file, label });
    writeFileSync(testInfo.outputPath("screenshots.json"), JSON.stringify({
      title: testInfo.title, width, screenshots,
    }, null, 2));
  };
}

async function expectRecoveryWarning(warning: Locator, action: Locator, response: Locator) {
  await expect(warning).toBeVisible();
  await expect(warning.getByRole("button")).toHaveCount(0);
  await expectAgentResponseActionAlignment(action);
  const presentation = await warning.evaluate((element) => {
    const probe = document.createElement("span");
    probe.className = "bg-warning/10 text-main border border-warning/40";
    const iconProbe = document.createElement("span");
    iconProbe.className = "text-warning-hover";
    element.append(probe, iconProbe);
    const actual = getComputedStyle(element);
    const expected = getComputedStyle(probe);
    const icon = getComputedStyle(element.querySelector("svg")!);
    const expectedIcon = getComputedStyle(iconProbe);
    const appearance = {
      background: actual.backgroundColor === expected.backgroundColor,
      body: actual.color === expected.color,
      border: actual.borderTopColor === expected.borderTopColor,
      icon: icon.color === expectedIcon.color,
      borderWidth: actual.borderTopWidth,
      padding: actual.padding,
    };
    probe.remove();
    iconProbe.remove();
    return appearance;
  });
  expect(presentation).toEqual({
    background: true, body: true, border: true, icon: true,
    borderWidth: "1px", padding: "12px 16px",
  });
  expect(await action.evaluate((element) => {
    const row = element.closest("[data-agent-action-group]");
    return row?.previousElementSibling?.getAttribute("role") === "alert" &&
      row.parentElement?.lastElementChild === row &&
      element.closest('[role="alert"]') === null;
  })).toBe(true);
  expect(await response.evaluate((element) => element.scrollWidth - element.clientWidth)).toBeLessThanOrEqual(1);
}

async function openSavedReceipt(page: Page, width: number) {
  const env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  const { workspace } = await env.api.getActuatorInfo();
  const workspaceId = workspace.split("/").at(-1)!;
  const chatId = `receipt-recovery-${width}`;
  const chatTitle = "Saved receipt recovery";
  const policy = `${workspace}/policies/MASKING_RULE`;
  await page.addInitScript(({ key, workspace, project, chatId, chatTitle, policy }) => {
    const now = Date.now();
    const draftId = "recovery-rule";
    localStorage.setItem(key, JSON.stringify({
      currentChatId: chatId,
      chats: [{
        id: chatId, title: chatTitle, context: project, workspaceName: workspace,
        createdTs: now, updatedTs: now, status: "idle", totalTokensUsed: 0, archived: false,
      }],
      messagesByChatId: { [chatId]: [
        { id: `${chatId}-user`, chatId, role: "user", content: "Review the saved fixture configuration.", createdTs: now },
        {
          id: `${chatId}-answer`, chatId, role: "assistant", createdTs: now + 1,
          content: "The configuration was saved earlier. No current-status check has been performed.",
          metadata: {
            actions: [{ kind: "draft-masking-rule", draftId }],
            actionReceipts: [{
              kind: "masking-rule", policy, draftId, savedAt: now,
              rule: {
                id: "recovery-rule", semanticType: "bb.default",
                condition: { title: "Saved feedback fixture", expression: "true" },
              },
            }],
          },
        },
      ] },
      pendingAskByChatId: {}, draftsByChatId: {}, queuedUserMessagesByChatId: {},
    }));
  }, {
    key: `bb-agent-state-v3.${workspaceId.length}:${workspaceId}.${env.adminEmail}`,
    workspace, project: env.project, chatId, chatTitle, policy,
  });
  await page.goto(`${env.baseURL}/landing`);
  await page.getByRole("button", { name: "Agent", exact: true }).click();
  const agent = page.locator("[data-agent-window]:not(button)");
  const row = agent.locator(`[data-agent-chat-row="${chatId}"]`);
  if (!(await row.isVisible())) await agent.getByRole("button", { name: "Chats", exact: true }).click();
  await row.getByRole("button").filter({ has: page.locator("[data-agent-chat-title]") }).click();
  return { agent, policy };
}

for (const width of [390, 1440]) {
  test(`a changed native draft shows a warning without applying or saving at ${width}px`, async ({ page, provider }, testInfo) => {
    const env = loadTestEnv();
    const capture = screenshotCapture(testInfo, width);
    const writes = trackWrites(page);
    await page.setViewportSize({ width, height: 900 });
    await page.goto(`${env.baseURL}/global-masking`);
    await page.getByRole("button", { name: "Create rule", exact: true }).first().click();
    const ruleName = page.getByRole("textbox", { name: "Rule name", exact: true });
    await expect(ruleName).toBeVisible();
    const tool = (id: string, name: string, args: object) => ({
      stopReason: "TURN_COMPLETED",
      toolCalls: [{ id, name, arguments: JSON.stringify(args) }],
    });
    provider.respond(tool("recovery-rule-skill", "get_skill", { name: "data-masking", section: "rule" }));
    provider.respond(tool("recovery-rule-current", "get_masking_rule_draft", {}));
    provider.respond(tool("recovery-rule-proposal", "prepare_masking_rule_draft", {
      title: "Prepared recovery rule", semanticType: "bb.default",
      condition: 'resource.column_name == "email"', scope: { kind: "workspace" },
    }));
    const prepared = "The unsaved masking proposal is ready for native review.";
    provider.respond(answer(10, prepared));
    await page.locator("#app").getByRole("button", { name: "Agent", exact: true }).click();
    const agent = page.locator("[data-agent-window]:not(button)");
    await agent.locator("textarea").last().fill("Prepare a masking rule for email columns using the default full masking type in this unsaved rule editor. Do not save it.");
    await agent.getByRole("button", { name: "Send", exact: true }).click();
    const response = agent.locator("[data-agent-answer]").filter({ hasText: prepared });
    const apply = response.getByRole("button", { name: "Apply to draft", exact: true });
    await expect(apply).toBeEnabled({ timeout: 30_000 });
    await agent.getByRole("button", { name: "Minimize", exact: true }).click();
    const editedTitle = "Member edit after proposal";
    await ruleName.fill(editedTitle);
    await page.getByRole("button", { name: "Agent", exact: true }).and(page.locator("[data-agent-window]")).click();
    await apply.click();
    const warning = response.getByRole("alert");
    await expect(warning).toHaveText("Couldn't apply this draft. The editor, permissions, or configuration may have changed. Review the current form and ask Agent to prepare it again.");
    await expect(apply).toBeEnabled();
    await expectRecoveryWarning(warning, apply, response);
    await capture(response, `draft-recovery-warning-${width}.png`, "A changed unsaved masking editor blocks Apply with a framed warning, preserving the member edit and response-aligned actions");
    await agent.getByRole("button", { name: "Minimize", exact: true }).click();
    await expect(ruleName).toHaveValue(editedTitle);
    expect(writes).toEqual([]);
    expect(provider.calls).toBe(4);
    expect(provider.unexpectedCalls).toBe(0);
  });

  test(`an unavailable receipt check preserves the saved outcome and shows a warning at ${width}px`, async ({ page, provider }, testInfo) => {
    await page.setViewportSize({ width, height: 900 });
    const capture = screenshotCapture(testInfo, width);
    const writes = trackWrites(page);
    const { agent, policy } = await openSavedReceipt(page, width);
    const receipt = agent.locator("[data-agent-action-receipt]");
    await expect(receipt.locator("[data-agent-action-status]")).toHaveText("Saved");
    let reads = 0;
    await page.route("**/bytebase.v1.OrgPolicyService/GetPolicy", async (route) => {
      const request = route.request();
      const decoded = request.headers()["content-type"]?.includes("proto")
        ? fromBinary(GetPolicyRequestSchema, request.postDataBuffer()!)
        : fromJsonString(GetPolicyRequestSchema, request.postData()!);
      if (decoded.name !== policy) return route.continue();
      reads++;
      await route.fulfill({
        status: 403, contentType: "application/json",
        body: JSON.stringify({ code: "permission_denied", message: "Synthetic status read unavailable" }),
      });
    });
    const check = receipt.getByRole("button", { name: "Check status", exact: true });
    await check.click();
    const warning = receipt.getByRole("alert");
    await expect(warning).toHaveText("Couldn't check the current configuration. The saved outcome is unchanged; check your permissions and try again.");
    await expect(check).toBeEnabled();
    const response = receipt.locator("xpath=ancestor::*[@data-agent-answer][1]");
    await expectRecoveryWarning(warning, check, response);
    await expect(receipt.getByText("Saved feedback fixture", { exact: true })).toBeVisible();
    await expect(receipt.getByRole("button", { name: "Open masking rules", exact: true })).toBeEnabled();
    await capture(response, `receipt-recovery-warning-${width}.png`, "An explicitly denied status read shows a warning without treating the earlier save as failed; Open and Check status remain outside the warning");
    expect(reads).toBe(1);
    expect(writes).toEqual([]);
    expect(provider.calls).toBe(0);
    expect(provider.unexpectedCalls).toBe(0);
  });
}
