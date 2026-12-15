import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { Engine } from "@/types/proto-es/v1/common_pb";
import { QueryPlanResultView } from "./QueryPlanResultView";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/apps/explain-visualizer/QueryPlanView", () => ({
  QueryPlanView: ({
    planSource,
    textPlanSource,
    note,
    actions,
    translate,
    disallowCopyingData,
  }: {
    planSource: string;
    textPlanSource?: string;
    note?: React.ReactNode;
    actions?: React.ReactNode;
    translate: (key: "tab.text") => string;
    disallowCopyingData?: boolean;
  }) => (
    <div
      data-testid="inline-query-plan"
      data-copy-disabled={disallowCopyingData}
    >
      {planSource}:{textPlanSource}:{translate("tab.text")}
      <span data-testid="plan-status">{note}</span>
      <div data-testid="plan-actions">{actions}</div>
    </div>
  ),
}));

vi.mock("@/apps/explain-visualizer/QueryPlanViewer", () => ({
  formatPlanSource: (source: string) => `formatted:${source}`,
}));

const COPY_PLAN = "sql-editor.query-plan-viewer.copy.plan";
const ANALYZE_PLAN = "sql-editor.agent.analyze-plan";

describe("QueryPlanResultView", () => {
  beforeEach(() => vi.clearAllMocks());

  test("separates estimate status from a neutral compact outlined analysis action", () => {
    const onAnalyze = vi.fn();
    render(
      <QueryPlanResultView
        engine={Engine.POSTGRES}
        rawPlan="text plan"
        initialPlan={{ source: "structured estimate" }}
        estimated
        onAnalyze={onAnalyze}
      />
    );
    const status = screen.getByTestId("plan-status");
    expect(status).toHaveTextContent("sql-editor.plan-estimated");
    expect(within(status).queryByRole("button", { name: ANALYZE_PLAN })).toBeNull();
    const action = within(screen.getByTestId("plan-actions")).getByRole("button", { name: ANALYZE_PLAN });
    expect(action).toHaveClass("h-7", "text-xs", "text-control", "border", "border-control-border");
    expect(action).not.toHaveClass("text-accent");
    fireEvent.click(action);
    expect(onAnalyze).toHaveBeenCalledExactlyOnceWith("structured estimate", "on-demand");
  });

  test("keeps status and analysis outside the text-only plan tablist", () => {
    render(<QueryPlanResultView rawPlan="text estimate" estimated onAnalyze={vi.fn()} />);
    const tabs = screen.getByRole("tablist");
    expect(within(tabs).getByRole("tab", { name: "common.plan" })).toBeVisible();
    expect(within(tabs).queryByText("sql-editor.plan-estimated")).toBeNull();
    expect(within(tabs).queryByRole("button", { name: ANALYZE_PLAN })).toBeNull();
    expect(screen.getByText("sql-editor.plan-estimated")).toBeVisible();
    expect(screen.getByRole("button", { name: ANALYZE_PLAN })).toHaveClass("text-control");
  });

  test("retains estimate status when copy policy hides the analysis command", () => {
    render(<QueryPlanResultView rawPlan="text estimate" estimated disallowCopyingData onAnalyze={vi.fn()} />);
    expect(screen.getByText("sql-editor.plan-estimated")).toBeVisible();
    expect(screen.queryByRole("button", { name: ANALYZE_PLAN })).toBeNull();
  });

  test("passes the structured and text plans to the inline viewer", () => {
    render(
      <QueryPlanResultView
        engine={Engine.POSTGRES}
        rawPlan="raw plan"
        initialPlan={{ source: "structured plan" }}
        disallowCopyingData
      />
    );

    expect(screen.getByTestId("inline-query-plan")).toHaveTextContent(
      "structured plan:raw plan:sql-editor.query-plan-viewer.tab.text"
    );
    expect(screen.queryByRole("tab")).toBeNull();
    expect(screen.getByTestId("inline-query-plan")).toHaveAttribute(
      "data-copy-disabled",
      "true"
    );
  });

  test("loads a drawable plan immediately and hands the viewer its text plan", async () => {
    const loadPlan = vi.fn().mockResolvedValue({
      source: "structured plan",
    });
    render(
      <QueryPlanResultView
        engine={Engine.POSTGRES}
        rawPlan="text plan"
        loadPlan={loadPlan}
      />
    );

    expect(screen.getByText("common.loading")).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByTestId("inline-query-plan")).toHaveTextContent(
        "structured plan:text plan:sql-editor.query-plan-viewer.tab.text"
      )
    );
    expect(loadPlan).toHaveBeenCalledTimes(1);
  });

  test("hands off the loaded plan rather than the text from the original execution", async () => {
    const loadPlan = vi.fn().mockResolvedValue({ source: "structured plan" });
    const onAnalyze = vi.fn();
    render(
      <QueryPlanResultView
        engine={Engine.POSTGRES}
        rawPlan="original plan"
        loadPlan={loadPlan}
        onAnalyze={onAnalyze}
      />
    );

    expect(screen.queryByRole("button", { name: ANALYZE_PLAN })).toBeNull();
    fireEvent.click(await screen.findByRole("button", { name: ANALYZE_PLAN }));

    expect(onAnalyze).toHaveBeenCalledExactlyOnceWith(
      "structured plan",
      "on-demand"
    );
    expect(loadPlan).toHaveBeenCalledTimes(1);
  });

  test("hands off a cached estimate as on-demand evidence", () => {
    const onAnalyze = vi.fn();
    render(
      <QueryPlanResultView
        rawPlan=""
        initialPlan={{ source: "cached estimate" }}
        estimated
        onAnalyze={onAnalyze}
      />
    );

    fireEvent.click(screen.getByRole("button", { name: ANALYZE_PLAN }));

    expect(onAnalyze).toHaveBeenCalledExactlyOnceWith(
      "cached estimate",
      "on-demand"
    );
  });

  test("hands off the text plan when it is the plan on display", () => {
    const onAnalyze = vi.fn();
    render(<QueryPlanResultView rawPlan="text plan" onAnalyze={onAnalyze} />);

    fireEvent.click(screen.getByRole("button", { name: ANALYZE_PLAN }));

    expect(onAnalyze).toHaveBeenCalledExactlyOnceWith("text plan", "execution");
  });

  test("does not reload when only the loader identity changes", async () => {
    const plan = { source: "structured plan" };
    const first = vi.fn().mockResolvedValue(plan);
    const second = vi.fn().mockResolvedValue(plan);
    const { rerender } = render(
      <QueryPlanResultView
        engine={Engine.POSTGRES}
        rawPlan="text plan"
        loadPlan={first}
      />
    );
    await screen.findByTestId("inline-query-plan");

    rerender(
      <QueryPlanResultView
        engine={Engine.POSTGRES}
        rawPlan="text plan"
        loadPlan={second}
      />
    );

    expect(screen.getByTestId("inline-query-plan")).toBeInTheDocument();
    expect(first).toHaveBeenCalledTimes(1);
    expect(second).not.toHaveBeenCalled();
  });

  test("uses a single Plan tab when no picture is available", () => {
    render(<QueryPlanResultView rawPlan="text plan" />);

    expect(screen.getByRole("tab", { name: "common.plan" })).toHaveAttribute(
      "aria-selected",
      "true"
    );
    expect(screen.queryAllByRole("tab")).toHaveLength(1);
    expect(screen.getByText("formatted:text plan")).toBeInTheDocument();
    // The same labelled copy control as the visualizer's Text tab.
    expect(screen.getByTestId("plan-copy-button")).toHaveAccessibleName(
      COPY_PLAN
    );
  });

  test("hides copying and Analysis for a protected text plan", () => {
    render(
      <QueryPlanResultView rawPlan="text plan" disallowCopyingData onAnalyze={vi.fn()} />
    );

    expect(screen.queryByTestId("plan-copy-button")).toBeNull();
    expect(screen.queryByRole("button", { name: ANALYZE_PLAN })).toBeNull();
    expect(screen.getByText("formatted:text plan").parentElement).toHaveClass(
      "select-none"
    );
  });

  test("keeps the text plan visible when the structured plan fails", async () => {
    render(
      <QueryPlanResultView
        engine={Engine.POSTGRES}
        rawPlan="text plan"
        loadPlan={vi.fn().mockResolvedValue(undefined)}
        onAnalyze={vi.fn()}
      />
    );

    await waitFor(() =>
      expect(screen.getByRole("alert")).toHaveTextContent(
        "sql-editor.query-plan-load-failed"
      )
    );
    const fallback = screen.getByText("formatted:text plan");
    expect(fallback.parentElement?.parentElement).toHaveClass("min-h-32");
    expect(screen.getByRole("alert").parentElement).toContainElement(fallback);
    expect(screen.getByTestId("plan-copy-button")).toHaveAccessibleName(
      COPY_PLAN
    );
    expect(screen.queryByRole("button", { name: ANALYZE_PLAN })).toBeNull();
  });

  test("does not offer analysis for an empty plan", () => {
    render(<QueryPlanResultView rawPlan="  " onAnalyze={vi.fn()} />);
    expect(screen.queryByRole("button", { name: ANALYZE_PLAN })).toBeNull();
  });

  test("loads a text plan on demand when no picture is available", async () => {
    const loadPlan = vi
      .fn()
      .mockResolvedValue({ source: "Seq Scan on t" });
    render(<QueryPlanResultView rawPlan="" loadPlan={loadPlan} estimated />);

    expect(screen.getByText("common.loading")).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByText("formatted:Seq Scan on t")).toBeInTheDocument()
    );
    expect(screen.getByText("sql-editor.plan-estimated")).toBeInTheDocument();
    expect(screen.queryAllByRole("tab")).toHaveLength(1);
    expect(loadPlan).toHaveBeenCalledWith(expect.any(AbortSignal));
  });

  test("cancel aborts the load and hands control back", () => {
    const onCancel = vi.fn();
    let signal: AbortSignal | undefined;
    const loadPlan = vi.fn((requested: AbortSignal) => {
      signal = requested;
      return new Promise<undefined>(() => {});
    });
    render(
      <QueryPlanResultView rawPlan="" loadPlan={loadPlan} onCancel={onCancel} />
    );

    fireEvent.click(screen.getByRole("button", { name: "common.cancel" }));

    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(signal?.aborted).toBe(true);
  });

  test("keeps a long engine error scrollable in a short result split", async () => {
    const reason = "permission denied to access resources: " + "table_".repeat(100);
    render(
      <QueryPlanResultView
        rawPlan=""
        loadPlan={vi.fn().mockRejectedValue(new Error(reason))}
      />
    );

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(reason);
    expect(alert).toHaveClass("shrink-0");
    expect(alert.parentElement).toHaveClass("min-h-0", "overflow-y-auto");
  });

  test("puts the estimate note in the drawable viewer's tab row", async () => {
    const loadPlan = vi
      .fn()
      .mockResolvedValue({ source: "structured plan" });
    render(
      <QueryPlanResultView
        engine={Engine.POSTGRES}
        rawPlan=""
        loadPlan={loadPlan}
        estimated
      />
    );

    await waitFor(() =>
      expect(screen.getByTestId("inline-query-plan")).toHaveTextContent(
        "sql-editor.plan-estimated"
      )
    );
  });
});
