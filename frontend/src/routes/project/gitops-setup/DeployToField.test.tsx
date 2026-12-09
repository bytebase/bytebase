import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { router } from "@/app/router";
import { PROJECT_V1_ROUTE_DATABASES } from "@/app/router/handles";
import { DeployToField } from "./DeployToField";

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/app/router", () => ({
  router: { resolve: vi.fn(() => ({ href: "/databases" })), push: vi.fn() },
}));
vi.mock("@/components/DatabaseSelect", () => ({ DatabaseSelect: () => null }));
vi.mock("./DeployOrder", () => ({ DeployOrder: () => null }));

beforeEach(() => vi.clearAllMocks());
afterEach(cleanup);

test("separates the environment recovery link from the alert description", () => {
  render(
    <DeployToField
      projectId="example"
      projectName="projects/example"
      groups={[]}
      databasePage={undefined}
      noPickableDatabase
      tab="databases"
      onTabChange={vi.fn()}
      groupName=""
      onGroupChange={vi.fn()}
      databaseNames={[]}
      onDatabasesChange={vi.fn()}
      targets={{ stages: [], unassigned: [], total: 0, loading: false }}
      unsupported={[]}
    />
  );

  const link = screen.getByRole("link", {
    name: "gitops.setup.databases.view-databases",
  });
  expect(link.closest('[data-slot="alert-actions"]')).toHaveClass("mt-3");
  expect(link.closest('[data-slot="alert-actions"]')?.parentElement).toHaveAttribute("data-slot", "alert-footer");
  expect(link).toHaveClass("min-h-7", "h-auto", "px-2", "text-xs", "leading-4", "gap-1.5", "bg-background", "text-control", "border-control-border", "whitespace-normal", "wrap-anywhere");
  expect(link.closest('[data-slot="alert-actions"]')).not.toContainElement(screen.getByText("gitops.setup.databases.none-pickable-description"));
  expect(link).toHaveAttribute("href", "/databases");
  expect(router.resolve).toHaveBeenCalledWith({
    name: PROJECT_V1_ROUTE_DATABASES,
    params: { projectId: "example" },
  });
});

test("omits the recovery alert when a database can be picked", () => {
  render(<DeployToField projectId="example" projectName="projects/example" groups={[]} databasePage={undefined} noPickableDatabase={false} tab="databases" onTabChange={vi.fn()} groupName="" onGroupChange={vi.fn()} databaseNames={[]} onDatabasesChange={vi.fn()} targets={{ stages: [], unassigned: [], total: 0, loading: false }} unsupported={[]} />);
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.queryByRole("link", { name: "gitops.setup.databases.view-databases" })).toBeNull();
});
