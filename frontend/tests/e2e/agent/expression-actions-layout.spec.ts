import { writeFileSync } from "node:fs";
import { fromBinary, fromJsonString } from "@bufbuild/protobuf";
import type { Locator, Page, TestInfo } from "@playwright/test";
import { BatchParseRequestSchema } from "../../../src/types/proto-es/v1/cel_service_pb";
import {
  answer,
  type DeterministicProvider,
  expect,
  test,
} from "../agent-token-budget/token-budget.fixture";
import { loadTestEnv } from "../framework/env";
import {
  expectAgentActionAppearance,
  expectAgentActionGroupHierarchy,
  expectAgentResponseActionAlignment,
  expectAgentResponseActionSize,
} from "./agent-action-appearance";

const expression = 'resource.column_name\n  == "email"';
const response = `Review this proposed column condition:\n\n\`\`\`cel\n${expression}\n\`\`\``;
const unsaved = "Applying replaces the current expression in this unsaved editor. It does not save the rule.";

function watchEffects(page: Page) {
  const calls: string[] = [];
  page.on("request", (request) => {
    const path = new URL(request.url()).pathname;
    const restWrite = ["PATCH", "PUT", "DELETE"].includes(request.method()) && path.startsWith("/v1/");
    const rpcWrite = request.method() === "POST" && /\/(?:Create|Update|Delete|BatchUpdate|Approve|Reject|Query|AdminExecute)[^/]*$/.test(path);
    if (restWrite || rpcWrite) calls.push(path);
  });
  return calls;
}

async function openRecoveryProposal(page: Page, provider: DeterministicProvider, width: number, cel: string) {
  const env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  const policyName = `${env.project}/policies/masking_exemption`;
  const beforePolicy = await env.api.getPolicy(policyName);
  await page.setViewportSize({ width, height: 900 });
  await page.addInitScript(() => {
    localStorage.setItem("bb.language", "en-US");
    localStorage.setItem("bb.release", JSON.stringify({
      ignoreRemindModalTillNextRelease: true,
      nextCheckTs: Date.now() + 86_400_000,
    }));
  });
  const effects = watchEffects(page);
  await page.goto(`${env.baseURL}/${env.project}/masking-exemption/create`);
  const reason = page.getByPlaceholder("Description", { exact: true });
  const memberReason = "Member-reviewed reason remains unsaved";
  await reason.fill(memberReason);
  const mode = page.getByRole("radio", { name: /Use CEL Expression/ });
  await mode.click();
  await expect(mode).toBeChecked();
  const editor = page.locator(".bb-risk-expr-editor");
  const originalEditor = await editor.textContent();
  const introduction = "Review this proposed recovery condition:";
  provider.respond(answer(10, `${introduction}\n\n\`\`\`cel\n${cel}\n\`\`\``));
  await editor.getByRole("button", { name: "Ask Agent to help build this expression", exact: true }).click();
  const agent = page.locator("[data-agent-window]:not(button)");
  const generated = agent.locator("[data-agent-answer]").filter({ hasText: introduction });
  const draft = generated.getByRole("group", { name: "Apply generated expression", exact: true });
  const selector = draft.locator('[data-agent-expression-draft="selector"]');
  const raw = draft.locator('[data-agent-expression-draft="raw"]');
  await expect(selector).toBeEnabled();
  await expect(raw).toBeEnabled();
  await expectAgentActionAppearance(selector, "primary");
  await expectAgentActionAppearance(raw, "secondary");
  await expectAgentActionGroupHierarchy(draft.locator("[data-agent-action-group]"));
  return { env, policyName, beforePolicy, effects, reason, memberReason, editor, originalEditor, agent, generated, draft, selector, raw };
}

async function captureRecovery(page: Page, agent: Locator, generated: Locator, stem: string, width: number, testInfo: TestInfo) {
  await generated.scrollIntoViewIfNeeded();
  await page.mouse.move(0, 0);
  for (const element of [generated.getByRole("alert"), ...await generated.locator('[data-agent-expression-draft] button, button[data-agent-expression-draft]').all()]) {
    await expectContained(element, agent);
  }
  const screenshots = [];
  for (const [surface, file, label] of [
    [generated, `${stem}-response-${width}.png`, "Full CEL response, warning, and both mode-specific actions"],
    [agent, `${stem}-window-${width}.png`, "Full Agent window with CEL recovery controls"],
  ] as const) {
    await surface.screenshot({ path: testInfo.outputPath(file) });
    screenshots.push({ file, label });
  }
  writeFileSync(testInfo.outputPath("screenshots.json"), JSON.stringify({ title: testInfo.title, width, screenshots }, null, 2));
}

async function expectContained(element: Locator, container: Locator) {
  await expect(element).toBeVisible();
  await expect.poll(async () => {
    const child = await element.boundingBox();
    const parent = await container.boundingBox();
    return child !== null && parent !== null &&
      child.x >= parent.x - 1 &&
      child.x + child.width <= parent.x + parent.width + 1 &&
      child.y >= parent.y - 1 &&
      child.y + child.height <= parent.y + parent.height + 1;
  }).toBe(true);
}

for (const width of [320, 390, 1440]) {
  test(`a real CEL editor exposes two final unsaved expression actions at ${width}px`, async ({ page, provider }, testInfo) => {
    const env = loadTestEnv();
    await env.api.login(env.adminEmail, env.adminPassword);
    const policyName = `${env.project}/policies/masking_exemption`;
    const beforePolicy = await env.api.getPolicy(policyName);
    await page.setViewportSize({ width, height: 900 });
    await page.addInitScript(() => localStorage.setItem("bb.release", JSON.stringify({
      ignoreRemindModalTillNextRelease: true,
      nextCheckTs: Date.now() + 86_400_000,
    })));
    const effects = watchEffects(page);
    await page.goto(`${env.baseURL}/${env.project}/masking-exemption/create`);
    const mode = page.getByRole("radio", { name: /Use CEL Expression/ });
    await expect(mode).toBeEnabled();
    await mode.click();
    await expect(mode).toBeChecked();
    const editor = page.locator(".bb-risk-expr-editor");
    const ask = editor.getByRole("button", { name: "Ask Agent to help build this expression", exact: true });
    await expect(ask).toBeVisible();
    const originalEditor = await editor.textContent();
    provider.respond(answer(10, response));
    await ask.click();

    const agent = page.locator("[data-agent-window]");
    await expect(agent).toBeVisible();
    const generated = agent.locator("[data-agent-answer]").filter({ hasText: "Review this proposed column condition:" });
    const pre = generated.locator("pre");
    await expect(pre).toContainText(expression);
    const draft = generated.getByRole("group", { name: "Apply generated expression", exact: true });
    const hint = draft.getByText(unsaved, { exact: true });
    const actions = draft.locator("[data-agent-action-group]");
    const selector = actions.getByRole("button", { name: "Apply to selector", exact: true });
    const raw = actions.getByRole("button", { name: "Apply as raw CEL", exact: true });
    await expect(selector).toBeEnabled();
    await expect(raw).toBeEnabled();
    await expect(actions.getByRole("button")).toHaveCount(2);
    await expectAgentActionAppearance(selector, "primary");
    await expectAgentActionAppearance(raw, "secondary");
    await expectAgentActionGroupHierarchy(actions);
    await actions.scrollIntoViewIfNeeded();
    const geometry = await actions.evaluate((node) => {
      const bounds = node.getBoundingClientRect();
      return {
        final: node.parentElement?.lastElementChild === node,
        top: bounds.top,
        left: bounds.left,
        wrap: getComputedStyle(node).flexWrap,
        buttons: Array.from(node.querySelectorAll("button"), (button) => {
          const rect = button.getBoundingClientRect();
          return {
            top: Math.round(rect.top),
            left: rect.left,
            overflow: button.scrollWidth - button.clientWidth,
          };
        }),
      };
    });
    expect(geometry.final).toBe(true);
    expect(geometry.wrap).toBe("wrap");
    const hintBounds = (await hint.boundingBox())!;
    expect(geometry.top).toBeGreaterThanOrEqual(hintBounds.y + hintBounds.height - 1);
    const rows = new Map<number, number>();
    for (const button of geometry.buttons) {
      expect(button.overflow).toBeLessThanOrEqual(1);
      rows.set(button.top, Math.min(rows.get(button.top) ?? Infinity, button.left));
    }
    for (const left of rows.values()) {
      expect(Math.abs(left - geometry.left)).toBeLessThanOrEqual(1);
    }
    for (const element of [pre, hint, selector, raw]) {
      await expectContained(element, agent);
    }
    expect(await generated.evaluate((node) => node.scrollWidth - node.clientWidth)).toBeLessThanOrEqual(1);
    const screenshots = [];
    for (const [surface, file, label] of [
      [agent, `expression-actions-window-${width}.png`, "CEL proposal and two unsaved actions"],
      [generated, `expression-actions-surface-${width}.png`, "Generated CEL with selector and raw action row"],
    ] as const) {
      await surface.screenshot({ path: testInfo.outputPath(file) });
      screenshots.push({ file, label });
      writeFileSync(testInfo.outputPath("screenshots.json"), JSON.stringify({ title: testInfo.title, width, screenshots }, null, 2));
    }
    expect(await editor.textContent()).toBe(originalEditor);
    expect(await env.api.getPolicy(policyName)).toEqual(beforePolicy);
    expect(effects).toEqual([]);
    expect(provider.calls).toBe(1);
  });
}

for (const width of [390, 1440]) {
  test(`an unsupported CEL selector is disabled while raw application remains unsaved at ${width}px`, async ({ page, provider }, testInfo) => {
    const cel = 'resource.column_name.lowerAscii().contains("email")';
    const scenario = await openRecoveryProposal(page, provider, width, cel);
    const { env, policyName, beforePolicy, effects, reason, memberReason, editor, originalEditor, agent, generated, draft, selector, raw } = scenario;
    await selector.click();
    const warning = draft.getByRole("alert");
    await expect(warning).toHaveText("Couldn't safely apply this CEL expression. Ask Agent to revise it or choose raw CEL if available.");
    await expect(selector).toBeDisabled();
    await expect(selector).toHaveText("Apply to selector");
    await expect(selector).toHaveAttribute("title", await warning.innerText());
    await expect(raw).toBeEnabled();
    await expect(raw).toHaveText("Apply as raw CEL");
    await expectAgentResponseActionSize(selector);
    await expectAgentActionAppearance(raw, "secondary");
    await expectAgentActionGroupHierarchy(draft.locator("[data-agent-action-group]"));
    expect(await editor.textContent()).toBe(originalEditor);
    await expect(reason).toHaveValue(memberReason);
    expect(effects).toEqual([]);
    await captureRecovery(page, agent, generated, "cel-blocked-selector", width, testInfo);

    await raw.click();
    await expect(agent).toBeHidden();
    await expect(editor.getByPlaceholder("Enter raw CEL expression", { exact: true })).toHaveValue(cel);
    await expect(reason).toHaveValue(memberReason);
    expect(await env.api.getPolicy(policyName)).toEqual(beforePolicy);
    expect(effects).toEqual([]);
    expect(provider.calls).toBe(1);
    expect(provider.unexpectedCalls).toBe(0);
  });

  test(`a temporary CEL conversion failure offers explicit selector retry without saving at ${width}px`, async ({ page, provider }, testInfo) => {
    const cel = 'resource.column_name == "email"';
    const scenario = await openRecoveryProposal(page, provider, width, cel);
    const { env, policyName, beforePolicy, effects, reason, memberReason, editor, originalEditor, agent, generated, draft, selector, raw } = scenario;
    let reads = 0;
    await page.route("**/bytebase.v1.CelService/BatchParse", async (route) => {
      const request = route.request();
      const body = request.postDataBuffer()!;
      const decoded = request.headers()["content-type"]?.includes("proto")
        ? fromBinary(BatchParseRequestSchema, body)
        : fromJsonString(BatchParseRequestSchema, body.toString());
      if (!decoded.expressions.includes(cel)) return route.continue();
      reads++;
      if (reads > 1) return route.continue();
      return route.fulfill({ status: 503, contentType: "application/json", body: JSON.stringify({ code: "unavailable", message: "Synthetic CEL parsing service unavailable" }) });
    });
    await selector.click();
    const warning = draft.getByRole("alert");
    await expect(warning).toContainText("Couldn't open or apply this draft. Check the current page and permissions, then try again.");
    const actions = warning.locator('[data-slot="alert-footer"] [data-slot="alert-actions"]');
    await expect(actions.getByRole("button").and(selector)).toHaveCount(1);
    await expect(warning.getByRole("button")).toHaveCount(1);
    await expectAgentResponseActionAlignment(selector);
    await expect(selector).toBeFocused();
    await expect(selector).toBeEnabled();
    await expect(selector).toHaveText("Retry selector");
    await expectAgentResponseActionSize(selector);
    await expectAgentResponseActionSize(raw);
    await expect(selector.locator("svg.lucide-refresh-cw")).toBeVisible();
    await expect(selector).toHaveCSS("border-left-width", "1px");
    await expect(raw).toBeEnabled();
    await expect(raw).toHaveText("Apply as raw CEL");
    await expectAgentActionAppearance(raw, "secondary");
    await expectAgentActionGroupHierarchy(draft.locator("[data-agent-action-group]"));
    await expect(selector).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
    expect(reads).toBe(1);
    expect(await editor.textContent()).toBe(originalEditor);
    await expect(reason).toHaveValue(memberReason);
    expect(effects).toEqual([]);
    await captureRecovery(page, agent, generated, "cel-retry-selector", width, testInfo);
    expect(reads).toBe(1);

    await selector.click();
    await expect(agent).toBeHidden();
    await expect(editor.getByPlaceholder("Input value", { exact: true })).toHaveValue("email");
    await expect(reason).toHaveValue(memberReason);
    expect(reads).toBe(2);
    expect(await env.api.getPolicy(policyName)).toEqual(beforePolicy);
    expect(effects).toEqual([]);
    expect(provider.calls).toBe(1);
    expect(provider.unexpectedCalls).toBe(0);
  });
}
