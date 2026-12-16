import { create } from "@bufbuild/protobuf";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { AuthenticationInfoSchema } from "@/types/proto-es/v1/auth_service_pb";
import { IdentityProviderSchema, IdentityProviderType } from "@/types/proto-es/v1/idp_service_pb";
import { IDPDetailPage } from "./IDPDetailPage";

const mocks = vi.hoisted(() => ({
  fetchIdentityProvider: vi.fn(),
  fetchAuthenticationInfo: vi.fn(),
  deleteIdentityProvider: vi.fn(),
  notify: vi.fn(),
  replace: vi.fn(),
  hasFeature: vi.fn(() => true),
  saas: false,
  idpId: "example",
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => undefined },
  useTranslation: () => ({ t: (key: string, values?: { name?: string }) => values?.name ? `${key}:${values.name}` : key }),
}));
vi.mock("@/app/router", () => ({
  router: { replace: mocks.replace },
  useCurrentRoute: () => ({ params: { idpId: mocks.idpId } }),
}));
vi.mock("@/hooks/useAppState", () => ({ useServerState: () => ({ isSaaSMode: mocks.saas }) }));
vi.mock("@/components/PermissionGuard", () => ({ PermissionGuard: ({ children }: { children: ReactNode }) => children }));
vi.mock("@/components/ResourceIdField", () => ({ ResourceIdField: () => null }));
vi.mock("@/components/WorkspacePageLayout", () => ({
  WorkspacePageInfo: () => null,
  WorkspacePageLayout: ({ children }: { children: ReactNode }) => children,
}));
vi.mock("./IdpTestConnection", () => ({ TestConnectionButton: () => null }));
vi.mock("@/stores", () => ({ pushNotification: mocks.notify }));
vi.mock("@/stores/app", () => {
  const state = {
    fetchIdentityProvider: mocks.fetchIdentityProvider,
    fetchAuthenticationInfo: mocks.fetchAuthenticationInfo,
    deleteIdentityProvider: mocks.deleteIdentityProvider,
    updateIdentityProvider: vi.fn(),
    hasFeature: mocks.hasFeature,
    getMinimumRequiredPlan: () => 0,
  };
  return { useAppStore: Object.assign((select: (value: typeof state) => unknown) => select(state), { getState: () => state }) };
});
vi.mock("@/utils", async (original) => ({
  ...(await original<typeof import("@/utils")>()),
  hasWorkspacePermissionV2: () => true,
}));

const authenticationInfo = (blocked = false) => create(AuthenticationInfoSchema, {
  restriction: { disallowPasswordSignin: blocked, allowEmailCodeSignin: false },
  identityProviders: [{ name: "idps/example", title: "Example provider" }],
});

beforeEach(() => {
  vi.clearAllMocks();
  mocks.saas = false;
  mocks.hasFeature.mockReturnValue(true);
  mocks.idpId = "example";
  mocks.fetchIdentityProvider.mockResolvedValue(create(IdentityProviderSchema, {
    name: "idps/example", title: "Example provider", type: IdentityProviderType.OAUTH2,
  }));
  mocks.fetchAuthenticationInfo.mockResolvedValue(authenticationInfo());
  mocks.deleteIdentityProvider.mockResolvedValue(undefined);
});

test("a built-in-only provider keeps its credentials editable but fixes its domain and URLs", async () => {
  mocks.hasFeature.mockReturnValue(false);
  const endpoints = {
    authUrl: "https://github.com/login/oauth/authorize",
    tokenUrl: "https://github.com/login/oauth/access_token",
    userInfoUrl: "https://api.github.com/user",
  };
  mocks.fetchIdentityProvider.mockResolvedValue(create(IdentityProviderSchema, {
    name: "idps/example", title: "GitHub", type: IdentityProviderType.OAUTH2,
    domain: "github.com",
    config: { config: { case: "oauth2Config", value: { clientId: "example-client", ...endpoints } } },
  }));
  render(<IDPDetailPage />);
  expect(await screen.findByDisplayValue("example-client")).toBeEnabled();
  for (const value of ["github.com", ...Object.values(endpoints)]) {
    expect(screen.getByDisplayValue(value)).toBeDisabled();
  }
});

describe("IDPDetailPage deletion", () => {
  async function requestDelete() {
    render(<IDPDetailPage />);
    fireEvent.click(await screen.findByRole("button", { name: "settings.sso.delete" }));
  }

  test("blocks a verified last sign-in path instead of offering deletion", async () => {
    mocks.fetchAuthenticationInfo.mockResolvedValue(authenticationInfo(true));
    await requestDelete();
    const blocker = await screen.findByRole("alertdialog");
    expect(within(blocker).getByText("identity-provider.delete-last-signin-path")).toBeVisible();
    expect(within(blocker).queryByRole("button", { name: "common.delete" })).toBeNull();
    expect(mocks.deleteIdentityProvider).not.toHaveBeenCalled();
  });

  test("rechecks sign-in paths when submitting an already open confirmation", async () => {
    mocks.fetchAuthenticationInfo.mockResolvedValueOnce(authenticationInfo()).mockResolvedValueOnce(authenticationInfo(true));
    await requestDelete();
    const confirm = await screen.findByRole("dialog", { name: "identity-provider.delete-title:Example provider" });
    fireEvent.click(within(confirm).getByRole("button", { name: "common.delete" }));
    expect(await screen.findByRole("alertdialog")).toBeVisible();
    expect(mocks.fetchAuthenticationInfo).toHaveBeenCalledTimes(2);
    expect(mocks.deleteIdentityProvider).not.toHaveBeenCalled();
  });

  test("reports unavailable sign-in options in the confirmation without deleting", async () => {
    await requestDelete();
    const confirm = await screen.findByRole("dialog");
    mocks.fetchAuthenticationInfo.mockResolvedValueOnce(undefined);
    fireEvent.click(within(confirm).getByRole("button", { name: "common.delete" }));
    const alert = await within(confirm).findByRole("alert");
    expect(alert).toHaveTextContent("auth.sign-in.load-failed");
    expect(mocks.notify).toHaveBeenCalledWith(expect.objectContaining({
      style: "CRITICAL",
      title: "identity-provider.identity-provider-delete-failed",
    }));
    expect(mocks.deleteIdentityProvider).not.toHaveBeenCalled();
  });

  test("keeps failed deletion in its contextual confirmation", async () => {
    mocks.deleteIdentityProvider.mockRejectedValueOnce(new Error("Unavailable"));
    await requestDelete();
    const confirm = await screen.findByRole("dialog", { name: "identity-provider.delete-title:Example provider" });
    fireEvent.click(within(confirm).getByRole("button", { name: "common.delete" }));
    const alert = await within(confirm).findByRole("alert");
    expect(alert).toHaveTextContent("identity-provider.identity-provider-delete-failed");
    expect(alert).toHaveTextContent("Unavailable");
    expect(mocks.notify).toHaveBeenCalledWith(expect.objectContaining({
      style: "CRITICAL",
      title: "identity-provider.identity-provider-delete-failed",
    }));
    expect(mocks.deleteIdentityProvider).toHaveBeenCalledWith("idps/example");
    expect(mocks.replace).not.toHaveBeenCalled();
  });

  test("invalidates a deletion review when navigating to another provider", async () => {
    const view = render(<IDPDetailPage />);
    fireEvent.click(await screen.findByRole("button", { name: "settings.sso.delete" }));
    await screen.findByRole("dialog", { name: "identity-provider.delete-title:Example provider" });
    mocks.idpId = "another";
    mocks.fetchIdentityProvider.mockResolvedValue(create(IdentityProviderSchema, {
      name: "idps/another", title: "Another provider", type: IdentityProviderType.OAUTH2,
    }));
    view.rerender(<IDPDetailPage />);
    await screen.findByDisplayValue("Another provider");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(mocks.deleteIdentityProvider).not.toHaveBeenCalled();
  });

  test("does not submit after the provider changes during sign-in verification", async () => {
    const view = render(<IDPDetailPage />);
    fireEvent.click(await screen.findByRole("button", { name: "settings.sso.delete" }));
    const confirm = await screen.findByRole("dialog");
    let finish!: (info: ReturnType<typeof authenticationInfo>) => void;
    mocks.fetchAuthenticationInfo.mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }));
    fireEvent.click(within(confirm).getByRole("button", { name: "common.delete" }));
    await waitFor(() => expect(mocks.fetchAuthenticationInfo).toHaveBeenCalledTimes(2));
    mocks.idpId = "another";
    mocks.fetchIdentityProvider.mockResolvedValue(create(IdentityProviderSchema, {
      name: "idps/another", title: "Another provider", type: IdentityProviderType.OAUTH2,
    }));
    view.rerender(<IDPDetailPage />);
    await screen.findByDisplayValue("Another provider");
    await act(async () => finish(authenticationInfo()));
    expect(mocks.deleteIdentityProvider).not.toHaveBeenCalled();
    expect(mocks.replace).not.toHaveBeenCalled();
  });
});
