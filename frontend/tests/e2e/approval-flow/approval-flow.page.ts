import { expect, type Locator, type Page } from "@playwright/test";

export class ApprovalFlowPage {
  readonly agent: Locator;
  readonly sheet: Locator;
  readonly title: Locator;

  constructor(
    readonly page: Page,
    readonly baseURL: string,
  ) {
    this.agent = page.locator("[data-agent-window]:not(button)");
    this.sheet = page
      .getByRole("dialog")
      .filter({ has: page.locator("#approval-rule-title") });
    this.title = page.locator("#approval-rule-title");
  }

  async goto() {
    await this.page.goto(`${this.baseURL}/custom-approval`);
    await expect(
      this.page.getByText("E2E existing database rule", { exact: true }),
    ).toBeVisible({ timeout: 45_000 });
    await expect(
      this.page.getByRole("button", { name: "Create", exact: true }).first(),
    ).toBeVisible();
  }

  async openAgent() {
    if (await this.agent.isVisible()) return;
    const launcher = this.page.locator("button[data-agent-window]");
    if (await launcher.isVisible()) await launcher.click();
    else
      await this.page
        .getByRole("button", { name: "Agent", exact: true })
        .click();
    await expect(this.agent).toBeVisible();
  }

  async ask(text: string) {
    await this.openAgent();
    const input = this.agent.getByRole("textbox").last();
    await input.fill(text);
    await this.agent.locator("[data-agent-send]").click();
  }

  async createManualDraft() {
    await this.page
      .getByRole("button", { name: "Create", exact: true })
      .first()
      .click();
    await expect(this.title).toBeVisible();
  }
}
