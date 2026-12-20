// OAuth2 consent (/oauth2/consent): the page an MCP client sends its user to
// before the client is granted a session. The layout rules it holds to, I1 to
// I6, are in docs/design/mcp-consent-layout.md.
//
// State safety: afterAll puts the MCP capability back to READ_ONLY, the value
// every workspace starts with.

import {
  create,
  type DescMessage,
  fromBinary,
  fromJson,
  type MessageShape,
  toBinary,
  toJsonString,
} from "@bufbuild/protobuf";
import { expect, type Page, test } from "@playwright/test";
import enUS from "../../../src/locales/en-US.json";
import esES from "../../../src/locales/es-ES.json";
import { ActuatorInfoSchema } from "../../../src/types/proto-es/v1/actuator_service_pb";
import type { MCPSetting_Capability } from "../../../src/types/proto-es/v1/setting_service_pb";
import {
  ListWorkspacesResponseSchema,
  WorkspaceSchema,
} from "../../../src/types/proto-es/v1/workspace_service_pb";
import { loadTestEnv } from "../framework/env";

// The card's design: centered in the viewport at one width (max-w-2xl), and
// narrower only when the viewport minus the page gutters (px-4) cannot hold it.
const CARD_WIDTH = 672;
const GUTTER = 16;

const VIEWPORTS = [
  { width: 390, height: 844 },
  { width: 700, height: 900 },
  { width: 900, height: 1000 },
  { width: 1024, height: 768 },
  { width: 1280, height: 800 },
  { width: 1440, height: 900 },
  { width: 1920, height: 1080 },
];

const REDIRECT_URI = "http://localhost:33418/callback";

type Mode = "READ_ONLY" | "READ_WRITE" | "DISABLED";

// Spanish is the longest locale.
const LOCALES = [
  { locale: "en-US", messages: enUS },
  { locale: "es-ES", messages: esES },
];

const setMode = (mode: Mode) =>
  loadTestEnv().api.upsertSetting(
    "MCP",
    { mcp: { capability: mode } },
    "value.mcp.capability"
  );

let consentURL: string;

// No teardown: registration has no delete endpoint, and a client nobody
// authorizes grants nothing.
async function registerConsent(clientName: string): Promise<string> {
  const env = loadTestEnv();
  const { client_id } = await env.api.registerOAuth2Client(clientName, [
    REDIRECT_URI,
  ]);
  return `${env.baseURL}/oauth2/consent?${new URLSearchParams({
    client_id,
    redirect_uri: REDIRECT_URI,
    state: "e2e",
    // The page only requires a challenge; the authorize POST verifies it, and
    // this spec never sends one.
    code_challenge: "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM",
    code_challenge_method: "S256",
  })}`;
}

const cardOf = (page: Page) => page.getByTestId("oauth2-consent-card");

async function openConsent(
  page: Page,
  {
    width,
    height,
    locale = "en-US",
    url = consentURL,
  }: { width: number; height: number; locale?: string; url?: string }
) {
  await page.setViewportSize({ width, height });
  await page.addInitScript(
    (value) => localStorage.setItem("bb.language", JSON.stringify(value)),
    locale
  );
  await page.goto(url);
  // Every branch that has loaded its client renders a level-1 heading.
  await expect(
    cardOf(page).getByRole("heading", { level: 1 })
  ).toBeVisible();
}

const bodyOf = (page: Page) => page.getByTestId("oauth2-consent-body");

const LONG_WORKSPACE = "Example Data Platform, Production and Staging";

// Changes what the server answers to `method`, in either wire format: a release
// build asks in binary, a dev build in JSON.
async function changeAnswer<T extends DescMessage>(
  page: Page,
  method: string,
  schema: T,
  change: (message: MessageShape<T>) => void
) {
  await page.route(new RegExp(`/bytebase\\.v1\\.${method}(?:\\?|$)`), async (route) => {
    if (route.request().method() === "OPTIONS") return route.continue();
    const response = await route.fetch();
    const json = !!response.headers()["content-type"]?.includes("json");
    const message = json
      ? fromJson(schema, await response.json())
      : fromBinary(schema, await response.body());
    change(message);
    await route.fulfill({
      response,
      body: json
        ? toJsonString(schema, message)
        : Buffer.from(toBinary(schema, message)),
    });
  });
}

// The harness runs a self-hosted server, and the switcher shows only on SaaS
// with more than one workspace.
async function answerAsSaaS(page: Page) {
  await changeAnswer(
    page,
    "ActuatorService/GetActuatorInfo",
    ActuatorInfoSchema,
    (info) => {
      info.saas = true;
    }
  );
  await changeAnswer(
    page,
    "WorkspaceService/ListWorkspaces",
    ListWorkspacesResponseSchema,
    (list) => {
      for (const workspace of list.workspaces) {
        workspace.title = LONG_WORKSPACE;
      }
      list.workspaces.push(
        create(WorkspaceSchema, {
          name: "workspaces/e2e-other",
          title: "Example Sandbox",
        })
      );
    }
  );
}

const sidewaysScroll = (page: Page) =>
  page.evaluate(
    () =>
      document.documentElement.scrollWidth -
      document.documentElement.clientWidth
  );

test.beforeAll(async () => {
  consentURL = await registerConsent("E2E consent layout");
});

test.afterAll(() => setMode("READ_ONLY"));

test.describe("OAuth2 consent title", () => {
  test.beforeAll(() => setMode("READ_ONLY"));

  for (const [registered, shown] of [
    ["E2E consent layout", "E2E consent layout"],
    ["Claude Code (e2e)", "Claude Code"],
  ]) {
    test(`D10: names the client registered as ${registered}`, async ({ page }) => {
      await openConsent(page, {
        width: 375,
        height: 667,
        url: registered === "E2E consent layout" ? consentURL : await registerConsent(registered),
      });
      const card = cardOf(page);
      await expect(card.getByRole("heading", { level: 1 })).toHaveText(
        enUS.oauth2.consent.title.replace("{{clientName}}", shown)
      );
      for (const label of [enUS.common.deny, enUS.oauth2.consent["allow-access"]]) {
        await expect(
          card.getByRole("button", { name: label, exact: true })
        ).toBeInViewport({ ratio: 1 });
      }
    });
  }
});

test.describe("OAuth2 consent card", () => {
  for (const viewport of VIEWPORTS) {
    test(`keeps its width unless the viewport is narrower, at ${viewport.width}px`, async ({
      page,
    }) => {
      await page.setViewportSize(viewport);
      await page.goto(consentURL);
      const card = page.getByTestId("oauth2-consent-card");
      // Every branch that has loaded its client renders a level-1 heading.
      await expect(card.getByRole("heading", { level: 1 })).toBeVisible();

      // clientWidth rather than the requested width, so a classic scrollbar
      // is not counted as room.
      const measured = await card.evaluate((el) => {
        const rect = el.getBoundingClientRect();
        return {
          viewport: document.documentElement.clientWidth,
          left: rect.left,
          width: rect.width,
        };
      });
      const expected = Math.min(CARD_WIDTH, measured.viewport - 2 * GUTTER);
      expect(
        Math.abs(measured.width - expected),
        `card ${measured.width}px in a ${measured.viewport}px viewport`
      ).toBeLessThanOrEqual(1);
      expect(
        Math.abs(measured.left - (measured.viewport - measured.width) / 2),
        `card starts at ${measured.left}px`
      ).toBeLessThanOrEqual(1);
    });
  }
});

// The heights of D1: a pinned footer from 30rem (480px), the frame from 40rem
// (640px).
const PINNED_WINDOWS = [
  { width: 320, height: 480 },
  { width: 320, height: 640 },
  { width: 375, height: 667 },
  { width: 390, height: 844 },
  { width: 640, height: 480 },
  { width: 768, height: 639 },
  { width: 1195, height: 896 },
  { width: 1280, height: 667 },
];

const MODES = ["READ_ONLY", "READ_WRITE"] as const;

for (const mode of MODES) {
  test.describe(`OAuth2 consent layout, ${mode}`, () => {
    test.beforeAll(() => setMode(mode));

    for (const { locale, messages } of LOCALES) {
      const { common, oauth2 } = messages;
      for (const window of PINNED_WINDOWS) {
        test(`I1: shows the decision on load at ${window.width}x${window.height}, ${locale}`, async ({
          page,
        }) => {
          await openConsent(page, { ...window, locale });
          const card = cardOf(page);
          const decision = [
            card.getByText(messages.settings.mcp.policy.bound),
            card.getByText(messages.settings.mcp.policy.audit),
            card.getByRole("button", { name: common.deny, exact: true }),
            card.getByRole("button", {
              name: oauth2.consent["allow-access"],
              exact: true,
            }),
          ];
          if (mode === "READ_WRITE") {
            decision.splice(2, 0, card.getByRole("alert"));
            await expect(card.getByRole("alert")).toContainText(
              oauth2.consent.mcp["write-caution"]
            );
          }
          for (const part of decision) {
            await expect(part).toBeInViewport({ ratio: 1 });
          }
          if (mode === "READ_WRITE") {
            const [caution, deny] = await Promise.all(
              decision.slice(2, 4).map((part) => part.boundingBox())
            );
            expect(caution!.y + caution!.height).toBeLessThanOrEqual(deny!.y);
          }
        });
      }
    }

    // Registration takes 200 bytes unauthenticated. The ligature is three bytes
    // and several letters wide, and the override reverses what follows it.
    for (const [kind, name] of [
      ["wide ligatures", "\uFDFD".repeat(64)],
      ["no break", "W".repeat(200)],
      ["a direction override", `\u202E${"abc ".repeat(40)}`],
    ]) {
      for (const { locale, messages } of LOCALES) {
        for (const window of [
          { width: 320, height: 480 },
          { width: 320, height: 640 },
          { width: 375, height: 667 },
          { width: 1280, height: 667 },
        ]) {
          test(`I1, I4: a client name of ${kind} moves nothing at ${window.width}x${window.height}, ${locale}`, async ({
            page,
          }) => {
            await openConsent(page, {
              ...window,
              locale,
              url: await registerConsent(name),
            });
            const card = cardOf(page);
            for (const name of [
              messages.common.deny,
              messages.oauth2.consent["allow-access"],
            ]) {
              await expect(
                card.getByRole("button", { name, exact: true })
              ).toBeInViewport({ ratio: 1 });
            }
            // D4: the name takes at most two lines, and the words of the title
            // around it stay on screen.
            const title = card.getByRole("heading", { level: 1 });
            for (const words of messages.oauth2.consent.title.split(
              "{{clientName}}"
            )) {
              if (words.trim()) {
                await expect(title).toContainText(words.trim());
              }
            }
            await expect(title).toBeInViewport({ ratio: 1 });
            const shownName = title.locator("bdi");
            const [nameHeight, lineHeight] = await shownName.evaluate((node) => [
              node.getBoundingClientRect().height,
              Number.parseFloat(getComputedStyle(node).lineHeight),
            ]);
            expect(nameHeight).toBeLessThanOrEqual(2 * lineHeight + 1);
            expect(await sidewaysScroll(page)).toBe(0);
            if (window.height >= 640) {
              // The name leaves the list reachable with the buttons in view:
              // at most a short scroll of the page moves it clear of the footer.
              const heading = card.getByRole("heading", {
                name: messages.oauth2.consent.mcp.title,
                exact: true,
              });
              const form = card.locator("form");
              const overlap = async () =>
                (await heading.boundingBox())!.y +
                (await heading.boundingBox())!.height -
                (await form.boundingBox())!.y;
              const covered = await overlap();
              if (covered > 0) {
                await page.evaluate((by) => scrollBy(0, by), covered);
              }
              expect(await overlap()).toBeLessThanOrEqual(0);
              await expect(heading).toBeInViewport({ ratio: 1 });
              await expect(
                card.getByRole("button", {
                  name: messages.oauth2.consent["allow-access"],
                  exact: true,
                })
              ).toBeInViewport({ ratio: 1 });
            }
          });
        }
      }
    }

    const pageScroll = (page: Page) =>
      page.evaluate(
        () => document.documentElement.scrollHeight - window.innerHeight
      );

    for (const { locale, messages } of LOCALES) {
      const { common, oauth2, settings } = messages;
      for (const width of [320, 375, 1280]) {
        test(`I4: a long workspace name in the switcher stays in the card at ${width}px, ${locale}`, async ({
          page,
        }) => {
          await answerAsSaaS(page);
          await openConsent(page, { width, height: 667, locale });
          await expect(cardOf(page).getByRole("combobox")).toContainText(
            LONG_WORKSPACE
          );
          expect(await sidewaysScroll(page)).toBe(0);
        });
      }

      for (const window of [
        { width: 320, height: 640 },
        { width: 375, height: 667 },
        { width: 1280, height: 667 },
      ]) {
        // Spanish Read-write at 320x640 leaves the body under 6rem.
        if (
          mode === "READ_WRITE" &&
          locale === "es-ES" &&
          window.width === 320
        ) {
          continue;
        }
        test(`I2, I6: the body scrolls under a header that stays, at ${window.width}x${window.height}, ${locale}`, async ({
          page,
        }) => {
          await openConsent(page, { ...window, locale });
          const card = cardOf(page);
          const body = bodyOf(page);
          expect(await pageScroll(page)).toBe(0);
          await page.keyboard.press("Tab");
          await expect(body).toBeFocused();
          await expect(body).toHaveRole("region");
          await expect(body).toHaveAccessibleName(
            oauth2.consent.mcp["policy-label"]
          );
          await page.keyboard.press("Tab");
          await expect(
            card.getByRole("button", { name: common.deny, exact: true })
          ).toBeFocused();
          await page.keyboard.press("Tab");
          await expect(
            card.getByRole("button", {
              name: oauth2.consent["allow-access"],
              exact: true,
            })
          ).toBeFocused();

          await body.evaluate((el) => el.scrollTo(0, el.scrollHeight));
          // On a phone the last row can be taller than the body's window.
          const last = body.getByText(settings.mcp.ladder.floor.text);
          await expect(last).toBeInViewport();
          expect(
            await last.evaluate((el) => el.getBoundingClientRect().bottom)
          ).toBeLessThanOrEqual((await card.locator("form").boundingBox())!.y);
          for (const part of [
            card.getByRole("heading", { level: 1 }),
            card.getByText(oauth2.consent["workspace-label"]),
            card.getByText(oauth2.consent.mcp["policy-label"]),
          ]) {
            await expect(part).toBeInViewport({ ratio: 1 });
          }
        });
      }

      test(`I6: a body that fits is not a tab stop, ${locale}`, async ({
        page,
      }) => {
        await openConsent(page, { width: 1280, height: 1400, locale });
        await page.keyboard.press("Tab");
        await expect(
          cardOf(page).getByRole("button", {
            name: common.deny,
            exact: true,
          })
        ).toBeFocused();
        await expect(bodyOf(page)).not.toHaveRole("region");
      });

      // Under 30rem nothing is pinned, and under 40rem the page scrolls.
      for (const window of [
        { width: 320, height: 480 },
        { width: 640, height: 360 },
        { width: 768, height: 639 },
        { width: 1280, height: 667 },
      ]) {
        test(`I3: the last line clears the footer at ${window.width}x${window.height}, ${locale}`, async ({
          page,
        }) => {
          await openConsent(page, { ...window, locale });
          const last = bodyOf(page).getByText(settings.mcp.ladder.floor.text);
          await bodyOf(page).evaluate((el) => el.scrollTo(0, el.scrollHeight));
          await page.evaluate(() =>
            scrollTo(0, document.documentElement.scrollHeight)
          );
          await expect(last).toBeInViewport();
          const footer = cardOf(page).locator("form");
          const gap =
            (await footer.boundingBox())!.y -
            (await last.evaluate((el) => el.getBoundingClientRect().bottom));
          expect(gap).toBeGreaterThanOrEqual(0);
          await expect(
            cardOf(page).getByRole("button", {
              name: oauth2.consent["allow-access"],
              exact: true,
            })
          ).toBeInViewport({ ratio: 1 });
        });
      }
    }

    if (mode === "READ_WRITE") {
      test("D1: where the body would get under 6rem, the page scrolls with the footer in the card", async ({
        page,
      }) => {
        await openConsent(page, {
          width: 320,
          height: 640,
          locale: "es-ES",
          url: await registerConsent("W".repeat(200)),
        });
        const card = cardOf(page);
        const body = bodyOf(page);
        await expect(
          card.getByRole("button", {
            name: esES.oauth2.consent["allow-access"],
            exact: true,
          })
        ).toBeInViewport({ ratio: 1 });
        expect(await body.evaluate((el) => el.scrollHeight - el.clientHeight)).toBe(0);
        await expect(body).not.toHaveRole("region");
        await page.evaluate(() =>
          scrollTo(0, document.documentElement.scrollHeight)
        );
        const last = body.getByText(esES.settings.mcp.ladder.floor.text);
        await expect(last).toBeInViewport();
        const form = (await card.locator("form").boundingBox())!;
        const cardBox = (await card.boundingBox())!;
        expect(
          await last.evaluate((el) => el.getBoundingClientRect().bottom)
        ).toBeLessThanOrEqual(form.y);
        expect(form.y + form.height).toBeLessThanOrEqual(
          cardBox.y + cardBox.height
        );
      });
    }

    test("a window under 30rem pins nothing", async ({ page }) => {
      await openConsent(page, { width: 640, height: 360 });
      await expect(
        cardOf(page).getByRole("button", {
          name: enUS.common.deny,
          exact: true,
        })
      ).not.toBeInViewport();
    });
  });
}

test.describe("OAuth2 consent with nothing to grant", () => {
  for (const { locale, messages } of LOCALES) {
    const { common, oauth2 } = messages;
    for (const width of [320, 375, 768]) {
      test(`I1, I4: MCP disabled shows Close on load at ${width}x568, ${locale}`, async ({
        page,
      }) => {
        await setMode("DISABLED");
        await openConsent(page, { width, height: 568, locale });
        const card = cardOf(page);
        await expect(
          card.getByRole("button", { name: common.close, exact: true })
        ).toBeInViewport({ ratio: 1 });
        await expect(
          card.getByText(oauth2.consent.mcp.disabled["ask-admin"])
        ).toBeInViewport({ ratio: 1 });
        expect(await sidewaysScroll(page)).toBe(0);
      });

      test(`I1, I4: an unreadable policy shows Close on load at ${width}x568, ${locale}`, async ({
        page,
      }) => {
        await changeAnswer(
          page,
          "ActuatorService/GetActuatorInfo",
          ActuatorInfoSchema,
          (info) => {
            // A tier newer than this build has a name for.
            info.mcpSetting!.capability = 99 as MCPSetting_Capability;
          }
        );
        await openConsent(page, { width, height: 568, locale });
        const card = cardOf(page);
        await expect(
          card.getByText(oauth2.consent.mcp.undisclosed.undisclosable.title)
        ).toBeVisible();
        await expect(
          card.getByRole("button", { name: common.close, exact: true })
        ).toBeInViewport({ ratio: 1 });
        expect(await sidewaysScroll(page)).toBe(0);
      });
    }
  }
});
