import { create } from "@bufbuild/protobuf";
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { router } from "@/app/router";
import { PROJECT_V1_ROUTE_MEMBERS } from "@/app/router/handles";
import {
  WorkloadIdentityConfig_ProviderType,
  WorkloadIdentitySchema,
} from "@/types/proto-es/v1/workload_identity_service_pb";
import { SignInField } from "./SignInField";

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/app/router", () => ({
  router: { resolve: vi.fn(() => ({ href: "/members" })), push: vi.fn() },
}));
vi.mock("@/utils", async () => ({
  ...(await vi.importActual<typeof import("@/utils/workloadIdentity")>(
    "@/utils/workloadIdentity"
  )),
  getWorkloadIdentityProviderText: () => "GitHub",
}));
vi.mock("@/utils/role", () => ({ displayRoleTitle: (role: string) => role }));
vi.mock("../WorkloadIdentitySelect", () => ({ WorkloadIdentitySelect: () => null }));

beforeEach(() => vi.clearAllMocks());
afterEach(cleanup);

test.each([WorkloadIdentityConfig_ProviderType.GITHUB, WorkloadIdentityConfig_ProviderType.GITLAB])("separates the missing-role recovery link for provider %s", providerType => {
  const identity = create(WorkloadIdentitySchema, {
    name: "workloadIdentities/example@example.com",
    email: "example@example.com",
    workloadIdentityConfig: {
      providerType,
      subjectPattern: "repo:example/deploy:ref:refs/heads/main",
    },
  });
  render(
    <SignInField
      projectId="example"
      projectName="projects/example"
      identityPage={undefined}
      canCreate={false}
      identityName={identity.name}
      identity={identity}
      roles={[]}
      onChange={vi.fn()}
      onCreate={vi.fn()}
    />
  );

  const link = screen.getByRole("link", {
    name: "gitops.setup.identity.open-members",
  });
  expect(link.closest('[data-slot="alert-actions"]')).toHaveClass("mt-3");
  expect(link.closest('[data-slot="alert-actions"]')?.parentElement).toHaveAttribute("data-slot", "alert-footer");
  expect(link).toHaveClass("h-auto", "min-h-7", "px-2", "text-xs", "leading-4", "bg-background", "text-control", "border-control-border", "whitespace-normal", "wrap-anywhere");
  expect(link.closest('[data-slot="alert-actions"]')).not.toContainElement(screen.getByText("gitops.setup.identity.no-role-description"));
  expect(link).toHaveAttribute("href", "/members");
  expect(router.resolve).toHaveBeenCalledWith({
    name: PROJECT_V1_ROUTE_MEMBERS,
    params: { projectId: "example" },
  });
});

test.each([undefined, ["roles/projectDeveloper"]])("omits missing-role recovery when roles are %s", roles => {
  const identity = create(WorkloadIdentitySchema, { name: "workloadIdentities/example@example.com", email: "example@example.com", workloadIdentityConfig: { providerType: WorkloadIdentityConfig_ProviderType.GITHUB, subjectPattern: "repo:example/deploy:ref:refs/heads/main" } });
  render(<SignInField projectId="example" projectName="projects/example" identityPage={undefined} canCreate={false} identityName={identity.name} identity={identity} roles={roles} onChange={vi.fn()} onCreate={vi.fn()} />);
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.queryByRole("link", { name: "gitops.setup.identity.open-members" })).toBeNull();
});
