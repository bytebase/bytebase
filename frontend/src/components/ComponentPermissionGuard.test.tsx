import { create } from "@bufbuild/protobuf";
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { ProjectSchema } from "@/types/proto-es/v1/project_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { PermissionDeniedFallback } from "./ComponentPermissionGuard";

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/components/FeatureBadge", () => ({ FeatureBadge: () => null }));
vi.mock("@/stores/app", () => ({
  useAppStore: (selector: (state: unknown) => unknown) =>
    selector({
      currentUser: { name: "users/member@example.com" },
      roles: [],
      workspacePolicy: undefined,
      projectPoliciesByName: {},
      hasFeature: (feature: PlanFeature) =>
        feature === PlanFeature.FEATURE_REQUEST_ROLE_WORKFLOW,
      loadSubscription: vi.fn(async () => undefined),
      hasWorkspacePermission: () => true,
      hasProjectPermission: () => true,
    }),
}));

afterEach(cleanup);

test("uses the shared error alert with permission evidence before its action footer", () => {
  render(
    <PermissionDeniedFallback
      missedBasicPermissions={[]}
      missedPermissions={["bb.databases.get"]}
      project={create(ProjectSchema, {
        name: "projects/example",
        allowRequestRole: true,
      })}
      path="/projects/example/databases"
      resources={["instances/example/databases/example"]}
      enableRequestRole
    />
  );

  const alert = screen.getByRole("alert");
  expect(alert).toHaveClass("leading-5", "px-4", "py-3", "bg-error/10");
  expect(alert.querySelectorAll("svg.lucide-circle-alert")).toHaveLength(1);
  expect(alert).toHaveTextContent("bb.databases.get");
  expect(alert).toHaveTextContent("instances/example/databases/example");
  const request = screen.getByRole("button", {
    name: "issue.title.request-role",
  });
  const footer = request.closest('[data-slot="alert-footer"]');
  expect(footer).not.toBeNull();
  expect(footer?.parentElement?.lastElementChild).toBe(footer);
  expect(request.closest('[data-slot="alert-actions"]')).not.toBeNull();
  expect(request).toHaveClass(
    "h-auto", "min-h-7", "max-w-full", "whitespace-normal", "wrap-anywhere"
  );
  expect(request.querySelector("svg")).toHaveClass("size-3.5", "shrink-0");
  expect(request).toBeEnabled();
});
