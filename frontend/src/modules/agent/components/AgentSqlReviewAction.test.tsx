import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import { useEffect } from "react";
import { afterEach, describe, expect, test, vi } from "vitest";
import enUS from "@/locales/en-US.json";
import esES from "@/locales/es-ES.json";
import jaJP from "@/locales/ja-JP.json";
import viVN from "@/locales/vi-VN.json";
import zhCN from "@/locales/zh-CN.json";
import { Engine } from "@/types/proto-es/v1/common_pb";
import type { DiffMonacoProps } from "@/components/monaco/DiffMonaco";
import type { AgentSqlTargetState } from "../logic/sqlEditorHost";
import type { AgentSqlActionSource } from "../logic/sqlResponse";
import { useAgentStore } from "../store/agent";
import { AgentSqlReviewAction } from "./AgentSqlReviewAction";

const { apply, inspect } = vi.hoisted(() => ({
  apply: vi.fn<(source: AgentSqlActionSource) => boolean>(),
  inspect: vi.fn<(source: AgentSqlActionSource) => AgentSqlTargetState>(),
}));

vi.mock("react-i18next", async () =>
  (await import("@/test-utils/i18n")).reactI18nextStub()
);
vi.mock("../logic/sqlResponse", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../logic/sqlResponse")>()),
  applyAgentSqlReview: apply,
  inspectAgentSqlReview: inspect,
}));
vi.mock("@/components/monaco/DiffMonaco", () => ({
  DiffMonaco: ({ original, modified, readOnly, onReady }: DiffMonacoProps) => {
    useEffect(() => {
      if (onReady) onReady({} as never, {} as never);
    }, [onReady]);
    return (
      <>
        <textarea aria-label="Original" readOnly={readOnly} value={original} />
        <textarea aria-label="Proposed" readOnly={readOnly} value={modified} />
      </>
    );
  },
}));

const snapshot = {
  version: 1,
  connection: {
    project: "projects/sample",
    database: "instances/main/databases/sample",
    engine: Engine.POSTGRES,
  },
  attachment: {
    kind: "query-error",
    sql: "SELECT invalid_column FROM sample;",
    statement: "SELECT invalid_column FROM sample;",
    execution: { id: "execution", resultIndex: 0, resultCount: 1 },
    error: { message: "Unknown column", truncated: false },
  },
} as const;
const source: AgentSqlActionSource = {
  blockIndex: 0,
  chatId: "chat",
  messageId: "message",
  snapshot,
  sourceHash: "hash",
  sql: "SELECT valid_column FROM sample;",
};

const initialState = useAgentStore.getState();

afterEach(() => {
  cleanup();
  useAgentStore.setState(initialState, true);
  vi.resetAllMocks();
});

async function openReview() {
  inspect.mockReturnValue({ status: "ready" });
  const view = render(<AgentSqlReviewAction source={source} />);
  fireEvent.click(
    view.getByRole("button", { name: "agent.sql-review.review-correction" })
  );
  const dialog = view.getByRole("dialog", {
    name: "agent.sql-review.review-correction",
  });
  await within(dialog).findByRole("textbox", { name: "Original" });
  return { ...view, dialog: within(dialog) };
}

describe("AgentSqlReviewAction", () => {
  test("names the proposed correction as a SQL fix in every locale", () => {
    expect(enUS.agent["sql-review"]["review-correction"]).toBe("Review SQL fix");
    for (const locale of [enUS, esES, jaJP, viVN, zhCN]) {
      expect(locale.agent["sql-review"]["review-correction"]).toBe(
        locale.agent["sql-fix"].review
      );
    }
  });

  test("keeps the SQL fix review text-only without changing the rewrite review icon", () => {
    const view = render(<AgentSqlReviewAction source={source} />);
    const correction = view.getByRole("button", { name: "agent.sql-review.review-correction" });
    expect(correction.querySelector("svg")).toBeNull();
    expect(correction).toBeEnabled();
    view.rerender(<AgentSqlReviewAction source={{
      ...source,
      snapshot: {
        ...snapshot,
        attachment: {
          kind: "execution-plan",
          sql: snapshot.attachment.sql,
          statement: snapshot.attachment.statement,
          execution: snapshot.attachment.execution,
          plan: { source: "Seq Scan on sample", truncated: false, origin: "execution", executed: false },
        },
      },
    }} />);
    expect(view.getByRole("button", { name: "agent.sql-review.review-rewrite" }).querySelector("svg"))
      .toHaveClass("lucide-eye");
  });

  test("shows the read-only SQL comparison and target without editing on Review or Cancel", async () => {
    const { dialog, queryByRole } = await openReview();
    const original = dialog.getByRole("textbox", { name: "Original" });
    expect(original).toHaveValue("SELECT invalid_column FROM sample;");
    expect(original).toHaveAttribute("readonly");
    const proposed = dialog.getByRole("textbox", { name: "Proposed" });
    expect(proposed).toHaveValue("SELECT valid_column FROM sample;");
    expect(proposed).toHaveAttribute("readonly");
    expect(
      dialog.getByText(/instances\/main\/databases\/sample/)
    ).toBeVisible();
    expect(dialog.getByText("agent.sql-review.autosave")).toBeVisible();
    expect(apply).not.toHaveBeenCalled();
    fireEvent.click(dialog.getByRole("button", { name: "common.cancel" }));
    expect(queryByRole("dialog")).not.toBeInTheDocument();
    expect(apply).not.toHaveBeenCalled();
  });

  test("identifies a numbered proposal without changing the source applied", async () => {
    inspect.mockReturnValue({ status: "ready" });
    apply.mockReturnValue(true);
    const view = render(
      <AgentSqlReviewAction source={source} proposalNumber={3} emphasis="secondary" />
    );
    const review = view.getByRole("button", { name: /agent.sql-review.review-proposal/ });
    expect(review).toHaveTextContent("3");
    expect(review).toHaveAttribute("data-agent-secondary-action", "true");
    fireEvent.click(review);
    const dialog = view.getByRole("dialog", { name: /agent.sql-review.review-proposal/ });
    await within(dialog).findByRole("textbox", { name: "Original" });
    expect(within(dialog).getByRole("textbox", { name: "Proposed" })).toHaveValue(source.sql);
    fireEvent.click(within(dialog).getByRole("button", { name: "agent.sql-review.apply" }));
    expect(apply).toHaveBeenCalledExactlyOnceWith(source);
  });

  test("applies the exact reviewed source once and reports that the query did not run", async () => {
    const view = await openReview();
    apply.mockReturnValue(true);
    const applyButton = view.dialog.getByRole("button", {
      name: "agent.sql-review.apply",
    });
    expect(applyButton).toBeEnabled();
    act(() => {
      fireEvent.click(applyButton);
      fireEvent.click(applyButton);
    });
    expect(apply).toHaveBeenCalledExactlyOnceWith(source);
    expect(view.queryByRole("dialog")).not.toBeInTheDocument();
    expect(view.getByRole("status")).toHaveTextContent("agent.sql-review.applied");
    expect(view.getByRole("status")).toHaveTextContent("agent.sql-review.not-run");
    expect(view.queryByRole("button", { name: "agent.sql-review.review-correction" })).not.toBeInTheDocument();
  });

  test.each(["stale", "readonly", "unavailable"] as const)(
    "shows why Apply is disabled when the open editor target becomes %s",
    async (status) => {
      const { dialog } = await openReview();
      act(() => {
        inspect.mockReturnValue({ status });
        useAgentStore.setState({ sqlEditorHost: undefined });
      });
      const button = dialog.getByRole("button", { name: "agent.sql-review.apply" });
      expect(button).toBeDisabled();
      expect(button).toHaveAccessibleDescription(`agent.sql-block.${status}`);
      fireEvent.click(button);
      expect(apply).not.toHaveBeenCalled();
    }
  );

  test("keeps the comparison open when click-time revalidation rejects the edit", async () => {
    const { dialog } = await openReview();
    apply.mockReturnValue(false);
    const button = dialog.getByRole("button", { name: "agent.sql-review.apply" });
    fireEvent.click(button);
    expect(dialog.getByRole("textbox", { name: "Original" })).toBeVisible();
    expect(button).toBeDisabled();
    expect(button).toHaveAccessibleDescription("agent.sql-block.stale");
  });
});
