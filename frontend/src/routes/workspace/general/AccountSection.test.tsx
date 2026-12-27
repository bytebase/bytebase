import type { ReactNode } from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { createRef } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  isSaaSMode: false,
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
  usePlanFeature: () => true,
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
    mocks.profile = {};
    mocks.updateWorkspaceProfile.mockReset();
  });

  // The inactive session timeout is the last number field in the section.
  const inactiveTimeoutInput = () =>
    screen.getAllByRole("textbox").at(-1) as HTMLInputElement;

  test.each([
    ["unset", undefined, "0"],
    ["a stored -1 hour", -3600n, "0"],
    ["8 hours", 28800n, "8"],
  ])("shows the inactive session timeout for %s", (_, seconds, expected) => {
    if (seconds !== undefined) {
      mocks.profile = { inactiveSessionTimeout: { seconds } };
    }
    const ref = createRef<SectionHandle>();
    render(<AccountSection ref={ref} title="Account" onDirtyChange={vi.fn()} />);

    expect(inactiveTimeoutInput()).toHaveValue(expected);
    expect(ref.current?.isDirty()).toBe(false);
  });

  test.each(["0", ""])("saves %j as no inactive session timeout", async (value) => {
    mocks.profile = { inactiveSessionTimeout: { seconds: 28800n } };
    const ref = createRef<SectionHandle>();
    render(<AccountSection ref={ref} title="Account" onDirtyChange={vi.fn()} />);

    const input = inactiveTimeoutInput();
    fireEvent.focus(input);
    fireEvent.change(input, { target: { value } });
    fireEvent.blur(input);
    await act(async () => ref.current?.update());

    expect(mocks.updateWorkspaceProfile).toHaveBeenCalledTimes(1);
    expect(mocks.updateWorkspaceProfile.mock.calls[0][0]).toMatchObject({
      payload: { inactiveSessionTimeout: { seconds: 0n } },
      updateMask: {
        paths: ["value.workspace_profile.inactive_session_timeout"],
      },
    });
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
