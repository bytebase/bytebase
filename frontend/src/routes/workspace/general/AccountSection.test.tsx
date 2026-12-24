import type { ReactNode } from "react";
import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  isSaaSMode: false,
  state: {
    authenticationInfo: { identityProviders: [] },
    fetchAuthenticationInfo: vi.fn(),
    getOrFetchSettingByName: vi.fn(),
    getSettingByName: () => undefined,
    getWorkspaceProfile: () => ({}),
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

const passwordRestriction =
  "settings.general.workspace.password-restriction.self";
const require2FA = "settings.general.workspace.require-2fa.enable";

describe("AccountSection", () => {
  beforeEach(() => {
    mocks.isSaaSMode = false;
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
