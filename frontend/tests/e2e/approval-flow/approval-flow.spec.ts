import { join } from "node:path";
import {
  create,
  fromBinary,
  fromJsonString,
  toBinary,
  toJsonString,
  type DescMessage,
  type MessageShape,
} from "@bufbuild/protobuf";
import {
  expect,
  test,
  type Locator,
  type Page,
  type Route,
  type TestInfo,
} from "@playwright/test";
import { ActuatorInfoSchema } from "../../../src/types/proto-es/v1/actuator_service_pb";
import enUS from "../../../src/locales/en-US.json";
import {
  AIChatMessageRole,
  AIChatRequestSchema,
  AIChatResponseSchema,
  type AIChatRequest,
} from "../../../src/types/proto-es/v1/ai_service_pb";
import {
  GetSettingRequestSchema,
  SettingSchema,
  UpdateSettingRequestSchema,
  type UpdateSettingRequest,
} from "../../../src/types/proto-es/v1/setting_service_pb";
import { BytebaseApiClient } from "../framework/api-client";
import { loadTestEnv } from "../framework/env";
import { resolveLicense } from "../framework/mode-start-new-bytebase";
import { loginBrowserContext } from "../framework/sign-in";
import { ApprovalFlowPage } from "./approval-flow.page";

test.setTimeout(120_000);
test.use({ actionTimeout: 15_000 });

const settingName = "WORKSPACE_APPROVAL";
const seedRules = [
  {
    source: "CHANGE_DATABASE",
    condition: { expression: "true" },
    template: {
      title: "E2E existing database rule",
      description: "Preserve every existing field and its position.",
      flow: { roles: ["roles/projectOwner", "roles/workspaceDBA"] },
    },
  },
  {
    source: "SOURCE_UNSPECIFIED",
    condition: { expression: "true" },
    template: {
      title: "E2E existing fallback rule",
      description: "The appended proposal must not replace this rule.",
      flow: { roles: ["roles/workspaceAdmin"] },
    },
  },
];
const scopeQuestion = "Which Database Changes should require approval?";
const reviewerQuestion = "Who should review these Database Changes?";
const customReviewers = "Project Owner, then Workspace DBA";

function environment() {
  const baseURL = process.env.BYTEBASE_APPROVAL_E2E_BASE_URL;
  if (baseURL) {
    const api = new BytebaseApiClient({
      baseURL: process.env.BYTEBASE_APPROVAL_E2E_API_URL ?? baseURL,
      credentials: { email: "demo@example.com", password: "12345678" },
    });
    return {
      baseURL,
      api,
      adminEmail: "demo@example.com",
      adminPassword: "12345678",
    };
  }
  return loadTestEnv();
}

function decode<T extends DescMessage>(schema: T, body: Buffer, json: boolean) {
  return json
    ? fromJsonString(schema, body.toString())
    : fromBinary(schema, body);
}

async function fulfill<T extends DescMessage>(
  route: Route,
  schema: T,
  message: MessageShape<T>,
) {
  const json = route.request().headers()["content-type"]?.includes("json");
  await route.fulfill({
    contentType: json ? "application/json" : "application/proto",
    body: json
      ? toJsonString(schema, message)
      : Buffer.from(toBinary(schema, message)),
  });
}

async function savedSetting(api: BytebaseApiClient) {
  const value = await api.getSetting(settingName);
  expect(
    value,
    "The real saved approval setting must be readable",
  ).not.toBeNull();
  return fromJsonString(SettingSchema, JSON.stringify(value));
}

async function seed(api: BytebaseApiClient) {
  await api.upsertSetting(
    settingName,
    { workspaceApproval: { rules: seedRules } },
    "value.workspace_approval",
  );
  return savedSetting(api);
}

// Only the AI provider and its enabled configuration are synthetic. Draft
// preparation, CEL/role validation, handoff, and persistence use real APIs.
async function stubAI(page: Page, proposalTitle: string, clarify = false) {
  const requests: AIChatRequest[] = [];
  const updates: UpdateSettingRequest[] = [];
  const approvalReads: string[] = [];
  const approvalReadStatuses: number[] = [];
  await page.route(
    "**/bytebase.v1.ActuatorService/GetActuatorInfo",
    async (route) => {
      const response = await route.fetch();
      const info = decode(
        ActuatorInfoSchema,
        await response.body(),
        response.headers()["content-type"]?.includes("json") ?? false,
      );
      info.aiEnabled = true;
      await fulfill(route, ActuatorInfoSchema, info);
    },
  );
  await page.route(
    "**/bytebase.v1.SettingService/GetSetting",
    async (route) => {
      const request = decode(
        GetSettingRequestSchema,
        route.request().postDataBuffer()!,
        route.request().headers()["content-type"]?.includes("json") ?? false,
      );
      if (request.name === `settings/${settingName}`)
        approvalReads.push(request.name);
      if (request.name !== "settings/AI") return route.continue();
      await fulfill(
        route,
        SettingSchema,
        create(SettingSchema, {
          name: "settings/AI",
          value: { value: { case: "ai", value: { enabled: true } } },
        }),
      );
    },
  );
  page.on("request", (request) => {
    if (!request.url().endsWith("/bytebase.v1.SettingService/UpdateSetting"))
      return;
    const update = decode(
      UpdateSettingRequestSchema,
      request.postDataBuffer()!,
      request.headers()["content-type"]?.includes("json") ?? false,
    );
    if (update.setting?.name === `settings/${settingName}`)
      updates.push(update);
  });
  page.on("response", (response) => {
    const request = response.request();
    if (!request.url().endsWith("/bytebase.v1.SettingService/GetSetting"))
      return;
    const read = decode(
      GetSettingRequestSchema,
      request.postDataBuffer()!,
      request.headers()["content-type"]?.includes("json") ?? false,
    );
    if (read.name === `settings/${settingName}`)
      approvalReadStatuses.push(response.status());
  });
  await page.route("**/bytebase.v1.AIService/Chat", async (route) => {
    const request = decode(
      AIChatRequestSchema,
      route.request().postDataBuffer()!,
      route.request().headers()["content-type"]?.includes("json") ?? false,
    );
    requests.push(request);
    const lastUser = request.messages.findLastIndex(
      (message) => message.role === AIChatMessageRole.AI_CHAT_MESSAGE_ROLE_USER,
    );
    if (request.messages[lastUser]?.content === "What did I save?") {
      await fulfill(
        route,
        AIChatResponseSchema,
        create(AIChatResponseSchema, {
          toolCalls: [
            {
              id: "saved-approval-summary",
              name: "done",
              arguments: JSON.stringify({
                text: "The native approval-rule save is recorded in this chat.",
                success: true,
              }),
            },
          ],
        }),
      );
      return;
    }
    const messages = request.messages.slice(lastUser + 1);
    const callId = (step: string) => `${step}-${lastUser}`;
    const result = (id: string) =>
      messages.find((message) => message.toolCallId === callId(id))?.content;
    let name: string;
    let id: string;
    let args: Record<string, unknown>;
    if (!result("approval-skill")) {
      name = "get_skill";
      id = "approval-skill";
      args = { name: "approval-configuration" };
    } else if (!result("approval-overview")) {
      name = "get_approval_overview";
      id = "approval-overview";
      args = {};
    } else if (!result("approval-editor")) {
      name = "get_approval_rule_draft";
      id = "approval-editor";
      args = {};
    } else if (clarify && !result("approval-scope-question")) {
      name = "ask_user";
      id = "approval-scope-question";
      args = {
        kind: "choose",
        resourceKind: "none",
        prompt: scopeQuestion,
        options: [
          { label: "All Database Changes", value: "all" },
          { label: "Only high-risk changes", value: "high-risk" },
          { label: "Something else", value: "custom", kind: "custom-input" },
        ],
      };
    } else if (clarify && !result("approval-reviewer-question")) {
      name = "ask_user";
      id = "approval-reviewer-question";
      args = {
        kind: "choose",
        resourceKind: "none",
        prompt: reviewerQuestion,
        options: [
          { label: "Project Owner", value: "owner" },
          { label: "Workspace DBA", value: "dba" },
          {
            label: "Something else",
            value: "custom",
            kind: "custom-input",
            placeholder: "Describe who should review",
          },
        ],
      };
    } else if (!result("approval-prepare")) {
      name = "prepare_approval_rule_draft";
      id = "approval-prepare";
      args = {
        source: "CHANGE_DATABASE",
        title: proposalTitle,
        description:
          "A deterministic provider proposal awaiting native review.",
        condition: "true",
        roles:
          clarify &&
          JSON.parse(result("approval-reviewer-question")!).value === "custom"
            ? ["roles/projectOwner", "roles/workspaceDBA"]
            : ["roles/projectOwner"],
        noApprovalRequired: false,
      };
    } else {
      const prepared = JSON.parse(result("approval-prepare")!);
      name = "done";
      id = "approval-done";
      args = {
        text: prepared.draftId
          ? "This proposal is unsaved. It appends after existing rules, which may take precedence."
          : `Draft refused: ${JSON.stringify(prepared)}`,
        success: Boolean(prepared.draftId),
        actions: prepared.draftId
          ? [{ kind: "draft-approval-rule", draftId: prepared.draftId }]
          : [],
      };
    }
    await fulfill(
      route,
      AIChatResponseSchema,
      create(AIChatResponseSchema, {
        toolCalls: [{ id: callId(id), name, arguments: JSON.stringify(args) }],
      }),
    );
  });
  return {
    requests,
    updates,
    approvalReads,
    approvalReadStatuses,
    persistent: () => updates.filter((request) => !request.validateOnly),
  };
}

async function capture(
  page: Page,
  testInfo: TestInfo,
  name: string,
  prefix = "approval-phase2",
) {
  const directory = process.env.BYTEBASE_E2E_SCREENSHOT_DIR;
  await page.screenshot({
    animations: "allow",
    path: directory
      ? join(directory, `${prefix}-${name}.png`)
      : testInfo.outputPath(`${prefix}-${name}.png`),
  });
}

async function assertFormHeaderFits(
  page: Page,
  approval: ApprovalFlowPage,
  action: Locator,
  testInfo: TestInfo,
  name: string,
) {
  const fieldGroup = approval.sheet
    .locator('[data-slot="form-field-group"]')
    .first();
  const fieldTitle = approval.sheet.locator("#approval-rule-title-title");
  const readGeometry = async () => {
    const [title, help, close, sheet] = await Promise.all([
      approval.sheet
        .getByRole("heading", { name: "Custom Approval Rule", exact: true })
        .boundingBox(),
      action.boundingBox(),
      approval.sheet
        .getByRole("button", { name: "Close", exact: true })
        .boundingBox(),
      approval.sheet.boundingBox(),
    ]);
    const styles = await approval.sheet.evaluate((element) => {
      const group = element.querySelector('[data-slot="form-field-group"]');
      const title = element.querySelector("#approval-rule-title-title");
      const description = element.querySelector(
        '[data-slot="form-field-description"]',
      );
      const groupStyle = group && getComputedStyle(group);
      const titleStyle = title && getComputedStyle(title);
      const descriptionStyle = description && getComputedStyle(description);
      return {
        groupDisplay: groupStyle?.display,
        groupRowGap: groupStyle?.rowGap,
        titleFontSize: titleStyle?.fontSize,
        titleFontWeight: titleStyle?.fontWeight,
        titleColor: titleStyle?.color,
        descriptionColor: descriptionStyle?.color,
      };
    });
    const centerOffsets =
      title && help && close
        ? {
            helpFromTitle:
              help.y + help.height / 2 - title.y - title.height / 2,
            closeFromTitle:
              close.y + close.height / 2 - title.y - title.height / 2,
          }
        : undefined;
    return {
      title,
      help,
      close,
      sheet,
      viewport: page.viewportSize(),
      styles,
      centerOffsets,
    };
  };
  try {
    await expect(fieldGroup).toHaveCSS("display", "flex");
    await expect(fieldGroup).toHaveCSS("row-gap", "24px");
    await expect(fieldTitle).toHaveCSS("font-size", "16px");
    await expect(fieldTitle).toHaveCSS("font-weight", "600");
    await expect
      .poll(
        async () => {
          const { title, help, close, sheet, viewport, centerOffsets } =
            await readGeometry();
          if (!title || !help || !close || !sheet || !viewport) return false;
          const inside = (rect: typeof title) =>
            rect.x >= 0 &&
            rect.y >= 0 &&
            rect.x + rect.width <= viewport.width + 1 &&
            rect.y + rect.height <= viewport.height + 1;
          return (
            inside(title) &&
            inside(help) &&
            inside(close) &&
            sheet.x >= -1 &&
            sheet.x + sheet.width <= viewport.width + 1 &&
            title.x + title.width <= help.x &&
            help.x + help.width <= close.x &&
            Math.abs(help.height - 28) <= 1 &&
            !!centerOffsets &&
            Math.abs(centerOffsets.helpFromTitle) <= 1 &&
            Math.abs(centerOffsets.closeFromTitle) <= 1
          );
        },
        {
          message:
            "Native title, 28px Agent entry, and Close must fit without overlap and share a vertical center",
        },
      )
      .toBe(true);
  } finally {
    await testInfo.attach(`${name}-form-header-geometry`, {
      body: JSON.stringify(await readGeometry(), null, 2),
      contentType: "application/json",
    });
  }
}

async function assertResponseActionStartsAtLeft(
  action: Locator,
  testInfo: TestInfo,
  name: string,
) {
  await action.scrollIntoViewIfNeeded();
  const geometry = await action.evaluate((button) => {
    const group = button.closest("[data-agent-action-group]");
    if (!group) throw new Error("Missing response action group");
    const buttonRect = button.getBoundingClientRect();
    const groupRect = group.getBoundingClientRect();
    return {
      leftGap: buttonRect.left - groupRect.left,
      rightGap: groupRect.right - buttonRect.right,
      buttonWidth: buttonRect.width,
      groupWidth: groupRect.width,
    };
  });
  await testInfo.attach(`${name}-response-action-geometry`, {
    body: JSON.stringify(geometry, null, 2),
    contentType: "application/json",
  });
  expect(Math.abs(geometry.leftGap)).toBeLessThanOrEqual(1);
  expect(geometry.rightGap).toBeGreaterThan(geometry.leftGap + 8);
}

async function assertNativeControlsAreClear(
  page: Page,
  approval: ApprovalFlowPage,
  testInfo: TestInfo,
  name: string,
) {
  const readGeometry = async () => {
    const [create, cancel, caption, noApproval, launcher, sheet, footer] =
      await Promise.all([
        approval.sheet
          .getByRole("button", { name: "Create", exact: true })
          .boundingBox(),
        approval.sheet
          .getByRole("button", { name: "Cancel", exact: true })
          .boundingBox(),
        approval.sheet
          .getByText("No approval required", { exact: true })
          .boundingBox(),
        approval.sheet.getByRole("switch").boundingBox(),
        page.locator("button[data-agent-window]").boundingBox(),
        approval.sheet.boundingBox(),
        approval.sheet.locator('[data-slot="sheet-footer"]').boundingBox(),
      ]);
    return {
      create,
      cancel,
      caption,
      noApproval,
      launcher,
      sheet,
      footer,
      viewport: page.viewportSize(),
    };
  };
  try {
    await expect
      .poll(
        async () => {
          const geometry = await readGeometry();
          const { create, launcher, sheet, viewport } = geometry;
          if (!create || !launcher || !sheet || !viewport) return {};
          const inside = (bounds: typeof create) =>
            bounds.x >= 0 &&
            bounds.x + bounds.width <= viewport.width &&
            bounds.y >= 0 &&
            bounds.y + bounds.height <= viewport.height;
          const clear = (bounds: typeof create | null) =>
            Boolean(
              bounds &&
                (bounds.x >= launcher.x + launcher.width ||
                  launcher.x >= bounds.x + bounds.width ||
                  bounds.y >= launcher.y + launcher.height ||
                  launcher.y >= bounds.y + bounds.height),
            );
          return {
            framed:
              sheet.x >= -1 &&
              sheet.x + sheet.width <= viewport.width + 1 &&
              inside(create) &&
              inside(launcher),
            create: clear(create),
            cancel: clear(geometry.cancel),
            caption: clear(geometry.caption),
            noApproval: clear(geometry.noApproval),
            nativeActionsEndAligned: Boolean(
              geometry.footer &&
                geometry.cancel &&
                create.x > geometry.cancel.x &&
                geometry.footer.x +
                  geometry.footer.width -
                  create.x -
                  create.width <=
                  32 &&
                geometry.cancel.x - geometry.footer.x >
                  geometry.footer.x +
                    geometry.footer.width -
                    create.x -
                    create.width,
            ),
          };
        },
        {
          message:
            "The minimized Agent must leave native actions and the No approval required control readable and unobscured",
        },
      )
      .toEqual({
        framed: true,
        create: true,
        cancel: true,
        caption: true,
        noApproval: true,
        nativeActionsEndAligned: true,
      });
  } finally {
    await testInfo.attach(`${name}-native-control-geometry`, {
      body: JSON.stringify(await readGeometry(), null, 2),
      contentType: "application/json",
    });
  }
}

test.beforeEach(async ({ context }) => {
  const env = environment();
  await env.api.login(env.adminEmail, env.adminPassword);
  await loginBrowserContext(
    context,
    env.baseURL,
    env.adminEmail,
    env.adminPassword,
  );
  await context.addInitScript(() => {
    if (!location.origin.startsWith("http")) return;
    localStorage.setItem("bb.language", "en-US");
    localStorage.setItem(
      "bb.release",
      JSON.stringify({
        ignoreRemindModalTillNextRelease: true,
        nextCheckTs: Date.now() + 86_400_000,
      }),
    );
  });
});

for (const viewport of [
  { label: "desktop", width: 1440, height: 1000 },
  { label: "mobile", width: 390, height: 844 },
]) {
  test(`${viewport.label}: the native form starts and continues its own Agent draft without a page entry`, async ({
    page,
  }, testInfo) => {
    const env = environment();
    const original = await savedSetting(env.api);
    try {
      const baseline = await seed(env.api);
      await page.setViewportSize(viewport);
      const proposalTitle = `E2E ${viewport.label} form proposal`;
      const ai = await stubAI(page, proposalTitle);
      const approval = new ApprovalFlowPage(page, env.baseURL);
      await approval.goto();
      const helpName = /^(Draft|Refine) with Agent$/;
      await expect(page.getByRole("button", { name: helpName })).toHaveCount(0);
      await expect(approval.agent).not.toBeVisible();
      await approval.createManualDraft();
      const draftHelp = approval.sheet.getByRole("button", {
        name: "Draft with Agent",
        exact: true,
      });
      await expect(draftHelp).toBeVisible();
      await expect(draftHelp).toBeEnabled();
      await assertFormHeaderFits(
        page,
        approval,
        draftHelp,
        testInfo,
        `${viewport.label}-blank`,
      );
      await capture(
        page,
        testInfo,
        `${viewport.label}-blank`,
        "approval-form-entry",
      );
      await expect(approval.title).toHaveValue("");
      await draftHelp.click();
      await expect(approval.agent).toBeVisible();
      const action = approval.agent.locator(
        "[data-agent-action-draft-approval-rule]",
      );
      await expect(action).toHaveText("Apply to draft", { timeout: 45_000 });
      expect(
        ai.requests[0]?.messages.find(
          (message) =>
            message.role === AIChatMessageRole.AI_CHAT_MESSAGE_ROLE_USER,
        )?.content,
      ).toBe(
        enUS["custom-approval"]["agent-draft"]["help-prompt"].replace(
          "{{source}}",
          "Change Database",
        ),
      );
      await expect(approval.title).toHaveValue("");
      expect(ai.persistent()).toEqual([]);
      expect(await savedSetting(env.api)).toEqual(baseline);
      await assertResponseActionStartsAtLeft(
        action,
        testInfo,
        `${viewport.label}-form-apply`,
      );
      await action.click();
      await expect(approval.title).toHaveValue(proposalTitle);
      const refineHelp = approval.sheet.getByRole("button", {
        name: "Refine with Agent",
        exact: true,
      });
      await expect(refineHelp).toBeVisible();
      await expect(refineHelp).toBeEnabled();
      await assertFormHeaderFits(
        page,
        approval,
        refineHelp,
        testInfo,
        `${viewport.label}-refine`,
      );
      await capture(
        page,
        testInfo,
        `${viewport.label}-refine`,
        "approval-form-entry",
      );
      expect(ai.persistent()).toEqual([]);
      expect(await savedSetting(env.api)).toEqual(baseline);
      await refineHelp.click();
      await expect(approval.agent).toBeVisible();
      await expect(action).toHaveCount(2);
      await expect(action.first()).toHaveText("Applied to draft");
      await expect(action.last()).toHaveText("Apply to draft", {
        timeout: 45_000,
      });
      expect(
        ai.requests
          .at(-1)
          ?.messages.filter(
            (message) =>
              message.role === AIChatMessageRole.AI_CHAT_MESSAGE_ROLE_USER,
          ),
      ).toHaveLength(2);
      expect(
        ai.requests
          .at(-1)
          ?.messages.findLast(
            (message) =>
              message.role === AIChatMessageRole.AI_CHAT_MESSAGE_ROLE_USER,
          )?.content,
      ).toBe(
        enUS["custom-approval"]["agent-draft"]["refine-prompt"].replace(
          "{{source}}",
          "Change Database",
        ),
      );
      await expect(approval.title).toHaveValue(proposalTitle);
      expect(ai.persistent()).toEqual([]);
      await approval.agent
        .getByRole("button", { name: "Minimize", exact: true })
        .click();
      await approval.sheet
        .getByRole("button", { name: "Cancel", exact: true })
        .click();
      await expect(page.getByRole("button", { name: helpName })).toHaveCount(0);
      expect(await savedSetting(env.api)).toEqual(baseline);
    } finally {
      await env.api.upsertSetting(
        settingName,
        JSON.parse(toJsonString(SettingSchema, original)).value,
        "value.workspace_approval",
      );
    }
  });

  test(`${viewport.label}: two approval choices preserve the observed draft across clarification`, async ({
    page,
  }, testInfo) => {
    const env = environment();
    const original = await savedSetting(env.api);
    try {
      const baseline = await seed(env.api);
      await page.setViewportSize(viewport);
      const proposalTitle = `E2E guided ${viewport.label} approval`;
      const ai = await stubAI(page, proposalTitle, true);
      const approval = new ApprovalFlowPage(page, env.baseURL);
      await approval.goto();
      await approval.createManualDraft();
      const help = approval.sheet.getByRole("button", {
        name: "Draft with Agent",
        exact: true,
      });
      await expect(help).toBeEnabled();
      await assertFormHeaderFits(
        page,
        approval,
        help,
        testInfo,
        `${viewport.label}-guided-blank`,
      );
      await help.click();
      await expect(
        approval.agent.getByText(scopeQuestion, { exact: true }),
      ).toBeVisible({ timeout: 45_000 });
      const scopeOptions = approval.agent.getByRole("radiogroup", {
        name: scopeQuestion,
        exact: true,
      });
      await expect(
        scopeOptions.getByRole("radio", {
          name: "Something else",
          exact: true,
        }),
      ).toBeVisible();
      await expect(approval.title).toHaveValue("");
      expect(ai.persistent()).toEqual([]);
      await capture(
        page,
        testInfo,
        `${viewport.label}-scope-options`,
        "approval-guided-question",
      );
      await scopeOptions
        .getByRole("radio", { name: "All Database Changes", exact: true })
        .click();
      await approval.agent
        .getByRole("button", { name: "Reply", exact: true })
        .click();
      await expect(
        approval.agent.getByText(reviewerQuestion, { exact: true }),
      ).toBeVisible();
      const reviewerOptions = approval.agent.getByRole("radiogroup", {
        name: reviewerQuestion,
        exact: true,
      });
      await expect(
        reviewerOptions.getByRole("radio", {
          name: "Something else",
          exact: true,
        }),
      ).toBeVisible();
      const custom = viewport.label === "mobile";
      await reviewerOptions
        .getByRole("radio", {
          name: custom ? "Something else" : "Project Owner",
          exact: true,
        })
        .click();
      if (custom) {
        const replyInput = approval.agent.getByRole("textbox", {
          name: enUS.agent["custom-input-label"],
          exact: true,
        });
        await expect(replyInput).toHaveValue("");
        const placeholder = approval.agent.locator(
          "[data-agent-input-placeholder]",
        );
        await expect(placeholder).toContainText("Describe who should review");
        await expect(placeholder).not.toContainText(reviewerQuestion);
        await replyInput.fill(customReviewers);
        await expect(placeholder).toHaveCount(0);
      }
      await capture(
        page,
        testInfo,
        `${viewport.label}-${custom ? "custom-reviewers" : "reviewer-options"}`,
        "approval-guided-question",
      );
      await expect(approval.title).toHaveValue("");
      expect(ai.persistent()).toEqual([]);
      if (custom) {
        await expect(approval.agent.locator("[data-agent-send]")).toBeEnabled();
        await approval.agent.locator("[data-agent-send]").click();
      } else {
        await approval.agent
          .getByRole("button", { name: "Reply", exact: true })
          .click();
      }
      const action = approval.agent.locator(
        "[data-agent-action-draft-approval-rule]",
      );
      await expect(action).toHaveText("Apply to draft", { timeout: 45_000 });
      await expect(action.locator("svg")).toHaveCount(0);
      const messages = ai.requests.at(-1)?.messages ?? [];
      const response = (step: string) =>
        JSON.parse(
          messages.find((message) => message.toolCallId?.startsWith(step))
            ?.content ?? "{}",
        );
      expect(response("approval-scope-question-")).toEqual({
        kind: "choose",
        answer: "All Database Changes",
        value: "all",
      });
      expect(response("approval-reviewer-question-")).toEqual(
        custom
          ? {
              kind: "choose",
              answer: `Something else: ${customReviewers}`,
              value: "custom",
              input: customReviewers,
            }
          : { kind: "choose", answer: "Project Owner", value: "owner" },
      );
      expect(
        messages.flatMap((message) =>
          message.toolCalls.filter(
            (call) => call.name === "get_approval_rule_draft",
          ),
        ),
      ).toHaveLength(1);
      await expect(approval.title).toHaveValue("");
      expect(ai.persistent()).toEqual([]);
      expect(await savedSetting(env.api)).toEqual(baseline);
      await assertResponseActionStartsAtLeft(
        action,
        testInfo,
        `${viewport.label}-guided-apply`,
      );
      await capture(
        page,
        testInfo,
        `${viewport.label}-apply-ready`,
        "approval-guided-question",
      );
      await capture(page, testInfo, viewport.label, "approval-apply-text-only");
      await action.click();
      await expect(approval.title).toHaveValue(proposalTitle);
      await expect(
        approval.sheet.getByRole("button", {
          name: "Refine with Agent",
          exact: true,
        }),
      ).toBeVisible();
      expect(ai.persistent()).toEqual([]);
      expect(await savedSetting(env.api)).toEqual(baseline);
      if (await approval.agent.isVisible()) {
        await approval.agent
          .getByRole("button", { name: "Minimize", exact: true })
          .click();
      }
      await approval.sheet
        .getByRole("button", { name: "Create", exact: true })
        .click();
      await expect(approval.sheet).toHaveCount(0);
      expect(ai.persistent()).toHaveLength(1);
      const saved = await savedSetting(env.api);
      if (
        saved.value?.value.case !== "workspaceApproval" ||
        baseline.value?.value.case !== "workspaceApproval"
      )
        throw new Error("Missing approval configuration");
      expect(saved.value.value.value.rules.slice(0, -1)).toEqual(
        baseline.value.value.value.rules,
      );
      expect(saved.value.value.value.rules.at(-1)?.template?.title).toBe(
        proposalTitle,
      );
      expect(
        saved.value.value.value.rules.at(-1)?.template?.flow?.roles,
      ).toEqual(
        custom
          ? ["roles/projectOwner", "roles/workspaceDBA"]
          : ["roles/projectOwner"],
      );
    } finally {
      await env.api.upsertSetting(
        settingName,
        JSON.parse(toJsonString(SettingSchema, original)).value,
        "value.workspace_approval",
      );
    }
  });

  test(`${viewport.label}: Open stays unsaved until native Create and preserves existing rules`, async ({
    page,
  }, testInfo) => {
    const env = environment();
    await env.api.login(env.adminEmail, env.adminPassword);
    const original = await savedSetting(env.api);
    try {
      const baseline = await seed(env.api);
      await page.setViewportSize(viewport);
      const title = `E2E Agent ${viewport.label} proposal`;
      const ai = await stubAI(page, title);
      const approval = new ApprovalFlowPage(page, env.baseURL);
      await approval.goto();
      await approval.ask(
        `Prepare a new Database Change approval rule titled ${title}, for all requests, requiring Project Owner. Do not save it.`,
      );
      const action = approval.agent.locator(
        "[data-agent-action-draft-approval-rule]",
      );
      await expect(action).toHaveText("Open approval rule draft", {
        timeout: 45_000,
      });
      await expect(action).toBeEnabled();
      await expect(action.locator("svg")).toHaveCount(1);
      await expect(action.locator("svg")).toHaveClass(/lucide-arrow-up-right/);
      await assertResponseActionStartsAtLeft(action, testInfo, viewport.label);
      expect(ai.updates.some((update) => update.validateOnly)).toBe(true);
      expect(ai.persistent()).toEqual([]);
      expect(await savedSetting(env.api)).toEqual(baseline);
      await capture(page, testInfo, `${viewport.label}-agent-open`);
      const selectedChat = approval.agent.locator(
        '[data-agent-chat-row]:has(button[aria-current="true"])',
      );
      if ((await selectedChat.count()) === 0)
        await approval.agent
          .getByRole("button", { name: "Chats", exact: true })
          .click();
      const sourceChat = await selectedChat.getAttribute("data-agent-chat-row");
      expect(sourceChat).toBeTruthy();
      if (!(await action.isVisible()))
        await selectedChat.getByRole("button").first().click();
      await action.click();
      await expect(approval.title).toHaveValue(title);
      await expect(
        approval.sheet.getByRole("button", { name: "Create", exact: true }),
      ).toBeEnabled();
      expect(ai.persistent()).toEqual([]);
      expect(await savedSetting(env.api)).toEqual(baseline);
      await assertNativeControlsAreClear(
        page,
        approval,
        testInfo,
        viewport.label,
      );
      await capture(page, testInfo, `${viewport.label}-native-unsaved`);
      const editedTitle = `${title} edited by member`;
      const editedDescription = "Member-reviewed native approval rule.";
      await approval.title.fill(editedTitle);
      await approval.sheet
        .getByRole("textbox", { name: "Description", exact: true })
        .fill(editedDescription);
      await approval.sheet
        .getByRole("button", { name: "Create", exact: true })
        .click();
      await expect(approval.sheet).toHaveCount(0);
      expect(ai.persistent()).toHaveLength(1);
      const saved = await savedSetting(env.api);
      expect(saved.value?.value.case).toBe("workspaceApproval");
      if (
        saved.value?.value.case !== "workspaceApproval" ||
        baseline.value?.value.case !== "workspaceApproval"
      )
        throw new Error("Missing approval configuration");
      expect(saved.value.value.value.rules.slice(0, -1)).toEqual(
        baseline.value.value.value.rules,
      );
      expect(saved.value.value.value.rules.at(-1)?.template?.title).toBe(
        editedTitle,
      );
      expect(saved.value.value.value.rules.at(-1)?.template?.description).toBe(
        editedDescription,
      );
      expect(
        saved.value.value.value.rules.at(-1)?.template?.flow?.roles,
      ).toEqual(["roles/projectOwner"]);
      expect(ai.requests).toHaveLength(5);
      const receipt = approval.agent.locator("[data-agent-action-receipt]");
      const restoreSource = async () => {
        await approval.openAgent();
        if (await receipt.isVisible()) return;
        const row = approval.agent.locator(
          `[data-agent-chat-row="${sourceChat}"]`,
        );
        if (!(await row.isVisible()))
          await approval.agent
            .getByRole("button", { name: "Chats", exact: true })
            .click();
        await row.getByRole("button").first().click();
        await expect(receipt).toBeVisible();
      };
      await restoreSource();
      await expect(receipt.getByText(editedTitle, { exact: true })).toBeVisible();
      await expect(receipt.locator("[data-agent-action-status]")).toHaveText("Saved");
      await expect(receipt.getByRole("button")).toHaveCount(0);
      await expect(action).toHaveCount(0);
      await capture(page, testInfo, `${viewport.label}-approval-saved-receipt`);
      await page.reload();
      await restoreSource();
      await expect(receipt.getByText(editedTitle, { exact: true })).toBeVisible();
      await expect(receipt.locator("[data-agent-action-status]")).toHaveText("Saved");
      expect(ai.requests).toHaveLength(5);
      expect(ai.persistent()).toHaveLength(1);
      await approval.ask("What did I save?");
      await expect(
        approval.agent.getByText(
          "The native approval-rule save is recorded in this chat.",
          { exact: true },
        ),
      ).toBeVisible();
      expect(ai.requests).toHaveLength(6);
      const history = ai.requests
        .at(-1)!
        .messages.map((message) => message.content ?? "")
        .join("\n");
      expect(history).toContain('"kind":"approval-rule"');
      expect(history).toContain(editedTitle);
      expect(history).toContain(editedDescription);
      expect(ai.persistent()).toHaveLength(1);
    } finally {
      await env.api.upsertSetting(
        settingName,
        JSON.parse(toJsonString(SettingSchema, original)).value,
        "value.workspace_approval",
      );
    }
  });
}

for (const change of ["edited", "reopened"]) {
  test(`clarification refuses an ${change} editor without rebasing the observed draft`, async ({
    page,
  }, testInfo) => {
    const env = environment();
    const original = await savedSetting(env.api);
    try {
      const baseline = await seed(env.api);
      const ai = await stubAI(page, "E2E stale clarification proposal", true);
      const approval = new ApprovalFlowPage(page, env.baseURL);
      await approval.goto();
      await approval.createManualDraft();
      await approval.sheet
        .getByRole("button", { name: "Draft with Agent", exact: true })
        .click();
      const scopeOptions = approval.agent.getByRole("radiogroup", {
        name: scopeQuestion,
        exact: true,
      });
      await expect(scopeOptions).toBeVisible({ timeout: 45_000 });
      await scopeOptions
        .getByRole("radio", { name: "All Database Changes", exact: true })
        .click();
      await approval.agent
        .getByRole("button", { name: "Reply", exact: true })
        .click();
      const reviewerOptions = approval.agent.getByRole("radiogroup", {
        name: reviewerQuestion,
        exact: true,
      });
      await expect(reviewerOptions).toBeVisible();
      await approval.agent
        .getByRole("button", { name: "Minimize", exact: true })
        .click();
      if (change === "reopened") {
        await approval.sheet
          .getByRole("button", { name: "Cancel", exact: true })
          .click();
        await approval.createManualDraft();
      } else {
        await approval.title.fill(
          "E2E member changed the title during clarification",
        );
      }
      const preservedTitle = await approval.title.inputValue();
      await approval.openAgent();
      await reviewerOptions
        .getByRole("radio", { name: "Project Owner", exact: true })
        .click();
      await approval.agent
        .getByRole("button", { name: "Reply", exact: true })
        .click();
      await expect(
        approval.agent.getByText("Draft refused:", { exact: false }),
      ).toContainText("The approval rule editor changed", { timeout: 45_000 });
      await expect(
        approval.agent.locator("[data-agent-action-draft-approval-rule]"),
      ).toHaveCount(0);
      await expect(approval.title).toHaveValue(preservedTitle);
      expect(ai.updates).toEqual([]);
      expect(await savedSetting(env.api)).toEqual(baseline);
      const draftReads = ai.requests
        .at(-1)
        ?.messages.flatMap((message) =>
          message.toolCalls.filter(
            (call) => call.name === "get_approval_rule_draft",
          ),
        );
      expect(draftReads).toHaveLength(1);
      await testInfo.attach(`${change}-clarification-tool-history`, {
        body: JSON.stringify(ai.requests.at(-1)?.messages, null, 2),
        contentType: "application/json",
      });
      await capture(page, testInfo, `desktop-${change}-during-clarification`);
    } finally {
      await env.api.upsertSetting(
        settingName,
        JSON.parse(toJsonString(SettingSchema, original)).value,
        "value.workspace_approval",
      );
    }
  });
}

test("Apply refuses a stale revision and records an explicitly saved rule refinement", async ({
  page,
  context,
}, testInfo) => {
  const env = environment();
  await env.api.login(env.adminEmail, env.adminPassword);
  const original = await savedSetting(env.api);
  try {
    const baseline = await seed(env.api);
    const ai = await stubAI(page, "E2E refined unsaved proposal");
    const approval = new ApprovalFlowPage(page, env.baseURL);
    await approval.goto();
    await approval.openAgent();
    await approval.agent
      .getByRole("button", { name: "Minimize", exact: true })
      .click();
    await approval.createManualDraft();
    await approval.title.fill("E2E member original local title");
    await approval.ask(
      "Refine this unsaved Database Change form, using the title E2E refined unsaved proposal, all requests, and Project Owner. Do not save.",
    );
    const action = approval.agent.locator(
      "[data-agent-action-draft-approval-rule]",
    );
    await expect(action).toHaveText("Apply to draft", { timeout: 45_000 });
    await assertResponseActionStartsAtLeft(action, testInfo, "desktop-apply");
    await capture(page, testInfo, "desktop-agent-apply-ready");
    // Agent is above native sheets. Minimize it before editing the underlying form.
    await approval.agent
      .getByRole("button", { name: "Minimize", exact: true })
      .click();
    await approval.title.fill("E2E member newer local title");
    await approval.openAgent();
    await action.click();
    await expect(
      approval.agent.getByText("Couldn't apply this draft.", { exact: false }),
    ).toBeVisible();
    await expect(approval.title).toHaveValue("E2E member newer local title");
    expect(ai.persistent()).toEqual([]);
    expect(await savedSetting(env.api)).toEqual(baseline);
    await capture(page, testInfo, "desktop-stale-revision-refused");
    await approval.ask(
      "Read the current local fields again and prepare a fresh proposal titled E2E refined unsaved proposal, all requests, requiring Project Owner. Do not save.",
    );
    await expect(action).toHaveCount(2);
    await expect(action.last()).toBeEnabled();
    await action.last().click();
    await expect(approval.title).toHaveValue("E2E refined unsaved proposal");
    expect(ai.persistent()).toEqual([]);
    expect(await savedSetting(env.api)).toEqual(baseline);
    await capture(page, testInfo, "desktop-native-applied-unsaved");
    await approval.openAgent();
    await approval.agent
      .getByRole("button", { name: "Minimize", exact: true })
      .click();
    await approval.sheet
      .getByRole("button", { name: "Cancel", exact: true })
      .click();
    const row = page
      .getByText(seedRules[0].template.title, { exact: true })
      .locator("..");
    await row.locator("button").first().click();
    await expect(approval.title).toHaveValue(seedRules[0].template.title);
    await expect(
      approval.sheet.getByRole("button", {
        name: /^(Draft|Refine) with Agent$/,
      }),
    ).toBeVisible();
    await approval.ask(
      "Prepare a replacement proposal for this saved rule. Do not save it.",
    );
    await expect(action).toHaveCount(3);
    await expect(action.last()).toHaveText("Apply to draft");
    await expect(approval.title).toHaveValue(seedRules[0].template.title);
    expect(ai.persistent()).toEqual([]);
    expect(await savedSetting(env.api)).toEqual(baseline);
    await action.last().click();
    await expect(approval.title).toHaveValue("E2E refined unsaved proposal");
    expect(ai.persistent()).toEqual([]);
    const editedTitle = "E2E member-reviewed saved rule refinement";
    await approval.title.fill(editedTitle);
    await approval.sheet
      .getByRole("button", { name: "Update", exact: true })
      .click();
    await expect(approval.sheet).toHaveCount(0);
    const saved = await savedSetting(env.api);
    if (
      saved.value?.value.case !== "workspaceApproval" ||
      baseline.value?.value.case !== "workspaceApproval"
    )
      throw new Error("Missing approval configuration");
    expect(saved.value.value.value.rules[0]?.template?.title).toBe(editedTitle);
    expect(saved.value.value.value.rules.slice(1)).toEqual(
      baseline.value.value.value.rules.slice(1),
    );
    expect(ai.persistent()).toHaveLength(1);
    const callsAfterSave = ai.requests.length;
    await approval.openAgent();
    const receipt = approval.agent.locator("[data-agent-action-receipt]");
    await expect(receipt.getByText(editedTitle, { exact: true })).toBeVisible();
    await expect(receipt.locator("[data-agent-action-status]")).toHaveText("Saved");
    await expect(receipt.getByRole("button")).toHaveCount(0);
    expect(ai.requests).toHaveLength(callsAfterSave);
    await capture(page, testInfo, "desktop-approval-refinement-saved-receipt");
    await context.clearCookies();
    await approval.ask(
      "Read current saved approval settings without changing anything.",
    );
    const recovery = page.locator("[data-session-expired-surface]");
    await expect(recovery).toBeVisible({ timeout: 45_000 });
    await expect.poll(() =>
      page.locator("#bb-react-layer-agent").evaluate((layer) =>
        layer.getAttribute("aria-hidden") === "true" ||
        layer.hasAttribute("inert") || layer.hasAttribute("data-base-ui-inert"),
      ),
    ).toBe(true);
    await expect(approval.agent.getByRole("textbox")).toHaveCount(0);
    await expect
      .poll(() =>
        recovery.evaluate((surface) =>
          surface.contains(document.activeElement),
        ),
      )
      .toBe(true);
    await capture(page, testInfo, "desktop-critical-session-recovery");
  } finally {
    await env.api.upsertSetting(
      settingName,
      JSON.parse(toJsonString(SettingSchema, original)).value,
      "value.workspace_approval",
    );
  }
});

test("native Create refuses a changed saved baseline and preserves the unsaved form", async ({
  page,
}, testInfo) => {
  const env = environment();
  await env.api.login(env.adminEmail, env.adminPassword);
  const original = await savedSetting(env.api);
  try {
    await seed(env.api);
    const title = "E2E baseline conflict proposal";
    const ai = await stubAI(page, title);
    const approval = new ApprovalFlowPage(page, env.baseURL);
    await approval.goto();
    await approval.ask(
      `Prepare a new Database Change rule titled ${title}, all requests, requiring Project Owner. Do not save.`,
    );
    const action = approval.agent.locator(
      "[data-agent-action-draft-approval-rule]",
    );
    await expect(action).toBeEnabled({ timeout: 45_000 });
    await action.click();
    await expect(approval.title).toHaveValue(title);
    await env.api.upsertSetting(
      settingName,
      {
        workspaceApproval: {
          rules: [
            ...seedRules,
            {
              source: "REQUEST_ROLE",
              condition: { expression: "true" },
              template: {
                title: "E2E concurrent member rule",
                flow: { roles: ["roles/projectOwner"] },
              },
            },
          ],
        },
      },
      "value.workspace_approval",
    );
    const changed = await savedSetting(env.api);
    await approval.sheet
      .getByRole("button", { name: "Create", exact: true })
      .click();
    await expect(
      approval.sheet.getByText("Approval configuration changed.", {
        exact: false,
      }),
    ).toBeVisible();
    await expect(approval.title).toHaveValue(title);
    expect(ai.persistent()).toEqual([]);
    expect(await savedSetting(env.api)).toEqual(changed);
    await capture(page, testInfo, "desktop-baseline-conflict-refused");
  } finally {
    await env.api.upsertSetting(
      settingName,
      JSON.parse(toJsonString(SettingSchema, original)).value,
      "value.workspace_approval",
    );
  }
});

test("a member without settings permission receives no actionable approval draft", async ({
  page,
  context,
}) => {
  const env = environment();
  await env.api.login(env.adminEmail, env.adminPassword);
  const email = `approval-restricted-${Date.now()}@example.com`;
  const { workspace } = await env.api.getActuatorInfo();
  try {
    await env.api.createUser(
      email,
      "12345678",
      "Approval E2E restricted member",
    );
    await env.api.addWorkspaceRoleMember(
      workspace,
      email,
      "roles/workspaceMember",
    );
    await context.clearCookies();
    await loginBrowserContext(context, env.baseURL, email, "12345678");
    const ai = await stubAI(page, "E2E forbidden approval proposal");
    await page.goto(`${env.baseURL}/custom-approval`);
    await expect(
      page.getByRole("heading", { name: "Missing required permissions" }),
    ).toBeVisible({ timeout: 45_000 });
    await expect(
      page.getByText("bb.settings.get", { exact: true }),
    ).toBeVisible();
    await expect(
      page.getByRole("button", { name: "Create", exact: true }),
    ).toHaveCount(0);
    await page.goto(`${env.baseURL}/landing`);
    const approval = new ApprovalFlowPage(page, env.baseURL);
    await approval.ask(
      "Prepare a new Database Change approval rule for all requests requiring Project Owner. Do not save.",
    );
    await expect(
      approval.agent.getByText("Draft refused:", { exact: false }),
    ).toBeVisible({ timeout: 45_000 });
    await expect(
      approval.agent.locator("[data-agent-action-draft-approval-rule]"),
    ).toHaveCount(0);
    expect(ai.updates).toEqual([]);
    expect(ai.approvalReads).toEqual([`settings/${settingName}`]);
    expect(ai.approvalReadStatuses).toEqual([403]);
  } finally {
    await env.api.removeWorkspaceRoleMember(
      workspace,
      email,
      "roles/workspaceMember",
    );
    await env.api.deleteUser(email);
  }
});

test("an unavailable approval feature cannot prepare or open a native rule draft", async ({
  page,
}) => {
  const env = environment();
  await env.api.login(env.adminEmail, env.adminPassword);
  const original = await savedSetting(env.api);
  const license = resolveLicense();
  expect(
    license,
    "The existing enterprise fixture license is required for cleanup",
  ).not.toBe("");
  try {
    const baseline = await seed(env.api);
    await env.api.uploadLicense("");
    expect((await env.api.getSubscription()).plan).toBe("FREE");
    const ai = await stubAI(page, "E2E unavailable feature proposal");
    const approval = new ApprovalFlowPage(page, env.baseURL);
    await approval.goto();
    await page
      .getByRole("button", { name: "Create", exact: true })
      .first()
      .click();
    await expect(approval.sheet).toHaveCount(0);
    await approval.ask(
      "Prepare a new Database Change approval rule for all requests requiring Project Owner. Do not save.",
    );
    await expect(
      approval.agent.getByText("Draft refused:", { exact: false }),
    ).toBeVisible({ timeout: 45_000 });
    await expect(
      approval.agent.locator("[data-agent-action-draft-approval-rule]"),
    ).toHaveCount(0);
    expect(ai.updates).toEqual([]);
    expect(await savedSetting(env.api)).toEqual(baseline);
  } finally {
    await env.api.uploadLicense(license);
    await env.api.upsertSetting(
      settingName,
      JSON.parse(toJsonString(SettingSchema, original)).value,
      "value.workspace_approval",
    );
  }
});
