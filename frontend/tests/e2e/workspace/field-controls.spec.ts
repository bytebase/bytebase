import { expect, type Locator, test } from "@playwright/test";
import { loadTestEnv } from "../framework/env";
import { SqlEditorPage } from "../sql-editor/sql-editor.page";

async function visibleRows(field: Locator) {
  return field.evaluate((el) => {
    const css = getComputedStyle(el);
    return (
      (el.clientHeight -
        parseFloat(css.paddingTop) -
        parseFloat(css.paddingBottom)) /
      parseFloat(css.lineHeight)
    );
  });
}

async function firstTextLine(locator: Locator) {
  return locator.evaluate((el) => {
    const range = document.createRange();
    range.selectNodeContents(el);
    const { top, left, right, height } = range.getClientRects()[0];
    return { top, left, right, height };
  });
}

test("text fields keep one continuous focus edge across pointer and keyboard input", async ({
  page,
}) => {
  await page.goto(`${loadTestEnv().baseURL}/roles`);
  await page.getByRole("button", { name: "Create", exact: true }).click();
  const dialog = page.getByRole("dialog");
  const title = dialog.getByRole("textbox", { name: "Title", exact: true });
  const description = dialog.getByRole("textbox", { name: "Description" });
  await title.fill("Reviewer");

  for (const field of [title, description]) {
    await field.click();
    await expect(field).toBeFocused();
    await expect(field).toHaveCSS("outline-color", "rgba(0, 0, 0, 0)");
    await field.press("ControlOrMeta+a");
    await expect(field).toHaveCSS("outline-color", "rgba(0, 0, 0, 0)");

    await field.press("Shift+Tab");
    await page.keyboard.press("Tab");
    await expect(field).toBeFocused();
    await expect.poll(() => field.evaluate((el) => {
      const style = getComputedStyle(el);
      return style.outlineColor === style.borderTopColor;
    })).toBe(true);
    await expect(field).toHaveCSS("outline-style", "solid");
    await expect(field).toHaveCSS("outline-width", "1px");
    await expect(field).toHaveCSS("outline-offset", "0px");
  }
});

for (const width of [390, 1440]) {
  test(`role validation keeps the description and count at ${width}px`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: 850 });
    await page.goto(`${loadTestEnv().baseURL}/roles`);
    await page.getByRole("button", { name: "Create", exact: true }).click();
    const dialog = page.getByRole("dialog");
    const title = dialog.getByRole("textbox", { name: "Title", exact: true });
    const description = dialog.getByRole("textbox", { name: "Description" });
    await expect(title).toHaveAttribute("required");
    // Let the sheet finish sliding in before measuring text positions.
    await title.click({ trial: true });
    await page.evaluate(() => document.fonts.ready);
    const generationHint = dialog.getByText("Role ID will be generated.", {
      exact: true,
    });
    const setManually = dialog.getByRole("button", {
      name: "Set manually",
      exact: true,
    });
    const edit = dialog.getByRole("button", { name: "Edit", exact: true });
    const initial = await firstTextLine(generationHint);
    const action = await firstTextLine(setManually);
    expect(action.top).toBeCloseTo(initial.top, 0);
    expect(action.height).toBeCloseTo(initial.height, 0);
    await title.focus();
    await title.blur();
    await expect(title).toHaveAttribute("aria-invalid", "true");
    expect((await firstTextLine(generationHint)).top).toBeCloseTo(initial.top, 0);

    await title.fill("x".repeat(201));
    await expect(title).toHaveValue("x".repeat(200));
    await expect(title).toHaveAccessibleDescription("200 / 200");
    const longId = dialog.getByText(/^x{200}-/);
    await expect(longId).toBeVisible();
    const editBox = (await edit.boundingBox())!;
    expect((await firstTextLine(longId)).right).toBeLessThan(editBox.x);
    expect(editBox.x + editBox.width).toBeLessThanOrEqual(width);
    await title.fill("Reviewer");
    await description.fill("Review proposed changes.");
    await expect(description).toHaveCSS("resize", "vertical");
    expect(await visibleRows(description)).toBeCloseTo(4, 1);
    await title.fill("");
    await title.blur();
    await expect(title).toHaveAccessibleDescription(
      "Enter a role title. 0 / 200"
    );
    const error = dialog.getByRole("alert");
    const counter = dialog.getByText("0 / 200", { exact: true });
    await expect(error).toHaveCount(1);
    await expect(generationHint).toBeVisible();
    await expect(setManually).toBeVisible();
    await expect(dialog.getByText("It cannot be changed later.")).toHaveCount(0);
    const fieldBox = (await title.boundingBox())!;
    const errorBox = (await error.boundingBox())!;
    const counterBox = (await counter.boundingBox())!;
    expect(errorBox.y).toBeCloseTo(counterBox.y, 0);
    expect(errorBox.x + errorBox.width).toBeLessThan(counterBox.x);
    expect(counterBox.x + counterBox.width).toBeCloseTo(
      fieldBox.x + fieldBox.width,
      0
    );
    await expect(description).toHaveValue("Review proposed changes.");
    await expect(description).toHaveAccessibleDescription("24 / 1,000");
    await expect(dialog.getByRole("button", { name: "Create" })).toBeDisabled();
    await title.fill("Reviewer");
    await expect(title).toHaveAccessibleDescription("8 / 200");
    const hint = dialog.getByText("It cannot be changed later.");
    await expect(hint).toBeVisible();
    await expect(generationHint).toHaveCount(0);
    await expect(setManually).toHaveCount(0);
    const generated = await firstTextLine(dialog.getByText(/^reviewer-/));
    const generatedEdit = await firstTextLine(edit);
    expect(generated.top).toBeCloseTo(initial.top, 0);
    expect(generatedEdit.top).toBeCloseTo(generated.top, 0);
    expect(generatedEdit.left - generated.right).toBeCloseTo(
      action.left - initial.right,
      0
    );
    await expect(dialog.getByRole("alert")).toHaveCount(0);
    await description.fill("x".repeat(1001));
    await expect(description).toHaveValue("x".repeat(1000));
    await expect(description).toHaveAccessibleDescription("1,000 / 1,000");
    await expect(description).toBeInViewport({ ratio: 1 });
  });
}

test("read-only project ID centers its copy action beside the value", async ({
  page,
}) => {
  const env = loadTestEnv();
  await page.goto(`${env.baseURL}/${env.project}/settings`);
  const value = page.getByText(env.project.split("/").pop()!, { exact: true });
  const copy = page.getByRole("button", { name: "Copy resource ID" });
  await expect(copy).toBeVisible();
  await page.evaluate(() => document.fonts.ready);
  const idBox = (await value.boundingBox())!;
  const copyBox = (await copy.boundingBox())!;
  expect(copyBox.x).toBeGreaterThan(idBox.x + idBox.width);
  expect(
    Math.abs(copyBox.y + copyBox.height / 2 - (idBox.y + idBox.height / 2))
  ).toBeLessThanOrEqual(1);
});

test("built-in roles use focusable, selectable read-only fields", async ({
  page,
}) => {
  await page.goto(`${loadTestEnv().baseURL}/roles?role=roles/workspaceAdmin`);
  const dialog = page.getByRole("dialog");
  for (const name of ["Title", "Description"]) {
    const field = dialog.getByRole("textbox", { name, exact: true });
    await expect(field).toHaveJSProperty("readOnly", true);
    await expect(field).toHaveCSS("opacity", "1");
    await expect(field).not.toHaveAttribute("required");
    await field.focus();
    await expect(field).toBeFocused();
    await field.selectText();
    expect(
      await field.evaluate(
        (el: HTMLInputElement | HTMLTextAreaElement) =>
          el.value.length > 0 &&
          el.selectionStart === 0 &&
          el.selectionEnd === el.value.length
      )
    ).toBe(true);
  }
});

test("access reason survives layout changes, scrolls at six lines and shrinks again", async ({
  page,
}) => {
  const env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  const previous = await env.api.getProject(env.project);
  await env.api.updateProjectSettings(env.project, {
    allowJustInTimeAccess: true,
  });
  try {
    await page.setViewportSize({ width: 1440, height: 960 });
    const editor = new SqlEditorPage(page, env.baseURL);
    await editor.gotoWithDb(
      env.project.split("/").pop()!,
      env.instanceId,
      env.databaseId
    );
    await editor.gutterAccessTab.click();
    await editor.requestAccessGrantButton.first().click();
    const reason = editor.accessGrantDrawer.getByRole("textbox", {
      name: "Reason",
      exact: true,
    });
    const hint = "Include the task and how long you need access.";
    await expect(reason).toHaveAttribute("required");
    await expect(reason).toHaveAccessibleDescription(hint);
    expect(await visibleRows(reason)).toBeCloseTo(2, 1);
    const text = "Review the query plan for the daily report. ".repeat(5);
    await reason.fill(text);
    const desktop = await visibleRows(reason);
    expect(desktop).toBeGreaterThan(2);
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(reason).toHaveValue(text);
    await expect.poll(() => visibleRows(reason)).toBeGreaterThan(desktop);
    await reason.fill("Check the query plan.\n".repeat(10));
    expect(await visibleRows(reason)).toBeCloseTo(6, 1);
    expect(
      await reason.evaluate((el) => el.scrollHeight > el.clientHeight)
    ).toBe(true);
    await reason.fill("");
    await reason.blur();
    await expect(reason).toHaveAccessibleDescription(
      hint + " Enter a reason for requesting access."
    );
    expect(await visibleRows(reason)).toBeCloseTo(2, 1);
    await reason.fill("Review the plan for one hour.");
    await expect(reason).toHaveAccessibleDescription(hint);
    await expect(reason).not.toHaveAttribute("aria-invalid");
    const drawer = editor.accessGrantDrawer;
    const pending = Promise.withResolvers<void>();
    let requests = 0;
    await page.route("**/CreateAccessGrant", async (route) => {
      requests++;
      await pending.promise;
      await route.fulfill({
        status: 503,
        json: { code: "unavailable", message: "Test failure" },
      });
    });
    await drawer.locator(".monaco-editor .view-lines").first().click();
    await page.keyboard.type("SELECT 1;");
    const submit = drawer.getByRole("button", { name: "Submit", exact: true });
    await submit.scrollIntoViewIfNeeded();
    const before = await submit.boundingBox();
    try {
      await submit.click();
      await expect.poll(() => requests).toBe(1);
      await expect(submit).toHaveAttribute("aria-busy", "true");
      await expect(submit).toBeDisabled();
      await expect(
        drawer.getByRole("button", { name: "Close", exact: true })
      ).toBeDisabled();
      await expect(drawer.getByRole("status")).toHaveText("Submitting");
      await page.keyboard.press("Escape");
      await expect(drawer).toBeVisible();
      expect(await submit.boundingBox()).toEqual(before);
    } finally {
      pending.resolve();
    }
    await expect(submit).toBeEnabled();
    await expect(reason).toBeEditable();
    await expect(reason).toHaveValue("Review the plan for one hour.");
    expect(requests).toBe(1);
  } finally {
    await env.api.updateProjectSettings(env.project, {
      allowJustInTimeAccess: previous.allowJustInTimeAccess === true,
    });
  }
});
