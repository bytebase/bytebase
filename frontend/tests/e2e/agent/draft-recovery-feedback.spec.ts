import { writeFileSync } from "node:fs";
import { fromBinary, fromJsonString } from "@bufbuild/protobuf";
import type { Locator, Page, TestInfo } from "@playwright/test";
import { GetPolicyRequestSchema } from "../../../src/types/proto-es/v1/org_policy_service_pb";
import { answer, type DeterministicProvider, expect, test } from "../agent-token-budget/token-budget.fixture";
import { loadTestEnv } from "../framework/env";
import { expectAgentResponseActionAlignment, expectAgentResponseActionSize } from "./agent-action-appearance";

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

function queueMaskingProposal(provider: DeterministicProvider, id: string, title: string, prepared: string) {
  const tool = (name: string, args: object) => ({
    stopReason: "TURN_COMPLETED",
    toolCalls: [{ id: `${id}-${name}`, name, arguments: JSON.stringify(args) }],
  });
  provider.respond(tool("get_skill", { name: "data-masking", section: "rule" }));
  provider.respond(tool("get_masking_rule_draft", {}));
  provider.respond(tool("prepare_masking_rule_draft", {
    title, semanticType: "bb.default",
    condition: 'resource.column_name == "email"', scope: { kind: "workspace" },
  }));
  provider.respond(answer(10, prepared));
}

async function expectRecoveryWarning(
  warning: Locator,
  action: Locator,
  response: Locator,
  placement: "alert" | "response" = "response",
) {
  await expect(warning).toBeVisible();
  if (placement === "alert") {
    const row = warning.locator('[data-slot="alert-footer"] [data-slot="alert-actions"]');
    await expect(row.getByRole("button").and(action)).toHaveCount(1);
  } else {
    await expect(warning.getByRole("button")).toHaveCount(0);
    expect(await action.evaluate((element) => {
      const row = element.closest("[data-agent-action-group]");
      return row?.previousElementSibling?.getAttribute("role") === "alert" &&
        row.parentElement?.lastElementChild === row &&
        element.closest('[role="alert"]') === null;
    })).toBe(true);
  }
  await expectAgentResponseActionAlignment(action);
  if ((await action.getAttribute("data-agent-primary-action")) !== null)
    await expectAgentResponseActionSize(action);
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
    const prepared = "The unsaved masking proposal is ready for native review.";
    queueMaskingProposal(provider, "recovery-rule", "Prepared recovery rule", prepared);
    await page.getByRole("dialog").getByRole("button", { name: "Ask Agent", exact: true }).click();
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
    await expect(apply).toBeDisabled();
    await expect(apply).toHaveAttribute("title", "Couldn't apply this draft. The editor, permissions, or configuration may have changed. Review the current form and ask Agent to prepare it again.");
    await expect(apply).toHaveCSS("opacity", "0.5");
    await expectRecoveryWarning(warning, apply, response);
    await capture(response, `draft-recovery-warning-${width}.png`, "A changed unsaved masking editor blocks Apply with a framed warning, preserving the member edit and response-aligned actions");
    await agent.getByRole("button", { name: "Minimize", exact: true }).click();
    await expect(ruleName).toHaveValue(editedTitle);
    expect(writes).toEqual([]);
    expect(provider.calls).toBe(4);

    const freshPrepared = "A fresh unsaved masking proposal is ready for the current editor.";
    queueMaskingProposal(provider, "fresh-recovery-rule", editedTitle, freshPrepared);
    await page.getByRole("button", { name: "Agent", exact: true }).and(page.locator("[data-agent-window]")).click();
    await agent.locator("textarea").last().fill("Prepare a fresh masking proposal for the current form and preserve my rule name. Do not apply or save it.");
    await agent.getByRole("button", { name: "Send", exact: true }).click();
    const fresh = agent.locator("[data-agent-answer]").filter({ hasText: freshPrepared });
    const freshApply = fresh.getByRole("button", { name: "Apply to draft", exact: true });
    await expect(freshApply).toBeEnabled({ timeout: 30_000 });
    await expect(fresh.getByRole("alert")).toHaveCount(0);
    await expect(apply).toBeDisabled();
    await capture(fresh, `draft-recovery-fresh-${width}.png`, "A newly prepared proposal is enabled in the same unsaved editor while the stale proposal stays blocked");
    await agent.getByRole("button", { name: "Minimize", exact: true }).click();
    await expect(ruleName).toHaveValue(editedTitle);
    expect(writes).toEqual([]);
    expect(provider.calls).toBe(8);
    expect(provider.unexpectedCalls).toBe(0);
  });

  test(`a temporary draft revalidation failure offers a member-controlled retry without saving at ${width}px`, async ({ page, provider }, testInfo) => {
    const env = loadTestEnv();
    const capture = screenshotCapture(testInfo, width);
    const writes = trackWrites(page);
    await page.setViewportSize({ width, height: 900 });
    await page.goto(`${env.baseURL}/global-masking`);
    await page.getByRole("button", { name: "Create rule", exact: true }).first().click();
    const ruleName = page.getByRole("textbox", { name: "Rule name", exact: true });
    await expect(ruleName).toBeVisible();
    const prepared = "The retry fixture is an unsaved masking proposal.";
    const title = "Transient recovery rule";
    queueMaskingProposal(provider, "transient-recovery-rule", title, prepared);
    await page.getByRole("dialog").getByRole("button", { name: "Ask Agent", exact: true }).click();
    const agent = page.locator("[data-agent-window]:not(button)");
    await agent.locator("textarea").last().fill("Prepare a masking rule for email columns in the current unsaved editor using the default full masking type. Do not save it.");
    await agent.getByRole("button", { name: "Send", exact: true }).click();
    const response = agent.locator("[data-agent-answer]").filter({ hasText: prepared });
    const apply = response.getByRole("button", { name: "Apply to draft", exact: true });
    await expect(apply).toBeEnabled({ timeout: 30_000 });
    let refreshes = 0;
    let failedReads = 0;
    let pendingRetry: Promise<void> | undefined;
    await page.route(/\/bytebase\.v1\.SubscriptionService\/GetSubscription(?:\?|$)/, async (route) => {
      refreshes++;
      if (failedReads) {
        if (pendingRetry) await pendingRetry;
        return route.continue();
      }
      failedReads++;
      await route.fulfill({
        status: 503, contentType: "application/json",
        body: JSON.stringify({ code: "unavailable", message: "Synthetic temporary subscription read failure" }),
      });
    });
    await apply.click();
    const warning = response.getByRole("alert");
    const retry = response.getByRole("button", { name: "Retry", exact: true });
    await expect(warning).toContainText("Couldn't open or apply this draft. Check the current page and permissions, then try again.");
    await expect(retry).toBeEnabled();
    await expect(retry).toBeFocused();
    await expect(response.getByRole("button", { name: "Apply to draft", exact: true })).toHaveCount(0);
    await expectRecoveryWarning(warning, retry, response, "alert");
    await page.mouse.move(0, 0);
    await expect(retry).toHaveCSS("border-top-width", "1px");
    await expect(retry.locator("svg.lucide-refresh-cw")).toHaveCount(1);
    await expect.poll(() => retry.evaluate((element) => {
      const probe = document.createElement("span");
      probe.className = "bg-transparent text-control border border-control-border";
      element.append(probe);
      const actual = getComputedStyle(element);
      const neutral = getComputedStyle(probe);
      const matches = {
        background: actual.backgroundColor === neutral.backgroundColor,
        foreground: actual.color === neutral.color,
        border: actual.borderTopColor === neutral.borderTopColor,
      };
      probe.remove();
      return matches;
    })).toEqual({ background: true, foreground: true, border: true });
    expect(failedReads).toBe(1);
    expect(refreshes).toBe(1);
    expect(writes).toEqual([]);
    expect(provider.calls).toBe(4);
    await capture(response, `draft-recovery-retry-${width}.png`, "One failed subscription read keeps the unsaved proposal available through an explicit neutral Retry action");
    await retry.focus();
    await page.keyboard.press("Shift+Tab");
    await page.keyboard.press("Tab");
    await expect(retry).toBeFocused();
    await capture(response, `draft-recovery-retry-focus-${width}.png`, "The Retry action remains keyboard reachable inside the alert");
    let releaseRetry!: () => void;
    pendingRetry = new Promise<void>((resolve) => { releaseRetry = resolve; });
    await retry.click();
    try {
      const pending = warning.locator('[data-slot="alert-actions"] button');
      await expect(pending).toBeDisabled();
      await expect(pending).toHaveAttribute("aria-busy", "true");
      await expect(pending.locator("svg.lucide-loader-circle")).toBeVisible();
      await expectAgentResponseActionSize(pending);
      await capture(response, `draft-recovery-retry-loading-${width}.png`, "The pending retry retains the regular command size and centered loading icon without saving");
    } finally {
      releaseRetry();
    }
    await expect(agent).toBeHidden();
    await expect(ruleName).toHaveValue(title);
    expect(failedReads).toBe(1);
    expect(refreshes).toBeGreaterThan(1);
    expect(writes).toEqual([]);
    expect(provider.calls).toBe(4);
    expect(provider.unexpectedCalls).toBe(0);
    await page.getByRole("button", { name: "Agent", exact: true }).and(page.locator("[data-agent-window]")).click();
    const applied = response.getByRole("button", { name: "Applied to draft", exact: true });
    await expect(applied).toBeDisabled();
    await expectAgentResponseActionSize(applied);
    await expect(response.getByRole("alert")).toHaveCount(0);
    await capture(response, `draft-recovery-retry-applied-${width}.png`, "An explicit successful Retry fills only the native unsaved draft and records its completed handoff");
    expect(writes).toEqual([]);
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
    const open = receipt.getByRole("button", { name: "Open masking rules", exact: true });
    await expect(open).toBeEnabled();
    await expectAgentResponseActionSize(open);
    await capture(response, `receipt-recovery-warning-${width}.png`, "An explicitly denied status read shows a warning without treating the earlier save as failed; Open and Check status remain outside the warning");
    expect(reads).toBe(1);
    expect(writes).toEqual([]);
    expect(provider.calls).toBe(0);
    expect(provider.unexpectedCalls).toBe(0);
  });
}
