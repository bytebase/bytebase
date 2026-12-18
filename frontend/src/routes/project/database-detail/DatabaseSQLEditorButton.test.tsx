import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { DatabaseSQLEditorButton } from "./DatabaseSQLEditorButton";

const mocks = vi.hoisted(() => ({
  hasProjectPermission: vi.fn((_project: unknown, _permission: string) => false),
  hasWorkspacePermission: vi.fn(() => false),
  push: vi.fn(),
  resolve: vi.fn(() => ({
    href: "/sql-editor/projects/proj/instances/prod/databases/customers",
    fullPath: "/sql-editor/projects/proj/instances/prod/databases/customers",
  })),
  routeName: "workspace.project.database.detail",
}));

vi.mock("react-i18next", () => ({
  initReactI18next: {
    init: vi.fn(),
    type: "3rdParty",
  },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/app/router", () => ({
  router: {
    push: mocks.push,
    resolve: mocks.resolve,
    currentRoute: {
      get value() {
        return { name: mocks.routeName };
      },
    },
  },
  useCurrentRoute: () => ({ name: mocks.routeName, params: {} }),
  SQL_EDITOR_DATABASE_MODULE: "sql-editor.database",
  SQL_EDITOR_HOME_MODULE: "sql-editor.home",
  SQL_EDITOR_PROJECT_MODULE: "sql-editor.project",
}));

vi.mock("@/stores/app", () => ({
  useAppStore: (selector: (state: Record<string, unknown>) => unknown) =>
    selector({
      currentUser: undefined,
      hasProjectPermission: mocks.hasProjectPermission,
      hasWorkspacePermission: mocks.hasWorkspacePermission,
      projectPoliciesByName: {},
      roles: [],
      workspacePolicy: undefined,
    }),
}));

vi.mock("@/hooks/useProjectByName", () => ({
  useProjectByName: (name: string) => ({ name }),
}));

const database = {
  name: "projects/proj/instances/prod/databases/customers",
  project: "projects/proj",
} as Database;

const editorPermissions = [
  "bb.projects.get",
  "bb.databases.list",
  "bb.projects.getIamPolicy",
];

beforeEach(() => {
  vi.clearAllMocks();
  mocks.hasProjectPermission.mockImplementation((_project, permission) =>
    editorPermissions.includes(permission)
  );
  mocks.routeName = "workspace.project.database.detail";
});

describe("DatabaseSQLEditorButton", () => {
  test("opens the database in a new tab without standing query access", () => {
    render(<DatabaseSQLEditorButton database={database} />);

    const link = screen.getByRole("link", { name: "database.open-sql-editor" });
    expect(link).not.toHaveAttribute("aria-disabled");
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", "noopener noreferrer");
    expect(mocks.resolve).toHaveBeenCalledWith({
      name: "sql-editor.database",
      params: {
        project: "proj",
        instance: "prod",
        database: "customers",
      },
    });
  });

  test.each(editorPermissions)("disables the link without %s even with query access", (missing) => {
    mocks.hasProjectPermission.mockImplementation(
      (_project, permission) => permission !== missing
    );
    mocks.routeName = "sql-editor.database";
    render(<DatabaseSQLEditorButton database={database} />);

    const link = screen.getByRole("link", { name: "database.open-sql-editor" });
    expect(link).toHaveAttribute("aria-disabled", "true");

    expect(fireEvent.click(link)).toBe(false);
    expect(mocks.push).not.toHaveBeenCalled();
  });
});
