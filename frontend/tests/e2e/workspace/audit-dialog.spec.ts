import { expect, test } from "@playwright/test";
import { loadTestEnv } from "../framework/env";

for (const hasTouch of [false, true]) {
  test.describe(hasTouch ? "Touch" : "Keyboard", () => {
    test.use({ hasTouch, viewport: hasTouch ? { width: 390, height: 844 } : { width: 1440, height: 900 } });

    test("audit details open without hover and return to the row", async ({ page }) => {
      const env = loadTestEnv();
      await env.api.login(env.adminEmail, env.adminPassword);
      await env.api.createSheet(env.project, "SELECT 1;");
      await page.goto(`${env.baseURL}/audit-log`);
      const row = page.getByRole("row").filter({ hasText: "SheetService/CreateSheet" }).first();
      const details = row.getByRole("button", { name: "View Details" }).first();
      await details.scrollIntoViewIfNeeded();
      if (!hasTouch) await details.focus();
      await expect.poll(() => details.evaluate(el => el.checkVisibility({ opacityProperty: true }))).toBe(true);
      if (hasTouch) await details.tap();
      else await details.press("Enter");
      const dialog = page.getByRole("dialog", { name: "View Details" });
      await expect(dialog).toHaveCSS("width", hasTouch ? "358px" : "1248px");
      if (hasTouch) await dialog.getByRole("button", { name: "Close" }).tap();
      else await page.keyboard.press("Escape");
      await expect(dialog).toBeHidden();
      if (!hasTouch) await expect(details).toBeFocused();
    });
  });
}
