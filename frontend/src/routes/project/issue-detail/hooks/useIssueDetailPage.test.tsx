import { create } from "@bufbuild/protobuf";
import { TimestampSchema } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { router } from "@/app/router";
import {
  clearPagedDataCache,
  readPagedDataCache,
  writePagedDataCache,
} from "@/hooks/pagedDataCache";
import {
  projectIssuesPagedDataCacheScope,
  projectPlansPagedDataCacheScope,
} from "@/lib/projectPagedDataCache";
import { IssueStatus, State } from "@/types/proto-es/v1/common_pb";
import { Issue_Type, IssueSchema } from "@/types/proto-es/v1/issue_service_pb";
import { PlanSchema } from "@/types/proto-es/v1/plan_service_pb";
import { ProjectSchema } from "@/types/proto-es/v1/project_service_pb";
import {
  RolloutSchema,
  Task_Status,
} from "@/types/proto-es/v1/rollout_service_pb";

const mocks = vi.hoisted(() => ({
  getIssue: vi.fn(),
  getPlan: vi.fn(),
  getPlanCheckRun: vi.fn(),
  getRollout: vi.fn(),
  listTaskRuns: vi.fn(),
  setDocumentTitle: vi.fn(),
  useUnsavedChangesGuard: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/api", () => ({
  issueServiceClientConnect: {
    getIssue: mocks.getIssue,
  },
  planServiceClientConnect: {
    getPlan: mocks.getPlan,
    getPlanCheckRun: mocks.getPlanCheckRun,
  },
  rolloutServiceClientConnect: {
    getRollout: mocks.getRollout,
    listTaskRuns: mocks.listTaskRuns,
  },
}));

vi.mock("@/hooks/useProjectByName", () => ({
  useProjectByName: () =>
    create(ProjectSchema, {
      name: "projects/foo",
      title: "Foo",
      state: State.ACTIVE,
    }),
}));

vi.mock("@/hooks/useUnsavedChangesGuard", () => ({
  useUnsavedChangesGuard: mocks.useUnsavedChangesGuard,
}));

vi.mock("@/app/router", () => ({
  router: {
    beforeEach: vi.fn(() => vi.fn()),
    currentRoute: { value: {} },
    push: vi.fn(),
    replace: vi.fn(),
  },
}));

vi.mock("@/stores/app", () => ({
  useAppStore: (
    selector: (state: { projectsByName: Map<string, never> }) => unknown
  ) => selector({ projectsByName: new Map<string, never>() }),
}));

vi.mock("@/utils", () => ({
  getRolloutFromPlan: (planName: string) => `${planName}/rollout`,
  minmax: (value: number, min: number, max: number) =>
    Math.max(min, Math.min(max, value)),
  setDocumentTitle: mocks.setDocumentTitle,
}));

import { useIssueDetailPage } from "./useIssueDetailPage";

const issue = create(IssueSchema, {
  name: "projects/foo/issues/1",
  title: "Issue",
  plan: "projects/foo/plans/1",
  status: IssueStatus.OPEN,
  updateTime: { seconds: 1n, nanos: 0 },
});

const plan = create(PlanSchema, {
  name: issue.plan,
  title: "Plan",
  state: State.ACTIVE,
  hasRollout: true,
});

const rolloutWithStatus = (status: Task_Status) =>
  create(RolloutSchema, {
    name: `${plan.name}/rollout`,
    stages: [
      {
        name: `${plan.name}/rollout/stages/prod`,
        tasks: [
          {
            name: `${plan.name}/rollout/stages/prod/tasks/1`,
            status,
          },
        ],
      },
    ],
  });

describe("useIssueDetailPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    clearPagedDataCache();
    mocks.getIssue.mockResolvedValue(issue);
    mocks.getPlan.mockResolvedValue(plan);
    mocks.getPlanCheckRun.mockRejectedValue(new Error("no plan check run"));
    mocks.getRollout.mockResolvedValue(
      rolloutWithStatus(Task_Status.NOT_STARTED)
    );
    mocks.listTaskRuns.mockResolvedValue({ taskRuns: [] });
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  test("a failed issue read offers a retry instead of leaving the loader active", async () => {
    mocks.getIssue.mockRejectedValueOnce(new Error("offline"));
    const { result } = renderHook(() =>
      useIssueDetailPage({ issueId: "1", pageHost: null, projectId: "foo" })
    );
    await waitFor(() => expect(result.current.retryInitialLoad).toBeDefined());
    expect(result.current.ready).toBe(false);
    expect(mocks.getIssue).toHaveBeenCalledTimes(1);
    act(() => result.current.retryInitialLoad?.());
    await waitFor(() => expect(result.current.ready).toBe(true));
    expect(result.current.retryInitialLoad).toBeUndefined();
    expect(result.current.issue?.name).toBe(issue.name);
    expect(mocks.getIssue).toHaveBeenCalledTimes(2);
  });

  test.each([true, false])("retry routes a change issue to its plan (draft: %s)", async (draft) => {
    mocks.getIssue.mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce(
      create(IssueSchema, { ...issue, type: Issue_Type.DATABASE_CHANGE, draft })
    );
    const { result } = renderHook(() =>
      useIssueDetailPage({ issueId: "1", pageHost: null, projectId: "foo" })
    );
    await waitFor(() => expect(result.current.retryInitialLoad).toBeDefined());
    act(() => result.current.retryInitialLoad?.());
    await waitFor(() => expect(router.replace).toHaveBeenCalledWith("/projects/foo/plans/1"));
    expect(result.current.ready).toBe(false);
    expect(mocks.getPlan).toHaveBeenCalledTimes(draft ? 0 : 1);
    expect(mocks.getPlanCheckRun).not.toHaveBeenCalled();
  });

  test("a late not-found response cannot redirect away from a different issue", async () => {
    let rejectFirst!: (error: Error) => void;
    mocks.getIssue.mockReturnValueOnce(new Promise((_, reject) => {
      rejectFirst = reject;
    }));
    const { result, rerender } = renderHook(
      (issueId) => useIssueDetailPage({ issueId, pageHost: null, projectId: "foo" }),
      { initialProps: "2" }
    );
    rerender("1");
    await waitFor(() => expect(result.current.ready).toBe(true));
    await act(async () => {
      rejectFirst(new ConnectError("missing", Code.NotFound));
    });
    expect(router.push).not.toHaveBeenCalled();
    expect(result.current.retryInitialLoad).toBeUndefined();
    expect(result.current.issue?.name).toBe(issue.name);
  });

  test("a stale in-flight refresh cannot overwrite a newer task status", async () => {
    const { result } = renderHook(() =>
      useIssueDetailPage({ issueId: "1", pageHost: null, projectId: "foo" })
    );
    await waitFor(() => expect(result.current.ready).toBe(true));

    let resolveStaleIssue: (value: typeof issue) => void = () => undefined;
    let resolveFreshIssue: (value: typeof issue) => void = () => undefined;
    mocks.getIssue
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveStaleIssue = resolve;
          })
      )
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveFreshIssue = resolve;
          })
      );
    mocks.getRollout
      .mockResolvedValueOnce(rolloutWithStatus(Task_Status.SKIPPED))
      .mockResolvedValueOnce(rolloutWithStatus(Task_Status.NOT_STARTED));

    let stalePending: Promise<void> = Promise.resolve();
    let freshPending: Promise<void> = Promise.resolve();
    act(() => {
      stalePending = result.current.refreshState();
      freshPending = result.current.refreshState();
    });

    await act(async () => {
      resolveFreshIssue(issue);
      await freshPending;
    });
    expect(result.current.rollout?.stages[0].tasks[0].status).toBe(
      Task_Status.SKIPPED
    );

    await act(async () => {
      resolveStaleIssue(issue);
      await stalePending;
    });
    expect(result.current.rollout?.stages[0].tasks[0].status).toBe(
      Task_Status.SKIPPED
    );
  });

  test("uses the shared unsaved changes guard while editing", async () => {
    const { result } = renderHook(() =>
      useIssueDetailPage({ issueId: "1", pageHost: null, projectId: "foo" })
    );
    await waitFor(() => expect(result.current.ready).toBe(true));

    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);
    act(() => result.current.setEditing("issue", true));
    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(true);
  });

  test("invalidates Issue and Plan lists when the linked Issue changes", async () => {
    const { result } = renderHook(() =>
      useIssueDetailPage({ issueId: "1", pageHost: null, projectId: "foo" })
    );
    await waitFor(() => expect(result.current.ready).toBe(true));
    writePagedDataCache(
      "plans",
      { dataList: ["plan"], hasMore: false, nextPageToken: "" },
      projectPlansPagedDataCacheScope("foo")
    );
    writePagedDataCache(
      "issues",
      { dataList: ["issue"], hasMore: false, nextPageToken: "" },
      projectIssuesPagedDataCacheScope("foo")
    );

    act(() => {
      result.current.patchState({
        issue: create(IssueSchema, {
          ...result.current.issue!,
          status: IssueStatus.CANCELED,
          updateTime: create(TimestampSchema, { seconds: 2n, nanos: 0 }),
        }),
      });
    });

    expect(readPagedDataCache("plans")).toBeUndefined();
    expect(readPagedDataCache("issues")).toBeUndefined();
  });
});
