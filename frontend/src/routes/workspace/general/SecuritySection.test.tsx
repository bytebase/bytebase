import { act, fireEvent, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { createRef } from "react";
import { describe, expect, test, vi } from "vitest";
import { SecuritySection } from "./SecuritySection";
import type { SectionHandle } from "./useSettingSection";

const mocks = vi.hoisted(() => {
  const updateWorkspaceProfile = vi.fn();
  const profile: { maximumRoleExpiration?: { seconds: bigint }; maximumRequestExpiration?: { seconds: bigint } } = {
    maximumRoleExpiration: { seconds: 86400n },
    maximumRequestExpiration: { seconds: 86400n },
  };
  return {
    updateWorkspaceProfile,
    state: {
      getWorkspaceProfile: vi.fn(() => profile),
      loadWorkspaceProfile: vi.fn(),
      updateWorkspaceProfile,
    },
  };
});

vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  Trans: () => null,
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/components/FeatureBadge", () => ({
  FeatureBadge: () => null,
}));
vi.mock("@/components/PermissionGuard", () => ({
  PermissionGuard: ({ children }: { children: ReactNode }) => children,
  usePermissionCheck: () => [true],
}));
vi.mock("@/hooks/useAppState", () => ({ usePlanFeature: () => true }));
vi.mock("@/lib/productIntro", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/productIntro")>()),
  useProductIntro: () => undefined,
}));
vi.mock("../identityFeatures", () => ({
  useIdentityFeatureVisible: () => true,
}));
vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (selector: (state: typeof mocks.state) => unknown) => selector(mocks.state),
    { getState: () => mocks.state }
  ),
}));

describe("SecuritySection", () => {
  test("saves never-expiring roles and requests as 0", async () => {
    mocks.state.getWorkspaceProfile.mockReset();
    const ref = createRef<SectionHandle>();
    const form = () => <SecuritySection ref={ref} title="Security" onDirtyChange={vi.fn()} />;
    const view = render(form());

    const neverExpires = screen.getAllByRole("switch", {
      name: "settings.general.workspace.maximum-expiration.never-expires",
    });
    expect(neverExpires).toHaveLength(2);
    for (const toggle of neverExpires) fireEvent.click(toggle);
    await act(async () => ref.current?.update());

    expect(
      mocks.updateWorkspaceProfile.mock.calls.map(([request]) => request)
    ).toMatchObject([
      { payload: { maximumRoleExpiration: { seconds: 0n } } },
      { payload: { maximumRequestExpiration: { seconds: 0n } } },
    ]);

    // The disabled day inputs retain their previous values when the server clears both limits.
    mocks.state.getWorkspaceProfile.mockReturnValue({});
    view.rerender(form());
    expect(ref.current?.isDirty()).toBe(false);
    fireEvent.click(neverExpires[0]);
    expect(ref.current?.isDirty()).toBe(true);
    await act(async () => ref.current?.update());
    expect(mocks.updateWorkspaceProfile).toHaveBeenCalledTimes(3);
    expect(mocks.updateWorkspaceProfile).toHaveBeenLastCalledWith(expect.objectContaining({
      payload: { maximumRoleExpiration: expect.objectContaining({ seconds: 86400n }) },
    }));
  });
});
