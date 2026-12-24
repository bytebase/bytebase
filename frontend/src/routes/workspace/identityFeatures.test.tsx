import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { createRef } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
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
  router: {},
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

test("shows only Google and GitHub templates when enterprise SSO is hidden", async () => {
  render(<IDPsPage />);
  await screen.findByText("No data");
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  const select = await screen.findByRole("combobox");
  expect(screen.queryByRole("radio")).toBeNull();
  fireEvent.click(select);
  expect((await screen.findAllByRole("option")).map((item) => item.textContent))
    .toEqual(["Google", "GitHub"]);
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
