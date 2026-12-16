import { renderHook, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import {
  storageKeyRecentProjects,
  workspaceCacheScope,
} from "@/utils/storage-keys";

const mocks = vi.hoisted(() => ({
  batchFetchProjects: vi.fn(),
  getProjectByName: vi.fn(),
  loadCurrentUser: vi.fn(),
  loadServerInfo: vi.fn(),
  loadSubscription: vi.fn(),
  isExpired: vi.fn(() => false),
  projectsByName: {} as Record<string, Project>,
  searchProjects: vi.fn(),
}));

vi.mock("@/stores/app", () => ({
  getProjectResourceId: (name: string) => name.split("/").pop() ?? "",
  isConnectAlreadyExists: () => false,
  isDefaultProjectName: (name: string) => name === "projects/default",
  useAppStore: (selector: (state: unknown) => unknown) =>
    selector({
      appFeatures: {},
      batchFetchProjects: mocks.batchFetchProjects,
      currentUser: {
        email: "dev@example.com",
        workspace: "workspaces/default",
      },
      getProjectByName: mocks.getProjectByName,
      loadCurrentUser: mocks.loadCurrentUser,
      loadServerInfo: mocks.loadServerInfo,
      loadSubscription: mocks.loadSubscription,
      isExpired: mocks.isExpired,
      hasFeature: () => !mocks.isExpired(),
      projectsByName: mocks.projectsByName,
      searchProjects: mocks.searchProjects,
      serverInfo: { saas: false },
    }),
}));

import { usePlanFeature, useProjectList } from "./useAppState";

const recentProjectsKey = storageKeyRecentProjects(
  workspaceCacheScope(false, "workspaces/default"),
  "dev@example.com"
);

test("a mounted plan gate reloads on expiry, not on each render of the expired policy", () => {
  const gate = renderHook(() => usePlanFeature(PlanFeature.FEATURE_TWO_FA));
  expect(gate.result.current).toBe(true);
  expect(mocks.loadSubscription).toHaveBeenCalledOnce();
  mocks.isExpired.mockReturnValue(true);
  gate.rerender();
  expect(gate.result.current).toBe(false);
  expect(mocks.loadSubscription).toHaveBeenCalledTimes(2);
  gate.rerender();
  expect(mocks.loadSubscription).toHaveBeenCalledTimes(2);
});

