import { join } from "node:path";
import {
  create,
  fromBinary,
  fromJsonString,
  toBinary,
  toJsonString,
} from "@bufbuild/protobuf";
import type { Locator, Page, TestInfo } from "@playwright/test";
import { ActuatorInfoSchema } from "../../../src/types/proto-es/v1/actuator_service_pb";
import {
  GetSettingRequestSchema,
  SettingSchema,
} from "../../../src/types/proto-es/v1/setting_service_pb";
import { answer, expect, test } from "../agent-token-budget/token-budget.fixture";
import { loadTestEnv } from "../framework/env";
import {
  expectAgentActionAppearance,
  expectAgentResponseActionAlignment,
} from "./agent-action-appearance";
import {
  captureSoftActionStates,
  expectUntintedAction,
  expectUntintedHeaderAgent,
} from "./alert-soft-actions";

test.setTimeout(90_000);

const chatId = "synthetic-alert-actions";
const chatTitle = "Synthetic alert-action layout";
const runId = "synthetic-alert-run";
const scenarios = [
  "ai-configuration",
  "request-error",
  "storage-error",
  "interrupted",
  "stopped",
  "token-budget",
  "token-budget-retry",
  "continuation-unavailable",
  "receipt-unavailable",
] as const;
type Scenario = (typeof scenarios)[number] | "idle";

async function disableAIReadiness(page: Page) {
  await page.route(
    "**/bytebase.v1.ActuatorService/GetActuatorInfo",
    async (route) => {
      const response = await route.fetch();
      const binary = response.headers()["content-type"]?.includes("proto");
      const info = binary
        ? fromBinary(ActuatorInfoSchema, await response.body())
        : fromJsonString(ActuatorInfoSchema, await response.text());
      info.aiEnabled = false;
      await route.fulfill({
        response,
        body: binary
          ? Buffer.from(toBinary(ActuatorInfoSchema, info))
          : toJsonString(ActuatorInfoSchema, info),
      });
    }
  );
  await page.route("**/bytebase.v1.SettingService/GetSetting", async (route) => {
    const binary = route.request().headers()["content-type"]?.includes("proto");
    const request = binary
      ? fromBinary(GetSettingRequestSchema, route.request().postDataBuffer()!)
      : fromJsonString(GetSettingRequestSchema, route.request().postData()!);
    if (request.name !== "settings/AI") return route.continue();
    const setting = create(SettingSchema, {
      name: "settings/AI",
      value: { value: { case: "ai", value: { enabled: false } } },
    });
    await route.fulfill({
      contentType: binary ? "application/proto" : "application/json",
      body: binary
        ? Buffer.from(toBinary(SettingSchema, setting))
        : toJsonString(SettingSchema, setting),
    });
  });
}

async function openSeededChat(page: Page, scenario: Scenario) {
  const env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  const { workspace } = await env.api.getActuatorInfo();
  const workspaceId = workspace.split("/").at(-1)!;
  if (scenario === "ai-configuration") await disableAIReadiness(page);
  // Seed only this disposable browser context, following chat-layout.spec.ts.
  // These states are synthetic layout fixtures, not recorded live failures.
  await page.addInitScript(
    ({ storageKey, workspace, project, scenario, chatId, chatTitle, runId }) => {
      const now = Date.now();
      const interruption = scenario === "interrupted" || scenario === "stopped";
      const tokenBudget = scenario === "token-budget" || scenario === "token-budget-retry";
      const continuationUnavailable = scenario === "continuation-unavailable";
      const checkpoint = scenario === "stopped" || tokenBudget;
      const hasRun = checkpoint || continuationUnavailable;
      const used = scenario === "token-budget" ? 1100 : scenario === "token-budget-retry" ? 800 : 100;
      const messages = [
        { role: "user", content: "Review the disposable database configuration." },
        { role: "assistant", content: "The recorded context is ready for review." },
      ].map((message, index) => ({
        ...message,
        id: `${chatId}-${index}`,
        chatId,
        createdTs: now + index,
        ...(interruption || hasRun || (scenario === "receipt-unavailable" && index === 1)
          ? {
              metadata: {
                ...(hasRun ? { runId } : {}),
                ...(interruption && index === 0
                  ? { interruptionReason: scenario === "stopped" ? "user" : "unexpected" }
                  : {}),
                ...(scenario === "receipt-unavailable" && index === 1 ? {
                  actions: [{ kind: "draft-masking-rule", draftId: "synthetic-rule" }],
                  actionReceipts: [{
                    kind: "masking-rule", policy: `${workspace}/policies/MASKING_RULE`,
                    draftId: "synthetic-rule", savedAt: now - 1000,
                    rule: {
                      id: "synthetic-rule", semanticType: "synthetic-type",
                      condition: { title: "Synthetic masking rule receipt", expression: "true" },
                    },
                    observation: { status: "UNAVAILABLE", observedAt: now },
                  }],
                } : {}),
              },
            }
          : {}),
      }));
      const chat = {
        id: chatId,
        title: chatTitle,
        context: project,
        workspaceName: workspace,
        createdTs: now,
        updatedTs: now,
        status: tokenBudget
          ? "paused"
          : ["request-error", "storage-error", "ai-configuration", "continuation-unavailable"].includes(scenario)
            ? "error"
            : "idle",
        totalTokensUsed: hasRun ? used : 0,
        archived: false,
        ...(scenario === "request-error" ? { lastError: "Synthetic provider request failed" } : {}),
        ...(scenario === "storage-error"
          ? { lastError: "SecurityError: Browser storage is unavailable" }
          : {}),
        ...(continuationUnavailable ? { runId, lastError: "Synthetic run has no resumable checkpoint" } : {}),
        ...(scenario === "ai-configuration" ? { requiresAIConfiguration: true } : {}),
        ...(interruption
          ? { interrupted: true, interruptionReason: scenario === "stopped" ? "user" : "unexpected" }
          : {}),
        ...(checkpoint ? {
          runId,
          runBudget: {
            version: 1, runId, limit: 1000, totalTokensUsed: used,
            hasUnreportedUsage: false, providerAttemptCount: 1, revision: 0,
          },
          modelAttempts: [{
            runId, attemptId: `${runId}:1`, ordinal: 1, outcome: "response",
            usage: { purpose: "agent", toolNames: [], totalTokens: used },
          }],
          runCheckpoint: {
            version: 1, runId,
            suspension: tokenBudget ? "token-limit" : "interrupted",
            rootUserMessageId: messages[0].id,
            throughMessageId: messages[1].id,
            bindings: {
              page: { path: "/landing", title: "Home" }, context: project,
              references: [], runMode: "default",
            },
            maskingSections: [], phase: "working", startupComplete: true,
          },
        } : {}),
      };
      localStorage.setItem(storageKey, JSON.stringify({
        currentChatId: chatId, chats: [chat],
        messagesByChatId: { [chatId]: messages }, pendingAskByChatId: {},
        draftsByChatId: {}, queuedUserMessagesByChatId: {},
      }));
      localStorage.setItem("bb.release", JSON.stringify({
        ignoreRemindModalTillNextRelease: true,
        nextCheckTs: now + 86_400_000,
      }));
      if (scenario === "storage-error") {
        const setItem = Storage.prototype.setItem;
        Storage.prototype.setItem = function (key, value) {
          if (key.startsWith("bb-agent-state-v"))
            throw new DOMException("Browser storage is unavailable", "SecurityError");
          setItem.call(this, key, value);
        };
      }
    },
    {
      storageKey: `bb-agent-state-v3.${workspaceId.length}:${workspaceId}.${env.adminEmail}`,
      workspace, project: env.project, scenario, chatId, chatTitle, runId,
    }
  );
  await page.goto(`${env.baseURL}/landing`);
  await page.getByRole("button", { name: "Agent", exact: true }).click();
  const agent = page.locator("[data-agent-window]");
  await expect(agent).toBeVisible();
  const title = agent.locator(`[data-agent-chat-row="${chatId}"]`).getByRole("button").filter({
    has: page.locator("[data-agent-chat-title]"),
  });
  if ((await title.count()) === 0)
    await agent.getByRole("button", { name: "Chats", exact: true }).click();
  await title.click();
  return agent;
}

async function expectFramedNotice(surface: Locator, copy: Locator) {
  await expect(surface).toHaveCSS("font-size", "14px");
  await expect(surface).toHaveCSS("line-height", "20px");
  await expect(surface).toHaveCSS("padding-top", "12px");
  await expect(surface).toHaveCSS("padding-left", "16px");
  await expect(surface).toHaveCSS("border-left-width", "1px");
  await expect(surface).not.toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
  const icon = surface.locator(":scope > svg");
  await expect(icon).toHaveCount(1);
  await expect(icon).toHaveAttribute("aria-hidden", "true");
  await expect(icon).toHaveCSS("width", "20px");
  await expect(icon).toHaveCSS("height", "20px");
  const iconBounds = (await icon.boundingBox())!;
  const copyBounds = (await copy.boundingBox())!;
  expect(Math.abs(copyBounds.x - iconBounds.x - iconBounds.width - 12)).toBeLessThanOrEqual(1);
  expect(await surface.evaluate((node) => node.scrollWidth - node.clientWidth)).toBeLessThanOrEqual(1);
}

async function expectLeftActions(
  actions: Locator,
  copy: Locator,
  width: number,
  preceding: Locator[] = []
) {
  await actions.scrollIntoViewIfNeeded();
  await expect(actions).toHaveAttribute("data-slot", "alert-actions");
  await expect(actions.locator("..")).toHaveAttribute("data-slot", "alert-footer");
  await expect(actions).toHaveCSS("margin-top", "12px");
  await expect(actions).toHaveCSS("flex-wrap", "wrap");
  const controls = actions.getByRole("button").or(actions.getByRole("link"));
  expect(await controls.count()).toBeGreaterThan(0);
  const first = (await controls.first().boundingBox())!;
  const contentLeft = (await copy.boundingBox())!.x;
  expect(Math.abs(first.x - contentLeft)).toBeLessThanOrEqual(1);
  const actionBounds = (await actions.boundingBox())!;
  expect(Math.abs(actionBounds.x - contentLeft)).toBeLessThanOrEqual(1);
  for (const content of [copy, ...preceding]) {
    const bounds = (await content.boundingBox())!;
    expect(first.y).toBeGreaterThanOrEqual(bounds.y + bounds.height - 1);
  }
  for (const control of await controls.all()) {
    const bounds = (await control.boundingBox())!;
    expect(bounds.x).toBeGreaterThanOrEqual(0);
    expect(bounds.x + bounds.width).toBeLessThanOrEqual(width);
    expect(await control.evaluate((node) => node.scrollWidth - node.clientWidth)).toBeLessThanOrEqual(1);
    if (await control.isEnabled()) {
      await control.focus();
      await expect(control).toBeFocused();
    }
  }
}

async function capture(page: Page, surface: Locator, name: string, testInfo: TestInfo) {
  const directory = process.env.BYTEBASE_E2E_SCREENSHOT_DIR;
  await page.mouse.move(0, 0);
  for (const [label, target] of [["surface", surface], ["context", page]] as const) {
    const file = `synthetic-agent-alert-${name}-${label}.png`;
    await target.screenshot({
      animations: "disabled",
      path: directory ? join(directory, file) : testInfo.outputPath(file),
    });
  }
}

async function expectSemanticTextColor(element: Locator, colorClass = "text-main") {
  expect(await element.evaluate((node, colorClass) => {
    const sample = document.createElement("span");
    sample.className = colorClass;
    node.parentElement!.appendChild(sample);
    const neutral = getComputedStyle(sample).color;
    sample.remove();
    return getComputedStyle(node).color === neutral;
  }, colorClass)).toBe(true);
}

for (const viewport of [
  { label: "desktop", width: 1440, height: 1000 },
  { label: "mobile", width: 390, height: 844 },
] as const) {
  for (const scenario of scenarios) {
    test(`${viewport.label} seeded ${scenario} alert-action layout is left aligned`, async ({
      page, provider,
    }, testInfo) => {
      await page.setViewportSize({ width: viewport.width, height: viewport.height });
      const agent = await openSeededChat(page, scenario);
      if (scenario === "continuation-unavailable") {
        const surface = agent.getByRole("alert").filter({ hasText: "This run cannot be resumed safely." });
        const copy = surface.getByText("This run cannot be resumed safely. Your messages and draft are preserved. Start a new chat to continue.", { exact: true });
        await expect(copy).toBeVisible();
        await expectFramedNotice(surface, copy);
        await expectSemanticTextColor(surface.locator(":scope > svg"), "text-warning-hover");
        await expectSemanticTextColor(copy);
        await expect(agent.getByRole("button", { name: "End run", exact: true })).toHaveCount(0);
        await expect(agent.getByRole("button", { name: "Retry", exact: true })).toHaveCount(0);
        const details = surface.getByRole("button", { name: "Error details", exact: true });
        await details.click();
        const panel = surface.locator("pre");
        await expect(panel).toHaveText("Synthetic run has no resumable checkpoint");
        const copyLeft = (await copy.boundingBox())!.x;
        for (const row of [details, panel]) {
          expect(Math.abs((await row.boundingBox())!.x - copyLeft)).toBeLessThanOrEqual(1);
        }
        await expect(agent.getByText("The recorded context is ready for review.", { exact: true })).toBeVisible();
        expect(await surface.evaluate((node) => node.scrollWidth - node.clientWidth)).toBeLessThanOrEqual(1);
        await capture(page, surface, `${viewport.label}-${scenario}`, testInfo);
        expect(provider.calls).toBe(0);
        return;
      }
      if (scenario === "receipt-unavailable") {
        const receipt = agent.locator("[data-agent-action-receipt]");
        const status = receipt.getByRole("alert");
        await expect(status).toContainText("Couldn't check the current configuration.");
        await expectSemanticTextColor(status);
        const open = receipt.getByRole("button", { name: "Open masking rules", exact: true });
        const check = receipt.getByRole("button", { name: "Check status", exact: true });
        await expectAgentResponseActionAlignment(open);
        await expectAgentActionAppearance(open, "primary");
        await expectAgentActionAppearance(check, "secondary");
        await status.scrollIntoViewIfNeeded();
        const statusBounds = (await status.boundingBox())!;
        const openBounds = (await open.boundingBox())!;
        const row = open.locator("..");
        const rowBounds = (await row.boundingBox())!;
        expect(Math.abs(rowBounds.x - statusBounds.x)).toBeLessThanOrEqual(1);
        expect(Math.abs(openBounds.x - statusBounds.x)).toBeLessThanOrEqual(1);
        await expect(row).toHaveCSS("margin-left", "0px");
        await expect(row).toHaveCSS("margin-right", "0px");
        expect(openBounds.y).toBeGreaterThanOrEqual(statusBounds.y + statusBounds.height);
        await capture(page, receipt, `${viewport.label}-${scenario}`, testInfo);
        expect(provider.calls).toBe(0);
        return;
      }
      let surface: Locator;
      let copy: Locator;
      let actions: Locator;
      if (scenario === "ai-configuration") {
        surface = agent.locator("[data-agent-ai-configuration]");
        copy = surface.getByText("AI Not Configured", { exact: true });
        actions = surface.locator("[data-agent-ai-configuration-actions]");
        await expect(surface).toHaveAttribute("role", "alert");
        const footer = surface.locator('[data-slot="alert-footer"]');
        await expect(footer).toBeVisible();
        await expect(footer.locator("[data-agent-ai-configuration-actions]")).toHaveCount(1);
        await expect(actions.getByRole("link", { name: "Configure", exact: true })).toBeVisible();
      } else if (scenario === "storage-error") {
        surface = agent.locator("[data-agent-storage-status]");
        copy = surface.locator("[data-agent-storage-header]");
        actions = surface.locator("[data-agent-error-actions]");
        await expect(actions.getByRole("button", { name: "Retry saving", exact: true })).toBeVisible();
      } else if (scenario === "request-error") {
        surface = agent.getByRole("alert").filter({ has: page.locator("[data-agent-error-summary]") });
        copy = surface.locator("[data-agent-error-summary]");
        actions = surface.locator("[data-agent-error-actions]");
        await expect(actions.getByRole("button", { name: "Retry", exact: true })).toBeEnabled();
      } else if (scenario === "token-budget" || scenario === "token-budget-retry") {
        surface = agent.locator("[data-agent-token-budget]");
        copy = surface.locator('[data-agent-token-budget-content] > [role="status"]');
        actions = surface.locator("[data-agent-token-budget-actions]");
        await expect(copy).toHaveText("Run paused at its token limit.");
        if (scenario === "token-budget-retry") {
          const retry = actions.getByRole("button", { name: "Retry", exact: true });
          await expect(retry).toBeEnabled();
          await expect(retry).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
          await expect(retry).toHaveCSS("border-left-width", "1px");
          await expectSemanticTextColor(retry, "text-control");
          await expect(actions.getByRole("button", { name: "Increase limit", exact: true })).toHaveCount(0);
        } else {
          await expect(actions.getByRole("button", { name: "Increase limit", exact: true })).toBeEnabled();
        }
      } else {
        surface = agent.locator("[data-agent-interruption-status]");
        copy = surface.getByText(scenario === "stopped" ? "Request stopped by user" : "Interrupted", { exact: true });
        actions = surface.locator("[data-agent-interruption-actions]");
        await expect(actions.getByRole("button", { name: "Retry", exact: true })).toBeEnabled();
      }
      const preceding = scenario === "ai-configuration"
        ? [surface.getByText("AI is not configured for this workspace.", { exact: true })]
        : scenario === "token-budget" || scenario === "token-budget-retry"
          ? await surface.locator('[data-agent-token-budget-content] > *').all()
          : scenario === "interrupted" || scenario === "stopped"
            ? [surface.locator("h5 + div")]
            : [];
      await expectFramedNotice(surface, copy);
      if (scenario === "interrupted" || scenario === "stopped") {
        const title = (await copy.boundingBox())!;
        const description = (await preceding[0].boundingBox())!;
        expect(Math.abs(description.x - title.x)).toBeLessThanOrEqual(1);
      }
      await expectLeftActions(actions, copy, viewport.width, preceding);
      if (scenario === "ai-configuration") {
        const footer = surface.locator('[data-slot="alert-footer"]');
        const bounds = await footer.evaluate((node) => {
          const content = node.parentElement!;
          const alert = node.closest('[role="alert"]')!;
          const surface = alert.getBoundingClientRect();
          const column = content.getBoundingClientRect();
          const style = getComputedStyle(alert);
          const footer = node.getBoundingClientRect();
          return {
            contentIsAlertChild: content.parentElement === alert,
            footerIsLast: node === content.lastElementChild,
            left: footer.left,
            right: footer.right,
            bottom: footer.bottom,
            contentLeft: column.left,
            contentRight: column.right,
            frameRight: surface.right - Number.parseFloat(style.borderRightWidth) - Number.parseFloat(style.paddingRight),
            contentBottom: surface.bottom - Number.parseFloat(style.borderBottomWidth) - Number.parseFloat(style.paddingBottom),
          };
        });
        expect(bounds.contentIsAlertChild).toBe(true);
        expect(bounds.footerIsLast).toBe(true);
        expect(Math.abs(bounds.left - bounds.contentLeft)).toBeLessThanOrEqual(1);
        expect(bounds.right).toBeLessThanOrEqual(bounds.contentRight + 1);
        expect(bounds.right).toBeLessThanOrEqual(bounds.frameRight + 1);
        expect(Math.abs(bounds.bottom - bounds.contentBottom)).toBeLessThanOrEqual(1);
      }
      await expectUntintedHeaderAgent(page);
      if (scenario === "ai-configuration") {
        await captureSoftActionStates(
          page, actions.getByRole("link", { name: "Configure", exact: true }),
          surface, `synthetic-${viewport.label}-configure`, testInfo
        );
      } else {
        for (const control of await actions.getByRole("button").all())
          await expectUntintedAction(control);
      }
      if (scenario === "storage-error" || scenario === "request-error") {
        await surface.locator("[data-agent-error-details]").click();
        await expect(surface.locator("pre")).toBeVisible();
        await expectLeftActions(actions, copy, viewport.width, [
          surface.locator("[data-agent-error-details]"),
          surface.locator("pre"),
        ]);
      }
      await capture(page, surface, `${viewport.label}-${scenario}`, testInfo);
      expect(provider.calls).toBe(0);
      if (scenario === "request-error") {
        provider.respond(answer(10, "Synthetic retry completed without changes."));
        await actions.getByRole("button", { name: "Retry", exact: true }).click();
        await expect(agent.getByText("Synthetic retry completed without changes.", { exact: true })).toBeVisible();
        expect(provider.calls).toBe(1);
      }
    });
  }

  test(`${viewport.label} API preview body is neutral while approval decisions remain right aligned`, async ({
    page, provider,
  }, testInfo) => {
    await page.setViewportSize({ width: viewport.width, height: viewport.height });
    const env = loadTestEnv();
    let writes = 0;
    await page.route("**/bytebase.v1.DatabaseService/UpdateDatabase", async (route) => {
      writes++;
      await route.abort();
    });
    provider.respond({
      toolCalls: [{
        id: "synthetic-alert-api-preview", name: "call_api",
        arguments: JSON.stringify({
          operationId: "bytebase.v1.DatabaseService.UpdateDatabase",
          body: {
            database: { name: env.database, labels: { "layout-review": "not-sent" } },
            updateMask: "labels",
          },
        }),
      }],
      usage: { totalTokens: 20, inputTokens: 15, outputTokens: 5 },
      stopReason: "TURN_COMPLETED",
    });
    const agent = await openSeededChat(page, "idle");
    await agent.locator("textarea").last().fill("Prepare a database label update for my review, without sending it.");
    await agent.getByRole("button", { name: "Send", exact: true }).click();
    const preview = agent.locator("[data-agent-pending-preview]");
    const actions = agent.locator("[data-agent-confirmation-actions]");
    await expect(preview.locator("pre")).toContainText('"layout-review": "not-sent"');
    await expect(actions.getByRole("button", { name: "Allow once", exact: true })).toBeEnabled();
    await expect(actions.getByRole("button", { name: "Deny", exact: true })).toBeEnabled();
    for (const control of await actions.getByRole("button").all())
      await expectUntintedAction(control);
    await expectSemanticTextColor(preview);
    const bounds = (await actions.boundingBox())!;
    const previewBounds = (await preview.boundingBox())!;
    expect(bounds.y).toBeGreaterThanOrEqual(previewBounds.y + previewBounds.height);
    const last = (await actions.getByRole("button").last().boundingBox())!;
    expect(Math.abs(last.x + last.width - bounds.x - bounds.width)).toBeLessThanOrEqual(1);
    expect(last.x + last.width).toBeLessThanOrEqual(viewport.width);
    await capture(page, actions.locator(".."), `${viewport.label}-api-preview`, testInfo);
    expect(writes).toBe(0);
    provider.respond(answer(10, "Synthetic permission denied. No request was sent."));
    await actions.getByRole("button", { name: "Deny", exact: true }).click();
    await expect(agent.getByText("Synthetic permission denied. No request was sent.", { exact: true })).toBeVisible();
    expect(writes).toBe(0);
    expect(provider.calls).toBe(2);
  });
}
