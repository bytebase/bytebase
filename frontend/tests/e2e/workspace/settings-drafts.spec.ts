import { create, toBinary, toJsonString } from "@bufbuild/protobuf";
import { expect, test } from "@playwright/test";
import { ProjectSchema } from "../../../src/types/proto-es/v1/project_service_pb";
import { loadTestEnv } from "../framework/env";
import {
  ensureSecondaryProject,
  SECONDARY_PROJECT_ID,
  SECONDARY_PROJECT_TITLE,
} from "../framework/seed-test-data";

test.beforeAll(async () => {
  const env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  await ensureSecondaryProject(env.api);
});

for (const width of [390, 1440]) {
  test.describe(`Settings drafts at ${width}px`, () => {
    test.use({ viewport: { width, height: 844 } });

    for (const scope of ["workspace", "project"]) {
      test(`Update returns to an offscreen ${scope} error without saving`, async ({ page }) => {
        const env = loadTestEnv();
        const project = scope === "project";
        const path = project ? "/" + env.project + "/settings" : "/setting/general";
        const main = page.locator("#bb-layout-main");
        const field = main.locator(project ? "#project-name" : "#workspace-external-url");
        const error = main.locator(project ? "#project-name-error" : "#external-url-error");
        const update = main.getByRole("button", { name: "Update", exact: true });
        const writes: string[] = [];
        await page.route("**/bytebase.v1.*/Update*", (route) => {
          writes.push(route.request().url());
          return route.abort();
        });
        await page.goto(env.baseURL + path);
        await expect(field).toBeVisible();
        const original = await field.inputValue();
        const draft = project ? "   " : "console.example.com";
        await field.fill(draft);
        await field.press("Tab");
        await expect(field).not.toBeFocused();
        await expect(field).toHaveAttribute("aria-invalid", "true");
        await expect(update).toBeEnabled();
        for (const action of ["keyboard", "pointer"]) {
          await main.evaluate((el) => { el.scrollTop = el.scrollHeight; });
          await expect(field).not.toBeInViewport();
          await expect(update).toBeInViewport({ ratio: 1 });
          if (action === "keyboard") await update.press("Enter");
          else await update.click();
          await expect(field).toBeFocused();
          await expect(field).toBeInViewport({ ratio: 1 });
          await expect(error).toBeInViewport({ ratio: 1 });
          await expect(field).toHaveValue(draft);
        }
        expect(writes).toEqual([]);
        await main.getByRole("button", { name: "Cancel", exact: true }).last().click();
        await expect(field).toHaveValue(original);
        await expect(error).toHaveCount(0);
      });

      test(`Back preserves the ${scope} draft until leaving is confirmed`, async ({ page }) => {
        const env = loadTestEnv();
        const project = scope === "project";
        const path = project ? "/" + env.project + "/settings" : "/setting/general";
        const field = page.locator(project ? "#project-name" : "#workspace-external-url");
        const draft = project ? "Pending changes" : "https://pending.example.com";
        await page.goto(env.baseURL + (project ? "/" + env.project : "/landing"));
        const home = page.url();
        if (width === 390) {
          await page.getByRole("button", { name: "Open mobile sidebar" }).click();
        }
        await page.getByRole("navigation", { name: "Navigation" })
          .locator('a[href$="' + path + '"]').first().click();
        await field.fill(draft);
        const prompts: string[] = [];
        page.on("dialog", async (dialog) => {
          prompts.push(dialog.type());
          if (prompts.length === 1) await dialog.dismiss();
          else await dialog.accept();
        });
        await page.goBack();
        await expect.poll(() => prompts.length).toBe(1);
        await expect(page).toHaveURL(env.baseURL + path);
        await expect(field).toHaveValue(draft);
        await page.goBack();
        await expect(page).toHaveURL(home);
        expect(prompts).toEqual(["confirm", "confirm"]);
      });
    }

    for (const operation of ["load", "save"]) {
      test(`a late project ${operation} leaves the next project's draft and actions intact`, async ({ page }) => {
        const env = loadTestEnv();
        const saving = operation === "save";
        const rpc = saving ? "**/bytebase.v1.ProjectService/UpdateProject*" : "**/bytebase.v1.OrgPolicyService/GetPolicy*";
        const pending = Promise.withResolvers<void>();
        const release = Promise.withResolvers<void>();
        let captured = false;
        await page.route(rpc, async (route) => {
          const request = route.request();
          if (captured || !request.postDataBuffer()?.toString().includes(env.project)) {
            return route.fallback();
          }
          captured = true;
          const response = saving ? undefined : await route.fetch();
          pending.resolve();
          await release.promise;
          if (response) return route.fulfill({ response });
          // Return a successful rename without modifying the shared sample project.
          const updated = create(ProjectSchema, { name: env.project, title: "Pending rename" });
          const binary = request.headers()["content-type"]?.includes("application/proto");
          return route.fulfill({
            contentType: binary ? "application/proto" : "application/json",
            body: binary ? Buffer.from(toBinary(ProjectSchema, updated)) : toJsonString(ProjectSchema, updated),
          });
        });
        const openSidebar = async () => {
          if (width === 390) {
            await page.getByRole("button", { name: "Open mobile sidebar" }).click();
          }
        };
        const name = page.locator("#project-name");
        const main = page.locator("#bb-layout-main");
        const prompts: string[] = [];
        page.on("dialog", async (dialog) => {
          prompts.push(dialog.type());
          await dialog.accept();
        });
        try {
          await page.goto(env.baseURL + "/" + env.project + "/settings");
          await expect(name).toBeVisible();
          if (saving) {
            await name.fill("Pending rename");
            await main.getByRole("button", { name: "Update", exact: true }).click();
          }
          await pending.promise;
          await openSidebar();
          await page.getByRole("button", { name: "Select project", exact: true }).click();
          const picker = page.getByRole("dialog", { name: "Select project" });
          await picker.getByRole("textbox").fill(SECONDARY_PROJECT_ID);
          await picker.getByRole("button", { name: new RegExp(SECONDARY_PROJECT_TITLE) }).first().click();
          const next = "/projects/" + SECONDARY_PROJECT_ID;
          await expect(page).toHaveURL(new RegExp(next + "(/|$)"));
          if (!page.url().endsWith("/settings")) {
            await openSidebar();
            await page.getByRole("navigation", { name: "Navigation" })
              .getByRole("link", { name: "Settings", exact: true }).click();
          }
          await expect(name).toHaveValue(SECONDARY_PROJECT_TITLE);
          expect(prompts).toEqual(saving ? ["confirm"] : []);
          await name.fill("New draft");
          const completed = page.waitForResponse(rpc);
          release.resolve();
          await (await completed).finished();
          await expect(name).toHaveValue("New draft");
          await expect(main.getByRole("button", { name: "Update", exact: true })).toBeEnabled();
          await main.getByRole("button", { name: "Cancel", exact: true }).last().click();
          await expect(name).toHaveValue(SECONDARY_PROJECT_TITLE);
          await expect(page.getByText("Project settings updated successfully.")).toHaveCount(0);
        } finally {
          release.resolve();
        }
      });
    }
  });
}
