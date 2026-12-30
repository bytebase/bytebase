import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { createRef } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { router } from "@/app/router";
import { IdentityProviderSchema, IdentityProviderType } from "@/types/proto-es/v1/idp_service_pb";
import { useAppStore } from "@/stores/app";
import { WorkspaceProfileSettingSchema } from "@/types/proto-es/v1/setting_service_pb";
import {
  PlanFeature,
  PlanType,
  SubscriptionSchema,
} from "@/types/proto-es/v1/subscription_service_pb";
import { IDPsPage } from "./IDPsPage";
import { SecuritySection } from "./general/SecuritySection";
import type { SectionHandle } from "./general/useSettingSection";
import { EmailInput } from "./profile/EmailInput";

vi.mock("@/app/router", () => ({
  router: { push: vi.fn(), resolve: ({params}: {params:{idpId:string}}) => ({href: `/idps/${params.idpId}`}) },
  useCurrentRoute: () => ({ query: {} }),
}));

const defaults = useAppStore.getInitialState();

beforeEach(() => {
  const subscription = create(SubscriptionSchema, {
    plan: PlanType.CLOUD,
    entitlements: {
      features: [PlanFeature.FEATURE_GOOGLE_AND_GITHUB_SSO, PlanFeature.FEATURE_WATERMARK],
    },
  });
  useAppStore.setState({
    subscription,
    loadSubscription: async () => useAppStore.getState().subscription,
    listIdentityProviders: async () => [],
    hasWorkspacePermission: () => true,
    workspaceProfile: create(WorkspaceProfileSettingSchema, {
      domains: ["example.com"],
      enforceIdentityDomain: true,
    }),
  });
});

afterEach(() => {
  cleanup();
  useAppStore.setState(defaults, true);
});

test("the SSO name is a link to the row destination without double navigation", async () => {
  const provider = create(IdentityProviderSchema, {
    name: "idps/example", title: "Example provider", type: IdentityProviderType.OAUTH2,
  });
  useAppStore.setState({ identityProvidersByName: { [provider.name]: provider } });
  render(<IDPsPage />);
  const link = await screen.findByRole("link", { name: provider.title });
  expect(link).toHaveAttribute("href", "/idps/example");
  fireEvent.click(link);
  expect(router.push).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByText("example"));
  expect(router.push).toHaveBeenCalledTimes(2);
  expect(vi.mocked(router.push).mock.calls[0]).toEqual(vi.mocked(router.push).mock.calls[1]);
});

test.each([PlanType.TEAM, PlanType.ENTERPRISE])(
  "existing plan %s keeps the provider type step",
  async (plan) => {
    useAppStore.setState({
      subscription: create(SubscriptionSchema, {
        plan,
        entitlements: {
          features: [
            PlanFeature.FEATURE_GOOGLE_AND_GITHUB_SSO,
            ...(plan === PlanType.ENTERPRISE ? [PlanFeature.FEATURE_ENTERPRISE_SSO] : []),
          ],
          requirements: plan === PlanType.TEAM
            ? [{ feature: PlanFeature.FEATURE_ENTERPRISE_SSO, minimumPlan: PlanType.ENTERPRISE }]
            : [],
        },
      }),
    });
    render(<IDPsPage />);
    await screen.findByText("No data");
    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    const options = await screen.findAllByRole("radio");
    expect(options).toHaveLength(3);
    expect(options[1].hasAttribute("data-disabled")).toBe(plan === PlanType.TEAM);
    fireEvent.click(screen.getByRole("button", { name: "Next" }));
    fireEvent.click(await screen.findByRole("combobox"));
    for (const name of ["Google", "GitHub"]) {
      expect(await screen.findByRole("option", { name })).not.toHaveAttribute("data-disabled");
    }
    const custom = screen.getByRole("option", { name: "Custom" });
    expect(custom.hasAttribute("data-disabled")).toBe(plan === PlanType.TEAM);
  }
);

test("allows both expiration controls and the domain input to fit narrow forms", () => {
  render(<SecuritySection title="Security" onDirtyChange={vi.fn()} />);
  const durations = screen.getAllByRole("spinbutton");
  expect(durations).toHaveLength(2);
  for (const input of durations) {
    expect(input.parentElement).toHaveClass("max-w-full");
    expect(input.parentElement?.parentElement).toHaveClass("flex-wrap");
  }
  expect(screen.getByRole("textbox")).toHaveClass("min-w-0");
});

test("Cloud can remove the last group domain even with a hidden stale member restriction", async () => {
  const updateWorkspaceProfile = vi.fn();
  useAppStore.setState({ updateWorkspaceProfile, loadWorkspaceProfile: vi.fn() });
  const section = createRef<SectionHandle>();
  render(<SecuritySection ref={section} title="Security" onDirtyChange={vi.fn()} />);
  expect(screen.queryByText("Members restriction")).toBeNull();
  fireEvent.click(within(screen.getByText("example.com")).getByRole("button"));
  await section.current!.update();
  expect(updateWorkspaceProfile).toHaveBeenCalledWith({
    report: { byCaller: true },
    payload: { domains: [], enforceIdentityDomain: false },
    updateMask: expect.objectContaining({
      paths: expect.arrayContaining([
        "value.workspace_profile.domains",
        "value.workspace_profile.enforce_identity_domain",
      ]),
    }),
  });
});

test("a stale member restriction doesn't constrain email outside group forms", () => {
  const props = { value: "member@other.example", onChange: vi.fn() };
  const view = render(<EmailInput {...props} />);
  expect(screen.getByDisplayValue(props.value)).toBeEnabled();
  expect(screen.queryByRole("combobox")).toBeNull();
  view.rerender(<EmailInput {...props} showDomain />);
  expect(screen.getByRole("combobox")).toBeEnabled();
});
