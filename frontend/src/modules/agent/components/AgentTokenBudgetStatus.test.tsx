import * as stylex from "@stylexjs/stylex";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { act } from "react";
import { afterEach, describe, expect, test, vi } from "vitest";
import { controlSizeStyle } from "@/components/ui/styles.stylex";
import enUS from "@/locales/en-US.json";
import type { AgentChat, AgentRunCheckpoint } from "../logic/types";
import { AgentTokenBudgetStatus } from "./AgentTokenBudgetStatus";

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({
    t: (key: string, values?: Record<string, unknown>) => {
      const value = key.split(".").reduce<unknown>((result, part) =>
        typeof result === "object" && result !== null ? (result as Record<string, unknown>)[part] : undefined, enUS);
      return typeof value === "string" ? value.replace(/{{(\w+)}}/g, (_, name) => String(values?.[name] ?? "")) : key;
    },
  }),
}));

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

const chat: AgentChat = {
  id: "chat-1", title: "Budget", createdTs: 0, updatedTs: 0, status: "running", archived: false,
  totalTokensUsed: 800,
  runBudget: { version: 1, runId: "run-1", limit: 1000, totalTokensUsed: 800, hasUnreportedUsage: false, providerAttemptCount: 0, revision: 0 },
};
const checkpoint: AgentRunCheckpoint = {
  version: 1, runId: "run-1", suspension: "token-limit", rootUserMessageId: "user-1", throughMessageId: "answer-1",
  bindings: { page: { path: "/", title: "Home" }, references: [], runMode: "default" }, maskingSections: [], phase: "working",
};

function setup(value: AgentChat | null = chat, disabled = false, recovery: { remoteBusy?: boolean; canResume?: boolean; pendingAttemptId?: string; error?: string } = {}) {
  if (value?.runBudget && value.modelAttempts === undefined) {
    value = { ...value, modelAttempts: [
      { attemptId: "run-1:1", runId: "run-1", ordinal: 1, outcome: "response", usage: { purpose: "agent", toolNames: [], totalTokens: value.runBudget.totalTokensUsed } },
      ...(value.runBudget.hasUnreportedUsage ? [{ attemptId: "run-1:2", runId: "run-1", ordinal: 2, outcome: "error" as const }] : []),
    ] };
  }
  const callbacks = { onIncreaseLimit: vi.fn(async (_value: number) => true), onResume: vi.fn<() => Promise<boolean | void> | boolean | void>(), onEndRun: vi.fn() };
  const view = render(<AgentTokenBudgetStatus chat={value} {...callbacks} disabled={disabled} {...recovery} />);
  return { ...view, ...callbacks };
}

async function openIncrease() {
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Increase limit" })));
  return screen.getByRole("spinbutton", { name: "This run's token limit" });
}

function expectRegularCommand(command: Element, compact = true) {
  if (compact) {
    expect(command).toHaveClass("h-auto", "min-h-7", "min-w-0", "max-w-full", "px-2", "py-1", "text-xs", "leading-4", "gap-1.5", "whitespace-normal", "wrap-anywhere");
    expect(command).not.toHaveClass("h-7", "h-8", "min-h-8", "px-3", "py-1.5", "text-compact", "leading-5", "gap-1", "gap-2");
    return;
  }
  expect(command).toHaveClass("h-auto", "min-h-8", "min-w-0", "max-w-full", "px-3", "py-1.5", "text-compact", "leading-5", "gap-1.5", "whitespace-normal", "wrap-anywhere");
  expect(command).not.toHaveClass("h-7", "h-8", "min-h-7", "px-2", "py-1", "text-xs", "leading-4", "gap-1", "gap-2");
}

describe("AgentTokenBudgetStatus", () => {
  test("uses compact recovery commands while keeping regular run-limit form decisions", async () => {
    setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 } });
    const endRun = screen.getByRole("button", { name: "End run" });
    const increase = screen.getByRole("button", { name: "Increase limit" });
    expectRegularCommand(endRun);
    expectRegularCommand(increase);
    expect(endRun).toHaveClass("border", "border-control-border", "bg-transparent", "text-control");
    expect(increase).toHaveClass("bg-primary", "text-primary-text");

    const input = await openIncrease();
    expect(input).toHaveClass(...(stylex.props(controlSizeStyle("md")).className ?? "").split(" "));
    const cancel = screen.getByRole("button", { name: "Cancel" });
    const confirm = screen.getByRole("button", { name: "Increase and resume" });
    expectRegularCommand(cancel, false);
    expectRegularCommand(confirm, false);
    expect(cancel).toHaveClass("border", "border-control-border", "bg-transparent", "text-control");
    expect(confirm).toHaveClass("bg-primary", "text-primary-text");
    expect(confirm.parentElement?.querySelectorAll(".bg-primary")).toHaveLength(1);
  });

  test("keeps the active-run limit command neutral and compact", () => {
    setup();
    const increase = screen.getByRole("button", { name: "Increase limit" });
    expectRegularCommand(increase);
    expect(increase).toHaveClass("border", "border-control-border", "bg-transparent", "text-control");
    expect(increase).not.toHaveClass("bg-primary", "text-primary-text");
  });

  test("identifies the current run and uses the preference's K-token input units", async () => {
    setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, limit: 6000, totalTokensUsed: 7202 } });
    const input = await openIncrease();
    expect(screen.getByRole("heading", { name: "Increase limit for this run" })).toBeVisible();
    expect(input).toHaveAttribute("inputmode", "decimal");
    expect(input).toHaveAttribute("min", "7.203");
    expect(input).toHaveAttribute("max", "9007199254740.991");
    expect(input).toHaveAttribute("step", "0.001");
    expect(input).toHaveDisplayValue("8");
    expect(input).toBeValid();
    expect(input).toHaveAccessibleDescription("K tokens");
    fireEvent.change(input, { target: { value: "7.202" } });
    expect(input).toHaveAccessibleDescription("K tokens Enter a limit greater than 7.202 K tokens, with up to 3 decimal places.");
    fireEvent.change(input, { target: { value: "7.203" } });
    expect(input).toBeValid();
    expect(input).toHaveAccessibleDescription("K tokens");
  });

  test.each<[number, number, string, number]>([
    [1000, 1100, "2", 2000],
    [6000, 8022, "9", 9000],
    [8000, 8000, "9", 9000],
    [10000, 8000, "11", 11000],
    [9007199253739999, 9007199253739999, "9007199253740", 9007199253740000],
    [9007199254740990, 9007199254740990, "9007199254740.991", 9007199254740991],
  ])("prefills a rounded cap above limit %i and usage %i within safe bounds", async (limit, totalTokensUsed, displayed, tokens) => {
    const paused = totalTokensUsed >= limit;
    const { onIncreaseLimit, onResume } = setup({ ...chat, status: paused ? "paused" : "running", runCheckpoint: paused ? checkpoint : undefined, runBudget: { ...chat.runBudget!, limit, totalTokensUsed } });
    const input = await openIncrease();
    expect(input).toHaveDisplayValue(displayed);
    expect(input).toBeValid();
    expect(input).not.toHaveAttribute("aria-invalid", "true");
    expect(screen.queryByRole("alert")).toBeNull();
    expect(onIncreaseLimit).not.toHaveBeenCalled();
    expect(onResume).not.toHaveBeenCalled();
    const confirm = screen.getByRole("button", { name: paused ? "Increase and resume" : "Apply" });
    expect(confirm).toBeEnabled();
    await act(async () => fireEvent.click(confirm));
    expect(onIncreaseLimit).toHaveBeenCalledExactlyOnceWith(tokens);
    expect(onResume).toHaveBeenCalledTimes(paused ? 1 : 0);
  });

  test("reopens with the valid default instead of a discarded draft", async () => {
    const { onIncreaseLimit, onResume } = setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 } });
    const input = await openIncrease();
    fireEvent.change(input, { target: { value: "5" } });
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Cancel" })));
    const reopened = await openIncrease();
    expect(reopened).toHaveDisplayValue("2");
    expect(reopened).toBeValid();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(onIncreaseLimit).not.toHaveBeenCalled();
    expect(onResume).not.toHaveBeenCalled();
  });

  test.each<[string, number]>([
    ["1.101", 1101],
    ["12.345", 12345],
    ["2.0000", 2000],
    ["9007199254740.991", Number.MAX_SAFE_INTEGER],
  ])("stores %s K as exactly %i tokens before resuming", async (entered, tokens) => {
    const { onIncreaseLimit, onResume } = setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 } });
    const input = await openIncrease();
    fireEvent.change(input, { target: { value: entered } });
    expect(input).not.toHaveAttribute("aria-invalid", "true");
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Increase and resume" })));
    expect(onIncreaseLimit).toHaveBeenCalledExactlyOnceWith(tokens);
    expect(onResume).toHaveBeenCalledOnce();
  });

  test("leaves normal and legacy chats to the compact usage trigger", () => {
    const { container, rerender } = setup({ ...chat, runBudget: { ...chat.runBudget!, totalTokensUsed: 790 } });
    expect(container.textContent).toBe("");
    rerender(<AgentTokenBudgetStatus chat={null} onIncreaseLimit={vi.fn()} onResume={vi.fn()} onEndRun={vi.fn()} />);
    expect(container.textContent).toBe("");
    rerender(<AgentTokenBudgetStatus chat={{ ...chat, runBudget: undefined }} onIncreaseLimit={vi.fn()} onResume={vi.fn()} onEndRun={vi.fn()} />);
    expect(container.textContent).toBe("");
  });

  test("warns at 80% without stealing focus or showing recovery commands", () => {
    const focus = document.createElement("textarea");
    document.body.appendChild(focus);
    focus.focus();
    setup();
    expect(screen.getByRole("status")).toHaveTextContent("Approaching this run's token limit.");
    expect(screen.getByText("800 / 1,000 tokens")).toBeVisible();
    expect(screen.queryByRole("button", { name: "Resume" })).toBeNull();
    expect(screen.getAllByRole("button")).toHaveLength(1);
    expect(focus).toHaveFocus();
    focus.remove();
  });

  test.each([800, 1100])("places wrapping actions below usage, error details, and partial accounting at %i tokens", async (totalTokensUsed) => {
    setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed, hasUnreportedUsage: true } }, false, { error: "Provider response unavailable" });
    const button = screen.getByRole("button", { name: totalTokensUsed >= 1000 ? "Increase limit" : "Retry" });
    const actions = button.parentElement!;
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Error details" })));

    expect(actions).toHaveClass("flex", "w-full", "flex-wrap", "justify-start", "gap-2");
    expect(actions).not.toHaveClass("justify-end");
    const recovery = screen.getByRole("region");
    expect(recovery).toHaveClass("border", "w-full", "min-w-0", "text-sm", "leading-5");
    expect(recovery).toHaveClass(totalTokensUsed >= 1000 ? "bg-warning/10" : "bg-info/10");
    expect(recovery.querySelector(":scope > svg")).toHaveClass("size-5");
    expect(recovery.querySelector('[data-slot="alert-footer"]')).toContainElement(actions);
    expect(actions).toHaveClass("mt-3");
    expect(actions.lastElementChild).toBe(button);
    for (const content of [
      screen.getByText(`At least ${totalTokensUsed.toLocaleString("en-US")} / 1,000 tokens`),
      screen.getByText("Provider response unavailable"),
      screen.getByText("Some token usage was not reported."),
    ]) {
      expect(actions.contains(content)).toBe(false);
      expect(content.compareDocumentPosition(actions) & Node.DOCUMENT_POSITION_FOLLOWING).not.toBe(0);
    }
    for (const command of actions.querySelectorAll("button")) {
      expectRegularCommand(command);
    }
  });

  test.each(["Retry", "End run"])("keeps failed %s feedback between expanded diagnostics and recovery actions", async (name) => {
    const { onResume, onEndRun } = setup({
      ...chat, status: "paused", runCheckpoint: checkpoint,
      runBudget: { ...chat.runBudget!, limit: 2000, totalTokensUsed: 1100, hasUnreportedUsage: true },
    }, false, { error: "Provider response unavailable" });
    onResume.mockReturnValueOnce(false);
    onEndRun.mockRejectedValueOnce(new Error("Run could not be saved"));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Error details" })));
    const command = screen.getByRole("button", { name });
    const original = Element.prototype.scrollIntoView;
    const reveal = vi.fn();
    Element.prototype.scrollIntoView = reveal;
    try {
      await act(async () => fireEvent.click(command));
    } finally {
      Element.prototype.scrollIntoView = original;
    }

    const actions = command.parentElement!;
    const failure = screen.getByRole("alert");
    expect(screen.getByText("Provider response unavailable")).toBeVisible();
    expect(failure.previousElementSibling).toHaveTextContent("Some token usage was not reported.");
    expect(actions.parentElement?.lastElementChild).toBe(actions);
    expect(failure.compareDocumentPosition(actions) & Node.DOCUMENT_POSITION_FOLLOWING).not.toBe(0);
    expect(reveal.mock.contexts).toEqual([failure, actions]);
    expect(reveal).toHaveBeenCalledWith({ block: "nearest" });
    expect(command).toBeEnabled();
  });

  test("does not show a missing-usage warning while the first response is pending", () => {
    const { container } = setup({ ...chat, runId: "run-1", modelAttempts: [], runBudget: { ...chat.runBudget!, totalTokensUsed: 0, providerAttemptCount: 1 } }, false, { pendingAttemptId: "run-1:1" });
    expect(container.textContent).toBe("");
  });

  test("keeps earlier missing usage below the threshold quiet while the next response is pending", () => {
    const { container } = setup({ ...chat, runId: "run-1", modelAttempts: [{ attemptId: "run-1:1", runId: "run-1", ordinal: 1, outcome: "error" }], runBudget: { ...chat.runBudget!, totalTokensUsed: 0, providerAttemptCount: 2 } }, false, { pendingAttemptId: "run-1:2" });
    expect(container).toBeEmptyDOMElement();
  });

  test.each(["running", "awaiting_user"] as const)("does not show a partial-usage banner below the warning threshold while %s", (status) => {
    const { container, onIncreaseLimit, onResume, onEndRun } = setup({ ...chat, status, runBudget: { ...chat.runBudget!, limit: 100_000, totalTokensUsed: 24_860, hasUnreportedUsage: true } });
    expect(container).toBeEmptyDOMElement();
    expect(onIncreaseLimit).not.toHaveBeenCalled();
    expect(onResume).not.toHaveBeenCalled();
    expect(onEndRun).not.toHaveBeenCalled();
  });

  test.each(["running", "awaiting_user"] as const)("preserves partial accounting when %s reaches the warning threshold", (status) => {
    setup({ ...chat, status, runBudget: { ...chat.runBudget!, hasUnreportedUsage: true } });
    expect(screen.getByRole("status")).toHaveTextContent("Approaching this run's token limit.");
    expect(screen.getByRole("region")).toHaveTextContent("At least 800 / 1,000 tokens");
    expect(screen.getByRole("region")).toHaveTextContent("Some token usage was not reported.");
    expect(screen.getByRole("button", { name: "Increase limit" })).toBeEnabled();
  });

  test("preserves partial accounting and recovery below the threshold for an actual token pause", () => {
    setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 100, hasUnreportedUsage: true } });
    expect(screen.getByRole("status")).toHaveTextContent("Run paused at its token limit.");
    expect(screen.getByRole("region")).toHaveTextContent("At least 100 / 1,000 tokens");
    expect(screen.getByRole("region")).toHaveTextContent("Some token usage was not reported.");
    expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "End run" })).toBeEnabled();
  });

  test("offers only Increase limit and End run at the limit", async () => {
    const { onEndRun, onResume } = setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 } });
    expect(screen.getByRole("status")).toHaveTextContent("Run paused at its token limit.");
    expect(screen.queryByRole("button", { name: "Resume" })).toBeNull();
    expect(screen.getAllByRole("button")).toHaveLength(2);
    expect(screen.getByRole("button", { name: "Increase limit" })).toBeEnabled();
    expect(onEndRun).not.toHaveBeenCalled();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "End run" })));
    expect(onEndRun).toHaveBeenCalledOnce();
    expect(onResume).not.toHaveBeenCalled();
  });

  test("requests an increase and resume for this run without writing defaults", async () => {
    const { onIncreaseLimit, onResume, onEndRun } = setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 } });
    const storageWrite = vi.spyOn(Storage.prototype, "setItem");
    const input = await openIncrease();
    expect(input.closest("#bb-react-layer-agent")).not.toBeNull();
    fireEvent.change(input, { target: { value: "2" } });
    expect(onIncreaseLimit).not.toHaveBeenCalled();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Increase and resume" })));
    expect(onIncreaseLimit).toHaveBeenCalledExactlyOnceWith(2000);
    expect(onResume).toHaveBeenCalledOnce();
    expect(onEndRun).not.toHaveBeenCalled();
    expect(storageWrite).not.toHaveBeenCalled();
    expect(screen.queryByRole("button", { name: "Resume" })).toBeNull();
    storageWrite.mockRestore();
  });

  test.each(["", "0", "-1", "1", "1.1", "1.1001", "9007199254740.992"])("rejects invalid or insufficient K-token run increase %j", async (value) => {
    const { onIncreaseLimit } = setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 } });
    const input = await openIncrease();
    fireEvent.change(input, { target: { value } });
    expect(input).toHaveAttribute("aria-invalid", "true");
    const validation = screen.getByRole("alert");
    expect(validation).toHaveTextContent("Enter a limit greater than 1.1 K tokens, with up to 3 decimal places.");
    expect(input).toHaveAccessibleDescription(/Enter a limit greater than 1\.1 K tokens/);
    expect(validation).toHaveAttribute("data-slot", "form-error");
    expect(screen.getByRole("button", { name: "Increase and resume" })).toBeDisabled();
    expect(onIncreaseLimit).not.toHaveBeenCalled();
  });

  test("cancels an increase without applying or resuming", async () => {
    const { onIncreaseLimit, onResume } = setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 } });
    await openIncrease();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Cancel" })));
    expect(screen.queryByRole("spinbutton")).toBeNull();
    expect(onIncreaseLimit).not.toHaveBeenCalled();
    expect(onResume).not.toHaveBeenCalled();
  });

  test("frames an increase failure above the popover decisions and keeps the limit editable", async () => {
    const { onIncreaseLimit, onResume } = setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 } });
    onIncreaseLimit.mockResolvedValueOnce(false);
    const input = await openIncrease();
    fireEvent.change(input, { target: { value: "2" } });
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Increase and resume" })));
    expect(screen.getByRole("spinbutton")).toHaveValue(2);
    const failure = screen.getByRole("alert");
    expect(failure).toHaveTextContent("Couldn't update this run. Try again.");
    expect(failure).toHaveClass("border-error/40", "bg-error/10", "text-sm");
    expect(failure.querySelector("svg.lucide-circle-alert")).not.toBeNull();
    expect(failure.closest('[data-slot="alert-actions"]')).toBeNull();
    const confirm = screen.getByRole("button", { name: "Increase and resume" });
    const actions = confirm.parentElement!;
    expect(actions).toHaveClass("w-full", "flex-wrap", "justify-end", "gap-2");
    expect(actions.parentElement?.lastElementChild).toBe(actions);
    expect(actions.previousElementSibling).toBe(failure);
    for (const command of actions.querySelectorAll("button")) {
      expectRegularCommand(command, false);
    }
    expect(screen.queryByRole("button", { name: "Resume" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("spinbutton")).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(onResume).not.toHaveBeenCalled();
  });

  test("prevents duplicate commands while an increase is pending", async () => {
    const { onIncreaseLimit, onResume, onEndRun } = setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 } });
    let finish!: (value: boolean) => void;
    onIncreaseLimit.mockImplementationOnce(() => new Promise<boolean>((resolve) => { finish = resolve; }));
    const input = await openIncrease();
    fireEvent.change(input, { target: { value: "2" } });
    fireEvent.click(screen.getByRole("button", { name: "Increase and resume" }));
    expect(screen.getByRole("spinbutton")).toBeDisabled();
    expect(screen.getByRole("button", { name: "Increase and resume" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "Increase and resume" }));
    expect(screen.queryByRole("button", { name: "Resume" })).toBeNull();
    expect(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "End run" })).toBeDisabled();
    expect(onIncreaseLimit).toHaveBeenCalledOnce();
    expect(onResume).not.toHaveBeenCalled();
    expect(onEndRun).not.toHaveBeenCalled();
    await act(async () => finish(true));
    expect(onResume).toHaveBeenCalledOnce();
    expect(screen.queryByRole("spinbutton")).toBeNull();
  });

  test("closes the editor after saving without waiting for the resumed run to finish", async () => {
    const exhaustedChat = { ...chat, status: "paused" as const, runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 } };
    const { rerender, onIncreaseLimit, onResume, onEndRun } = setup(exhaustedChat);
    let finish!: () => void;
    onResume.mockImplementationOnce(() => new Promise<void>((resolve) => { finish = resolve; }));
    const input = await openIncrease();
    fireEvent.change(input, { target: { value: "2" } });
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Increase and resume" })));
    rerender(<AgentTokenBudgetStatus chat={{ ...exhaustedChat, runBudget: { ...exhaustedChat.runBudget, limit: 2000 } }} onIncreaseLimit={onIncreaseLimit} onResume={onResume} onEndRun={onEndRun} />);
    expect(screen.queryByRole("spinbutton")).toBeNull();
    expect(onIncreaseLimit).toHaveBeenCalledExactlyOnceWith(2000);
    expect(onResume).toHaveBeenCalledOnce();
    expect(screen.getByRole("button", { name: "Retry" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "End run" })).toBeDisabled();
    await act(async () => finish());
  });

  test("shows a prevented resume after closing the successfully saved editor", async () => {
    const { onIncreaseLimit, onResume } = setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 } });
    onResume.mockReturnValueOnce(false);
    const input = await openIncrease();
    fireEvent.change(input, { target: { value: "2" } });
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Increase and resume" })));
    expect(screen.queryByRole("spinbutton")).toBeNull();
    expect(screen.getByRole("alert")).toHaveTextContent("Couldn't update this run. Try again.");
    expect(onIncreaseLimit).toHaveBeenCalledExactlyOnceWith(2000);
    expect(onResume).toHaveBeenCalledOnce();
  });

  test.each([1100, 1600, 1999])("keeps an increased-budget run labeled token-paused and offers Retry at %i tokens", async (totalTokensUsed) => {
    const { onResume, onIncreaseLimit } = setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, limit: 2000, totalTokensUsed } });
    expect(onResume).not.toHaveBeenCalled();
    expect(screen.getByRole("status")).toHaveTextContent("Run paused at its token limit.");
    expect(screen.getByRole("status")).not.toHaveTextContent("Interrupted");
    expect(screen.queryByRole("button", { name: "Resume" })).toBeNull();
    expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Retry" })).toHaveClass("border", "border-control-border", "bg-transparent", "text-control");
    expect(screen.getByRole("button", { name: "Retry" })).not.toHaveClass("bg-primary", "text-primary-text");
    const retry = screen.getByRole("button", { name: "Retry" });
    expectRegularCommand(retry);
    expect(retry.firstElementChild).toHaveTextContent("Retry");
    expect(retry.lastElementChild).toHaveClass("lucide-refresh-cw", "shrink-0");
    expect(retry.lastElementChild).toHaveAttribute("width", "14");
    expect(screen.queryByRole("button", { name: "Increase limit" })).toBeNull();
    expect(screen.getAllByRole("button")).toHaveLength(2);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Retry" })));
    expect(onResume).toHaveBeenCalledOnce();
    expect(onIncreaseLimit).not.toHaveBeenCalled();
  });

  test("keeps a failed Retry available without requiring another token increase", async () => {
    const { onResume, onIncreaseLimit } = setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, limit: 2000, totalTokensUsed: 1100 } });
    onResume.mockReturnValueOnce(false);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Retry" })));
    expect(screen.getByRole("alert")).toHaveTextContent("Couldn't update this run. Try again.");
    expect(screen.getByRole("region")).toHaveClass("border-error/40", "bg-error/10");
    expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Retry" })));
    expect(onResume).toHaveBeenCalledTimes(2);
    expect(onIncreaseLimit).not.toHaveBeenCalled();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.getByRole("region")).toHaveClass("bg-info/10");
  });

  test("prevents duplicate Retry and End run while continuation is pending", async () => {
    const { onResume, onEndRun, onIncreaseLimit } = setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, limit: 2000, totalTokensUsed: 1100 } });
    let finish!: (value: boolean) => void;
    onResume.mockImplementationOnce(() => new Promise<boolean>((resolve) => { finish = resolve; }));
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(screen.getByRole("button", { name: "Retry" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "End run" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(onResume).toHaveBeenCalledOnce();
    expect(onEndRun).not.toHaveBeenCalled();
    expect(onIncreaseLimit).not.toHaveBeenCalled();
    await act(async () => finish(true));
  });

  test.each([
    [80000, false], [80000, true],
    [100000, false], [100000, true],
    [106028, false], [106028, true],
  ] as const)("leaves completed usage of %i tokens and partial=%s to the token details", (totalTokensUsed, hasUnreportedUsage) => {
    const { container } = setup({
      ...chat, status: "idle",
      runBudget: { ...chat.runBudget!, limit: 100000, totalTokensUsed, hasUnreportedUsage },
    });
    expect(container).toBeEmptyDOMElement();
  });

  test.each([0, 100, 800, 1100].flatMap((totalTokensUsed) =>
    (["response", "error"] as const).map((outcome) => ({ totalTokensUsed, outcome }))
  ))("leaves provider errors at $totalTokensUsed tokens with unreported $outcome usage to message-level recovery", ({ totalTokensUsed, outcome }) => {
    const { container, onEndRun, onResume, onIncreaseLimit } = setup({
      ...chat, runId: "run-1", status: "error", lastError: "Connection lost",
      runBudget: { ...chat.runBudget!, totalTokensUsed, providerAttemptCount: 2 },
      modelAttempts: [
        { attemptId: "run-1:1", runId: "run-1", ordinal: 1, outcome: "response", usage: { purpose: "agent", toolNames: [], totalTokens: totalTokensUsed } },
        { attemptId: "run-1:2", runId: "run-1", ordinal: 2, outcome },
      ],
    }, false, { canResume: false });
    expect(container).toBeEmptyDOMElement();
    expect(onEndRun).not.toHaveBeenCalled();
    expect(onResume).not.toHaveBeenCalled();
    expect(onIncreaseLimit).not.toHaveBeenCalled();
  });

  test("leaves idle managed interrupted work to its message-level Retry", () => {
    const { container, onEndRun, onResume } = setup({ ...chat, runId: "run-1", status: "idle", interrupted: true, runBudget: { ...chat.runBudget!, totalTokensUsed: 100 } });
    expect(container).toBeEmptyDOMElement();
    expect(onEndRun).not.toHaveBeenCalled();
    expect(onResume).not.toHaveBeenCalled();
  });

  test.each([41266, 80000, 110000].flatMap((totalTokensUsed) => [
    { totalTokensUsed, checkpoint: undefined },
    { totalTokensUsed, checkpoint: { ...checkpoint, suspension: "awaiting-user" as const, startupComplete: false } },
  ]))("does not render token recovery for failed managed work at $totalTokensUsed tokens with checkpoint $checkpoint", ({ totalTokensUsed, checkpoint: runCheckpoint }) => {
    const { container, onEndRun, onResume, onIncreaseLimit } = setup({
      ...chat, runId: "run-1", status: "error", interrupted: true, runCheckpoint,
      runBudget: { ...chat.runBudget!, limit: 100000, totalTokensUsed },
    }, false, { canResume: false });
    expect(container).toBeEmptyDOMElement();
    expect(onEndRun).not.toHaveBeenCalled();
    expect(onResume).not.toHaveBeenCalled();
    expect(onIncreaseLimit).not.toHaveBeenCalled();
  });

  test("keeps token-pause End run disabled during persistence and reports its failure", async () => {
    const { onEndRun, onResume, onIncreaseLimit } = setup({
      ...chat, runId: "run-1", status: "error", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 },
    });
    let fail!: (reason: Error) => void;
    onEndRun.mockImplementationOnce(() => new Promise<void>((_resolve, reject) => { fail = reject; }));
    fireEvent.click(screen.getByRole("button", { name: "End run" }));
    expect(screen.getByRole("button", { name: "End run" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "End run" }));
    expect(onEndRun).toHaveBeenCalledOnce();
    await act(async () => fail(new Error("Run could not be saved")));
    expect(screen.getByRole("alert")).toHaveTextContent("Couldn't update this run. Try again.");
    const region = screen.getByRole("region");
    expect(region).toHaveClass("border-error/40", "bg-error/10");
    expect(region.querySelector(":scope > svg")).toHaveClass("lucide-circle-alert");
    expect(region.querySelector('[data-slot="alert-footer"]')).toContainElement(screen.getByRole("button", { name: "End run" }));
    expect(screen.getByRole("button", { name: "End run" })).toBeEnabled();
    expect(onResume).not.toHaveBeenCalled();
    expect(onIncreaseLimit).not.toHaveBeenCalled();
  });

  test("hides an open limit editor after a provider failure", async () => {
    const managed = { ...chat, runId: "run-1" };
    const { rerender, onEndRun, onResume, onIncreaseLimit } = setup(managed);
    await openIncrease();
    rerender(<AgentTokenBudgetStatus chat={{ ...managed, status: "error" }} onEndRun={onEndRun} onResume={onResume} onIncreaseLimit={onIncreaseLimit} />);
    expect(screen.queryByRole("spinbutton")).toBeNull();
    expect(screen.queryByRole("button", { name: "Increase limit" })).toBeNull();
    expect(screen.queryByRole("region")).toBeNull();
    expect(screen.queryByRole("button", { name: "End run" })).toBeNull();
    expect(onEndRun).not.toHaveBeenCalled();
    expect(onIncreaseLimit).not.toHaveBeenCalled();
    expect(onResume).not.toHaveBeenCalled();
  });

  test.each([
    [17783, false], [17783, true], [110000, false], [110000, true],
  ] as const)("leaves manually stopped work at %i tokens and partial=%s to its existing stop notice", (totalTokensUsed, hasUnreportedUsage) => {
    const { container, onEndRun, onResume, onIncreaseLimit } = setup({
      ...chat, runId: "run-1", status: "idle", interrupted: true, interruptionReason: "user",
      runCheckpoint: { ...checkpoint, suspension: "interrupted" },
      runBudget: { ...chat.runBudget!, limit: 100000, totalTokensUsed, hasUnreportedUsage },
    });
    expect(container).toBeEmptyDOMElement();
    expect(onEndRun).not.toHaveBeenCalled();
    expect(onResume).not.toHaveBeenCalled();
    expect(onIncreaseLimit).not.toHaveBeenCalled();
  });

  test("preserves actual token-pause controls despite stale interruption metadata", () => {
    setup({
      ...chat, runId: "run-1", status: "idle", interrupted: true, interruptionReason: "user",
      runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 },
    });
    expect(screen.getByRole("status")).toHaveTextContent("Run paused at its token limit.");
    expect(screen.getByRole("button", { name: "Increase limit" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "End run" })).toBeEnabled();
  });

  test("does not duplicate interruption recovery when budget metadata is missing", () => {
    const { container } = setup({ ...chat, runId: "run-1", status: "error", runBudget: undefined }, false, { canResume: false });
    expect(container).toBeEmptyDOMElement();
  });

  test("preserves token-pause controls when configuration recovery changes status", () => {
    setup({ ...chat, status: "error", requiresAIConfiguration: true, runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 } }, false, { canResume: false });
    expect(screen.getByRole("status")).toHaveTextContent("Run paused at its token limit.");
    expect(screen.getByRole("button", { name: "Increase limit" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Resume" })).toBeNull();
    expect(screen.getByRole("button", { name: "End run" })).toBeEnabled();
  });

  test("preserves the partial-usage qualifier for an actual token pause after an error", () => {
    setup({ ...chat, runId: "run-1", status: "error", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100, hasUnreportedUsage: true } });
    expect(screen.getByRole("status")).toHaveTextContent("Run paused at its token limit.");
    expect(screen.getByRole("region")).toHaveTextContent("At least 1,100 / 1,000 tokens");
    expect(screen.getByRole("region")).toHaveTextContent("Some token usage was not reported.");
    expect(screen.getByRole("button", { name: "Increase limit" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "End run" })).toBeEnabled();
  });

  test.each([100, 800, 1100])("does not present remote ownership as a token-limit warning at %i tokens", (totalTokensUsed) => {
    const { container, onResume, onEndRun, onIncreaseLimit } = setup({
      ...chat, runId: "run-1", runCheckpoint: { ...checkpoint, suspension: "interrupted" },
      runBudget: { ...chat.runBudget!, totalTokensUsed },
    }, false, { remoteBusy: true, canResume: true });
    expect(container).toBeEmptyDOMElement();
    expect(onResume).not.toHaveBeenCalled();
    expect(onEndRun).not.toHaveBeenCalled();
    expect(onIncreaseLimit).not.toHaveBeenCalled();
  });

  test.each([800, 1100])("keeps an active increase apply-only at %i tokens", async (totalTokensUsed) => {
    const { onIncreaseLimit, onResume } = setup({ ...chat, runBudget: { ...chat.runBudget!, totalTokensUsed } });
    const input = await openIncrease();
    expect(screen.queryByRole("button", { name: "Increase and resume" })).toBeNull();
    fireEvent.change(input, { target: { value: "2" } });
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Apply" })));
    expect(onIncreaseLimit).toHaveBeenCalledExactlyOnceWith(2000);
    expect(onResume).not.toHaveBeenCalled();
  });

  test("does not promise automatic continuation for an invalid token checkpoint", async () => {
    const { onIncreaseLimit, onResume } = setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 } }, false, { canResume: false });
    const input = await openIncrease();
    expect(screen.queryByRole("button", { name: "Increase and resume" })).toBeNull();
    fireEvent.change(input, { target: { value: "2" } });
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Apply" })));
    expect(onIncreaseLimit).toHaveBeenCalledExactlyOnceWith(2000);
    expect(onResume).not.toHaveBeenCalled();
  });

  test("does not show token actions for a remotely owned token pause", () => {
    const { container, onIncreaseLimit, onResume } = setup({ ...chat, status: "paused", runId: "run-1", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 } }, false, { remoteBusy: true, canResume: true });
    expect(container).toBeEmptyDOMElement();
    expect(onIncreaseLimit).not.toHaveBeenCalled();
    expect(onResume).not.toHaveBeenCalled();
  });

  test("keeps a thrown increase failure editable", async () => {
    const { onIncreaseLimit } = setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 } });
    onIncreaseLimit.mockRejectedValueOnce(new Error("save failed"));
    const input = await openIncrease();
    fireEvent.change(input, { target: { value: "2" } });
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Increase and resume" })));
    expect(screen.getByRole("alert")).toHaveTextContent("Couldn't update this run. Try again.");
    expect(screen.getByRole("spinbutton")).toHaveValue(2);
    expect(screen.getByRole("button", { name: "Increase and resume" })).toBeEnabled();
    expect(onIncreaseLimit).toHaveBeenCalledExactlyOnceWith(2000);
  });

  test("retains the editor through an optimistic increase and failed save", async () => {
    const exhaustedChat = { ...chat, status: "paused" as const, runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 1100 } };
    const { rerender, onIncreaseLimit, onResume, onEndRun } = setup(exhaustedChat);
    let finish!: (value: boolean) => void;
    onIncreaseLimit.mockImplementationOnce(() => new Promise<boolean>((resolve) => { finish = resolve; }));
    const input = await openIncrease();
    fireEvent.change(input, { target: { value: "3" } });
    fireEvent.click(screen.getByRole("button", { name: "Increase and resume" }));
    rerender(<AgentTokenBudgetStatus chat={{ ...exhaustedChat, runBudget: { ...exhaustedChat.runBudget, limit: 3000 } }} onIncreaseLimit={onIncreaseLimit} onResume={onResume} onEndRun={onEndRun} />);
    expect(screen.getByRole("spinbutton")).toHaveValue(3);
    await act(async () => finish(false));
    const failure = screen.getByText("Couldn't update this run. Try again.");
    expect(failure.closest('[role="alert"]')).toHaveClass("border-error/40", "bg-error/10");
    expect(screen.getByRole("spinbutton")).toBeEnabled();
    fireEvent.change(screen.getByRole("spinbutton"), { target: { value: "4" } });
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.getByRole("button", { name: "Increase and resume" })).toBeEnabled();
    expect(onResume).not.toHaveBeenCalled();
  });

  test("disables Retry for an invalid token checkpoint without hiding End run", () => {
    setup({ ...chat, status: "paused", runId: "run-1", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 100 } }, false, { canResume: false });
    expect(screen.getByRole("button", { name: "Retry" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "End run" })).toBeEnabled();
  });

  test("keeps Retry disabled during a local operation", () => {
    setup({ ...chat, status: "paused", runId: "run-1", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, totalTokensUsed: 100 } }, true);
    expect(screen.getByRole("button", { name: "Retry" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "End run" })).toBeDisabled();
  });

  test.each([800, 1100])("uses a lower bound for partial accounting without a precise percentage at %i tokens", (totalTokensUsed) => {
    setup({ ...chat, runBudget: { ...chat.runBudget!, totalTokensUsed, hasUnreportedUsage: true } });
    expect(screen.getByRole("status")).toHaveTextContent(totalTokensUsed >= 1000 ? "This run's token limit has been reached." : "Approaching this run's token limit.");
    expect(screen.getByRole("region")).toHaveTextContent(`At least ${totalTokensUsed.toLocaleString("en-US")} / 1,000 tokens`);
    expect(screen.getByRole("region")).toHaveTextContent("Some token usage was not reported.");
    expect(screen.getByRole("region").textContent).not.toContain("%");
  });

  test("disables all commands for a non-owner", () => {
    setup({ ...chat, status: "paused", runCheckpoint: checkpoint, runBudget: { ...chat.runBudget!, limit: 2000 } }, true);
    for (const button of screen.getAllByRole("button")) expect(button).toBeDisabled();
  });
});
