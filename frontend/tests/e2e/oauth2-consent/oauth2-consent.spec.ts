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
import { expect, type Locator, type Page, test } from "@playwright/test";
import enUS from "../../../src/locales/en-US.json";
import esES from "../../../src/locales/es-ES.json";
import { ActuatorInfoSchema } from "../../../src/types/proto-es/v1/actuator_service_pb";
import { State } from "../../../src/types/proto-es/v1/common_pb";
import {
  ProjectSchema,
  SearchProjectsResponseSchema,
} from "../../../src/types/proto-es/v1/project_service_pb";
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
async function registerConsent(
  clientName: string,
  redirectUri = REDIRECT_URI
): Promise<string> {
  const env = loadTestEnv();
  const { client_id } = await env.api.registerOAuth2Client(clientName, [
    redirectUri,
  ]);
  return `${env.baseURL}/oauth2/consent?${new URLSearchParams({
    client_id,
    redirect_uri: redirectUri,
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
    // Layout is read at rest; the motion tests ask for motion.
    reducedMotion = "reduce",
  }: {
    width: number;
    height: number;
    locale?: string;
    url?: string;
    reducedMotion?: "reduce" | "no-preference";
  }
) {
  await page.emulateMedia({ reducedMotion });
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
    test(`I7: names the client registered as ${registered}`, async ({ page }) => {
      await openConsent(page, {
        width: 375,
        height: 667,
        url: registered === "E2E consent layout" ? consentURL : await registerConsent(registered),
      });
      const card = cardOf(page);
      await expect(card.getByRole("heading", { level: 1 })).toHaveText(
        enUS.oauth2.consent.title.replace("{{clientName}}", shown)
      );
      await expect(card.getByTestId("oauth2-consent-name-line")).toHaveText(
        enUS.oauth2.consent.mcp.unverified.replace("{{clientName}}", shown)
      );
      for (const label of [enUS.common.cancel, enUS.oauth2.consent["allow-access"]]) {
        await expect(
          card.getByRole("button", { name: label, exact: true })
        ).toBeInViewport({ ratio: 1 });
      }
    });
  }

  test("D10: names Claude by its own site, and drops the name line", async ({ page }) => {
    const url = await registerConsent(
      "E2E another name",
      "https://claude.ai/api/mcp/auth_callback"
    );
    await openConsent(page, { width: 375, height: 667, url });
    const card = cardOf(page);
    await expect(card.getByRole("heading", { level: 1 })).toHaveText(
      enUS.oauth2.consent.title.replace("{{clientName}}", "Claude")
    );
    await expect(card.getByTestId("oauth2-consent-name-line")).toHaveCount(0);
    await expect(card).not.toContainText("E2E another name");
  });

  for (const { width, height, shown } of [
    { width: 639, height: 703, shown: false },
    { width: 639, height: 704, shown: true },
    { width: 640, height: 703, shown: true },
  ]) {
    test(`D6: the logo is ${shown ? "shown" : "hidden"} at ${width}x${height}`, async ({ page }) => {
      await openConsent(page, { width, height });
      const logo = cardOf(page).getByAltText("Bytebase", { exact: true });
      await expect(logo).toHaveCount(1);
      await expect(logo).toBeVisible({ visible: shown });
    });
  }

  test("D11: names the signed-in account", async ({ page }) => {
    await openConsent(page, { width: 375, height: 667 });
    const header = bodyOf(page).locator("xpath=preceding-sibling::*[1]");
    await expect(header).toContainText(enUS.oauth2.consent["account-label"]);
    await expect(header).toContainText(loadTestEnv().adminEmail);
  });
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

// What the workspace allows, and the permission the person picked (D13).
const STATES = [
  { mode: "READ_ONLY", writes: false, name: "a Read-only workspace" },
  { mode: "READ_WRITE", writes: false, name: "Read only picked" },
  { mode: "READ_WRITE", writes: true, name: "Read and write as opened" },
] as const;
type State = (typeof STATES)[number];
type Messages = typeof enUS;

const choiceOf = (state: State) => state.mode === "READ_WRITE";

// Picks the state's permission on a loaded page; Read and write is the default.
async function pick(page: Page, state: State, messages: Messages) {
  if (choiceOf(state) && !state.writes) {
    await cardOf(page)
      .getByRole("radio", {
        name: new RegExp(messages.oauth2.consent.mcp.permission["read-only"].title),
      })
      .click();
  }
}

const fullListToggle = (page: Page, messages: Messages) =>
  cardOf(page).getByRole("button", {
    name: new RegExp(messages.oauth2.consent.mcp["full-list"]),
  });

const projectsToggle = (page: Page, messages: Messages) =>
  cardOf(page).getByRole("button", {
    name: new RegExp(`^${messages.common.projects}`),
  });

for (const state of STATES) {
  test.describe(`OAuth2 consent layout, ${state.name}`, () => {
    test.beforeAll(() => setMode(state.mode));

    for (const { locale, messages } of LOCALES) {
      const { common, oauth2 } = messages;
      for (const window of PINNED_WINDOWS) {
        test(`I1: shows the decision at ${window.width}x${window.height}, ${locale}`, async ({
          page,
        }) => {
          await openConsent(page, { ...window, locale });
          await pick(page, state, messages);
          const card = cardOf(page);
          const decision = [
            card.getByText(oauth2.consent.mcp.caption),
            card.getByTestId("oauth2-consent-name-line"),
            card.getByRole("button", { name: common.cancel, exact: true }),
            card.getByRole("button", {
              name: oauth2.consent["allow-access"],
              exact: true,
            }),
          ];
          if (state.writes) {
            decision.splice(1, 0, card.getByRole("alert"));
            await expect(card.getByRole("alert")).toContainText(
              oauth2.consent.mcp["write-caution"]
            );
          } else {
            await expect(card.getByRole("alert")).toHaveCount(0);
          }
          for (const part of decision) {
            await expect(part).toBeInViewport({ ratio: 1 });
          }
          // D2: the caution sits above the buttons and moves with them.
          if (state.writes) {
            const [caution, cancel] = await Promise.all(
              [decision[1], decision[3]].map((part) => part.boundingBox())
            );
            expect(caution!.y + caution!.height).toBeLessThanOrEqual(cancel!.y);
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
            await pick(page, state, messages);
            const card = cardOf(page);
            for (const name of [
              messages.common.cancel,
              messages.oauth2.consent["allow-access"],
            ]) {
              await expect(
                card.getByRole("button", { name, exact: true })
              ).toBeInViewport({ ratio: 1 });
            }
            // D4: in the title and the name line the name takes at most two
            // lines, and the words around it stay on screen.
            const title = card.getByRole("heading", { level: 1 });
            const nameLine = card.getByTestId("oauth2-consent-name-line");
            for (const [shown, template] of [
              [title, messages.oauth2.consent.title],
              [nameLine, messages.oauth2.consent.mcp.unverified],
            ] as const) {
              for (const words of template.split("{{clientName}}")) {
                if (words.trim()) {
                  await expect(shown).toContainText(words.trim());
                }
              }
              const [nameHeight, lineHeight] = await shown
                .locator("bdi")
                .evaluate((node) => [
                  node.getBoundingClientRect().height,
                  Number.parseFloat(getComputedStyle(node).lineHeight),
                ]);
              expect(nameHeight).toBeLessThanOrEqual(2 * lineHeight + 1);
            }
            await expect(nameLine).toBeInViewport({ ratio: 1 });
            await page.evaluate(() => scrollTo(0, 0));
            await bodyOf(page).evaluate((body) => body.scrollTo(0, 0));
            await expect(title).toBeInViewport({ ratio: 1 });
            expect(await sidewaysScroll(page)).toBe(0);
            if (window.height >= 640) {
              // The name leaves the body reachable with the buttons in view:
              // at most a short scroll of the page moves it clear of the footer.
              const heading = card.getByRole("heading", {
                name: messages.oauth2.consent.mcp.permission.label,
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
          const switcher = cardOf(page).getByRole("combobox", {
            name: oauth2.consent["workspace-label"],
            exact: true,
          });
          await expect(switcher).toContainText(LONG_WORKSPACE);
          // I6: the switcher comes first.
          await page.keyboard.press("Tab");
          await expect(switcher).toBeFocused();
          expect(await sidewaysScroll(page)).toBe(0);
        });
      }

      for (const window of [
        { width: 320, height: 640 },
        { width: 375, height: 667 },
        { width: 1280, height: 667 },
      ]) {
        // Read and write at 320x640 leaves the body under 6rem (D1).
        if (state.writes && window.width === 320) {
          continue;
        }
        test(`I2, I6: the open list scrolls under a header that stays, at ${window.width}x${window.height}, ${locale}`, async ({
          page,
        }) => {
          await openConsent(page, { ...window, locale });
          await pick(page, state, messages);
          const card = cardOf(page);
          const body = bodyOf(page);
          const toggle = fullListToggle(page, messages);
          await toggle.click();
          await expect(toggle).toHaveAttribute("aria-expanded", "true");
          await expect(body).toHaveRole("region");
          expect(await pageScroll(page)).toBe(0);
          // I4, I5 with every capability row on screen, in the page and in the body.
          expect(await sidewaysScroll(page)).toBe(0);
          expect(
            await body.evaluate((el) => el.scrollWidth - el.clientWidth)
          ).toBe(0);
          const widths = await card.evaluate((el) => ({
            card: el.getBoundingClientRect().width,
            viewport: document.documentElement.clientWidth,
          }));
          expect(
            Math.abs(widths.card - Math.min(CARD_WIDTH, widths.viewport - 2 * GUTTER))
          ).toBeLessThanOrEqual(1);

          // The keyboard order, walked back from the toggle and then forward.
          const radio = card.getByRole("radio", {
            checked: true,
          });
          const projects = projectsToggle(page, messages);
          await page.keyboard.press("Shift+Tab");
          await expect(projects).toBeFocused();
          if (choiceOf(state)) {
            await page.keyboard.press("Shift+Tab");
            await expect(radio).toBeFocused();
          }
          await page.keyboard.press("Shift+Tab");
          await expect(body).toBeFocused();
          await expect(body).toHaveRole("region");
          await expect(body).toHaveAccessibleName(
            oauth2.consent.mcp["access-label"]
          );
          const order = [
            ...(choiceOf(state) ? [radio] : []),
            projects,
            toggle,
            card.getByRole("button", { name: common.cancel, exact: true }),
            card.getByRole("button", {
              name: oauth2.consent["allow-access"],
              exact: true,
            }),
          ];
          for (const next of order) {
            await page.keyboard.press("Tab");
            await expect(next).toBeFocused();
          }

          await body.evaluate((el) => el.scrollTo(0, el.scrollHeight));
          // On a phone the last row can be taller than the body's window.
          const last = body.getByText(settings.mcp.ladder.floor.text);
          await expect(last).toBeInViewport();
          expect(
            await last.evaluate((el) => el.getBoundingClientRect().bottom)
          ).toBeLessThanOrEqual((await card.locator("form").boundingBox())!.y);
          for (const part of [
            card.getByRole("heading", { level: 1 }),
            card.getByText(oauth2.consent["workspace-label"], { exact: true }),
            card.getByText(oauth2.consent["account-label"]),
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
          choiceOf(state)
            ? cardOf(page).getByRole("radio", { checked: true })
            : projectsToggle(page, messages)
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
        for (const open of [false, true]) {
          test(`I3: the last line clears the footer at ${window.width}x${window.height}, ${locale}, list ${open ? "open" : "closed"}`, async ({
            page,
          }) => {
            await openConsent(page, { ...window, locale });
            await pick(page, state, messages);
            const toggle = fullListToggle(page, messages);
            if (open) {
              await toggle.click();
            }
            const last = open
              ? bodyOf(page).getByText(settings.mcp.ladder.floor.text)
              : toggle;
            await bodyOf(page).evaluate((el) =>
              el.scrollTo(0, el.scrollHeight)
            );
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
    }

    const d1Locales = [
      ["en-US", enUS],
      ["es-ES", esES],
    ] as const;
    for (const [locale, strings] of state.writes ? d1Locales : []) {
      test(`D1: where the body would get under 6rem, the page scrolls with the footer in the card, ${locale}`, async ({
        page,
      }) => {
        await openConsent(page, {
          width: 320,
          height: 640,
          locale,
          url: await registerConsent("W".repeat(200)),
        });
        await pick(page, state, strings);
        const card = cardOf(page);
        const body = bodyOf(page);
        await fullListToggle(page, strings).click();
        // I4, I5 at the narrowest window, with every row Read and write serves.
        expect(await sidewaysScroll(page)).toBe(0);
        expect(
          await body.evaluate((el) => el.scrollWidth - el.clientWidth)
        ).toBe(0);
        const widths = await card.evaluate((el) => ({
          card: el.getBoundingClientRect().width,
          viewport: document.documentElement.clientWidth,
        }));
        expect(
          Math.abs(widths.card - (widths.viewport - 2 * GUTTER))
        ).toBeLessThanOrEqual(1);
        await expect(
          card.getByRole("button", {
            name: strings.oauth2.consent["allow-access"],
            exact: true,
          })
        ).toBeInViewport({ ratio: 1 });
        expect(await body.evaluate((el) => el.scrollHeight - el.clientHeight)).toBe(0);
        await expect(body).not.toHaveRole("region");
        await page.evaluate(() =>
          scrollTo(0, document.documentElement.scrollHeight)
        );
        const last = body.getByText(strings.settings.mcp.ladder.floor.text);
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
          name: enUS.common.cancel,
          exact: true,
        })
      ).not.toBeInViewport();
    });
  });
}

// D18: titles come from people, so one is as wide as a title gets.
const PROJECTS = Array.from({ length: 60 }, (_, i) =>
  create(ProjectSchema, {
    name: `projects/e2e-${i}`,
    title: i === 1 ? "W".repeat(200) : `Example project ${i}`,
    state: State.ACTIVE,
  })
);

const DEFAULT_PROJECT = "projects/default";

async function answerWithProjects(page: Page) {
  await changeAnswer(
    page,
    "ProjectService/SearchProjects",
    SearchProjectsResponseSchema,
    (list) => {
      // The page asks for the default project apart; that answer stays real.
      if (list.projects.some(({ name }) => name.startsWith(DEFAULT_PROJECT)))
        return;
      list.projects = PROJECTS;
      list.nextPageToken = "";
    }
  );
}

test.describe("OAuth2 consent, projects open", () => {
  test.beforeAll(() => setMode("READ_WRITE"));

  for (const { locale, messages } of LOCALES) {
    const { oauth2 } = messages;
    for (const window of PINNED_WINDOWS) {
      test(`D18, I1, I4: picking projects keeps the decision in view at ${window.width}x${window.height}, ${locale}`, async ({
        page,
      }) => {
        await answerWithProjects(page);
        await openConsent(page, { ...window, locale });
        const card = cardOf(page);
        const toggle = projectsToggle(page, messages);
        const allow = card.getByRole("button", {
          name: oauth2.consent["allow-access"],
          exact: true,
        });
        const fits = async () => {
          expect(await sidewaysScroll(page)).toBe(0);
          expect(
            await bodyOf(page).evaluate((el) => el.scrollWidth - el.clientWidth)
          ).toBe(0);
          await expect(allow).toBeInViewport({ ratio: 1 });
        };

        await toggle.click();
        await expect(card.getByText("Example project 59")).toBeVisible();
        await fits();

        await card.getByRole("switch").click();
        await expect(toggle).toContainText(
          oauth2.consent.mcp.projects["none-picked"]
        );
        await expect(allow).toBeDisabled();
        await fits();

        // I6, with the keyboard alone from the row's toggle to a second pick.
        const { projects } = messages.settings.mcp.policy;
        const add = card.getByRole("button", { name: projects.add });
        await toggle.focus();
        await page.keyboard.press("Tab");
        await expect(card.getByRole("switch")).toBeFocused();
        await page.keyboard.press("Tab");
        await expect(add).toBeFocused();
        await page.keyboard.press("Enter");
        const panel = page.getByRole("dialog", { name: projects.add });
        await expect(
          panel.getByRole("textbox", { name: projects.search })
        ).toBeFocused();
        await expect(panel.getByRole("checkbox").first()).toBeVisible();
        const last = panel.getByRole("checkbox").last();
        await expect(last).toHaveAccessibleName(
          new RegExp(projects["default-description"])
        );
        await expect(last).toBeInViewport({ ratio: 1 });
        for (const title of [/^Example project 0/, /^W+/]) {
          await page.keyboard.press("Tab");
          const box = panel.getByRole("checkbox", { name: title });
          await expect(box).toBeFocused();
          await page.keyboard.press("Space");
          await expect(box).toBeChecked();
        }
        const { x, y, right, bottom } = await panel.evaluate((el) =>
          el.getBoundingClientRect().toJSON()
        );
        expect(Math.min(x, y)).toBeGreaterThanOrEqual(0);
        expect(right).toBeLessThanOrEqual(window.width);
        expect(bottom).toBeLessThanOrEqual(window.height);
        await fits();

        await page.keyboard.press("Escape");
        await expect(panel).toBeHidden();
        await expect(add).toBeFocused();
        await expect(allow).toBeEnabled();
        await fits();
        const removes = card
          .getByRole("list", { name: messages.common.projects })
          .getByRole("button");
        await expect(removes).toHaveCount(2);
        for (const remove of [removes.first(), removes.last()]) {
          await page.keyboard.press("Tab");
          await expect(remove).toBeFocused();
          await expect(remove).toBeInViewport({ ratio: 1 });
        }
        await page.keyboard.press("Tab");
        await expect(
          card.getByRole("button", { expanded: false }).last()
        ).toBeFocused();

        await removes.first().click();
        await expect(toggle).toContainText("WWWW");
        await fits();
      });
    }
  }
});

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

// D22: what each painted frame of a click's move shows, in the fold or the footer.
async function framesOf(page: Page, target: Locator, fold?: Locator) {
  const toggle = await fold?.elementHandle();
  await target.evaluate((el, toggle) => {
    const card = document.querySelector('[data-testid="oauth2-consent-card"]')!;
    const body = document.querySelector('[data-testid="oauth2-consent-body"]')!;
    const footer = card.querySelector("form")!;
    const frames: Frame[] = [];
    Object.assign(globalThis, { frames });
    const read = () => {
      const panel = toggle && toggle.nextElementSibling;
      const box = panel ? panel.getBoundingClientRect() : undefined;
      const bottom = Math.min(footer.getBoundingClientRect().top, innerHeight);
      const moving = card
        .getAnimations({ subtree: true })
        .map((move) => (move.effect as KeyframeEffect).target as HTMLElement)
        .filter((moved) => moved.firstElementChild?.tagName === "DIV");
      frames.push({
        at: performance.now(),
        size: !toggle
          ? footer.getBoundingClientRect().height
          : box
            ? Math.max(0, Math.min(box.bottom, bottom) - Math.max(box.top, body.getBoundingClientRect().top))
            : 0,
        // How much of a moving box its content leaves empty.
        empty: Math.max(
          0,
          ...moving.map(
            (moved) =>
              moved.offsetHeight -
              (moved.firstElementChild as HTMLElement).offsetHeight
          )
        ),
      });
    };
    const start = performance.now();
    // Read in a task after the frame, so each is one that was painted.
    const sample = () =>
      requestAnimationFrame(() =>
        setTimeout(() => {
          read();
          if (performance.now() - start < 800) sample();
        })
      );
    read();
    (el as HTMLElement).focus({ preventScroll: true });
    (el as HTMLElement).click();
    sample();
  }, toggle);
  await page.waitForTimeout(900);
  const frames = await page.evaluate(
    () => (globalThis as unknown as { frames: Frame[] }).frames
  );
  const [from, to] = [frames[0].size, frames.at(-1)!.size];
  const change = Math.abs(to - from);
  const steps = frames.slice(1).map(({ at, size }, i) => ({
    ms: Math.max(at - frames[i].at, 16),
    share: ((size - frames[i].size) * Math.sign(to - from)) / change,
  }));
  const moved = frames.filter(
    ({ size }, i) => i > 0 && Math.abs(size - frames[i - 1].size) > 0.5
  );
  return {
    change,
    empty: Math.max(...frames.map(({ empty }) => empty)),
    // The largest share of the move done per millisecond.
    pace: Math.max(...steps.map(({ ms, share }) => share / ms)),
    back: Math.min(...steps.map(({ share }) => share * change)),
    ms: moved.length ? moved.at(-1)!.at - frames[0].at : 0,
    sizes: moved.map(({ at, size }) => [at - frames[0].at, size].map(Math.round)),
  };
}
interface Frame {
  at: number;
  size: number;
  empty: number;
}

test.describe("OAuth2 consent, motion", () => {
  test.beforeAll(() => setMode("READ_WRITE"));

  for (const window of [
    { width: 1280, height: 2400 },
    { width: 922, height: 1149 },
    { width: 1280, height: 800 },
    { width: 375, height: 667 },
    { width: 320, height: 600 },
  ]) {
    for (const reducedMotion of ["no-preference", "reduce"] as const) {
      test(`D22: what each click changes at ${window.width}x${window.height}, motion ${reducedMotion}`, async ({
        page,
      }) => {
        await answerWithProjects(page);
        await openConsent(page, { ...window, reducedMotion });
        const card = cardOf(page);
        const folds = card.locator("button[aria-expanded]:not([aria-haspopup])");
        const targets: [string, Locator, Locator?][] = [
          ["Read only", card.getByRole("radio", { name: /^Read only/ })],
          ["Read and write", card.getByRole("radio", { name: /^Read and write/ })],
        ];
        // Every fold on the page, so a new row is covered as it is added.
        for (let i = 0; i < (await folds.count()); i++) {
          const name = await folds.nth(i).innerText();
          targets.push([`${name}, once`, folds.nth(i), folds.nth(i)]);
          targets.push([`${name}, again`, folds.nth(i), folds.nth(i)]);
        }
        const projects = projectsToggle(page, enUS);
        targets.push(
          ["Projects, open", projects, projects],
          ["Projects, switch off", card.getByRole("switch"), projects]
        );
        expect(targets.length).toBeGreaterThanOrEqual(8);
        for (const [name, target, fold] of targets) {
          // At the top of what scrolls, so that a short window has room for it.
          await target.evaluate((el) => {
            scrollTo(0, 0);
            el.scrollIntoView({ block: "start" });
          });
          const { change, empty, pace, back, ms, sizes } = await framesOf(page, target, fold);
          expect.soft(change, name).toBeGreaterThan(8);
          const seen = `${name}: ${JSON.stringify({ change, empty, pace, back, ms, sizes })}`;
          // What a pick or the switch removes is gone before its space closes.
          if (fold !== undefined && fold === target) {
            expect.soft(empty, seen).toBeLessThanOrEqual(1);
          }
          await expect.soft(target, seen).toBeInViewport({ ratio: 0.9 });
          expect.soft(back, seen).toBeGreaterThanOrEqual(-1);
          if (reducedMotion === "reduce") {
            // The names of the projects arrive after their row has opened.
            if (!name.startsWith("Projects")) {
              expect.soft(pace, seen).toBeGreaterThan(0.05);
            }
          } else {
            expect.soft(pace, seen).toBeLessThan(0.022);
            expect.soft(ms, seen).toBeGreaterThan(80);
            expect.soft(ms, seen).toBeLessThan(500);
          }
        }
      });
    }
  }

  test("D22: a choice stays under the finger where it changes what scrolls (D1)", async ({
    page,
  }) => {
    await openConsent(page, {
      width: 320,
      height: 640,
      url: await registerConsent("W".repeat(60)),
    });
    const scrolls = () =>
      bodyOf(page).evaluate((el) => getComputedStyle(el).overflowY);
    expect(await scrolls()).toBe("visible");
    const readOnly = cardOf(page).getByRole("radio", { name: /^Read only/ });
    // Between the header and the footer, or the click scrolls the page itself.
    await page.evaluate(() => scrollTo(0, 52));
    const top = async () => (await readOnly.boundingBox())!.y;
    const before = await top();
    await readOnly.click();
    await expect.poll(scrolls).toBe("auto");
    expect(Math.abs((await top()) - before)).toBeLessThanOrEqual(1);
  });
});
