import { renderHook } from "@testing-library/react";
import { describe, expect, test } from "vitest";
import {
  PROJECT_V1_ROUTE_PLAN_DETAIL,
  PROJECT_V1_ROUTE_PLAN_DETAIL_SPECS,
  PROJECT_V1_ROUTE_PLAN_DETAIL_SPEC_DETAIL,
  PROJECT_V1_ROUTE_PLAN_ROLLOUT,
  PROJECT_V1_ROUTE_PLAN_ROLLOUT_STAGE,
  PROJECT_V1_ROUTE_PLAN_ROLLOUT_TASK,
} from "@/app/router/handles";
import { useRouteSelection } from "./useRouteSelection";

type RouteSelectionParams = Parameters<typeof useRouteSelection>[0];

const renderSelection = (initialProps: RouteSelectionParams) =>
  renderHook(
    (params: RouteSelectionParams) => {
      const route = useRouteSelection(params);
      return { route };
    },
    { initialProps }
  );

describe("useRouteSelection", () => {
  test.each([
    {
      expected: {
        phase: "changes",
        selectionKey: "spec:",
        specId: undefined,
        stageId: undefined,
        taskId: undefined,
      },
      name: "spec collection",
      params: {
        routeName: PROJECT_V1_ROUTE_PLAN_DETAIL_SPECS,
        routeQuery: {},
      },
    },
    {
      expected: {
        phase: "changes",
        selectionKey: "spec:spec-2",
        specId: "spec-2",
        stageId: undefined,
        taskId: undefined,
      },
      name: "specific spec",
      params: {
        routeName: PROJECT_V1_ROUTE_PLAN_DETAIL_SPEC_DETAIL,
        routeQuery: {},
        specId: "spec-2",
      },
    },
    {
      expected: {
        phase: "deploy",
        selectionKey: "rollout",
        specId: undefined,
        stageId: undefined,
        taskId: undefined,
      },
      name: "rollout",
      params: {
        routeName: PROJECT_V1_ROUTE_PLAN_ROLLOUT,
        routeQuery: {},
      },
    },
    {
      expected: {
        phase: "deploy",
        selectionKey: "stage:prod",
        specId: undefined,
        stageId: "prod",
        taskId: undefined,
      },
      name: "specific stage",
      params: {
        routeName: PROJECT_V1_ROUTE_PLAN_ROLLOUT_STAGE,
        routeQuery: {},
        stageId: "prod",
      },
    },
    {
      expected: {
        phase: "deploy",
        selectionKey: "task:42",
        specId: undefined,
        stageId: "prod",
        taskId: "42",
      },
      name: "specific task",
      params: {
        routeName: PROJECT_V1_ROUTE_PLAN_ROLLOUT_TASK,
        routeQuery: {},
        stageId: "prod",
        taskId: "42",
      },
    },
  ] as const)(
    "derives the owning phase and identity for $name",
    ({ expected, params }) => {
      const { result } = renderSelection(params);

      expect(result.current.route).toEqual(expected);
    }
  );

  test.each(["changes", "review", "deploy"] as const)(
    "accepts the legacy %s phase only on the plan root",
    (phase) => {
      const { result } = renderSelection({
        routeName: PROJECT_V1_ROUTE_PLAN_DETAIL,
        routeQuery: { phase },
      });

      expect(result.current.route).toEqual({
        phase,
        selectionKey: `plan:${phase}`,
        specId: undefined,
        stageId: undefined,
        taskId: undefined,
      });
    }
  );

  test("ignores contradictory legacy selectors on a resource path", () => {
    const { result } = renderSelection({
      routeName: PROJECT_V1_ROUTE_PLAN_DETAIL_SPEC_DETAIL,
      routeQuery: {
        phase: "deploy",
        specId: "query-spec",
        stageId: "prod",
        taskId: "42",
      },
      specId: "path-spec",
      stageId: "ignored-stage",
      taskId: "ignored-task",
    });

    expect(result.current.route).toEqual({
      phase: "changes",
      selectionKey: "spec:path-spec",
      specId: "path-spec",
      stageId: undefined,
      taskId: undefined,
    });
  });

  test.each([
    {
      expected: {
        phase: "changes",
        selectionKey: "spec:spec-1",
        specId: "spec-1",
        stageId: undefined,
        taskId: undefined,
      },
      name: "spec wins over rollout selectors",
      routeQuery: {
        phase: "review",
        specId: "spec-1",
        stageId: "prod",
        taskId: "42",
      },
    },
    {
      expected: {
        phase: "deploy",
        selectionKey: "task:42",
        specId: undefined,
        stageId: "prod",
        taskId: "42",
      },
      name: "task wins over stage and phase",
      routeQuery: {
        phase: "review",
        stageId: "prod",
        taskId: "42",
      },
    },
    {
      expected: {
        phase: "deploy",
        selectionKey: "task:42",
        specId: undefined,
        stageId: undefined,
        taskId: "42",
      },
      name: "task remains identifiable without a legacy stage",
      routeQuery: { phase: "review", taskId: "42" },
    },
    {
      expected: {
        phase: "deploy",
        selectionKey: "stage:prod",
        specId: undefined,
        stageId: "prod",
        taskId: undefined,
      },
      name: "stage wins over phase",
      routeQuery: { phase: "review", stageId: "prod" },
    },
  ] as const)(
    "applies legacy selector precedence when $name",
    ({ expected, routeQuery }) => {
      const { result } = renderSelection({
        routeName: PROJECT_V1_ROUTE_PLAN_DETAIL,
        routeQuery,
      });

      expect(result.current.route).toEqual(expected);
    }
  );

  test("uses the task identity while canonicalizing its owning stage", () => {
    const { result, rerender } = renderSelection({
      routeName: PROJECT_V1_ROUTE_PLAN_ROLLOUT_TASK,
      routeQuery: {},
      stageId: "stale",
      taskId: "42",
    });

    expect(result.current.route.selectionKey).toBe("task:42");

    rerender({
      routeName: PROJECT_V1_ROUTE_PLAN_ROLLOUT_TASK,
      routeQuery: {},
      stageId: "prod",
      taskId: "42",
    });

    expect(result.current.route.selectionKey).toBe("task:42");
  });

  test("clears resource selection when returning to the plain plan root", () => {
    const { result, rerender } = renderSelection({
      routeName: PROJECT_V1_ROUTE_PLAN_ROLLOUT_TASK,
      routeQuery: {},
      stageId: "prod",
      taskId: "42",
    });

    rerender({
      routeName: PROJECT_V1_ROUTE_PLAN_DETAIL,
      routeQuery: { activity: "comment-7" },
    });

    expect(result.current.route).toEqual({
      phase: undefined,
      selectionKey: "plan:",
      specId: undefined,
      stageId: undefined,
      taskId: undefined,
    });
  });
});
