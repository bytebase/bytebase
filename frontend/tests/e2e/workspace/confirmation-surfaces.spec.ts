import { randomUUID } from "node:crypto";
import { fromBinary, fromJsonString } from "@bufbuild/protobuf";
import { expect, test, type Locator, type Page } from "@playwright/test";
import enUS from "../../../src/locales/en-US.json";
import { GetPolicyRequestSchema } from "../../../src/types/proto-es/v1/org_policy_service_pb";
import { loadTestEnv } from "../framework/env";

test.setTimeout(120_000);

type ApprovalSetting = {
  value: {
    workspaceApproval: { rules?: Record<string, unknown>[] };
    [key: string]: unknown;
  };
};
type MaskingPolicy = Record<string, unknown> & {
  maskingRulePolicy?: { rules?: { id: string; [key: string]: unknown }[] };
};

const approvalCopy = enUS["custom-approval"];
const maskingCopy = enUS.settings["sensitive-data"]["global-rules"];

async function dismissErrorNotification(page: Page, message: string) {
  const close = page.locator('[data-type="error"]').filter({ hasText: message })
    .getByRole("button", { name: enUS.common.close, exact: true, includeHidden: true });
  await close.click();
  await expect(close).toHaveCount(0);
}

async function readApproval(page: Page, baseURL: string, token: string) {
  const response = await page.request.get(`${baseURL}/v1/settings/WORKSPACE_APPROVAL`, {
    headers: { Authorization: `Bearer ${token}` },
  });
  expect(response.status()).toBe(200);
  const setting = await response.json() as ApprovalSetting;
  expect(setting.value?.workspaceApproval).toBeDefined();
  return setting;
}

async function readMasking(page: Page, baseURL: string, token: string, workspace: string) {
  const response = await page.request.get(`${baseURL}/v1/${workspace}/policies/masking_rule`, {
    headers: { Authorization: `Bearer ${token}` },
  });
  expect([200, 404]).toContain(response.status());
  return response.status() === 404 ? null : await response.json() as MaskingPolicy;
}

async function expectInViewport(page: Page, surface: Locator) {
  await expect(surface).toBeVisible();
  await expect.poll(async () => {
    const box = await surface.boundingBox();
    const viewport = page.viewportSize()!;
    return !!box && box.x >= -1 && box.y >= -1 &&
      box.x + box.width <= viewport.width + 1 &&
      box.y + box.height <= viewport.height + 1;
  }).toBe(true);
  for (const button of await surface.getByRole("button").all()) {
    if (!await button.isVisible()) continue;
    await button.scrollIntoViewIfNeeded();
    const box = await button.boundingBox();
    const viewport = page.viewportSize()!;
    expect(box!.x).toBeGreaterThanOrEqual(-1);
    expect(box!.x + box!.width).toBeLessThanOrEqual(viewport.width + 1);
  }
}

async function expectAnchored(page: Page, popup: Locator, trigger: Locator) {
  await expectInViewport(page, popup);
  await expect(page.getByRole("alertdialog")).toHaveCount(0);
  await expect(trigger).toBeVisible();
  await expect.poll(async () => {
    const anchor = await trigger.boundingBox();
    const box = await popup.boundingBox();
    if (!anchor || !box) return false;
    const horizontalGap = Math.max(anchor.x - box.x - box.width, box.x - anchor.x - anchor.width, 0);
    const verticalGap = Math.max(anchor.y - box.y - box.height, box.y - anchor.y - anchor.height, 0);
    return box.width <= 360 && horizontalGap <= 16 && verticalGap <= 16;
  }).toBe(true);
}

test("failed project purge keeps the warning and actions reachable in landscape", async ({ page }) => {
  const env = loadTestEnv();
  const title = "Landscape purge confirmation";
  const project = await env.api.createProject(`purge-layout-${randomUUID().slice(0, 8)}`, title);
  // Permanent deletion is only available after the project is archived.
  await env.api.deleteProject(project.name);
  const message = "Could not delete this project. There are still databases assigned to this project. Please move them to another project and try again.";
  await page.route("**/bytebase.v1.ProjectService/DeleteProject", (route) =>
    route.fulfill({ status: 400, json: { code: "failed_precondition", message } })
  );
  await page.setViewportSize({ width: 568, height: 320 });
  await page.goto(`${env.baseURL}/${project.name}/settings`);
  await page.getByRole("button", { name: enUS.common.delete, exact: true }).click();
  const dialog = page.getByRole("alertdialog", { name: enUS.project.settings["confirm-delete-project-title"].replace("{{name}}", title) });
  const confirm = dialog.getByRole("button", { name: enUS.common.delete, exact: true });
  await confirm.click();
  const failure = dialog.getByRole("alert");
  await expect(failure).toContainText(message);
  await expectInViewport(page, dialog);
  await dismissErrorNotification(page, message);
  await expect(dialog.getByText(message)).toHaveCount(1);
  const gaps = await failure.evaluate((alert) => {
    const bounds = alert.getBoundingClientRect();
    return [
      bounds.top - alert.previousElementSibling!.getBoundingClientRect().bottom,
      alert.nextElementSibling!.getBoundingClientRect().top - bounds.bottom,
    ];
  });
  expect(gaps).toEqual([16, 16]);
  const cancel = dialog.getByRole("button", { name: enUS.common.cancel, exact: true });
  for (const target of [dialog.getByRole("heading"), failure, confirm, cancel]) {
    await target.scrollIntoViewIfNeeded();
    await expect(target).toBeInViewport({ ratio: 1 });
  }
  await confirm.click({ trial: true, timeout: 5000 });
  await cancel.click({ timeout: 5000 });
  await expect(dialog).toHaveCount(0);
});

for (const width of [1280, 390]) {
  test(`exemption read failure offers recovery at ${width}px`, async ({ page }, testInfo) => {
    const env = loadTestEnv();
    const project = await env.api.createProject(`confirmation-read-${randomUUID().slice(0, 8)}`, "E2E exemption read recovery");
    const policyName = `${project.name}/policies/masking_exemption`;
    let failReads = true;
    let failedReads = 0;
    let retryReads = 0;
    await page.setViewportSize({ width, height: 844 });
    await page.route("**/bytebase.v1.OrgPolicyService/GetPolicy", async (route) => {
      const request = route.request();
      const body = request.postDataBuffer()!;
      const policy = request.headers()["content-type"]?.startsWith("application/proto")
        ? fromBinary(GetPolicyRequestSchema, body)
        : fromJsonString(GetPolicyRequestSchema, body.toString());
      if (policy.name !== policyName) {
        await route.continue();
        return;
      }
      if (failReads) {
        failedReads++;
        await route.fulfill({
          status: 503,
          contentType: "application/json",
          body: JSON.stringify({ code: "unavailable", message: "E2E policy read unavailable" }),
        });
      } else {
        retryReads++;
        await route.continue();
      }
    });
    try {
      await page.goto(`${env.baseURL}/${project.name}/masking-exemption`);
      const failure = page.getByRole("alert").filter({
        has: page.getByRole("button", { name: enUS.common.retry, exact: true }),
      });
      await expect(failure).toBeVisible();
      expect(failedReads).toBeGreaterThan(0);
      await expectInViewport(page, failure);
      await page.screenshot({ path: testInfo.outputPath(`exemption-read-failure-${width}.png`) });
      failReads = false;
      await failure.getByRole("button", { name: enUS.common.retry, exact: true }).click();
      await expect(failure).toHaveCount(0);
      await expect(page.getByText(enUS.project["masking-exemption"]["no-exemptions"], { exact: true }).first()).toBeVisible();
      expect(retryReads).toBeGreaterThan(0);
    } finally {
      await env.api.deleteProject(project.name);
    }
  });

  test(`approval deletion stays anchored and preserves its row controls at ${width}px`, async ({ page }, testInfo) => {
    const env = loadTestEnv();
    const token = await env.api.login(env.adminEmail, env.adminPassword);
    const original = await readApproval(page, env.baseURL, token);
    const title = `E2E confirmation approval ${randomUUID().slice(0, 8)}`;
    await page.setViewportSize({ width, height: 844 });
    try {
      await env.api.upsertSetting("WORKSPACE_APPROVAL", {
        ...original.value,
        workspaceApproval: {
          ...original.value.workspaceApproval,
          rules: [...(original.value.workspaceApproval.rules ?? []), {
            source: "CHANGE_DATABASE",
            condition: { expression: "false" },
            template: { title, flow: { roles: ["roles/workspaceAdmin"] } },
          }],
        },
      }, "value.workspace_approval");
      await page.goto(`${env.baseURL}/custom-approval`);
      const row = page.getByText(title, { exact: true }).locator("..");
      const trigger = row.getByRole("button", { name: enUS.common.delete, exact: true });
      const edit = row.getByRole("button", { name: enUS.common.edit, exact: true });
      await expect(trigger).toBeVisible();
      for (const action of [edit, trigger]) {
        await expect(action).toHaveCSS("width", "24px");
        await expect(action).toHaveCSS("height", "24px");
        await expect(action.locator("svg")).toHaveCSS("width", "12px");
        await expect(action.locator("svg")).toHaveCSS("height", "12px");
      }
      await trigger.click();
      const popup = page.getByRole("dialog", {
        name: approvalCopy["delete-rule-title"].replace("{{name}}", title), exact: true,
      });
      await expectAnchored(page, popup, trigger);
      await expect(edit).toBeVisible();
      await expect(popup.getByRole("button", { name: enUS.common.cancel, exact: true })).toBeFocused();
      await page.screenshot({ path: testInfo.outputPath(`approval-delete-${width}.png`) });
      await popup.getByRole("button", { name: enUS.common.cancel, exact: true }).click();
      await expect(popup).toHaveCount(0);
      await expect(trigger).toBeFocused();
      await trigger.click();
      await expect(popup).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(popup).toHaveCount(0);
      await expect(trigger).toBeFocused();

      await edit.click();
      const form = page.getByRole("dialog").filter({ has: page.locator("#approval-rule-title") });
      await expect(form.locator("#approval-rule-title")).toHaveValue(title);
      await expect(page.getByRole("alertdialog")).toHaveCount(0);
      await expectInViewport(page, form);
      await page.screenshot({ path: testInfo.outputPath(`approval-form-${width}.png`) });
      await form.getByRole("button", { name: enUS.common.cancel, exact: true }).click();
      await expect(form).toHaveCount(0);
      expect((await readApproval(page, env.baseURL, token)).value.workspaceApproval.rules)
        .toContainEqual(expect.objectContaining({ template: expect.objectContaining({ title }) }));

      await trigger.click();
      await popup.getByRole("button", { name: enUS.common.delete, exact: true }).click();
      await expect(page.getByText(title, { exact: true })).toHaveCount(0);
      await expect.poll(async () => (await readApproval(page, env.baseURL, token))
        .value.workspaceApproval.rules?.some((rule) => (rule.template as { title?: string } | undefined)?.title === title) ?? false).toBe(false);
    } finally {
      await env.api.upsertSetting("WORKSPACE_APPROVAL", original.value, "value.workspace_approval");
    }
  });

  test(`global masking deletion keeps the existing contextual surface at ${width}px`, async ({ page }, testInfo) => {
    const env = loadTestEnv();
    const token = await env.api.login(env.adminEmail, env.adminPassword);
    const { workspace } = await env.api.getActuatorInfo();
    const original = await readMasking(page, env.baseURL, token, workspace);
    const id = randomUUID();
    const title = `E2E confirmation masking ${id.slice(0, 8)}`;
    await page.setViewportSize({ width, height: 844 });
    try {
      await env.api.upsertPolicy(workspace, "masking_rule", {
        ...original,
        type: "MASKING_RULE",
        maskingRulePolicy: {
          ...original?.maskingRulePolicy,
          rules: [...(original?.maskingRulePolicy?.rules ?? []), {
            id, semanticType: "bb.default", condition: { title, expression: "false" },
          }],
        },
      });
      await page.goto(`${env.baseURL}/global-masking`);
      const edit = page.getByRole("button", { name: maskingCopy["edit-rule"].replace("{{name}}", title), exact: true });
      await edit.click();
      const name = page.getByRole("textbox", { name: maskingCopy.name, exact: true });
      await expect(name).toHaveValue(title);
      await page.getByRole("dialog").getByRole("button", { name: enUS.common.cancel, exact: true }).click();
      await expect(name).toHaveCount(0);
      const row = page.getByTestId("masking-rule-row").filter({ has: edit });
      const trigger = row.getByRole("button", { name: maskingCopy["delete-rule"], exact: true });
      const popup = page.getByRole("dialog", { name: maskingCopy["delete-rule-tip"], exact: true });
      await trigger.click();
      await expectAnchored(page, popup, trigger);
      await expect(popup.getByText(title, { exact: true })).toBeVisible();
      await page.screenshot({ path: testInfo.outputPath(`global-masking-delete-${width}.png`) });
      await popup.getByRole("button", { name: enUS.common.cancel, exact: true }).click();
      await expect(popup).toHaveCount(0);
      await expect(trigger).toBeFocused();
      await trigger.click();
      await expect(popup).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(popup).toHaveCount(0);
      await expect(trigger).toBeFocused();
      await expect(edit).toBeEnabled();
      await trigger.click();
      const message = "The masking rule could not be deleted.";
      await page.route("**/bytebase.v1.OrgPolicyService/UpdatePolicy", (route) =>
        route.fulfill({ status: 400, json: { code: "failed_precondition", message } }),
        { times: 1 }
      );
      const confirm = popup.getByRole("button", { name: enUS.common.delete, exact: true });
      await confirm.click();
      await expect(popup.getByRole("alert")).toContainText(message);
      await dismissErrorNotification(page, message);
      await expect(popup.getByText(message)).toHaveCount(1);
      await expect(page.getByText(maskingCopy.error["save-failed"])).toHaveCount(0);
      await expectInViewport(page, popup);
      await confirm.click();
      await expect(edit).toHaveCount(0);
      await expect.poll(async () => (await readMasking(page, env.baseURL, token, workspace))
        ?.maskingRulePolicy?.rules?.some((rule) => rule.id === id) ?? false).toBe(false);
    } finally {
      if (original) await env.api.upsertPolicy(workspace, "masking_rule", original);
      else {
        const response = await page.request.delete(`${env.baseURL}/v1/${workspace}/policies/masking_rule`, {
          headers: { Authorization: `Bearer ${token}` },
        });
        expect([200, 204, 404]).toContain(response.status());
      }
    }
  });

  test(`permanent project purge remains an urgent alert and is canceled at ${width}px`, async ({ page }, testInfo) => {
    const env = loadTestEnv();
    const title = `E2E purge confirmation ${randomUUID().slice(0, 8)}`;
    const project = await env.api.createProject(`confirmation-purge-${randomUUID().slice(0, 8)}`, title);
    await env.api.deleteProject(project.name);
    let deleteAttempts = 0;
    await page.route((url) => /\/bytebase\.v1\.ProjectService\/(DeleteProject|PurgeProject)$/.test(url.pathname) || url.pathname === `/v1/${project.name}` || url.pathname === `/v1/${project.name}:purge`, async (route) => {
      if (/\/(DeleteProject|PurgeProject)$/.test(new URL(route.request().url()).pathname) || route.request().method() === "DELETE" || new URL(route.request().url()).pathname.endsWith(":purge")) {
        deleteAttempts++;
        await route.abort();
      } else await route.continue();
    });
    await page.setViewportSize({ width, height: 844 });
    await page.goto(`${env.baseURL}/${project.name}/settings`);
    await page.getByRole("button", { name: enUS.common.delete, exact: true }).click();
    const alert = page.getByRole("alertdialog", {
      name: enUS.project.settings["confirm-delete-project-title"].replace("{{name}}", title), exact: true,
    });
    await expectInViewport(page, alert);
    await expect(alert.getByText(enUS.project.settings["confirm-delete-project"], { exact: true })).toBeVisible();
    const cancel = alert.getByRole("button", { name: enUS.common.cancel, exact: true });
    const gap = await cancel.evaluate((button) => {
      const footer = button.parentElement!;
      return footer.getBoundingClientRect().top - footer.previousElementSibling!.getBoundingClientRect().bottom;
    });
    expect(gap).toBe(24);
    await expect(alert.getByRole("button", { name: enUS.common.delete, exact: true })).toBeEnabled();
    await page.screenshot({ path: testInfo.outputPath(`project-purge-alert-${width}.png`) });
    await cancel.click();
    await expect(alert).toHaveCount(0);
    expect(deleteAttempts).toBe(0);
    expect((await env.api.getProject(project.name)).state).toBe("DELETED");
  });
}
