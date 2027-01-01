import { expect, type Page, test } from "@playwright/test";
import { loadTestEnv } from "../framework/env";

test.use({ storageState: { cookies: [], origins: [] } });

async function expectNoOverflow(page: Page) {
  expect(
    await page.evaluate(
      () =>
        document.documentElement.scrollWidth <=
        document.documentElement.clientWidth
    )
  ).toBe(true);
}

async function expectCodeFits(page: Page) {
  const digits = page.getByRole("textbox", {
    name: /Verification code, digit/,
  });
  await expect(digits).toHaveCount(6);
  await expect(digits.first()).toBeInViewport({ ratio: 1 });
  await expect(digits.last()).toBeInViewport({ ratio: 1 });
  await expectNoOverflow(page);
}

for (const viewport of [
  { width: 1440, height: 900 },
  { width: 390, height: 844 },
]) {
  test.describe(`Auth recovery at ${viewport.width}px`, () => {
    test.use({ viewport });

    test("returning from password recovery preserves the original destination through sign-in", async ({
      page,
    }) => {
      const { baseURL, adminEmail, adminPassword } = loadTestEnv();
      await page.goto(`${baseURL}/auth/signin?redirect=%2Fprojects`);
      await page.getByRole("link", { name: "Forgot your password?" }).click();
      await page.getByRole("link", { name: "Return to Sign in" }).click();
      await expect(page).toHaveURL(
        (url) => url.searchParams.get("redirect") === "/projects"
      );
      await page.getByRole("textbox", { name: /email/i }).fill(adminEmail);
      await page.locator("#password").fill(adminPassword);
      await page.getByRole("button", { name: "Sign in", exact: true }).click();
      await expect(page).toHaveURL((url) => url.pathname === "/projects");
    });

    test("an expired challenge offers a fresh sign-in without forwarding the token", async ({
      page,
    }) => {
      const { baseURL } = loadTestEnv();
      await page.goto(
        `${baseURL}/auth/mfa?mfaTempToken=expired&redirect=%2Fprojects`
      );
      await expectCodeFits(page);
      await page.getByLabel("Verification code, digit 1 of 6").fill("123456");
      await expect(page.getByRole("alert")).toContainText("Sign in again");
      await page.getByRole("button", { name: "Back to Sign in" }).click();
      await expect(page).toHaveURL(
        (url) =>
          url.pathname.startsWith("/auth") &&
          url.searchParams.get("redirect") === "/projects" &&
          !url.searchParams.has("mfaTempToken")
      );
    });

    test("reset code fits, and returning to sign-in drops the recovery email", async ({
      page,
    }) => {
      const { baseURL } = loadTestEnv();
      await page.goto(
        `${baseURL}/auth/password-reset?email=demo%40example.com&redirect=%2Fprojects`
      );
      await expectCodeFits(page);
      await page.getByRole("link", { name: "Return to Sign in" }).click();
      await expect(page).toHaveURL(
        (url) =>
          url.searchParams.get("redirect") === "/projects" &&
          !url.searchParams.has("email")
      );
    });

    for (const provider of ["oauth", "oidc"]) {
      test(`${provider} callback with missing state supports language switching and recovery`, async ({
        page,
      }) => {
        const { baseURL } = loadTestEnv();
        await page.goto(`${baseURL}/${provider}/callback`);
        const alert = page.getByRole("alert");
        await expect(
          alert.getByRole("button", { name: "Back to Sign in" })
        ).toBeVisible();
        await page.getByRole("button", { name: "English" }).click();
        await page.getByRole("menuitem", { name: "Español" }).click();
        await expect(alert).not.toContainText("Back to Sign in");
        await expectNoOverflow(page);
        await alert.getByRole("button").click();
        await expect(page.locator("#password")).toBeVisible();
      });
    }
  });
}
