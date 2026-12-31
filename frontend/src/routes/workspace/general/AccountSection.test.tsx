import type { ReactNode } from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { createRef } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  isSaaSMode: false,
  hasPlanFeature: true,
  profile: {} as { inactiveSessionTimeout?: { seconds: bigint } },
  updateWorkspaceProfile: vi.fn(),
  state: {
    authenticationInfo: { identityProviders: [] },
    fetchAuthenticationInfo: vi.fn(),
    getOrFetchSettingByName: vi.fn(),
    getSettingByName: () => undefined,
    getWorkspaceProfile: () => mocks.profile,
    updateWorkspaceProfile: (request: unknown) =>
      mocks.updateWorkspaceProfile(request),
  },
}));

vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/components/FeatureBadge", () => ({
  FeatureBadge: () => null,
}));
vi.mock("@/components/PermissionGuard", () => ({
  PermissionGuard: ({ children }: { children: ReactNode }) => children,
  usePermissionCheck: () => [true],
}));
vi.mock("@/hooks/useAppState", () => ({
  usePlanFeature: () => mocks.hasPlanFeature,
  useServerState: () => ({ isSaaSMode: mocks.isSaaSMode }),
}));
vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (selector: (state: typeof mocks.state) => unknown) =>
      selector(mocks.state),
    { getState: () => mocks.state }
  ),
}));

import { AccountSection } from "./AccountSection";
import type { SectionHandle } from "./useSettingSection";

const passwordRestriction =
  "settings.general.workspace.password-restriction.self";
const require2FA = "settings.general.workspace.require-2fa.enable";

describe("AccountSection", () => {
  beforeEach(() => {
    mocks.isSaaSMode = false;
    mocks.hasPlanFeature = true;
    mocks.profile = {};
    mocks.updateWorkspaceProfile.mockReset();
  });

  const key = "settings.general.workspace.inactive-session-timeout";
  const timeoutSwitch = () => screen.getByRole("switch", { name: `${key}.self` });
  const timeoutInput = () => screen.queryByLabelText("common.minutes");
  const setup = (seconds?: bigint) => {
    if (seconds !== undefined) {
      mocks.profile = { inactiveSessionTimeout: { seconds } };
    }
    const ref = createRef<SectionHandle>();
    render(<AccountSection ref={ref} title="Account" onDirtyChange={vi.fn()} />);
    return ref;
  };
  const type = (value: string) => {
    const input = timeoutInput() as HTMLInputElement;
    fireEvent.focus(input);
    fireEvent.change(input, { target: { value } });
    fireEvent.blur(input);
  };
  const saved = async (ref: ReturnType<typeof setup>) => {
    await act(async () => ref.current?.update());
    expect(mocks.updateWorkspaceProfile).toHaveBeenCalledTimes(1);
    const request = mocks.updateWorkspaceProfile.mock.calls[0][0];
    expect(request.updateMask.paths).toEqual([
      "value.workspace_profile.inactive_session_timeout",
    ]);
    return request.payload.inactiveSessionTimeout.seconds;
  };

  test.each([undefined, 0n, -1n, -3600n])(
    "shows the inactivity timeout as off for %s",
    (seconds) => {
      const ref = setup(seconds);
      expect(timeoutSwitch()).not.toBeChecked();
      expect(timeoutInput()).not.toBeInTheDocument();
      expect(ref.current?.isDirty()).toBe(false);
    }
  );

  test.each([
    [600n, "10"],
    [5400n, "90"],
    [28800n, "480"],
  ])("shows a stored timeout of %s seconds exactly", (seconds, value) => {
    const ref = setup(seconds);
    expect(timeoutSwitch()).toBeChecked();
    expect(timeoutInput()).toHaveValue(value);
    expect(ref.current?.isDirty()).toBe(false);
  });

  test("does not overwrite a newer edit when the submitted value is confirmed",async()=>{
    const ref=setup();
    fireEvent.click(timeoutSwitch());
    const pending=Promise.withResolvers<void>();
    mocks.updateWorkspaceProfile.mockReturnValueOnce(pending.promise);
    const updating=ref.current!.update();
    fireEvent.click(timeoutSwitch());
    mocks.profile={inactiveSessionTimeout:{seconds:900n}};
    await act(async()=>{pending.resolve();await updating;});
    expect(timeoutSwitch()).not.toBeChecked();
    expect(ref.current!.isDirty()).toBe(true);
    act(()=>ref.current!.revert());
    expect(timeoutSwitch()).toBeChecked();
  });

  test("turns on at 15 minutes, which is the minimum", async () => {
    const ref = setup();
    fireEvent.click(timeoutSwitch());
    expect(timeoutInput()).toHaveValue("15");
    type("5");
    expect(timeoutInput()).toHaveValue("15");
    expect(await saved(ref)).toBe(900n);
  });

  test("turns off without the plan and saves 0", async () => {
    mocks.hasPlanFeature = false;
    const ref = setup(28800n);
    expect(timeoutInput()).toBeDisabled();
    fireEvent.click(timeoutSwitch());
    expect(ref.current?.isDirty()).toBe(true);
    // Until it is saved, the change can be undone.
    fireEvent.click(timeoutSwitch());
    expect(ref.current?.isDirty()).toBe(false);
    fireEvent.click(timeoutSwitch());
    expect(await saved(ref)).toBe(0n);
  });

  test("cannot be turned on without the plan", () => {
    mocks.hasPlanFeature = false;
    setup();
    expect(timeoutSwitch()).toHaveAttribute("aria-disabled", "true");
  });

  test("shows password restrictions when self-hosted", () => {
    render(<AccountSection title="Account" onDirtyChange={vi.fn()} />);

    expect(screen.getByText(passwordRestriction)).toBeInTheDocument();
    expect(screen.getByText(require2FA)).toBeInTheDocument();
  });

  test("hides password restrictions on Cloud, which has no password sign-in", () => {
    mocks.isSaaSMode = true;
    render(<AccountSection title="Account" onDirtyChange={vi.fn()} />);

    expect(screen.queryByText(passwordRestriction)).not.toBeInTheDocument();
    expect(screen.getByText(require2FA)).toBeInTheDocument();
  });
});
