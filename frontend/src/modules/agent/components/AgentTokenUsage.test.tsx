import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, test, vi } from "vitest";
import enUS from "@/locales/en-US.json";
import type { AgentChat } from "../logic/types";
import { AgentTokenUsage } from "./AgentTokenUsage";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const translationLocale = vi.hoisted(() => ({ resolvedLanguage: "en-US" }));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({
    i18n: translationLocale,
    t: (key: string, values?: Record<string, unknown>) => {
      const translationKey = key === "agent.token-usage.model-calls" ? `${key}_${values?.count === 1 ? "one" : "other"}` : key;
      const value = translationKey.split(".").reduce<unknown>((result, part) =>
        typeof result === "object" && result !== null ? (result as Record<string, unknown>)[part] : undefined, enUS);
      return typeof value === "string" ? value.replace(/{{(\w+)}}/g, (_, name) => String(values?.[name] ?? "")) : key;
    },
  }),
}));

const chat: AgentChat = {
  id: "chat-1", title: "Ping", createdTs: 0, updatedTs: 0, status: "idle", archived: false,
  totalTokensUsed: 150,
  lastRunUsage: {
    runId: "run-1",
    calls: [
      { purpose: "agent", toolNames: ["done"], totalTokens: 120, inputTokens: 100, outputTokens: 20, cachedInputTokens: 0 },
      { purpose: "follow-up", toolNames: [], totalTokens: 30, inputTokens: 20, outputTokens: 10, cachedInputTokens: 0 },
    ],
  },
};

const detailedChat: AgentChat = {
  ...chat,
  totalTokensUsed: 123456,
  lastRunUsage: {
    runId: "run-1",
    calls: [
      { purpose: "agent", toolNames: ["done"], totalTokens: 12540, inputTokens: 10200, outputTokens: 2340, cachedInputTokens: 5000 },
      { purpose: "follow-up", toolNames: [], totalTokens: 23450, inputTokens: 20000, outputTokens: 3450, cachedInputTokens: 10000 },
    ],
  },
  runBudget: { version: 1, runId: "run-1", limit: 100000, totalTokensUsed: 35990, hasUnreportedUsage: false, providerAttemptCount: 2, revision: 0 },
  modelAttempts: [
    { attemptId: "run-1:1", runId: "run-1", ordinal: 1, outcome: "response", usage: { purpose: "agent", toolNames: ["done"], totalTokens: 12540, inputTokens: 10200, outputTokens: 2340, cachedInputTokens: 5000 } },
    { attemptId: "run-1:2", runId: "run-1", ordinal: 2, outcome: "response", usage: { purpose: "follow-up", toolNames: [], totalTokens: 23450, inputTokens: 20000, outputTokens: 3450, cachedInputTokens: 10000 } },
  ],
};

let root: Root | undefined;
afterEach(() => {
  act(() => root?.unmount());
  root = undefined;
  vi.restoreAllMocks();
  translationLocale.resolvedLanguage = "en-US";
  document.body.innerHTML = "";
});

function mockLegacyNumberFormat() {
  const NativeNumberFormat = Intl.NumberFormat;
  vi.spyOn(Intl, "NumberFormat").mockImplementation(function (locales, options) {
    const legacyOptions = { ...options };
    Reflect.deleteProperty(legacyOptions, "roundingMode");
    const numberFormat = new NativeNumberFormat(locales, legacyOptions);
    const resolvedOptions = numberFormat.resolvedOptions.bind(numberFormat);
    numberFormat.resolvedOptions = () => {
      const resolved = resolvedOptions();
      Reflect.deleteProperty(resolved, "roundingMode");
      return resolved;
    };
    return numberFormat;
  });
}

async function renderUsage(value: AgentChat | null, pendingAttemptId?: string, showEmpty?: boolean) {
  const container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
  await act(async () => root!.render(<AgentTokenUsage chat={value} pendingAttemptId={pendingAttemptId} showEmpty={showEmpty} />));
  const trigger = container.querySelector("button")!;
  await act(async () => trigger.click());
  return { trigger, panel: document.querySelector("[data-agent-token-usage]")! };
}

describe("AgentTokenUsage", () => {
  test("provides a responsive usage label without changing the accessible exact count", async () => {
    const { trigger } = await renderUsage({ ...chat, totalTokensUsed: 12540 });
    const label = trigger.querySelector("[data-agent-token-label]");
    expect(label).toHaveTextContent("Token usage:");
    expect(label).toHaveClass("hidden", "shrink-0", "whitespace-nowrap", "@lg/agent-metadata:inline");
    expect(label).toHaveAttribute("aria-hidden", "true");
    expect(trigger.querySelector("[data-agent-token-count]")).toHaveTextContent("12.5K");
    expect(trigger).toHaveAttribute("aria-label", "Chat tokens: 12,540");
    expect(trigger).toHaveAttribute("title", "Chat tokens: 12,540");
  });

  test("shows zero usage for an explicitly empty new chat without inventing an answer or run", async () => {
    const { trigger, panel } = await renderUsage(null, undefined, true);
    expect(trigger.querySelector("[data-agent-token-count]")?.textContent).toBe("0");
    expect(trigger).toHaveAttribute("aria-label", "Chat tokens: 0");
    expect(trigger).toHaveAttribute("title", "Chat tokens: 0");
    expect(panel.querySelector("[data-agent-run-usage]")).toBeNull();
    expect(panel.querySelector("table")).toBeNull();
    expect(panel.textContent).toContain("Not recorded");
  });

  test("does not describe its pending local attempt as missing usage", async () => {
    const { panel } = await renderUsage({
      ...chat, status: "running", runId: "run-1", hasUnreportedUsage: true,
      runBudget: { version: 1, runId: "run-1", limit: 1000, totalTokensUsed: 0, hasUnreportedUsage: true, providerAttemptCount: 1, revision: 1 },
      modelAttempts: [],
    }, "run-1:1");
    expect(panel.querySelector("[data-agent-run-usage]")?.textContent).not.toContain("Some token usage was not reported.");
  });

  test("opens the latest answer breakdown in the agent layer", async () => {
    const { trigger, panel } = await renderUsage(chat);
    expect(trigger.querySelector("[data-agent-token-count]")?.textContent).toBe("150");
    expect(trigger).toHaveAttribute("aria-label", "Chat tokens: 150");
    expect(trigger).toHaveAttribute("title", "Chat tokens: 150");
    expect(trigger.getAttribute("aria-expanded")).toBe("true");
    expect(trigger.querySelector("svg")).toHaveAttribute("width", "14");
    expect(trigger.querySelector("svg")).toHaveAttribute("height", "14");
    expect(panel.closest("#bb-react-layer-agent")).not.toBeNull();
    expect(panel.textContent).toContain("Latest answer");
    expect(panel.textContent).toContain("2 model calls");
    expect(panel.textContent).toContain("Follow-up questions");
    const totals = panel.querySelector("tfoot")!.textContent;
    expect(totals).toContain("120");
    expect(totals).toContain("30");
    expect(totals).toContain("150");
    expect(panel.querySelector("[data-agent-cached-input]")?.textContent).toContain("0");
    const close = panel.querySelector<HTMLButtonElement>('[aria-label="Close"]')!;
    expect(close).toHaveAttribute("title", "Close");
    expect(close).toHaveClass("h-7", "text-control");
    expect(close.querySelector("svg")).toHaveClass("lucide-x");
    expect(close.querySelector("svg")).toHaveAttribute("width", "16");
    expect(close.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
    await act(async () => close.click());
    expect(trigger.getAttribute("aria-expanded")).toBe("false");
  });

  test("does not fabricate a breakdown for a legacy chat", async () => {
    const { panel } = await renderUsage({ ...chat, lastRunUsage: undefined });
    expect(panel.textContent).toContain("150");
    expect(panel.textContent).toContain("Not recorded");
    expect(panel.querySelector("table")).toBeNull();
  });

  test("abbreviates the trigger while keeping the exact lifetime usage accessible and in the details", async () => {
    const { trigger, panel } = await renderUsage({ ...chat, totalTokensUsed: 12540 });
    expect(trigger.querySelector("[data-agent-token-count]")?.textContent).toBe("12.5K");
    expect(trigger).toHaveAttribute("aria-label", "Chat tokens: 12,540");
    expect(trigger).toHaveAttribute("title", "Chat tokens: 12,540");
    expect(trigger).toHaveClass("shrink-0");
    expect(panel.textContent).toContain("Chat total12,540");
  });

  test("localizes the compact trigger using the resolved application language", async () => {
    translationLocale.resolvedLanguage = "zh-CN";
    const { trigger } = await renderUsage({ ...chat, totalTokensUsed: 12540 });
    expect(trigger.querySelector("[data-agent-token-count]")?.textContent).toBe("1.3\u4e07");
    expect(trigger).toHaveAttribute("aria-label", "Chat tokens: 12,540");
  });

  test.each([
    ["es-ES", "123,5\u00a0mil", "2340", "3450", "5790"],
    ["vi-VN", "123,5\u00a0N", "2.340", "3.450", "5.790"],
  ] as const)("uses the application locale %s for exact usage throughout the breakdown", async (locale, compactTotal, firstOutput, secondOutput, answerOutput) => {
    translationLocale.resolvedLanguage = locale;
    const { trigger, panel } = await renderUsage(detailedChat);

    expect(trigger.querySelector("[data-agent-token-count]")?.textContent).toBe(compactTotal);
    expect(trigger).toHaveAttribute("aria-label", "Chat tokens: 123.456");
    expect(trigger).toHaveAttribute("title", "Chat tokens: 123.456");
    expect(panel.querySelector("[data-agent-run-usage]")?.textContent).toBe("Run usage35.990Run limit100.000");
    expect(panel.textContent).toContain("Chat total123.456");
    expect(Array.from(panel.querySelectorAll("tbody tr"), (row) =>
      Array.from(row.querySelectorAll("td"), (cell) => cell.textContent)
    )).toEqual([
      ["done", "10.200", firstOutput, "12.540"],
      ["Follow-up questions", "20.000", secondOutput, "23.450"],
    ]);
    expect(Array.from(panel.querySelectorAll("tfoot td"), (cell) => cell.textContent)).toEqual([
      "Answer total", "30.200", answerOutput, "35.990",
    ]);
    expect(panel.querySelector("[data-agent-cached-input]")?.textContent).toBe("Cached input15.000");
  });

  test("updates compact and exact usage when the application language changes", async () => {
    const { trigger, panel } = await renderUsage(detailedChat);
    expect(trigger.querySelector("[data-agent-token-count]")?.textContent).toBe("123.5K");
    expect(trigger).toHaveAttribute("title", "Chat tokens: 123,456");

    translationLocale.resolvedLanguage = "vi-VN";
    await act(async () => root!.render(<AgentTokenUsage chat={detailedChat} />));

    expect(trigger.querySelector("[data-agent-token-count]")?.textContent).toBe("123,5\u00a0N");
    expect(trigger).toHaveAttribute("aria-label", "Chat tokens: 123.456");
    expect(trigger).toHaveAttribute("title", "Chat tokens: 123.456");
    expect(panel.textContent).toContain("Chat total123.456");
    expect(panel.querySelector("[data-agent-run-usage]")?.textContent).toBe("Run usage35.990Run limit100.000");
    expect(panel.querySelector("[data-agent-cached-input]")?.textContent).toBe("Cached input15.000");
  });

  test("does not round a partial usage lower bound upward", async () => {
    const { trigger, panel } = await renderUsage({ ...chat, totalTokensUsed: 12490, hasUnreportedUsage: true });
    expect(trigger.querySelector("[data-agent-token-count]")?.textContent).toBe(">=12.4K");
    expect(trigger).toHaveAttribute("aria-label", "Chat tokens: At least 12,490");
    expect(panel.textContent).toContain("Chat totalAt least 12,490");
  });

  test.each([
    ["en-US", 12490, ">=12,490"],
    ["en-US", 999999, ">=999,999"],
    ["zh-CN", 99990, ">=99,990"],
    ["de-DE", 12490, ">=12.490"],
    ["es-ES", 12490, ">=12.490"],
    ["vi-VN", 12490, ">=12.490"],
  ] as const)("keeps partial usage exact without rounding support in %s for %i tokens", async (locale, totalTokensUsed, expected) => {
    mockLegacyNumberFormat();
    translationLocale.resolvedLanguage = locale;
    const { trigger, panel } = await renderUsage({ ...chat, totalTokensUsed, hasUnreportedUsage: true });
    expect(trigger.querySelector("[data-agent-token-count]")?.textContent).toBe(expected);
    const exactTotal = new Intl.NumberFormat(locale).format(totalTokensUsed);
    expect(trigger).toHaveAttribute("aria-label", `Chat tokens: At least ${exactTotal}`);
    expect(trigger).toHaveAttribute("title", `Chat tokens: At least ${exactTotal}`);
    expect(panel.textContent).toContain(`Chat totalAt least ${exactTotal}`);
  });

  test("keeps complete usage compact without rounding support", async () => {
    mockLegacyNumberFormat();
    const { trigger } = await renderUsage({ ...chat, totalTokensUsed: 12490 });
    expect(trigger.querySelector("[data-agent-token-count]")?.textContent).toBe("12.5K");
    expect(trigger).toHaveAttribute("aria-label", "Chat tokens: 12,490");
  });

  test("shows partial reported totals and distinguishes unknown metrics from zero", async () => {
    const { trigger, panel } = await renderUsage({
      ...chat, hasUnreportedUsage: true,
      lastRunUsage: { runId: "run-1", calls: [
        { purpose: "agent", toolNames: [], totalTokens: 0, inputTokens: 0, outputTokens: 0 },
        { purpose: "follow-up", toolNames: [] },
      ] },
    });
    expect(trigger.querySelector("[data-agent-token-count]")?.textContent).toBe(">=150");
    expect(trigger).toHaveAttribute("aria-label", "Chat tokens: At least 150");
    expect(trigger).toHaveAttribute("title", "Chat tokens: At least 150");
    expect(panel.textContent).toContain("Not reported");
    expect(panel.querySelector("tbody tr")!.textContent).toContain("0");
    expect(panel.querySelector("tfoot")!.textContent).toContain("At least 0");
    expect(panel.querySelector("[data-agent-cached-input]")?.textContent).toContain("Not reported");
  });

  test("separates the logical run from lifetime usage across continuation segments", async () => {
    const { panel } = await renderUsage({
      ...chat,
      totalTokensUsed: 5000,
      runBudget: { version: 1, runId: "run-1", limit: 1000, totalTokensUsed: 150, hasUnreportedUsage: false, providerAttemptCount: 2, revision: 0 },
      modelAttempts: [
        { attemptId: "run-1:1", runId: "run-1", ordinal: 1, outcome: "response", usage: chat.lastRunUsage!.calls[0] },
        { attemptId: "run-1:2", runId: "run-1", ordinal: 2, outcome: "response", usage: chat.lastRunUsage!.calls[1] },
      ],
    });
    expect(panel.querySelector("[data-agent-run-usage]")?.textContent).toContain("Run usage150");
    expect(panel.querySelector("[data-agent-run-usage]")?.textContent).toContain("Run limit1,000");
    expect(panel.textContent).toContain("Chat total5,000");
    expect(panel.textContent).toContain("Latest answer");
  });

  test("reports failed attempts as unknown consumption, not free successful calls", async () => {
    const { panel } = await renderUsage({
      ...chat,
      runBudget: { version: 1, runId: "run-1", limit: 1000, totalTokensUsed: 150, hasUnreportedUsage: true, providerAttemptCount: 3, revision: 0 },
      modelAttempts: [
        { attemptId: "run-1:1", runId: "run-1", ordinal: 1, outcome: "response", usage: { purpose: "agent", toolNames: [], totalTokens: 150 } },
        { attemptId: "run-1:2", runId: "run-1", ordinal: 2, outcome: "error" },
        { attemptId: "run-1:3", runId: "run-1", ordinal: 3, outcome: "aborted" },
      ],
    });
    expect(panel.querySelector("[data-agent-run-usage]")?.textContent).toContain("At least 150");
    expect(panel.textContent).toContain("Failed or interrupted attempts: 2");
    expect(panel.textContent).toContain("Some token usage was not reported.");
    expect(panel.textContent).not.toContain("%");
  });

  test.each([false, true])("retains completed over-limit usage in the token details with partial=%s", async (hasUnreportedUsage) => {
    const { panel } = await renderUsage({
      ...chat, totalTokensUsed: 106028, hasUnreportedUsage,
      runBudget: { version: 1, runId: "run-1", limit: 100000, totalTokensUsed: 106028, hasUnreportedUsage, providerAttemptCount: hasUnreportedUsage ? 2 : 1, revision: 0 },
      modelAttempts: [
        { attemptId: "run-1:1", runId: "run-1", ordinal: 1, outcome: "response", usage: { purpose: "agent", toolNames: [], totalTokens: 106028 } },
        ...(hasUnreportedUsage ? [{ attemptId: "run-1:2", runId: "run-1", ordinal: 2, outcome: "error" as const }] : []),
      ],
    });
    const runUsage = panel.querySelector("[data-agent-run-usage]")?.textContent;
    expect(runUsage).toContain(`Run usage${hasUnreportedUsage ? "At least " : ""}106,028`);
    expect(runUsage).toContain("Run limit100,000");
    expect(runUsage?.includes("Some token usage was not reported.")).toBe(hasUnreportedUsage);
  });
});
