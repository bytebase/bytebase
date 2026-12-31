import { act } from "react";
import { createRoot } from "react-dom/client";
import { describe, expect, test, vi } from "vitest";
import { manualResult } from "../dom/interactionRegistry";
import { agentApiExecutionEvidence } from "../logic/apiExecution";
import { resolveSkill } from "../logic/skills";
import { ToolCallCard } from "./ToolCallCard";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT =
  true;

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({
    t: (key: string, options?: Record<string, unknown>) =>
      key === "agent.query-result.sampled-rows" ||
      key === "agent.query-result.omitted-rows"
        ? `${key} ${JSON.stringify(options)}`
        : key,
  }),
}));

vi.mock("@tanstack/react-virtual", () => ({
  useVirtualizer: (options: {
    count: number;
    estimateSize: (index: number) => number;
  }) => ({
    getVirtualItems: () =>
      Array.from({ length: options.count }, (_, index) => ({
        index,
        key: index,
        start: index * options.estimateSize(index),
      })),
    getTotalSize: () => options.count * options.estimateSize(0),
    measureElement: () => undefined,
    scrollToIndex: vi.fn(),
  }),
}));

class ResizeObserverStub implements ResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}

globalThis.ResizeObserver = ResizeObserverStub;
Object.defineProperty(HTMLCanvasElement.prototype, "getContext", {
  configurable: true,
  value: () => ({ measureText: (text: string) => ({ width: text.length * 8 }) }),
});

const renderCard = (
  operationId: string,
  result: string,
  name = "call_api",
  hideQueryPreview = false
) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  act(() => {
    root.render(
      <ToolCallCard
        toolCall={{
          id: "query-1",
          name,
          arguments: JSON.stringify({ operationId }),
        }}
        result={result}
        hideQueryPreview={hideQueryPreview}
      />
    );
  });
  return {
    container,
    unmount: () => act(() => root.unmount()),
  };
};

const renderUnmaskMethod = (result: unknown, name = "ask_unmask_method") => {
  const container = document.createElement("div");
  const root = createRoot(container);
  act(() => {
    root.render(
      <ToolCallCard
        toolCall={{ id: "unmask-method", name, arguments: "{}" }}
        result={JSON.stringify(result)}
      />
    );
  });
  return {
    container,
    unmount: () => act(() => root.unmount()),
  };
};

const unmaskExplanation = {
  label: "Access Grant",
  description: "Request temporary access for yourself to one exact query.",
  alternativeReason: "A masking exemption cannot grant missing query access.",
};

describe("ToolCallCard", () => {
  test.each([
    {
      result: manualResult(),
      status: "agent.tool-manual-required",
      color: "text-warning",
    },
    {
      result: { success: false, message: "The page has changed." },
      status: "agent.tool-failed",
      color: "text-error",
    },
  ])("shows $status instead of success for a refused DOM action", ({ result, status, color }) => {
    const { container, unmount } = renderCard("", JSON.stringify(result), "dom_action");
    try {
      expect(container.querySelector(`button .${color}`)).toHaveTextContent(status);
      expect(container.querySelector("button .text-success")).toBeNull();
      expect(container.querySelector("button")).toHaveAttribute("aria-expanded", "false");
      act(() => (container.querySelector("button") as HTMLElement).click());
      expect(container.querySelectorAll("pre")[1]).toHaveTextContent(result.message);
    } finally {
      unmount();
    }
  });

  test.each([
    { success: true, effect: "local-draft" },
    { success: true, value: "draft", agentExecution: { result: "unknown" } },
  ])("preserves ordinary local DOM results: %j", (result) => {
    const { container, unmount } = renderCard("", JSON.stringify(result), "dom_action");
    try {
      expect(container.querySelector(".text-success")).not.toBeNull();
      expect(container).not.toHaveTextContent("agent.api-recovery.");
    } finally {
      unmount();
    }
  });

  test.each([
    ["fetch-failed", "unknown", undefined],
    ["unverified-response", "unknown", 200],
    ["permission-rejected", "not-sent", undefined],
    ["rpc-success", "acknowledged", 200],
  ] as const)("reports a DOM write's %s outcome without trusting model operation hints", (reason, label, status) => {
    const container = document.createElement("div");
    const root = createRoot(container);
    act(() => root.render(
      <ToolCallCard
        toolCall={{
          id: "dom-write",
          name: "dom_action",
          arguments: JSON.stringify({ type: "click", ref: "e1", operationId: "bytebase.v1.ProjectService.GetProject" }),
        }}
        result={JSON.stringify({ status, response: status === 200 ? {} : undefined,
          agentExecution: agentApiExecutionEvidence(reason, { httpStatus: status }) })}
      />
    ));
    try {
      expect(container.textContent).toContain(`agent.api-recovery.${label}`);
      expect(container.querySelector("button .text-success")).toBeNull();
    } finally {
      act(() => root.unmount());
    }
  });

  test("keeps a local DOM result outside API outcome reporting", () => {
    const container = document.createElement("div");
    const root = createRoot(container);
    act(() => root.render(
      <ToolCallCard
        toolCall={{ id: "dom-local", name: "dom_action", arguments: JSON.stringify({
          type: "input", ref: "e1", agentExecution: agentApiExecutionEvidence("fetch-failed"),
        }) }}
        result={JSON.stringify({ success: true, message: "Local draft updated." })}
      />
    ));
    try {
      expect(container.querySelector("button .text-success")).toHaveTextContent("\u2713");
      expect(container.textContent).not.toContain("agent.api-recovery.");
    } finally {
      act(() => root.unmount());
    }
  });

  test.each([
    ["DeleteProject", "rpc-success", "acknowledged", 200, {}],
    ["DeleteProject", "fetch-failed", "unknown", undefined, undefined],
    ["DeleteProject", "permission-rejected", "not-sent", undefined, undefined],
    ["DeleteProject", "rpc-error", "failed-possible", 500, {code:"internal"}],
    ["ImportInstances", "rpc-rejected-before-effects", "rejected", 403, {code:"permission_denied"}],
    ["ImportInstances", "import-partial", "partial", 200, {}],
    ["ImportInstances", "import-none-created", "none-created", 200, {}],
    ["Query", "query-result-error", "possible", 200, {results:[{error:"denied"}]}],
  ] as const)("describes %s %s without implying rollback or completion", (method, reason, label, status, response) => {
    const service = method === "Query" ? "SQL" : method === "DeleteProject" ? "Project" : "Instance";
    const {container, unmount} = renderCard(`bytebase.v1.${service}Service.${method}`, JSON.stringify({status, response,
      agentExecution:agentApiExecutionEvidence(reason, {httpStatus:status, connectCode:status === 500 ? 13 : status === 403 ? 7 : undefined})}));
    expect(container.textContent).toContain(`agent.api-recovery.${label}`);
    expect(container.textContent).not.toContain("agent.tool-failed");
    unmount();
  });

  test.each(["just-in-time", "masking-exemption"])(
    "shows the sole %s method explanation without expanding or adding an action",
    (method) => {
      const explanation =
        method === "just-in-time"
          ? unmaskExplanation
          : {
              label: "Masking exemption",
              description: "Unmask selected data across different queries.",
              alternativeReason: "Access Grants are disabled in this project.",
            };
      const { container, unmount } = renderUnmaskMethod({
        method,
        needsScope: false,
        methodExplanation: explanation,
      });
      try {
        const summary = container.querySelector(
          "[data-agent-unmask-method-explanation]"
        );
        expect(summary).not.toBeNull();
        expect(summary).toHaveTextContent(explanation.label);
        expect(summary).toHaveTextContent(explanation.description);
        expect(summary).toHaveTextContent(explanation.alternativeReason);
        expect(container.querySelectorAll("button")).toHaveLength(1);
        expect(container.querySelector("button")).toHaveAttribute(
          "aria-expanded",
          "false"
        );
        expect(container.querySelector("pre")).toBeNull();
      } finally {
        unmount();
      }
    }
  );

  test.each([
    { method: "just-in-time", needsScope: false },
    { method: "just-in-time", methodExplanation: unmaskExplanation },
    { method: null, needsScope: false, methodExplanation: unmaskExplanation },
    { method: "other", needsScope: false, methodExplanation: unmaskExplanation },
    { method: "just-in-time", needsScope: true, methodExplanation: unmaskExplanation },
    { method: "just-in-time", needsScope: false, methodExplanation: null },
    { method: "just-in-time", needsScope: false, methodExplanation: [] },
    { method: "just-in-time", needsScope: false, methodExplanation: { ...unmaskExplanation, label: " " } },
    { method: "just-in-time", needsScope: false, methodExplanation: { ...unmaskExplanation, description: " " } },
    { method: "just-in-time", needsScope: false, methodExplanation: { ...unmaskExplanation, alternativeReason: 1 } },
    { method: "just-in-time", needsScope: false, methodExplanation: { ...unmaskExplanation, alternativeReason: " " } },
    { method: "just-in-time", needsScope: false, methodExplanation: unmaskExplanation, error: "Unavailable" },
    { method: "just-in-time", needsScope: false, methodExplanation: unmaskExplanation, kind: "error", message: "Unavailable" },
  ])("omits an incomplete or unsuccessful unmask explanation: %j", (result) => {
    const { container, unmount } = renderUnmaskMethod(result);
    try {
      expect(
        container.querySelector("[data-agent-unmask-method-explanation]")
      ).toBeNull();
    } finally {
      unmount();
    }
  });

  test("does not show unmask explanations supplied by another tool", () => {
    const { container, unmount } = renderUnmaskMethod(
      { method: "just-in-time", needsScope: false, methodExplanation: unmaskExplanation },
      "get_skill"
    );
    try {
      expect(
        container.querySelector("[data-agent-unmask-method-explanation]")
      ).toBeNull();
    } finally {
      unmount();
    }
  });

  test.each(["sampled", "omitted"])(
    "labels %s row previews without an empty-success message",
    (level) => {
      const result = JSON.stringify({
        status: 200,
        response: { results: [{ columnNames: ["payload"], rows: [] }] },
        agentQueryPreview: {
          version: 1,
          level,
          results: [{ receivedRows: 50, retainedRows: 0 }],
        },
      });
      const { container, unmount } = renderCard("SQLService/Query", result);

      expect(container.textContent).toContain(
        level === "sampled"
          ? 'agent.query-result.sampled-rows {"retained":0,"received":50}'
          : 'agent.query-result.omitted-rows {"received":50}'
      );
      expect(container.textContent).not.toContain("common.no-data");
      act(() => (container.querySelector("button") as HTMLElement).click());
      expect(container.textContent).toContain(
        `agent.query-result.preview-${level === "omitted" ? "expired" : "partial"}`
      );
      expect(container.querySelector("pre:last-of-type")).toHaveTextContent(
        '"receivedRows": 50'
      );
      act(() =>
        (container.querySelectorAll('[role="radio"]')[1] as HTMLElement).click()
      );
      expect(container.textContent).not.toContain("common.no-data");
      unmount();
    }
  );

  test("distinguishes retained and displayed row counts for a partial sample", () => {
    const result = JSON.stringify({
      status: 200,
      response: {
        results: [
          {
            columnNames: ["id"],
            rows: Array.from({ length: 101 }, (_, value) => ({
              values: [{ int32Value: value }],
            })),
          },
        ],
      },
      agentQueryPreview: {
        version: 1,
        level: "sampled",
        results: [{ receivedRows: 200, retainedRows: 101 }],
      },
    });
    const { container, unmount } = renderCard("SQLService/Query", result);
    expect(container.textContent).toContain(
      'agent.query-result.sampled-rows {"retained":101,"received":200}'
    );
    expect(container.textContent).toContain("agent.query-result.showing-rows");
    unmount();
  });

  test("labels expired rows beyond the displayed result sets in raw details", () => {
    const result = JSON.stringify({
      status: 200,
      response: {
        results: Array.from({ length: 4 }, () => ({
          columnNames: ["value"],
          rows: [],
        })),
      },
      agentQueryPreview: {
        version: 1,
        level: "omitted",
        results: [
          { receivedRows: 0, retainedRows: 0 },
          { receivedRows: 0, retainedRows: 0 },
          { receivedRows: 0, retainedRows: 0 },
          { receivedRows: 50, retainedRows: 0 },
        ],
      },
    });
    const { container, unmount } = renderCard("SQLService/Query", result);
    act(() => (container.querySelector("button") as HTMLElement).click());
    expect(container.textContent).toContain("agent.query-result.preview-expired");
    unmount();
  });

  test("marks a rejected skill load as failed rather than showing a success check", () => {
    const container = document.createElement("div");
    const root = createRoot(container);
    const args = { name: "query", section: "overview" as const };
    const result = resolveSkill(args);
    expect(result.kind).toBe("error");

    act(() =>
      root.render(
        <ToolCallCard
          toolCall={{
            id: "skill",
            name: "get_skill",
            arguments: JSON.stringify(args),
          }}
          result={JSON.stringify(result)}
        />
      )
    );

    expect(container.querySelector("button .text-error")).toHaveTextContent(
      "agent.tool-failed"
    );
    expect(container.querySelector("button .text-success")).toBeNull();
    act(() => (container.querySelector("button") as HTMLElement).click());
    expect(
      JSON.parse(container.querySelectorAll("pre")[1].textContent ?? "null")
    ).toEqual(result);
    act(() => root.unmount());
  });

  test("keeps a loaded masking skill successful", () => {
    const container = document.createElement("div");
    const root = createRoot(container);
    act(() =>
      root.render(
        <ToolCallCard
          toolCall={{
            id: "skill",
            name: "get_skill",
            arguments: '{"name":"data-masking","section":"rule"}',
          }}
          result={JSON.stringify({
            kind: "loaded",
            name: "data-masking",
            section: "rule",
          })}
        />
      )
    );

    expect(container.querySelector("button .text-success")).not.toBeNull();
    expect(container.querySelector("button .text-error")).toBeNull();
    act(() => root.unmount());
  });

  test("shows a structured runtime-choice error message without a success status", () => {
    const container = document.createElement("div");
    const root = createRoot(container);
    act(() =>
      root.render(
        <ToolCallCard
          toolCall={{
            id: "scope",
            name: "ask_masking_rule_scope",
            arguments: "{}",
          }}
          result={JSON.stringify({
            kind: "error",
            message: "Scope access is unverified.",
          })}
        />
      )
    );

    expect(container.querySelector("button .text-error")).toHaveTextContent(
      "agent.tool-failed"
    );
    expect(container.querySelector('[role="alert"]')).toHaveTextContent(
      "Scope access is unverified."
    );
    act(() => root.unmount());
  });

  test.each([
    ["ask_masking_rule_scope", "agent.masking.rule-scope.question"],
    ["ask_masking_semantic_type", "agent.masking.semantic-type-choice.question"],
  ])("renders %s as its own runtime choice question", (name, prompt) => {
    const container = document.createElement("div");
    const root = createRoot(container);
    act(() => root.render(<ToolCallCard toolCall={{id: "runtime", name, arguments: "{}"}} />));
    expect(container.textContent).toContain("agent.tool-ask-user");
    act(() => (container.querySelector("button") as HTMLElement).click());
    expect(container.querySelector("pre")).toHaveTextContent(prompt);
    expect(container.textContent).toContain("agent.tool-ask-user-choose");
    act(() => root.unmount());
  });

  test.each([
    { result: undefined, status: "agent.tool-ask-user" },
    {
      result: JSON.stringify({
        kind: "choose",
        answer: "All databases in this project",
        value: "projects/orders",
      }),
      status: "agent.tool-response-submitted",
    },
    {
      result: JSON.stringify({ kind: "cancelled", reason: "user" }),
      status: "agent.tool-request-canceled",
    },
    {
      result: "Error: Select an exact project first.",
      status: "agent.tool-failed",
    },
  ])(
    "renders the dedicated scope question with $status",
    ({ result, status }) => {
      const container = document.createElement("div");
      const root = createRoot(container);
      act(() =>
        root.render(
          <ToolCallCard
            toolCall={{
              id: "scope",
              name: "ask_masking_exemption_scope",
              arguments: "{}",
            }}
            result={result}
          />
        )
      );

      expect(container.textContent).toContain(status);
      act(() => (container.querySelector("button") as HTMLElement).click());
      expect(container.textContent).toContain("agent.tool-ask-user-choose");
      expect(container.querySelector("pre")).toHaveTextContent(
        "agent.masking.exemption-scope.question"
      );
      expect(container.textContent).not.toContain("agent.tool-ask-user-input");
      act(() => root.unmount());
    }
  );

  test.each([
    {
      name: "a rejected ask as failed",
      result:
        "Error: Resource choices could not be verified with current access. Ask a free-form question instead; do not describe the list as empty.",
      status: "agent.tool-failed",
    },
    {
      name: "a skipped ask as skipped",
      result: JSON.stringify({
        skipped: true,
        blockedByToolCallId: "ask-previous",
        blockedByKind: "ask_user",
        reason: "Skipped because this assistant turn already emitted ask_user",
      }),
      status: "common.skipped",
    },
    {
      name: "an unrecognized ask result as completed",
      result: JSON.stringify({ status: "complete" }),
      status: "agent.tool-completed",
    },
    {
      name: "a malformed answer as completed",
      result: JSON.stringify({ kind: "input" }),
      status: "agent.tool-completed",
    },
    {
      name: "an unanswered ask as asking the user",
      result: undefined,
      status: "agent.tool-ask-user",
    },
    {
      name: "an input answer as submitted",
      result: JSON.stringify({ kind: "input", answer: "Production" }),
      status: "agent.tool-response-submitted",
    },
    {
      name: "a choice answer as submitted",
      result: JSON.stringify({
        kind: "choose",
        answer: "Production",
        value: "prod",
      }),
      status: "agent.tool-response-submitted",
    },
    {
      name: "a declined confirmation as submitted",
      result: JSON.stringify({
        kind: "confirm",
        answer: "Cancel",
        confirmed: false,
      }),
      status: "agent.tool-response-submitted",
    },
  ])("shows $name", ({ result, status }) => {
    const container = document.createElement("div");
    const root = createRoot(container);
    act(() => {
      root.render(
        <ToolCallCard
          toolCall={{
            id: "ask-1",
            name: "ask_user",
            arguments: JSON.stringify({ kind: "input", prompt: "Which project?" }),
          }}
          result={result}
        />
      );
    });

    expect(container.textContent).toContain(status);
    if (status !== "agent.tool-response-submitted") {
      expect(container.textContent).not.toContain("agent.tool-response-submitted");
    }
    act(() => root.unmount());
  });

  test("shows a canceled ask without claiming the user submitted an answer", () => {
    const container = document.createElement("div");
    const root = createRoot(container);
    act(() => {
      root.render(
        <ToolCallCard
          toolCall={{
            id: "ask-1",
            name: "ask_user",
            arguments: JSON.stringify({ kind: "input", prompt: "Which project?" }),
          }}
          result={JSON.stringify({ kind: "cancelled", reason: "user" })}
        />
      );
    });

    expect(container.textContent).toContain("agent.tool-request-canceled");
    expect(container.textContent).not.toContain("agent.tool-response-submitted");
    act(() => root.unmount());
  });

  test.each([
    "Error: The database choices could not be verified.",
    JSON.stringify({ error: "The database choices could not be verified." }),
  ])("shows an ask failure reason without requiring expansion: %s", (result) => {
    const container = document.createElement("div");
    const root = createRoot(container);
    const toolCall = {
      id: "ask-1",
      name: "ask_user",
      arguments: JSON.stringify({
        kind: "choose",
        prompt: "Which database?",
        options: [{ label: "Example database", value: "example" }],
      }),
    };
    act(() => root.render(<ToolCallCard toolCall={toolCall} />));
    expect(container.querySelector('[role="alert"]')).toBeNull();

    act(() => root.render(<ToolCallCard toolCall={toolCall} result={result} />));

    const alert = container.querySelector('[role="alert"]');
    expect(alert).toHaveTextContent("The database choices could not be verified.");
    expect(alert).toHaveClass("whitespace-pre-wrap", "text-xs");
    expect(alert?.className).not.toMatch(/\b(?:max-h-|overflow-y-)/);
    expect(container.textContent).toContain("agent.tool-failed");
    expect(container.textContent).not.toContain("agent.tool-response-submitted");

    act(() => (container.querySelector("button") as HTMLElement).click());

    expect(container.querySelectorAll('[role="alert"]')).toHaveLength(1);
    expect(container.textContent).toContain("Which database?");
    expect(container.textContent).toContain("Example database");
    act(() => root.unmount());
  });

  const queryResult = JSON.stringify({
    status: 200,
    response: {
      results: [
        {
          columnNames: ["id", "name"],
          rows: [
            { values: [{ int32Value: 7 }, { stringValue: "Ada" }] },
            { values: [{ int32Value: 8 }, { stringValue: "Grace" }] },
          ],
          rowsCount: "2",
        },
      ],
    },
  });

  test("shows SQL query rows without expanding raw tool details", () => {
    const { container, unmount } = renderCard("SQLService/Query", queryResult);

    const grid = container.querySelector("[data-query-result-table-grid]");
    expect(grid).not.toBeNull();
    expect(grid?.querySelectorAll('[role="columnheader"]')).toHaveLength(3);
    const values = grid?.querySelector('[role="rowgroup"]');
    expect(values).toHaveClass("font-mono", "text-compact");
    expect(values?.querySelector('[data-col-index="1"]')).not.toHaveClass("text-sm");
    expect(grid?.textContent).toContain("Ada");
    expect(grid?.textContent).toContain("Grace");
    expect(container.querySelector("pre")).toBeNull();

    unmount();
  });

  test("keeps query activity details without duplicating an answer-owned preview", () => {
    const { container, unmount } = renderCard(
      "SQLService/Query",
      queryResult,
      "call_api",
      true
    );
    try {
      expect(container.querySelector("[data-agent-query-result]")).toBeNull();
      expect(container.querySelector("button")).toHaveAttribute(
        "aria-expanded",
        "false"
      );
      expect(container.querySelector("button .text-success")).not.toBeNull();
      act(() => (container.querySelector("button") as HTMLElement).click());
      expect(container.querySelectorAll("pre")[1]).toHaveTextContent("Ada");
      expect(container.querySelectorAll("pre")[1]).toHaveTextContent("Grace");
      expect(container.querySelector("[data-agent-query-result]")).toBeNull();
    } finally {
      unmount();
    }
  });

  test("switches a SQL query result between table and vertical views", () => {
    const { container, unmount } = renderCard("SQLService/Query", queryResult);

    const viewChoices = container.querySelectorAll('[role="radio"]');
    expect(viewChoices).toHaveLength(2);
    expect(container.querySelector("[data-query-result-table-grid]")).not.toBeNull();

    act(() => {
      (viewChoices[1] as HTMLElement).click();
    });

    expect(container.querySelector("[data-query-result-table-grid]")).toBeNull();
    expect(container.querySelectorAll("[data-agent-query-result] dl")).toHaveLength(2);
    expect(container.querySelector("[data-agent-query-result] dd")).toHaveClass("text-compact");
    expect(container.querySelector("[data-agent-query-result] dl")?.textContent).toContain(
      "Ada"
    );

    act(() => {
      (viewChoices[0] as HTMLElement).click();
    });
    expect(container.querySelector("[data-query-result-table-grid]")).not.toBeNull();

    unmount();
  });

  test("presents SQL query rows in the indexed, horizontally scrollable result grid", () => {
    const { container, unmount } = renderCard("SQLService/Query", queryResult);

    const firstRow = container.querySelector(
      '[data-agent-query-result] [data-row-index="0"]'
    );
    expect(firstRow).not.toBeNull();
    expect(firstRow?.querySelector('[data-col-index="0"]')).toHaveTextContent(
      "1"
    );
    expect(firstRow?.querySelector('[data-col-index="1"]')).toHaveTextContent(
      "7"
    );
    expect(firstRow?.querySelector('[data-col-index="2"]')).toHaveTextContent(
      "Ada"
    );
    expect(firstRow?.closest(".overflow-auto")).toHaveClass("w-full");

    unmount();
  });

  test("presents vertical results in the shared numbered row frame", () => {
    const { container, unmount } = renderCard("SQLService/Query", queryResult);

    act(() => {
      (container.querySelectorAll('[role="radio"]')[1] as HTMLElement).click();
    });

    const rows = container.querySelectorAll(
      "[data-agent-query-result] [data-query-result-vertical-row]"
    );
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveTextContent("1. row");
    expect(rows[0]).toHaveTextContent("Ada");
    expect(rows[1]).toHaveTextContent("2. row");
    expect(rows[1]).toHaveTextContent("Grace");

    unmount();
  });

  test("does not show a query table for another API operation", () => {
    const { container, unmount } = renderCard(
      "DatabaseService/ListDatabases",
      queryResult
    );

    expect(container.querySelector("[data-agent-query-result]")).toBeNull();

    unmount();
  });

  test("marks denied and failed API results as failed instead of completed", () => {
    for (const result of [
      { error: "Permission request denied." },
      { status: 403, error: "Permission denied.", response: null },
    ]) {
      const { container, unmount } = renderCard(
        "ProjectService/UpdateProject",
        JSON.stringify(result)
      );

      const status = container.querySelector(".text-error");
      expect(status).toHaveTextContent("agent.tool-failed");
      expect(container.querySelector(".text-success")).toBeNull();

      unmount();
    }
  });

  test("keeps masked, null, zero, and false values as table data", () => {
    const { container, unmount } = renderCard(
      "bytebase.v1.SQLService.Query",
      JSON.stringify({
        status: 200,
        response: {
          results: [
            {
              columnNames: ["mask", "null", "number", "flag"],
              rows: [
                {
                  values: [
                    { stringValue: "**rn**" },
                    { nullValue: null },
                    { int32Value: 0 },
                    { boolValue: false },
                  ],
                },
              ],
            },
          ],
        },
      })
    );

    const cells = Array.from(
      container.querySelectorAll(
        '[data-agent-query-result] [data-row-index="0"] [data-col-index]:not([data-col-index="0"])'
      )
    ).map((cell) => cell.textContent);
    expect(cells).toEqual(["**rn**", "NULL", "0", "false"]);

    act(() => {
      (container.querySelectorAll('[role="radio"]')[1] as HTMLElement).click();
    });
    const verticalValues = Array.from(
      container.querySelectorAll("[data-agent-query-result] dd")
    ).map((cell) => cell.textContent);
    expect(verticalValues).toEqual(["**rn**", "NULL", "0", "false"]);

    unmount();
  });

  test("does not turn a missing row value into SQL NULL", () => {
    const { container, unmount } = renderCard(
      "SQLService/Query",
      JSON.stringify({
        status: 200,
        response: {
          results: [
            {
              columnNames: ["id", "name"],
              rows: [{ values: [{ int32Value: 7 }] }],
            },
          ],
        },
      })
    );

    expect(
      container.querySelector('[data-row-index="0"] [data-col-index="2"]')
        ?.textContent
    ).toBe("");
    act(() => {
      (container.querySelectorAll('[role="radio"]')[1] as HTMLElement).click();
    });
    expect(container.querySelectorAll("dd")[1]?.textContent).toBe("");

    unmount();
  });

  test("formats binary values using the SQL Editor column type", () => {
    const { container, unmount } = renderCard(
      "SQLService/Query",
      JSON.stringify({
        status: 200,
        response: {
          results: [{
            columnNames: ["flags"],
            columnTypeNames: ["BIT"],
            rows: [{ values: [{ bytesValue: "pQ==" }] }],
          }],
        },
      })
    );

    expect(
      container.querySelector('[data-row-index="0"] [data-col-index="1"]')
        ?.textContent
    ).toBe("10100101");
    act(() => {
      (container.querySelectorAll('[role="radio"]')[1] as HTMLElement).click();
    });
    expect(container.querySelector("dd")?.textContent).toBe("10100101");

    unmount();
  });

  test("shows empty and failed SQL result sets without raw JSON", () => {
    const { container, unmount } = renderCard(
      "SQLService/Query",
      JSON.stringify({
        status: 200,
        response: {
          results: [
            { columnNames: ["name"], rows: [] },
            { error: "query failed", columnNames: [], rows: [] },
          ],
        },
      })
    );

    expect(container.querySelectorAll("[data-agent-query-result]")).toHaveLength(
      1
    );
    expect(container.querySelector("[data-agent-query-result]")?.textContent).toContain(
      "common.no-data"
    );
    expect(container.querySelector('[role="alert"]')?.textContent).toBe(
      "query failed"
    );
    expect(container.querySelector("pre")).toBeNull();

    unmount();
  });

  test("does not offer view modes when a query only returned an error", () => {
    const error = "Column daily_order_totals_by_warehouse_id_for_current_reporting_period does not exist.";
    const { container, unmount } = renderCard(
      "SQLService/Query",
      JSON.stringify({
        status: 200,
        response: { results: [{ error }] },
      })
    );

    expect(container.querySelector('[role="radio"]')).toBeNull();
    const alert = container.querySelector('[data-agent-query-result] [role="alert"]');
    expect(alert?.textContent).toBe(error);
    expect(alert).toHaveClass("text-main", "text-xs", "leading-4");
    expect(alert?.querySelector(":scope > svg")).toHaveClass("text-error");
    expect(alert?.querySelector("svg")).toHaveClass("size-3.5");
    expect(alert?.lastElementChild).toHaveClass("min-w-0", "wrap-anywhere");
    expect(container.querySelector("button .text-error")).toHaveTextContent(
      "agent.tool-failed"
    );
    unmount();
  });

  test("marks a query failed when an error is beyond the displayed result sets", () => {
    const { container, unmount } = renderCard(
      "SQLService/Query",
      JSON.stringify({
        status: 200,
        response: {
          results: [
            { columnNames: ["value"], rows: [] },
            { columnNames: ["value"], rows: [] },
            { columnNames: ["value"], rows: [] },
            { error: "fourth statement failed" },
          ],
        },
      })
    );

    expect(container.querySelector("button .text-error")).toHaveTextContent(
      "agent.tool-failed"
    );
    unmount();
  });

  test("shows the effective failed done result rather than the model's success claim", () => {
    const container = document.createElement("div");
    const root = createRoot(container);
    act(() => {
      root.render(
        <ToolCallCard
          toolCall={{
            id: "done-1",
            name: "done",
            arguments: JSON.stringify({ text: "Query succeeded", success: true }),
          }}
          result={JSON.stringify({ text: "query failed", success: false })}
        />
      );
    });

    expect(container.querySelector(".text-error")).toHaveTextContent(
      "agent.tool-failed"
    );
    act(() => {
      (container.querySelector("button") as HTMLElement).click();
    });
    expect(container.querySelector("pre")).toHaveTextContent("query failed");
    expect(container.querySelector("pre")).not.toHaveTextContent(
      "Query succeeded"
    );
    act(() => root.unmount());
  });

  test("warns when a successful answer followed a failed API attempt", () => {
    const container = document.createElement("div");
    const root = createRoot(container);
    act(() => {
      root.render(
        <ToolCallCard
          toolCall={{
            id: "done-1",
            name: "done",
            arguments: JSON.stringify({ text: "Recovered", success: true }),
          }}
          result={JSON.stringify({
            text: "Recovered",
            success: true,
            failedApiCallCount: 1,
          })}
        />
      );
    });

    expect(container.querySelector("button .text-warning")).toHaveTextContent(
      "agent.tool-completed-with-warnings"
    );
    act(() => root.unmount());
  });

  test("warns when a failed done result has a verified recovery draft", () => {
    const container = document.createElement("div");
    const root = createRoot(container);
    const result = { text: "Query blocked; access draft prepared", success: false };
    act(() => {
      root.render(
        <ToolCallCard
          toolCall={{ id: "done-1", name: "done", arguments: "{}" }}
          result={JSON.stringify(result)}
          hasRecoveryDraft
        />
      );
    });

    expect(container.querySelector("button .text-warning")).toHaveTextContent(
      "agent.tool-completed-with-warnings"
    );
    expect(container.querySelector("button .text-error")).toBeNull();
    expect(container.querySelector("button .text-success")).toBeNull();
    act(() => (container.querySelector("button") as HTMLElement).click());
    expect(container.querySelector("pre")).toHaveTextContent(result.text);
    act(() => root.unmount());
  });

  test.each([
    ["missing", undefined],
    ["invalid JSON", "invalid JSON"],
    ["array", JSON.stringify([{ success: false, text: "Blocked" }])],
    ["missing success", JSON.stringify({ text: "Blocked" })],
    ["non-boolean success", JSON.stringify({ success: "false", text: "Blocked" })],
    ["missing text", JSON.stringify({ success: false })],
    ["empty text", JSON.stringify({ success: false, text: "   " })],
    ["skipped", JSON.stringify({ success: false, text: "Skipped", skipped: true })],
    ["error", JSON.stringify({ success: false, text: "Blocked", kind: "error" })],
  ])("does not label a %s done result as recovered", (_name, result) => {
    const container = document.createElement("div");
    const root = createRoot(container);
    act(() => {
      root.render(
        <ToolCallCard
          toolCall={{
            id: "done-1",
            name: "done",
            arguments: JSON.stringify({ success: false, text: "Draft prepared" }),
          }}
          result={result}
          hasRecoveryDraft
        />
      );
    });

    expect(container.querySelector("button .text-warning")).toBeNull();
    expect(container.querySelector("button .text-error")).toHaveTextContent(
      "agent.tool-failed"
    );
    act(() => root.unmount());
  });

  test("does not treat model recovery claims as runtime evidence", () => {
    const container = document.createElement("div");
    const root = createRoot(container);
    const recoveryClaim = {
      success: false,
      text: "Access draft prepared",
      hasRecoveryDraft: true,
      accessRequestDraft: { statement: "SELECT 1" },
    };
    act(() => {
      root.render(
        <ToolCallCard
          toolCall={{
            id: "done-1",
            name: "done",
            arguments: JSON.stringify(recoveryClaim),
          }}
          result={JSON.stringify(recoveryClaim)}
        />
      );
    });

    expect(container.querySelector("button .text-warning")).toBeNull();
    expect(container.querySelector("button .text-error")).toHaveTextContent(
      "agent.tool-failed"
    );
    act(() => root.unmount());
  });

  test("keeps failed API calls failed when a recovery draft exists", () => {
    const container = document.createElement("div");
    const root = createRoot(container);
    act(() => {
      root.render(
        <ToolCallCard
          toolCall={{
            id: "query-1",
            name: "call_api",
            arguments: JSON.stringify({ operationId: "SQLService/Query" }),
          }}
          result={JSON.stringify({ status: 403, error: "Permission denied" })}
          hasRecoveryDraft
        />
      );
    });

    expect(container.querySelector("button .text-warning")).toBeNull();
    expect(container.querySelector("button .text-error")).toHaveTextContent(
      "agent.tool-failed"
    );
    act(() => root.unmount());
  });

  test("keeps malformed SQL tool results behind the raw disclosure", () => {
    const { container, unmount } = renderCard(
      "SQLService/Query",
      "invalid JSON"
    );

    expect(container.querySelector("[data-agent-query-result]")).toBeNull();

    unmount();
  });

  // Each case takes one dimension past its cap and leaves the others small.
  // What survives truncation is what renders, and the virtualizer stub above
  // draws every row, so one fixture past all three caps at once renders 3 x 100
  // x 20 cells and costs over a second. parseAgentQueryResult's own test covers
  // the three caps together.
  const truncatedQueryResult = (results: unknown[]) =>
    JSON.stringify({ status: 200, response: { results } });

  const resultSet = (rows: number, columns: number) => {
    const columnNames = Array.from({ length: columns }, (_, i) => `column_${i}`);
    return {
      columnNames,
      rows: Array.from({ length: rows }, () => ({
        values: columnNames.map((column) => ({ stringValue: column })),
      })),
    };
  };

  test("labels a row preview truncated past the row cap", () => {
    const { container, unmount } = renderCard(
      "SQLService/Query",
      truncatedQueryResult([resultSet(101, 1)])
    );

    expect(container.textContent).toContain("agent.query-result.showing-rows");
    expect(container.textContent).not.toContain(
      "agent.query-result.showing-columns"
    );

    unmount();
  });

  test("labels a column preview truncated past the column cap", () => {
    const { container, unmount } = renderCard(
      "SQLService/Query",
      truncatedQueryResult([resultSet(1, 21)])
    );

    expect(container.textContent).toContain(
      "agent.query-result.showing-columns"
    );
    expect(container.textContent).not.toContain(
      "agent.query-result.showing-rows"
    );

    unmount();
  });

  test("draws only the result sets it keeps and labels the rest away", () => {
    const { container, unmount } = renderCard(
      "SQLService/Query",
      truncatedQueryResult(Array.from({ length: 4 }, () => resultSet(1, 1)))
    );

    expect(container.querySelectorAll("[data-query-result-table-grid]")).toHaveLength(
      3
    );
    expect(container.textContent).toContain("agent.query-result.showing-results");

    unmount();
  });
});
