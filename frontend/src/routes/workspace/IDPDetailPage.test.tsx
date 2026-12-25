import { create } from "@bufbuild/protobuf";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { AuthenticationInfoSchema } from "@/types/proto-es/v1/auth_service_pb";
import { type IdentityProviderConfig, IdentityProviderSchema, IdentityProviderType, LDAPIdentityProviderConfig_SecurityProtocol } from "@/types/proto-es/v1/idp_service_pb";
import { IDPDetailPage } from "./IDPDetailPage";

const mocks = vi.hoisted(() => ({
  fetchIdentityProvider: vi.fn(),
  fetchAuthenticationInfo: vi.fn(),
  deleteIdentityProvider: vi.fn(),
  updateIdentityProvider: vi.fn(),
  notify: vi.fn(),
  replace: vi.fn(),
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
vi.mock("@/components/PermissionGuard", () => ({ PermissionGuard: ({ children }: { children: ReactNode }) => children }));
vi.mock("@/components/ResourceIdField", () => ({ ResourceIdField: () => null }));
vi.mock("@/components/WorkspacePageLayout", () => ({
  WorkspacePageInfo: () => null,
  WorkspacePageLayout: ({ children }: { children: ReactNode }) => children,
}));
vi.mock("./IdpTestConnection", () => ({
  TestConnectionButton: ({ disabled }: { disabled: boolean }) => <button disabled={disabled}>test</button>,
}));
vi.mock("@/stores", () => ({ pushNotification: mocks.notify }));
vi.mock("@/stores/app", () => {
  const state = {
    fetchIdentityProvider: mocks.fetchIdentityProvider,
    fetchAuthenticationInfo: mocks.fetchAuthenticationInfo,
    deleteIdentityProvider: mocks.deleteIdentityProvider,
    updateIdentityProvider: mocks.updateIdentityProvider,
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
  mocks.idpId = "example";
  mocks.fetchIdentityProvider.mockResolvedValue(create(IdentityProviderSchema, {
    name: "idps/example", title: "Example provider", type: IdentityProviderType.OAUTH2,
  }));
  mocks.fetchAuthenticationInfo.mockResolvedValue(authenticationInfo());
  mocks.deleteIdentityProvider.mockResolvedValue(undefined);
});

test("self-hosted admins can edit a provider's credentials, domain and endpoints", async () => {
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
    expect(screen.getByDisplayValue(value)).toBeEnabled();
  }
});

describe("IDPDetailPage saved secret", () => {
  const fieldMapping = { identifier: "email" };
  const oauth2 = { clientId: "client", authUrl: "https://idp.example.com/auth", tokenUrl: "https://idp.example.com/token", userInfoUrl: "https://idp.example.com/user", fieldMapping };
  const oidc = { clientId: "client", issuer: "https://idp.example.com", fieldMapping };
  const ldap = { host: "ldap.example.com", port: 389, bindDn: "cn=bind", baseDn: "dc=example", userFilter: "(uid=%s)", securityProtocol: LDAPIdentityProviderConfig_SecurityProtocol.START_TLS, fieldMapping };

  let view: ReturnType<typeof render>;
  const secretInput = () => screen.getByLabelText(/client-secret|bind-password/);

  async function openProvider(type: IdentityProviderType, config: object) {
    mocks.fetchIdentityProvider.mockResolvedValue(create(IdentityProviderSchema, {
      name: "idps/example", title: "Example provider", type, config: { config: config as IdentityProviderConfig["config"] },
    }));
    view = render(<IDPDetailPage />);
    await screen.findByDisplayValue("Example provider");
    return secretInput();
  }
  const update = () => screen.getByRole("button", { name: "common.update" });
  const change = (from: string, to: string) => fireEvent.change(screen.getByDisplayValue(from), { target: { value: to } });
  const toggleTLS = () => fireEvent.click(screen.getByRole("switch", { name: /skip-tls-verification/ }));

  test.each([
    ["OAuth2 token URL", IdentityProviderType.OAUTH2, { case: "oauth2Config", value: oauth2 }, () => change(oauth2.tokenUrl, "https://other.example.com")],
    ["OAuth2 TLS check", IdentityProviderType.OAUTH2, { case: "oauth2Config", value: oauth2 }, toggleTLS],
    ["OIDC issuer", IdentityProviderType.OIDC, { case: "oidcConfig", value: oidc }, () => change(oidc.issuer, "https://other.example.com")],
    ["OIDC TLS check", IdentityProviderType.OIDC, { case: "oidcConfig", value: oidc }, toggleTLS],
    ["LDAP host", IdentityProviderType.LDAP, { case: "ldapConfig", value: ldap }, () => change(ldap.host, "other.example.com")],
    ["LDAP port", IdentityProviderType.LDAP, { case: "ldapConfig", value: ldap }, () => change("389", "390")],
    ["LDAP security protocol", IdentityProviderType.LDAP, { case: "ldapConfig", value: ldap }, () => fireEvent.click(screen.getByRole("radio", { name: /ldaps/i }))],
    ["LDAP TLS check", IdentityProviderType.LDAP, { case: "ldapConfig", value: ldap }, toggleTLS],
  ])("asks for the secret again when the %s changes", async (_, type, config, edit) => {
    const secret = await openProvider(type, config);
    edit();
    expect(secret).toBeRequired();
    expect(secret).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByRole("alert")).toHaveTextContent("settings.sso.form.secret-required-again");
    expect(secret).toHaveAccessibleDescription("settings.sso.form.secret-required-again");
    expect(update()).toBeDisabled();
    expect(screen.getByRole("button", { name: "test" })).toBeDisabled();
    fireEvent.change(secret, { target: { value: "new" } });
    expect(secret).not.toHaveAttribute("aria-invalid");
    expect(screen.queryByRole("alert")).toBeNull();
    expect(update()).toBeEnabled();
    expect(screen.getByRole("button", { name: "test" })).toBeEnabled();
  });

  test("keeps the saved secret when other settings change", async () => {
    const secret = await openProvider(IdentityProviderType.OAUTH2, { case: "oauth2Config", value: oauth2 });
    change("client", "another-client");
    expect(secret).not.toBeRequired();
    expect(secret).toHaveAccessibleDescription("settings.sso.form.secret-keep-hint");
    expect(secret).toHaveAttribute("placeholder", "common.secret-input.unchanged");
    expect(revealButton()).toBeNull();
    expect(update()).toBeEnabled();
  });

  const revealButton = () => screen.queryByRole("button", { name: "common.toggle-password-visibility" });

  test.each([
    ["saving", async () => {
      mocks.updateIdentityProvider.mockImplementation(() => mocks.fetchIdentityProvider());
      fireEvent.click(update());
      await waitFor(() => expect(mocks.updateIdentityProvider).toHaveBeenCalled());
    }],
    ["discarding", async () => {
      fireEvent.click(screen.getByRole("button", { name: /discard/ }));
    }],
    ["opening another provider", async () => {
      mocks.idpId = "another";
      mocks.fetchIdentityProvider.mockResolvedValue(create(IdentityProviderSchema, {
        name: "idps/another", title: "Another provider", type: IdentityProviderType.OAUTH2, config: { config: { case: "oauth2Config", value: oauth2 } },
      }));
      view.rerender(<IDPDetailPage />);
      await screen.findByDisplayValue("Another provider");
    }],
  ])("hides a revealed replacement secret again after %s", async (_, leave) => {
    const secret = await openProvider(IdentityProviderType.OAUTH2, { case: "oauth2Config", value: oauth2 });
    fireEvent.change(secret, { target: { value: "new" } });
    fireEvent.click(revealButton()!);
    expect(secret).toHaveAttribute("type", "text");
    expect(secret.closest("[data-agent-sensitive]")).not.toBeNull();
    await leave();
    await waitFor(() => expect(secretInput()).toHaveValue(""));
    fireEvent.change(secretInput(), { target: { value: "another" } });
    expect(secretInput()).toHaveAttribute("type", "password");
  });

  test.each([
    ["StartTLS", LDAPIdentityProviderConfig_SecurityProtocol.START_TLS, "389"],
    ["LDAPS", LDAPIdentityProviderConfig_SecurityProtocol.LDAPS, "636"],
  ])("keeps the saved password when an omitted port becomes the default of %s", async (_, securityProtocol, port) => {
    const secret = await openProvider(IdentityProviderType.LDAP, { case: "ldapConfig", value: { ...ldap, securityProtocol, port: 0 } });
    const portInput = screen.getByPlaceholderText("389");
    fireEvent.change(portInput, { target: { value: port } });
    expect(secret).not.toBeRequired();
    expect(update()).toBeEnabled();
    fireEvent.change(portInput, { target: { value: "1389" } });
    expect(secret).toBeRequired();
  });

  test.each([
    ["OAuth2", IdentityProviderType.OAUTH2, { case: "oauth2Config", value: oauth2 }, oauth2.tokenUrl, "client"],
    ["OIDC", IdentityProviderType.OIDC, { case: "oidcConfig", value: oidc }, oidc.issuer, "client"],
    ["LDAP", IdentityProviderType.LDAP, { case: "ldapConfig", value: ldap }, ldap.host, "cn=bind"],
  ])("%s keeps the saved secret after an address change is undone", async (_, type, config, address, account) => {
    const secret = await openProvider(type, config);
    change(address, "https://other.example.com");
    fireEvent.change(secret, { target: { value: "new" } });
    change("https://other.example.com", address);
    fireEvent.change(secret, { target: { value: "" } });
    change(account, "another");
    expect(secret).toHaveAccessibleDescription("settings.sso.form.secret-keep-hint");
    expect(update()).toBeEnabled();
    expect(screen.getByRole("button", { name: "test" })).toBeEnabled();
  });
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
