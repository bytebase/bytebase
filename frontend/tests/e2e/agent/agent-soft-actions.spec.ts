import { writeFileSync } from "node:fs";
import { answer, expect, test } from "../agent-token-budget/token-budget.fixture";
import { loadTestEnv } from "../framework/env";
import { expectAgentActionAppearance } from "./agent-action-appearance";

test.setTimeout(90_000);
test.use({ actionTimeout: 15_000 });

for (const width of [390, 1440]) {
  test(`Apply to draft keeps a visible soft action surface without saving at ${width}px`, async ({ page, provider }, testInfo) => {
    const env = loadTestEnv();
    const title = "Soft action masking rule";
    await page.setViewportSize({ width, height: 900 });
    const writes: string[] = [];
    page.on("request", (request) => {
      if (/\/bytebase\.v1\.OrgPolicyService\/(?:CreatePolicy|UpdatePolicy)$/.test(new URL(request.url()).pathname))
        writes.push(request.url());
    });
    await page.addInitScript(() => {
      localStorage.setItem("bb.language", "en-US");
      localStorage.setItem("bb.release", JSON.stringify({
        ignoreRemindModalTillNextRelease: true,
        nextCheckTs: Date.now() + 86_400_000,
      }));
    });
    await page.goto(`${env.baseURL}/global-masking`);
    await page.getByRole("button", { name: "Create rule", exact: true }).first().click();
    await expect(page.getByRole("textbox", { name: "Rule name", exact: true })).toBeVisible();
    const tool = (id: string, name: string, args: object) => ({
      stopReason: "TURN_COMPLETED",
      toolCalls: [{ id, name, arguments: JSON.stringify(args) }],
    });
    provider.respond(tool("soft-rule-skill", "get_skill", { name: "data-masking", section: "rule" }));
    provider.respond(tool("soft-rule-current-draft", "get_masking_rule_draft", {}));
    provider.respond(tool("soft-rule-draft", "prepare_masking_rule_draft", {
      title,
      semanticType: "bb.default",
      condition: 'resource.column_name == "email"',
      scope: { kind: "workspace" },
    }));
    provider.respond(answer(10, "The rule suggestion is ready for the unsaved editor. Nothing was saved."));
    await page.locator("#app").getByRole("button", { name: "Agent", exact: true }).click();
    const agent = page.locator("[data-agent-window]:not(button)");
    await agent.locator("textarea").last().fill("Prepare a masking rule for email columns in this current unsaved rule editor. Do not save it.");
    await agent.getByRole("button", { name: "Send", exact: true }).click();
    const response = agent.locator("[data-agent-answer]").filter({ hasText: "The rule suggestion is ready for the unsaved editor." });
    const apply = response.getByRole("button", { name: "Apply to draft", exact: true });
    await expect(apply).toBeEnabled({ timeout: 30_000 });
    await expectAgentActionAppearance(apply, "primary");
    await expect(apply.locator("svg")).toHaveCount(0);
    const file = `agent-apply-to-draft-rest-${width}.png`;
    await response.screenshot({ path: testInfo.outputPath(file) });
    writeFileSync(testInfo.outputPath("screenshots.json"), JSON.stringify({
      title: testInfo.title, width,
      screenshots: [{ file, label: "Apply to draft has a persistent accent-soft fill before hover or click" }],
    }, null, 2));
    expect(writes).toEqual([]);
    await apply.click();
    await expect(agent).toBeHidden();
    await expect(page.getByRole("textbox", { name: "Rule name", exact: true })).toHaveValue(title);
    expect(writes).toEqual([]);
    expect(provider.calls).toBe(4);
    expect(provider.unexpectedCalls).toBe(0);
    await page.getByRole("button", { name: "Cancel", exact: true }).last().click();
  });
}
