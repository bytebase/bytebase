import { act, fireEvent, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { ProjectDatabaseGroupDetailPage } from "./ProjectDatabaseGroupDetailPage";

const mocks = vi.hoisted(() => ({
  permission: true,
  confirmation: undefined as { open: boolean; onConfirm: () => Promise<unknown> } | undefined,
  remove: vi.fn(),
  fetch: vi.fn(),
  push: vi.fn(),
}));
vi.mock("react-i18next", () => ({ initReactI18next: { type: "3rdParty", init: () => undefined }, useTranslation: () => ({ t: (key: string) => key }) }));
vi.mock("@/app/router", () => ({ router: { push: mocks.push } }));
vi.mock("@/hooks/useProjectByName", () => ({ useProjectByName: (name: string) => ({ name }) }));
vi.mock("@/components/DatabaseGroupForm", () => ({ DatabaseGroupForm: () => null }));
vi.mock("@/components/FeatureAttention", () => ({ FeatureAttention: () => null }));
vi.mock("@/components/PermissionGuard", () => ({ PermissionGuard: ({ children }: { children: ReactNode }) => children }));
vi.mock("@/lib/plan/issue", () => ({ preCreateIssue: vi.fn() }));
vi.mock("@/components/ui/confirmation-popover", () => ({ ConfirmationPopover: (props: NonNullable<typeof mocks.confirmation>) => { mocks.confirmation = props; return null; } }));
vi.mock("@/components/ui/dropdown-menu", () => ({
  DropdownMenu: ({ children }: { children: ReactNode }) => children,
  DropdownMenuContent: ({ children }: { children: ReactNode }) => children,
  DropdownMenuItem: ({ children, onClick }: { children: ReactNode; onClick: () => void }) => <button onClick={onClick}>{children}</button>,
  DropdownMenuTrigger: ({ render }: { render: ReactNode }) => render,
}));
vi.mock("@/utils", () => ({ hasProjectPermissionV2: () => mocks.permission, PERMISSIONS_FOR_DATABASE_CHANGE_ISSUE: [] }));
vi.mock("@/types", () => ({ isValidDatabaseGroupName: () => true, unknownDatabaseGroup: () => ({ name: "", matchedDatabases: [] }) }));
vi.mock("@/stores/app", () => {
  const group = (name: string) => ({ name, title: name, matchedDatabases: [] });
  const state = {
    projectsByName: {},
    dbGroupsByName: { "projects/a/databaseGroups/one": group("projects/a/databaseGroups/one"), "projects/b/databaseGroups/two": group("projects/b/databaseGroups/two") },
    hasFeature: () => true,
    getProjectByName: (name: string) => ({ name }),
    getOrFetchDBGroupByName: mocks.fetch,
    deleteDatabaseGroup: mocks.remove,
  };
  return { useAppStore: Object.assign((select: (value: typeof state) => unknown) => select(state), { getState: () => state }) };
});

beforeEach(() => { vi.clearAllMocks(); mocks.permission = true; mocks.remove.mockResolvedValue(undefined); });

describe("ProjectDatabaseGroupDetailPage deletion", () => {
  test("does not retarget an open delete confirmation after route scope changes", async () => {
    const page = render(<ProjectDatabaseGroupDetailPage projectId="a" databaseGroupName="one" />);
    expect(screen.getByRole("button", { name: "common.more-actions-for" })).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "common.delete" }));
    expect(mocks.confirmation?.open).toBe(true);
    const originalConfirm = mocks.confirmation!.onConfirm;
    page.rerender(<ProjectDatabaseGroupDetailPage projectId="b" databaseGroupName="two" />);
    await act(async () => { await mocks.confirmation?.onConfirm(); await originalConfirm(); });
    expect(mocks.remove).not.toHaveBeenCalled();
    expect(mocks.confirmation?.open).toBe(false);
  });

  test("deletes only the reviewed database group in the current scope", async () => {
    render(<ProjectDatabaseGroupDetailPage projectId="a" databaseGroupName="one" />);
    fireEvent.click(screen.getByRole("button", { name: "common.delete" }));
    await act(async () => { await mocks.confirmation?.onConfirm(); });
    expect(mocks.remove).toHaveBeenCalledWith("projects/a/databaseGroups/one");
    expect(mocks.push).toHaveBeenCalledTimes(1);
  });

  test("does not delete after its permission proof is revoked", async () => {
    render(<ProjectDatabaseGroupDetailPage projectId="a" databaseGroupName="one" />);
    fireEvent.click(screen.getByRole("button", { name: "common.delete" }));
    mocks.permission = false;
    await act(async () => { await mocks.confirmation?.onConfirm(); });
    expect(mocks.remove).not.toHaveBeenCalled();
  });
});
