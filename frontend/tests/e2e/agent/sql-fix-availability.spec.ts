import type { Locator, Page } from "@playwright/test";
import { answer, expect, test } from "../agent-token-budget/token-budget.fixture";
import { loadTestEnv } from "../framework/env";
import { loginBrowserContext } from "../framework/sign-in";
import { expectAgentResponseActionAlignment } from "./agent-action-appearance";
import {
  captureSqlFixScreenshots,
  createSqlFixFixture,
  openSqlFixDiagnostic,
  waitForRenderedSqlFixDiff,
} from "./sql-fix-helpers";

test.setTimeout(180_000);
test.use({ actionTimeout: 15_000 });

const busyMessage =
  "Wait for this diagnostic to finish before applying the suggestion.";

async function statusAlertStyle(alert: Locator) {
  return alert.evaluate((element) => {
    const style = getComputedStyle(element);
    const icon = getComputedStyle(element.querySelector("svg")!);
    return {
      background: style.backgroundColor,
      border: style.borderTopColor,
      borderWidth: style.borderTopWidth,
      radius: style.borderRadius,
      padding: style.padding,
      color: style.color,
      fontSize: style.fontSize,
      lineHeight: style.lineHeight,
      iconColor: icon.color,
      iconWidth: icon.width,
      iconHeight: icon.height,
    };
  });
}

function observeMutations(page: Page, requests: string[] = []) {
  page.on("request", (request) => {
    const path = new URL(request.url()).pathname;
    if (
      ["PATCH", "PUT", "DELETE"].includes(request.method()) ||
      (request.method() === "POST" &&
        /\/(?:Create|Update|Delete|Undelete|BatchRun|BatchCancel|Run|Approve|Reject|Query|Export|AdminExecute)[^/]*$/.test(
          path
        ))
    ) {
      requests.push(`${request.method()} ${path}`);
    }
  });
  return requests;
}

async function expectContained(surface: Locator, page: Page) {
  const viewport = page.viewportSize()!;
  const bounds = await surface.boundingBox();
  expect(bounds).not.toBeNull();
  expect(bounds!.x).toBeGreaterThanOrEqual(0);
  expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(viewport.width + 1);
  for (const button of await surface.getByRole("button").all()) {
    if (!(await button.isVisible())) continue;
    expect(
      await button.evaluate((node) => node.scrollWidth - node.clientWidth)
    ).toBeLessThanOrEqual(1);
    const rect = (await button.boundingBox())!;
    expect(rect.x).toBeGreaterThanOrEqual(bounds!.x - 1);
    expect(rect.x + rect.width).toBeLessThanOrEqual(
      bounds!.x + bounds!.width + 1
    );
  }
}

async function expectPreviewOnly(page: Page, dialog: Locator, reason: string) {
  await expect(dialog).toBeVisible();
  await waitForRenderedSqlFixDiff(dialog);
  await expect(dialog.getByRole("alert")).toHaveText(reason);
  await expect(
    dialog.getByText("Read-only suggestion", { exact: true })
  ).toBeVisible();
  await expect(
    dialog.getByRole("button", { name: "Apply to draft", exact: true })
  ).toHaveCount(0);
  await expect(
    dialog.getByRole("button", { name: "Review current SQL", exact: true })
  ).toHaveCount(0);
  await expect(
    dialog.getByRole("button", { name: "Open original change", exact: true })
  ).toHaveCount(0);
  const actions = dialog.locator("[data-agent-action-group]");
  await expect(actions.getByRole("button")).toHaveText(["Close"]);
  await expect(actions.getByRole("button", { name: "Close", exact: true }))
    .toBeEnabled();
  await expectContained(dialog, page);
}

async function expectUnavailableEntry(
  page: Page,
  response: Locator,
  reason: string
) {
  await expect(response.getByText(reason, { exact: true })).toBeVisible({
    timeout: 30_000,
  });
  await expect(response.locator("[data-agent-action-review-sql-fix]"))
    .toHaveCount(0);
  await expect(response.locator("[data-agent-action-recover-sql-fix]"))
    .toHaveCount(0);
  const view = response.locator("[data-agent-action-view-sql-fix]");
  await expect(view).toBeEnabled();
  await expectAgentResponseActionAlignment(view);
  await expect(view).toHaveAttribute("data-agent-primary-action", "true");
  await expect(response.locator("[data-agent-primary-action]")).toHaveCount(1);
  const reasonBounds = (await response.getByText(reason, { exact: true })
    .boundingBox())!;
  const viewBounds = (await view.boundingBox())!;
  expect(viewBounds.y).toBeGreaterThanOrEqual(
    reasonBounds.y + reasonBounds.height - 1
  );
  await expectContained(response, page);
  return view;
}

async function reopenMinimizedAgent(page: Page) {
  await page.getByRole("button", { name: "Agent", exact: true })
    .and(page.locator("[data-agent-window]"))
    .click();
}

async function selectedChatId(agent: Locator) {
  const selected = agent.locator(
    '[data-agent-chat-row]:has(button[aria-current="true"])'
  );
  if (!(await selected.isVisible())) {
    await agent.getByRole("button", { name: "Chats", exact: true }).click();
  }
  await expect(selected).toBeVisible();
  const id = await selected.getAttribute("data-agent-chat-row");
  expect(id).not.toBeNull();
  await selected.locator('button[aria-current="true"]').click();
  return id!;
}

for (const width of [390, 1440]) {
  test(`a closed plan exposes only the SQL-fix suggestion at ${width}px`, async (
    { page, provider },
    testInfo
  ) => {
    const env = loadTestEnv();
    const fixture = await createSqlFixFixture(env);
    const capture = captureSqlFixScreenshots(testInfo, width);
    const mutations = observeMutations(page);
    try {
      const { agent, changes, checks, planPage, response, review } =
        await openSqlFixDiagnostic({ page, provider, env, fixture, width });
      await expect(review).toBeEnabled();
      await env.api.closePlan(fixture.plan);
      await agent.getByRole("button", { name: "Minimize", exact: true }).click();
      await checks.getByRole("button", { name: "Close", exact: true }).click();
      await expect(checks).toBeHidden();
      await planPage.expandSection("Changes");
      await changes.getByTestId("plan-check-row").getByRole("button").first().click();
      await expect(checks).toBeVisible();
      await reopenMinimizedAgent(page);

      const reason = "This SQL is read-only.";
      const view = await expectUnavailableEntry(page, response, reason);
      const alertStyle = await statusAlertStyle(response.getByRole("alert"));
      await capture(
        response,
        `sql-fix-readonly-entry-${width}.png`,
        "Closed plan explains that SQL is read-only and offers only View suggestion"
      );
      const sourceUrl = page.url();
      await view.click();
      const preview = page.getByRole("dialog", {
        name: "View suggestion", exact: true,
      });
      await expectPreviewOnly(page, preview, reason);
      expect(await statusAlertStyle(preview.getByRole("alert"))).toEqual(alertStyle);
      await capture(
        preview,
        `sql-fix-readonly-preview-${width}.png`,
        "Closed-plan SQL snapshots remain readable with Close and without Apply or recovery"
      );
      await preview.locator("[data-agent-action-group]")
        .getByRole("button", { name: "Close", exact: true }).click();
      await expect(preview).toBeHidden();
      await expect(view).toBeFocused();
      expect(page.url()).toBe(sourceUrl);
      expect(provider.calls).toBe(1);
      expect(mutations).toEqual([]);
      const persisted = await env.api.getPlan(fixture.plan);
      expect(persisted.state).toBe("DELETED");
      expect(persisted.specs?.[0]?.changeDatabaseConfig?.sheet).toBe(fixture.sheet);
    } finally {
      await fixture.cleanup();
    }
  });

  test(`a read-only plan viewer can inspect but cannot apply a SQL fix at ${width}px`, async (
    { page, context, provider },
    testInfo
  ) => {
    const env = loadTestEnv();
    const fixture = await createSqlFixFixture(env);
    const capture = captureSqlFixScreenshots(testInfo, width);
    const { workspace } = await env.api.getActuatorInfo();
    const email = `sql-fix-viewer-${width}-${Date.now()}@example.com`;
    const password = "12345678";
    let userCreated = false;
    let workspaceMember = false;
    let projectMember = false;
    let readerRole = "";
    const mutations = observeMutations(page);
    try {
      await env.api.createUser(email, password, "SQL-fix viewer fixture");
      userCreated = true;
      await env.api.addWorkspaceRoleMember(workspace, email, "roles/workspaceMember");
      workspaceMember = true;
      readerRole = (await env.api.createRole(
        `sql-fix-reader-${width}-${Date.now()}`,
        "SQL-fix read-only plan viewer",
        [
          "bb.databases.get",
          "bb.databases.list",
          "bb.issueComments.list",
          "bb.issues.get",
          "bb.planCheckRuns.get",
          "bb.plans.get",
          "bb.projects.get",
          "bb.projects.getIamPolicy",
          "bb.sheets.get",
          "bb.taskRuns.list",
        ]
      )).name;
      await env.api.appendProjectBinding(
        env.project, readerRole, [`user:${email}`]
      );
      projectMember = true;
      await loginBrowserContext(context, env.baseURL, email, password);
      const identity = await context.request.get(`${env.baseURL}/v1/users/me`);
      expect(identity.ok()).toBe(true);
      expect(await identity.json()).toMatchObject({ email });
      const persistedBefore = await env.api.getPlan(fixture.plan);
      const readable = await context.request.get(
        `${env.baseURL}/v1/${fixture.plan}`
      );
      expect(readable.status()).toBe(200);
      expect(await readable.json()).toMatchObject({ name: fixture.plan });
      const denied = await context.request.patch(
        `${env.baseURL}/v1/${fixture.plan}?updateMask=title`,
        { data: { name: fixture.plan, title: "Unauthorized SQL-fix plan edit" } }
      );
      expect(denied.status()).toBe(403);

      const { response } = await openSqlFixDiagnostic({
        page, provider, env, fixture, width,
        expectReady: false, expectEditable: false,
      });
      const reason = "You don't have permission to edit this SQL.";
      const view = await expectUnavailableEntry(page, response, reason);
      const alertStyle = await statusAlertStyle(response.getByRole("alert"));
      await capture(
        response,
        `sql-fix-permission-entry-${width}.png`,
        "Real read-only plan viewer receives a permission explanation and View suggestion, not a disabled Apply command"
      );
      const sourceUrl = page.url();
      await view.click();
      const preview = page.getByRole("dialog", {
        name: "View suggestion", exact: true,
      });
      await expectPreviewOnly(page, preview, reason);
      expect(await statusAlertStyle(preview.getByRole("alert"))).toEqual(alertStyle);
      await capture(
        preview,
        `sql-fix-permission-preview-${width}.png`,
        "Read-only plan viewer can compare exact SQL snapshots with only Close and no Apply or recovery"
      );
      await preview.locator("[data-agent-action-group]")
        .getByRole("button", { name: "Close", exact: true }).click();
      await expect(preview).toBeHidden();
      await expect(view).toBeFocused();
      expect(page.url()).toBe(sourceUrl);
      expect(provider.calls).toBe(1);
      expect(mutations).toEqual([]);
      const persisted = await env.api.getPlan(fixture.plan);
      expect(persisted.title).toBe(persistedBefore.title);
      expect(persisted.specs?.[0]?.changeDatabaseConfig?.sheet).toBe(fixture.sheet);
    } finally {
      try {
        if (projectMember) {
          const policy = await env.api.getProjectIamPolicy(env.project);
          policy.bindings = policy.bindings.filter(
            (binding) => binding.role !== readerRole
          );
          await env.api.setProjectIamPolicy(env.project, policy);
        }
      } finally {
        try {
          if (workspaceMember)
            await env.api.removeWorkspaceRoleMember(workspace, email, "roles/workspaceMember");
        } finally {
          try {
            if (userCreated) await env.api.deleteUser(email);
          } finally {
            try {
              if (readerRole) await env.api.deleteRole(readerRole);
            } finally {
              await fixture.cleanup();
            }
          }
        }
      }
    }
  });

  test(`SQL-fix commands are disabled only while their diagnostic is busy at ${width}px`, async (
    { page, context, provider },
    testInfo
  ) => {
    const env = loadTestEnv();
    const fixture = await createSqlFixFixture(env);
    const capture = captureSqlFixScreenshots(testInfo, width);
    const mutations = observeMutations(page);
    let release: (() => void) | undefined;
    let peer: Page | undefined;
    try {
      const { agent, response, review } = await openSqlFixDiagnostic({
        page, provider, env, fixture, width,
      });
      const chatId = await selectedChatId(agent);
      release = provider.hold(answer(10, "The diagnostic follow-up completed without changing SQL."));
      await agent.locator("textarea").last().fill("Explain the warning without changing the SQL.");
      await agent.getByRole("button", { name: "Send", exact: true }).click();
      await expect.poll(() => provider.calls).toBe(2);
      await expect(response.getByText(busyMessage, { exact: true })).toBeVisible();
      const alertStyle = await statusAlertStyle(response.getByRole("status").getByRole("note"));
      expect(alertStyle).toMatchObject({ borderWidth: "1px", padding: "12px 16px", fontSize: "14px", iconWidth: "20px", iconHeight: "20px" });
      await expect(review).toBeDisabled();
      await expectAgentResponseActionAlignment(review);
      await expect(response.locator("[data-agent-action-recover-sql-fix]"))
        .toHaveCount(0);
      await expectContained(response, page);
      await capture(
        response,
        `sql-fix-busy-entry-${width}.png`,
        "Same-chat follow-up temporarily disables Review SQL fix and explains why"
      );
      await capture(response.getByRole("status"), `sql-fix-busy-entry-alert-${width}.png`, "Busy status uses the shared informational alert in the Agent response");
      expect(mutations).toEqual([]);
      release();
      release = undefined;
      await expect(agent.getByText(
        "The diagnostic follow-up completed without changing SQL.", { exact: true }
      )).toBeVisible();
      await expect(review).toBeEnabled();
      await expectAgentResponseActionAlignment(review);
      await expect(response.getByText(busyMessage, { exact: true })).toHaveCount(0);
      await review.click();
      const dialog = page.getByRole("dialog", {
        name: "Review SQL fix", exact: true,
      });
      await expect(dialog).toBeVisible();
      await waitForRenderedSqlFixDiff(dialog);
      await expect(dialog.getByRole("button", {
        name: "Apply to draft", exact: true,
      })).toBeEnabled();

      // Another real tab can make the chat busy while its review is already open.
      peer = await context.newPage();
      observeMutations(peer, mutations);
      await peer.setViewportSize({ width, height: 900 });
      await peer.addInitScript(() => {
        localStorage.setItem("bb.language", "en-US");
        localStorage.setItem("bb.release", JSON.stringify({
          ignoreRemindModalTillNextRelease: true,
          nextCheckTs: Date.now() + 86_400_000,
        }));
      });
      await peer.goto(`${env.baseURL}/landing`);
      await peer.getByRole("button", { name: "Agent", exact: true }).click();
      const peerAgent = peer.locator("[data-agent-window]");
      await expect(peerAgent).toBeVisible();
      const chat = peerAgent.locator(`[data-agent-chat-row="${chatId}"]`);
      if (!(await chat.isVisible()))
        await peerAgent.getByRole("button", { name: "Chats", exact: true }).click();
      await chat.locator("button[title]").click();
      await expect(peerAgent.getByText(
        "The diagnostic follow-up completed without changing SQL.", { exact: true }
      )).toBeVisible();
      release = provider.hold(answer(10, "The second-tab diagnostic finished without changing SQL."));
      await peerAgent.locator("textarea").last().fill("Continue explaining this same diagnostic without changing SQL.");
      await peerAgent.getByRole("button", { name: "Send", exact: true }).click();
      await expect.poll(() => provider.calls).toBe(3);
      await expect(dialog.getByRole("status")).toHaveText(busyMessage);
      expect(await statusAlertStyle(dialog.getByRole("status").getByRole("note"))).toEqual(alertStyle);
      await expect(dialog.getByRole("button", {
        name: "Apply to draft", exact: true,
      })).toHaveCount(0);
      const actions = dialog.locator("[data-agent-action-group]");
      await expect(actions.getByRole("button")).toHaveText(["Close", "Review SQL fix"]);
      await expect(actions.getByRole("button", { name: "Review SQL fix", exact: true }))
        .toBeDisabled();
      await expect(actions.getByRole("button", { name: "Close", exact: true }))
        .toBeEnabled();
      await expectContained(dialog, page);
      await capture(
        dialog,
        `sql-fix-busy-preview-${width}.png`,
        "Open review reacts to the same diagnostic running in another browser tab: Apply is absent and Review is temporarily disabled"
      );
      await capture(dialog.getByRole("status"), `sql-fix-busy-preview-alert-${width}.png`, "The same busy status uses the identical informational alert in the review dialog");
      expect(mutations).toEqual([]);
      release();
      release = undefined;
      await expect(peerAgent.getByText(
        "The second-tab diagnostic finished without changing SQL.", { exact: true }
      )).toBeVisible();
      await expect(dialog.getByRole("status")).toBeEmpty();
      await expect(dialog.getByRole("alert")).toHaveCount(0);
      await expect(dialog.getByRole("button", {
        name: "Apply to draft", exact: true,
      })).toBeEnabled();
      await dialog.getByRole("button", { name: "Cancel", exact: true }).click();
      await expect(dialog).toBeHidden();
      await expect(review).toBeEnabled();
      expect(provider.calls).toBe(3);
      expect(mutations).toEqual([]);
      const persisted = await env.api.getPlan(fixture.plan);
      expect(persisted.specs?.[0]?.changeDatabaseConfig?.sheet).toBe(fixture.sheet);
    } finally {
      release?.();
      if (peer) await peer.close();
      await fixture.cleanup();
    }
  });
}
