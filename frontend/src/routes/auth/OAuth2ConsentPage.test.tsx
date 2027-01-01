import { fireEvent, waitFor, within } from "@testing-library/react";
import type { ReactElement, ReactNode } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { MCPSetting_Customized_Row } from "@/types/proto-es/v1/setting_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useAuthStore: vi.fn(),
  useAppStore: vi.fn(),
  useWorkspace: vi.fn(),
  useCurrentUser: vi.fn(() => ({ email: "dana@example.com" })),
  isLoggedIn: { value: true },
  isSaaSMode: { value: false },
  currentWorkspace: {
    value: { name: "workspaces/ws-1", title: "Acme Corp" } as
      | {
          name: string;
          title: string;
        }
      | undefined,
  },
  workspaceList: { value: [] as { name: string; title: string }[] },
  loadWorkspace: vi.fn(async () => {}),
  loadWorkspaceList: vi.fn(async () => {}),
  loadServerInfo: vi.fn(),
  refreshServerInfo: vi.fn(),
  switchWorkspace: vi.fn(async () => {}),
  routerReplace: vi.fn(),
  routerBack: vi.fn(),
  currentRoute: {
    value: {
      query: {} as Record<string, string>,
      fullPath: "/oauth2/consent?x=1",
    },
  },
  fetchImpl: vi.fn(),
  fetchProjectList: vi.fn(),
  defaultProject: { value: "" },
}));
mocks.useAuthStore.mockImplementation(() => ({
  get isLoggedIn() {
    return mocks.isLoggedIn.value;
  },
}));
mocks.useWorkspace.mockImplementation(() => mocks.currentWorkspace.value);
// The OAuth2 consent page selects discrete app-store slices via
// `useAppStore((state) => state.X)`. Resolve each selector against a
// mock state that exposes the workspace list (live via getter) plus
// the action mocks under test. `isSaaSMode` is now an app-store method.
mocks.useAppStore.mockImplementation((selector: (state: unknown) => unknown) =>
  selector({
    get workspaceList() {
      return mocks.workspaceList.value;
    },
    get serverInfo() {
      return { defaultProject: mocks.defaultProject.value };
    },
    isSaaSMode: () => mocks.isSaaSMode.value,
    isLoggedIn: () => mocks.isLoggedIn.value,
    loadWorkspace: mocks.loadWorkspace,
    loadWorkspaceList: mocks.loadWorkspaceList,
    loadServerInfo: mocks.loadServerInfo,
    refreshServerInfo: mocks.refreshServerInfo,
    switchWorkspace: mocks.switchWorkspace,
  })
);
vi.mock("@/hooks/useAppState", () => ({
  useWorkspace: mocks.useWorkspace,
  useCurrentUser: mocks.useCurrentUser,
}));

vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(mocks.useAppStore, {
    getState: () => ({ fetchProjectList: mocks.fetchProjectList }),
  }),
}));

vi.mock("@/stores", () => ({
  useAuthStore: mocks.useAuthStore,
  getCurrentUserV1: mocks.useCurrentUser,
}));

// Test-only Select stub: Base UI's Select renders its popup through a portal,
// which makes click-through-portal flows fragile in jsdom. We swap in a native
// <select> here so we can exercise the consent page's switch wiring directly.
// The real Select component is covered by its own tests.
vi.mock("@/components/ui/select", () => ({
  Select: ({
    value,
    onValueChange,
    children,
    disabled,
  }: {
    value: string;
    onValueChange?: (v: string) => void;
    children: ReactNode;
    disabled?: boolean;
  }) => (
    <select
      data-testid="workspace-select"
      value={value}
      disabled={disabled}
      onChange={(e) => onValueChange?.(e.target.value)}
    >
      {children}
    </select>
  ),
  SelectTrigger: ({ children }: { children: React.ReactNode }) => (
    <>{children}</>
  ),
  SelectValue: () => null,
  SelectContent: ({ children }: { children: React.ReactNode }) => (
    <>{children}</>
  ),
  SelectItem: ({ value, children }: { value: string; children: ReactNode }) => (
    <option value={value}>{children}</option>
  ),
}));

vi.mock("@/app/router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/app/router")>()),
  router: {
    replace: mocks.routerReplace,
    back: mocks.routerBack,
    currentRoute: mocks.currentRoute,
  },
}));

vi.mock("@/components/BytebaseLogo", () => ({
  BytebaseLogo: () => null,
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string, vars?: Record<string, unknown>) =>
      vars ? `${key}:${JSON.stringify(vars)}` : key,
  }),
  initReactI18next: { type: "3rdParty", init: () => {} },
}));

let OAuth2ConsentPage: typeof import("./OAuth2ConsentPage").OAuth2ConsentPage;

const renderIntoContainer = (element: ReactElement) => {
  // Attached, so accessible names resolve through aria-labelledby.
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  return {
    container,
    render: () => {
      act(() => {
        root.render(element);
      });
    },
    unmount: () =>
      act(() => {
        root.unmount();
        container.remove();
      }),
  };
};

const flushPromises = () =>
  act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.isLoggedIn.value = true;
  mocks.isSaaSMode.value = false;
  mocks.currentWorkspace.value = {
    name: "workspaces/ws-1",
    title: "Acme Corp",
  };
  mocks.workspaceList.value = [];
  mocks.defaultProject.value = "";
  mocks.currentRoute.value.query = {};
  mocks.currentRoute.value.fullPath = "/oauth2/consent";
  globalThis.fetch = mocks.fetchImpl as typeof fetch;
  mocks.fetchImpl.mockReset();
  mocks.fetchProjectList.mockReset();
  mocks.fetchProjectList.mockResolvedValue({ projects: [], nextPageToken: "" });
  // Default: a served read-only ceiling, the page's ordinary case. Allow
  // renders only under one, so a failing default would leave every test that
  // is not about the ceiling asserting against the undisclosed card.
  const serverInfo = { mcpSetting: { capability: 3 } };
  mocks.loadServerInfo.mockResolvedValue(serverInfo);
  mocks.refreshServerInfo.mockResolvedValue(serverInfo);
  ({ OAuth2ConsentPage } = await import("./OAuth2ConsentPage"));
});

describe("OAuth2ConsentPage", () => {
  test("redirects to signin when user is not logged in", async () => {
    mocks.isLoggedIn.value = false;
    mocks.currentRoute.value.fullPath = "/oauth2/consent?client_id=abc";
    const { render, unmount } = renderIntoContainer(<OAuth2ConsentPage />);
    render();
    await flushPromises();
    expect(mocks.routerReplace).toHaveBeenCalledWith({
      name: "auth.signin",
      query: { redirect: "/oauth2/consent?client_id=abc" },
    });
    unmount();
  });

  test("renders error when required params are missing", async () => {
    mocks.currentRoute.value.query = { client_id: "abc" };
    const { container, render, unmount } = renderIntoContainer(
      <OAuth2ConsentPage />
    );
    render();
    await flushPromises();
    const error = container.querySelector('[role="alert"]');
    expect(error).toHaveTextContent("oauth2.consent.error-missing-params");
    expect(error?.querySelector('[data-slot="alert-footer"] button')).toHaveTextContent("common.go-back");
    unmount();
  });

  test("fetches client info and renders consent form", async () => {
    mocks.currentRoute.value.query = {
      client_id: "c1",
      redirect_uri: "https://app/callback",
      state: "s",
      code_challenge: "ch",
      code_challenge_method: "S256",
    };
    mocks.fetchImpl.mockResolvedValue({
      ok: true,
      json: async () => ({ client_name: "Acme" }),
    });
    const { container, render, unmount } = renderIntoContainer(
      <OAuth2ConsentPage />
    );
    render();
    await flushPromises();
    expect(mocks.fetchImpl).toHaveBeenCalledWith("/api/oauth2/clients/c1");
    expect(container.textContent).toContain("Acme");
    expect(container.querySelector('form[method="POST"]')).not.toBeNull();
    const hiddenClientId = container.querySelector<HTMLInputElement>(
      'input[name="client_id"]'
    );
    expect(hiddenClientId?.value).toBe("c1");
    unmount();
  });

  test.each([
    ["Claude Code (bytebase)", "Claude Code"],
    ["Claude via Bytebase MCP", "Claude Desktop"],
    ["claude-ai via Bytebase MCP", "Claude Desktop"],
    ["Cursor via Bytebase MCP", "Cursor via Bytebase MCP"],
    ["Claude Code", "Claude Code"],
    ["Claude Codex (bytebase)", "Claude Codex (bytebase)"],
    ["Not Claude Code (bytebase)", "Not Claude Code (bytebase)"],
    ["Google Antigravity", "Google Antigravity"],
    [" ", "c1"],
  ])("titles the card with the client registered as %s: %s", async (registered, shown) => {
    mocks.currentRoute.value.query = {
      client_id: "c1",
      redirect_uri: "https://app/callback",
      code_challenge: "ch",
      code_challenge_method: "S256",
    };
    mocks.fetchImpl.mockResolvedValue({
      ok: true,
      json: async () => ({ client_name: registered }),
    });
    const { container, render, unmount } = renderIntoContainer(
      <OAuth2ConsentPage />
    );
    render();
    await flushPromises();
    expect(within(container).getByRole("heading", { level: 1 })).toHaveTextContent(
      `oauth2.consent.title:{"clientName":"${shown}"}`,
      { normalizeWhitespace: false }
    );
    unmount();
  });

  test("once approved, posts allow and takes no second answer until the person comes back", async () => {
    const { container, unmount } = await renderConsent(4);
    const buttons = () =>
      ["oauth2.consent.allow-access", "common.cancel"].map(
        (name) =>
          within(container).getByRole<HTMLButtonElement>("button", { name })
            .disabled
      );
    const form = container.querySelector<HTMLFormElement>('form[method="POST"]')!;
    expect(new FormData(form).getAll("action")).toEqual(["allow"]);
    act(() => {
      form.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    });
    expect(buttons()).toEqual([true, true]);
    expect(new FormData(form).getAll("action")).toEqual(["allow"]);
    act(() => {
      window.dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true }));
    });
    expect(buttons()).toEqual([false, false]);
    unmount();
  });

  // D10: a sign-in that returns to a company's own site is that company's,
  // whatever name was registered.
  test.each([
    ["https://claude.ai/api/mcp/auth_callback", "Claude"],
    ["https://chatgpt.com/connector/oauth/abc", "ChatGPT"],
    ["https://www.cursor.com/agents/mcp/oauth/callback", "Cursor"],
    ["https://antigravity.google/oauth-callback", "Google Antigravity"],
    ["https://vscode.dev/redirect", "VS Code"],
    ["https://insiders.vscode.dev/redirect", "VS Code"],
  ])("a sign-in returning to %s is named %s, with no name line", async (redirectUri, shown) => {
    const { container, unmount } = await renderConsent(4, { redirect_uri: redirectUri });
    expect(within(container).getByRole("heading", { level: 1 })).toHaveTextContent(
      `oauth2.consent.title:{"clientName":"${shown}"}`
    );
    expect(within(container).queryByTestId("oauth2-consent-name-line")).toBeNull();
    expect(container.textContent?.replaceAll("Acme Corp", "")).not.toContain("Acme");
    unmount();
  });

  test.each([
    "http://localhost:33418/callback",
    "http://127.0.0.1:33418/",
    "http://[::1]:33418/",
    "cursor://anysphere.cursor-mcp/oauth/callback",
    "vscode://vscode.github-authentication",
    "https://example.com/callback",
    "http://claude.ai/api/mcp/auth_callback",
    "https://claude.ai:8443/api/mcp/auth_callback",
    "https://claude.ai.example.com/api/mcp/auth_callback",
    "https://claude.ai@example.com/api/mcp/auth_callback",
    "not a url",
  ])("a sign-in returning to %s shows the registered name and the name line", async (redirectUri) => {
    const { container, unmount } = await renderConsent(4, { redirect_uri: redirectUri });
    expect(within(container).getByRole("heading", { level: 1 })).toHaveTextContent(
      'oauth2.consent.title:{"clientName":"Acme"}'
    );
    expect(within(container).getByTestId("oauth2-consent-name-line")).toHaveTextContent("Acme");
    unmount();
  });

  test("names the client in the title and the name line only, and keeps the buttons' labels", async () => {
    const { container, unmount } = await renderWithCeiling({ capability: 4 });
    expect(container.textContent).not.toContain("oauth2.consent.description");
    // "Acme Corp" is the workspace; the client is "Acme".
    expect(container.textContent?.replaceAll("Acme Corp", "").split("Acme")).toHaveLength(3);
    expect(within(container).getByRole("heading", { level: 1 })).toHaveTextContent("Acme");
    expect(container.querySelector('button[type="submit"]')).toHaveTextContent(
      /^oauth2\.consent\.allow-access$/
    );
    expect(within(container).getByRole("button", { name: "common.cancel" })).toHaveTextContent(
      /^common\.cancel$/
    );
    unmount();
  });

  test("renders error when client lookup fails", async () => {
    mocks.currentRoute.value.query = {
      client_id: "c1",
      redirect_uri: "https://app/callback",
      state: "s",
      code_challenge: "ch",
      code_challenge_method: "S256",
    };
    mocks.fetchImpl.mockResolvedValue({
      ok: false,
      json: async () => ({ error_description: "client unknown" }),
    });
    const { container, render, unmount } = renderIntoContainer(
      <OAuth2ConsentPage />
    );
    render();
    await flushPromises();
    expect(container.textContent).toContain("client unknown");
    unmount();
  });

  test("shows current workspace title on the consent card", async () => {
    mocks.currentRoute.value.query = {
      client_id: "c1",
      redirect_uri: "https://app/callback",
      state: "s",
      code_challenge: "ch",
      code_challenge_method: "S256",
    };
    mocks.fetchImpl.mockResolvedValue({
      ok: true,
      json: async () => ({ client_name: "Acme" }),
    });
    const { container, render, unmount } = renderIntoContainer(
      <OAuth2ConsentPage />
    );
    render();
    await flushPromises();
    expect(container.textContent).toContain("oauth2.consent.workspace-label");
    expect(container.textContent).toContain("Acme Corp");
    // Self-hosted (default in this test) does NOT prefetch the workspace list.
    expect(mocks.loadWorkspaceList).not.toHaveBeenCalled();
    unmount();
  });

  test("prefetches workspace list and shows picker on SaaS with multiple workspaces", async () => {
    mocks.isSaaSMode.value = true;
    mocks.workspaceList.value = [
      { name: "workspaces/ws-1", title: "Acme Corp" },
      { name: "workspaces/ws-2", title: "Side Project" },
    ];
    mocks.currentRoute.value.query = {
      client_id: "c1",
      redirect_uri: "https://app/callback",
      state: "s",
      code_challenge: "ch",
      code_challenge_method: "S256",
    };
    mocks.fetchImpl.mockResolvedValue({
      ok: true,
      json: async () => ({ client_name: "Acme" }),
    });
    const { container, render, unmount } = renderIntoContainer(
      <OAuth2ConsentPage />
    );
    render();
    await flushPromises();
    expect(mocks.loadWorkspaceList).toHaveBeenCalledTimes(1);
    // Picker trigger renders the current workspace title.
    expect(container.textContent).toContain("Acme Corp");
    unmount();
  });

  test("picking a different workspace calls SwitchWorkspace and reloads", async () => {
    mocks.isSaaSMode.value = true;
    mocks.workspaceList.value = [
      { name: "workspaces/ws-1", title: "Acme Corp" },
      { name: "workspaces/ws-2", title: "Side Project" },
    ];
    mocks.currentRoute.value.query = {
      client_id: "c1",
      redirect_uri: "https://app/callback",
      state: "s",
      code_challenge: "ch",
      code_challenge_method: "S256",
    };
    mocks.fetchImpl.mockResolvedValue({
      ok: true,
      json: async () => ({ client_name: "Acme" }),
    });

    // Stub globalThis.location.reload so the test doesn't actually navigate.
    // window === globalThis in jsdom, so this also stubs the value the
    // component reads via globalThis.location.reload().
    const reload = vi.fn();
    Object.defineProperty(globalThis, "location", {
      writable: true,
      value: { ...globalThis.location, reload },
    });

    const { container, render, unmount } = renderIntoContainer(
      <OAuth2ConsentPage />
    );
    render();
    await flushPromises();

    const select = container.querySelector<HTMLSelectElement>(
      'select[data-testid="workspace-select"]'
    );
    expect(select).not.toBeNull();
    expect(select?.value).toBe("workspaces/ws-1");

    await act(async () => {
      select!.value = "workspaces/ws-2";
      select!.dispatchEvent(new Event("change", { bubbles: true }));
      await Promise.resolve();
    });
    await flushPromises();

    // Verifies the consent page calls the workspace store's
    // *withoutRedirect* variant, which posts on the store's own channel —
    // crucially, that variant does NOT fire the store's onmessage handler
    // in this tab, so we don't race-redirect to the landing page and lose
    // the OAuth query params.
    expect(mocks.switchWorkspace).toHaveBeenCalledTimes(1);
    expect(mocks.switchWorkspace).toHaveBeenCalledWith(
      "workspaces/ws-2",
      false
    );
    expect(reload).toHaveBeenCalledTimes(1);
    unmount();
  });

  test("picking the same workspace is a no-op", async () => {
    mocks.isSaaSMode.value = true;
    mocks.workspaceList.value = [
      { name: "workspaces/ws-1", title: "Acme Corp" },
      { name: "workspaces/ws-2", title: "Side Project" },
    ];
    mocks.currentRoute.value.query = {
      client_id: "c1",
      redirect_uri: "https://app/callback",
      state: "s",
      code_challenge: "ch",
      code_challenge_method: "S256",
    };
    mocks.fetchImpl.mockResolvedValue({
      ok: true,
      json: async () => ({ client_name: "Acme" }),
    });
    const { container, render, unmount } = renderIntoContainer(
      <OAuth2ConsentPage />
    );
    render();
    await flushPromises();

    const select = container.querySelector<HTMLSelectElement>(
      'select[data-testid="workspace-select"]'
    );
    await act(async () => {
      // Re-dispatching the same value should not trigger a switch.
      select!.dispatchEvent(new Event("change", { bubbles: true }));
      await Promise.resolve();
    });
    expect(mocks.switchWorkspace).not.toHaveBeenCalled();
    unmount();
  });

  test("deny creates a programmatic form and submits it", async () => {
    mocks.currentRoute.value.query = {
      client_id: "c1",
      redirect_uri: "https://app/callback",
      state: "s",
      code_challenge: "ch",
      code_challenge_method: "S256",
    };
    mocks.fetchImpl.mockResolvedValue({
      ok: true,
      json: async () => ({ client_name: "Acme" }),
    });
    const { container, render, unmount } = renderIntoContainer(
      <OAuth2ConsentPage />
    );
    render();
    await flushPromises();
    const denyBtn = Array.from(
      container.querySelectorAll<HTMLButtonElement>("button")
    ).find((b) => b.textContent === "common.cancel");
    expect(denyBtn).toBeDefined();
    const submitSpy = vi
      .spyOn(HTMLFormElement.prototype, "submit")
      .mockImplementation(() => {});
    act(() => {
      denyBtn?.click();
    });
    expect(submitSpy).toHaveBeenCalledTimes(1);
    submitSpy.mockRestore();
    unmount();
  });

  // The consent page is the only hop between /authorize's validation of
  // `resource`/`scope` and the POST that persists them. Dropping either one
  // silently unbinds the grant, and the allow and deny paths build their field
  // lists separately, so both are asserted.
  test("forwards resource and scope on both the allow and deny paths", async () => {
    mocks.currentRoute.value.query = {
      client_id: "c1",
      redirect_uri: "https://app/callback",
      state: "s",
      code_challenge: "ch",
      code_challenge_method: "S256",
      resource: "https://bb.example.com/mcp",
      scope: "mcp:read-only",
    };
    mocks.fetchImpl.mockResolvedValue({
      ok: true,
      json: async () => ({ client_name: "Acme" }),
    });
    const { container, render, unmount } = renderIntoContainer(
      <OAuth2ConsentPage />
    );
    render();
    await flushPromises();

    const allowForm = container.querySelector<HTMLFormElement>(
      'form[method="POST"]'
    );
    expect(
      allowForm?.querySelector<HTMLInputElement>('input[name="resource"]')?.value
    ).toBe("https://bb.example.com/mcp");
    expect(
      allowForm?.querySelector<HTMLInputElement>('input[name="scope"]')?.value
    ).toBe("mcp:read-only");

    const denyBtn = Array.from(
      container.querySelectorAll<HTMLButtonElement>("button")
    ).find((b) => b.textContent === "common.cancel");
    let denyFields: Record<string, string> = {};
    const submitSpy = vi
      .spyOn(HTMLFormElement.prototype, "submit")
      .mockImplementation(function (this: HTMLFormElement) {
        denyFields = Object.fromEntries(
          Array.from(this.querySelectorAll("input")).map((i) => [
            i.name,
            i.value,
          ])
        );
      });
    act(() => {
      denyBtn?.click();
    });
    expect(denyFields.resource).toBe("https://bb.example.com/mcp");
    expect(denyFields.scope).toBe("mcp:read-only");
    submitSpy.mockRestore();
    unmount();
  });

  // The ceiling states. The same ceiling refuses the POST server-side, so what
  // these pin is that the page says the same thing first — including the one
  // state where there is nothing to approve.
  const consentQuery = () => ({
    client_id: "c1",
    redirect_uri: "https://app/callback",
    state: "s",
    code_challenge: "ch",
    code_challenge_method: "S256",
  });

  const renderWithCeiling = async (setting: Record<string, unknown>) => {
    mocks.currentRoute.value.query = consentQuery();
    mocks.fetchImpl.mockResolvedValue({
      ok: true,
      json: async () => ({ client_name: "Acme" }),
    });
    mocks.refreshServerInfo.mockResolvedValue({ mcpSetting: setting });
    const handle = renderIntoContainer(<OAuth2ConsentPage />);
    handle.render();
    await flushPromises();
    return handle;
  };

  test("refreshes the ceiling before presenting consent", async () => {
    mocks.currentRoute.value.query = consentQuery();
    mocks.fetchImpl.mockResolvedValue({
      ok: true,
      json: async () => ({ client_name: "Acme" }),
    });
    mocks.loadServerInfo.mockResolvedValue({ mcpSetting: { capability: 3 } });
    mocks.refreshServerInfo.mockResolvedValue({ mcpSetting: { capability: 4 } });

    const { container, render, unmount } = renderIntoContainer(
      <OAuth2ConsentPage />
    );
    render();
    await flushPromises();

    expect(mocks.refreshServerInfo).toHaveBeenCalledOnce();
    expect(mocks.loadServerInfo).not.toHaveBeenCalled();
    expect(within(container).getByRole("radiogroup")).toBeInTheDocument();
    unmount();
  });

  // Codex, #21237: the !response.ok branch returned, its sibling catch did not.
  // The render checks loading before error, so a failed client lookup sat
  // behind the spinner until an optional policy request it no longer needed
  // finally settled.
  test("a failed client lookup shows its error without waiting on the policy", async () => {
    mocks.currentRoute.value.query = consentQuery();
    mocks.fetchImpl.mockRejectedValue(new Error("network down"));
    const handle = renderIntoContainer(<OAuth2ConsentPage />);
    handle.render();
    await flushPromises();

    expect(handle.container.textContent).toContain(
      "oauth2.consent.error-load-failed"
    );
    expect(handle.container.querySelector(".animate-spin")).toBeNull();
    handle.unmount();
  });

  const renderConsent = async (
    capability: number,
    query: Record<string, string> = {},
    customized?: { allowedRows: MCPSetting_Customized_Row[] }
  ) => {
    mocks.currentRoute.value.query = { ...consentQuery(), ...query };
    mocks.fetchImpl.mockResolvedValue({
      ok: true,
      json: async () => ({ client_name: "Acme" }),
    });
    mocks.refreshServerInfo.mockResolvedValue({ mcpSetting: { capability, customized } });
    const handle = renderIntoContainer(<OAuth2ConsentPage />);
    handle.render();
    await flushPromises();
    return handle;
  };

  const postedScope = (container: HTMLElement) =>
    container
      .querySelector('form[method="POST"]')
      ?.querySelector<HTMLInputElement>('input[name="scope"]')?.value;

  const pick = (container: HTMLElement, title: string) => {
    const option = within(container).getByRole("radio", { name: new RegExp(title) });
    act(() => option.click());
  };

  const READ_WRITE = "oauth2.consent.mcp.permission.read-write.title";
  const READ_ONLY = "oauth2.consent.mcp.permission.read-only.title";

  // D13: the choice is offered only where the workspace serves writes and the
  // client did not ask for reads alone. D14: the page posts what it showed.
  test.each([
    ["no scope", {}],
    ["mcp:read-write", { scope: "mcp:read-write" }],
    ["both modes", { scope: "mcp:read-only mcp:read-write" }],
  ])("a Read-write workspace offers the choice when the client asked for %s, Read and write first", async (_name, query) => {
    const { container, unmount } = await renderConsent(4, query);
    expect(within(container).getAllByRole("radio")).toHaveLength(2);
    expect(within(container).getByRole("radio", { name: new RegExp(READ_WRITE) })).toHaveAttribute(
      "aria-checked",
      "true"
    );
    expect(container.textContent).toContain("oauth2.consent.mcp.permission.read-only.description");
    expect(container.textContent).toContain("oauth2.consent.mcp.permission.read-write.description");
    expect(postedScope(container)).toBe("mcp:read-write");
    unmount();
  });

  test.each([
    ["a Read-write workspace whose client asked for mcp:read-only", 4, { scope: "mcp:read-only" }],
    ["a Read-only workspace", 3, { scope: "mcp:read-write" }],
    ["a Read-only workspace whose client sent no scope", 3, {}],
  ])("%s shows Read only with no choice, and posts it", async (_name, capability, query) => {
    const { container, unmount } = await renderConsent(capability, query);
    expect(within(container).queryByRole("radiogroup")).toBeNull();
    expect(container.textContent).toContain("oauth2.consent.mcp.permission.label");
    expect(container.textContent).toContain(READ_ONLY);
    expect(container.textContent).not.toContain(READ_WRITE);
    expect(postedScope(container)).toBe("mcp:read-only");
    unmount();
  });

  test("picking Read only posts it, and the count and caution follow", async () => {
    const { container, unmount } = await renderConsent(4);
    expect(container.textContent).toContain('oauth2.consent.mcp.full-list-all:{"total":25}');
    expect(container.textContent).toContain("oauth2.consent.mcp.write-caution");

    pick(container, READ_ONLY);
    expect(postedScope(container)).toBe("mcp:read-only");
    expect(container.textContent).toContain(
      'oauth2.consent.mcp.full-list-some:{"count":6,"total":25}'
    );
    expect(container.textContent).not.toContain("oauth2.consent.mcp.write-caution");

    pick(container, READ_WRITE);
    expect(postedScope(container)).toBe("mcp:read-write");
    expect(container.textContent).toContain("oauth2.consent.mcp.write-caution");
    unmount();
  });

  // The consent page table of docs/design/mcp-customized-mode.md.
  describe("a Customized workspace", () => {
    const { READ_WORKSPACE, READ_SCHEMAS, READ_CHANGES, RUN_READ_ONLY_QUERIES, RUN_DML_DDL, PROPOSE_CHANGES, ROLL_OUT_CHANGES, MANAGE_SERVICE_ACCOUNTS, MANAGE_USERS, MANAGE_CUSTOM_ROLES, MANAGE_SIGN_IN } =
      MCPSetting_Customized_Row;
    const renderCustomized = async (
      allowedRows: MCPSetting_Customized_Row[],
      query: Record<string, string> = {}
    ) => {
      const handle = await renderConsent(6, query, { allowedRows });
      return { ...handle, text: () => handle.container.textContent ?? "" };
    };
    const count = (n: number) => `oauth2.consent.mcp.full-list-some:{"count":${n},"total":25}`;
    const CAUTION = "oauth2.consent.mcp.write-caution";

    test("with a write row, offers the choice and counts what each permission allows", async () => {
      const { container, text, unmount } = await renderCustomized([
        READ_WORKSPACE,
        READ_SCHEMAS,
        READ_CHANGES,
        PROPOSE_CHANGES,
      ]);
      expect(within(container).getByRole("radio", { name: new RegExp(READ_WRITE) })).toHaveAttribute(
        "aria-checked",
        "true"
      );
      expect(postedScope(container)).toBe("mcp:read-write");
      expect(text()).toContain(count(4));

      pick(container, READ_ONLY);
      expect(postedScope(container)).toBe("mcp:read-only");
      expect(text()).toContain(count(3));
      expect(text()).not.toContain(CAUTION);
      unmount();
    });

    test("with read rows only, shows Read only with no choice, and posts it", async () => {
      const { container, text, unmount } = await renderCustomized([READ_WORKSPACE, READ_SCHEMAS, READ_CHANGES], {
        scope: "mcp:read-write",
      });
      expect(within(container).queryByRole("radiogroup")).toBeNull();
      expect(text()).toContain(READ_ONLY);
      expect(text()).toContain(count(3));
      expect(postedScope(container)).toBe("mcp:read-only");
      expect(text()).not.toContain(CAUTION);
      unmount();
    });

    test("a client that asked for reads gets the read rows and no choice", async () => {
      const { container, text, unmount } = await renderCustomized([READ_WORKSPACE, PROPOSE_CHANGES], {
        scope: "mcp:read-only",
      });
      expect(within(container).queryByRole("radiogroup")).toBeNull();
      expect(text()).toContain(count(1));
      unmount();
    });

    test.each([
      ["no row", []],
      ["a row this page does not know", [READ_WORKSPACE, 999 as MCPSetting_Customized_Row]],
    ])("with %s, offers no grant", async (_name, rows) => {
      const { container, unmount } = await renderCustomized(rows);
      expect(within(container).queryByRole("button", { name: "oauth2.consent.allow-access" })).toBeNull();
      expect(postedScope(container)).toBeUndefined();
      unmount();
    });

    test("never says the mode is Customized", async () => {
      const { text, unmount } = await renderCustomized([READ_WORKSPACE, PROPOSE_CHANGES]);
      expect(text()).not.toContain("customized");
      unmount();
    });

    test.each([
      ["proposing alone", [PROPOSE_CHANGES], "changes", null],
      ["managing users", [MANAGE_USERS], "changes-identity", null],
      ["service accounts", [MANAGE_SERVICE_ACCOUNTS], "changes-identity", null],
      ["custom roles", [MANAGE_CUSTOM_ROLES], "changes-identity", null],
      ["sign-in", [MANAGE_SIGN_IN], "changes-identity", null],
      ["DML and DDL", [RUN_READ_ONLY_QUERIES, RUN_DML_DDL], "changes", "unasked-queries"],
      ["rollouts", [READ_CHANGES, ROLL_OUT_CHANGES], "changes", "unasked-rollouts"],
      ["rollouts of plans it may not read", [ROLL_OUT_CHANGES], "changes", null],
      ["DML and DDL with no query to carry it", [RUN_DML_DDL, READ_CHANGES, ROLL_OUT_CHANGES], "changes", "unasked-rollouts"],
      ["both, and users", [RUN_READ_ONLY_QUERIES, RUN_DML_DDL, READ_CHANGES, ROLL_OUT_CHANGES, MANAGE_USERS], "changes-identity", "unasked-both"],
    ])("the caution for %s names only what is allowed", async (_name, rows, changes, unasked) => {
      const { container, unmount } = await renderCustomized([READ_WORKSPACE, ...rows]);
      const vars = { changes: `${CAUTION}.${changes}`, unasked: `${CAUTION}.${unasked}` };
      expect(container.querySelector('form [role="alert"]')?.textContent).toBe(
        unasked
          ? `${CAUTION}.text:${JSON.stringify(vars)}`
          : `${CAUTION}.text-asked:${JSON.stringify({ changes: vars.changes })}`
      );
      unmount();
    });
  });

  // The permission states the choice, and the list below it the detail.
  test("the page has no summary between the permission and the list", async () => {
    const { container, unmount } = await renderConsent(4);
    expect(
      within(container).getAllByRole("heading", { level: 2 }).map((node) => node.textContent)
    ).toEqual(["oauth2.consent.mcp.permission.label"]);
    unmount();
  });

  test("the capability list is folded, and opens to what the chosen permission allows", async () => {
    const { container, unmount } = await renderConsent(4);
    pick(container, READ_ONLY);
    const toggle = within(container).getByRole("button", { name: /oauth2\.consent\.mcp\.full-list/ });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(container.textContent).not.toContain("settings.mcp.ladder.row.read-schemas.title");

    act(() => toggle.click());
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    const marks = (mark: "allowed" | "refused") =>
      [...container.querySelectorAll("li")].filter((item) =>
        item.textContent?.includes(`settings.mcp.ladder.mark.${mark}`)
      ).length;
    const groups = () =>
      [...container.querySelectorAll("h3")]
        .map((node) => node.textContent ?? "")
        .filter((text) => text.includes("settings.mcp.ladder."));
    const readGroups = [
      'settings.mcp.ladder.group.databases settings.mcp.ladder.count:{"allowed":2,"total":5}',
      'settings.mcp.ladder.group.changes settings.mcp.ladder.count:{"allowed":1,"total":6}',
      'settings.mcp.ladder.group.workspace settings.mcp.ladder.count:{"allowed":3,"total":14}',
    ];
    expect([marks("allowed"), marks("refused")]).toEqual([6, 0]);
    expect(groups()).toEqual(readGroups);

    // What Read only gives up counts as not allowed, with what no mode serves.
    act(() =>
      within(container)
        .getByRole("switch", { name: 'settings.mcp.ladder.show-refused:{"refused":19}' })
        .click()
    );
    expect([marks("allowed"), marks("refused")]).toEqual([6, 20]);
    expect(groups()).toEqual([...readGroups, "settings.mcp.ladder.floor.title"]);

    pick(container, READ_WRITE);
    expect([marks("allowed"), marks("refused")]).toEqual([25, 0]);
    expect(within(container).queryByRole("switch", { name: /show-/ })).toBeNull();
    unmount();
  });

  describe("projects (D18)", () => {
    const P = "oauth2.consent.mcp.projects";
    const S = "settings.mcp.policy.projects";
    const project = (id: string, title = id.toUpperCase()) => ({ name: `projects/${id}`, title });
    const listOf = (...projects: { name: string; title: string }[]) =>
      mocks.fetchProjectList.mockResolvedValue({ projects, nextPageToken: "" });
    const toggleOf = (container: HTMLElement) =>
      within(container).getByRole("button", { name: /^common\.projects/ });
    const click = async (element: HTMLElement) => {
      act(() => element.click());
      await flushPromises();
    };
    const open = (container: HTMLElement) => click(toggleOf(container));
    const allSwitch = (container: HTMLElement) => within(container).getByRole("switch");
    const openPanel = (container: HTMLElement) => click(within(container).getByRole("button", { name: `${S}.add` }));
    // The panel is mounted outside the page.
    const box = (title: string) => within(document.body).getByRole("checkbox", { name: new RegExp(`^${title}`) });
    const removeOf = (container: HTMLElement, title: string) =>
      within(container).getByRole("button", { name: `${S}.remove:${JSON.stringify({ project: title })}` });
    const posted = (container: HTMLElement) =>
      [...container.querySelectorAll<HTMLInputElement>('form input[name="project"]')].map((input) => input.value);
    const postedScope = (container: HTMLElement) =>
      container.querySelector<HTMLInputElement>('form input[name="scope"]')?.value;
    const allowOf = (container: HTMLElement) =>
      within(container).getByRole("button", { name: "oauth2.consent.allow-access" });

    test.each([
      { row: "READ_POLICIES", line: "switch-off" },
      { row: "MANAGE_USERS", line: "switch-off" },
      { row: "MANAGE_SERVICE_ACCOUNTS", line: "switch-off" },
      { row: "PROPOSE_CHANGES", line: "switch-off-projects" },
    ] as const)("under Customized, says a project limit leaves settings open only where they are allowed: $row", async ({ row, line }) => {
      listOf(project("a"));
      const { READ_WORKSPACE, [row]: on } = MCPSetting_Customized_Row;
      const { container, unmount } = await renderConsent(6, {}, { allowedRows: [READ_WORKSPACE, on] });
      await open(container);
      await click(allSwitch(container));
      expect(allSwitch(container)).toHaveAccessibleDescription(`${P}.${line}`);
      unmount();
    });

    test("is closed on load, says all available, posts no project and reads none", async () => {
      const { container, unmount } = await renderConsent(4);
      expect(toggleOf(container)).toHaveAttribute("aria-expanded", "false");
      expect(toggleOf(container)).toHaveTextContent(`${P}.all`);
      expect(posted(container)).toEqual([]);
      expect(postedScope(container)).toBe("mcp:read-write");
      expect(allowOf(container)).toBeEnabled();
      expect(mocks.fetchProjectList).not.toHaveBeenCalled();
      unmount();
    });

    test("opens to the names of the projects MCP may reach, with nothing to pick", async () => {
      listOf(project("a"), project("b"));
      const { container, unmount } = await renderConsent(3);
      await open(container);
      expect(mocks.fetchProjectList.mock.calls[0][0]).toMatchObject({
        mcpOnly: true,
        filter: { state: 1, excludeDefault: false },
      });
      expect(allSwitch(container)).toHaveAttribute("aria-checked", "true");
      expect(allSwitch(container)).toHaveAccessibleName(`${P}.switch`);
      expect(allSwitch(container)).toHaveAccessibleDescription(`${P}.switch-on`);
      expect(within(container).getByText("A")).toBeInTheDocument();
      expect(within(container).getByText("B")).toBeInTheDocument();
      expect(within(container).queryByRole("button", { name: `${S}.add` })).toBeNull();
      unmount();
    });

    test("holds the connection to what is picked, and the toggle says it", async () => {
      listOf(project("a"), project("b"));
      const { container, unmount } = await renderConsent(4);
      await open(container);
      await click(allSwitch(container));
      expect(allSwitch(container)).toHaveAccessibleDescription(`${P}.switch-off`);
      expect(toggleOf(container)).toHaveTextContent(`${P}.none-picked`);
      expect(allowOf(container)).toBeDisabled();
      expect(allowOf(container)).toHaveAccessibleDescription(new RegExp(`${P}\\.none-picked`));

      await openPanel(container);
      await click(box("B"));
      expect(toggleOf(container)).toHaveTextContent(/^common\.projectsB$/);
      expect(posted(container)).toEqual(["projects/b"]);
      expect(postedScope(container)).toBe("mcp:read-write mcp:selected-projects");
      expect(allowOf(container)).toBeEnabled();

      await click(box("A"));
      expect(toggleOf(container)).toHaveTextContent('settings.mcp.policy.projects.some:{"count":2}');
      expect(posted(container)).toEqual(["projects/b", "projects/a"]);

      await click(box("B"));
      expect(posted(container)).toEqual(["projects/a"]);

      await click(allSwitch(container));
      expect(toggleOf(container)).toHaveTextContent(`${P}.all`);
      expect(posted(container)).toEqual([]);
      expect(postedScope(container)).toBe("mcp:read-write");
      unmount();
    });

    test("keeps the picks when the row is closed", async () => {
      listOf(project("a"));
      const { container, unmount } = await renderConsent(4);
      await open(container);
      await click(allSwitch(container));
      await openPanel(container);
      await click(box("A"));
      await click(toggleOf(container));
      expect(posted(container)).toEqual(["projects/a"]);
      await open(container);
      expect(removeOf(container, "A")).toBeInTheDocument();
      unmount();
    });

    test("shows every project it posts, whatever the panel lists, and each can be removed", async () => {
      listOf(project("a"), project("b"));
      const { container, unmount } = await renderConsent(4);
      await open(container);
      await click(allSwitch(container));
      await openPanel(container);
      await click(box("A"));
      await click(box("B"));
      // The panel now lists neither, as after a search for something else.
      await openPanel(container);
      listOf(project("c"));
      await openPanel(container);
      expect(within(document.body).queryByRole("checkbox", { name: /^A/ })).toBeNull();
      expect(posted(container)).toEqual(["projects/a", "projects/b"]);
      expect(removeOf(container, "B")).toBeInTheDocument();
      await click(removeOf(container, "A"));
      expect(posted(container)).toEqual(["projects/b"]);
      await click(removeOf(container, "B"));
      expect(posted(container)).toEqual([]);
      expect(allowOf(container)).toBeDisabled();
      unmount();
    });

    test("names all the available projects after a search in the panel", async () => {
      const all = [project("a"), project("b")];
      let gate = Promise.resolve();
      mocks.fetchProjectList.mockImplementation(async ({ filter }: { filter: { query: string } }) => {
        await gate;
        return {
          projects: all.filter(({ title }) => title.includes(filter.query.toUpperCase())),
          nextPageToken: "",
        };
      });
      const { container, unmount } = await renderConsent(4);
      await open(container);
      await click(allSwitch(container));
      await openPanel(container);
      fireEvent.change(within(document.body).getByRole("textbox"), { target: { value: "a" } });
      await waitFor(() => expect(box("A")).toBeInTheDocument());
      await waitFor(() => expect(within(document.body).queryByRole("checkbox", { name: /^B/ })).toBeNull());

      let answer = () => {};
      gate = new Promise((resolve) => {
        answer = resolve;
      });
      await click(allSwitch(container));
      expect(within(container).queryByText("A")).toBeNull();
      await act(async () => answer());
      await flushPromises();
      expect(within(container).getByText("A")).toBeInTheDocument();
      expect(within(container).getByText("B")).toBeInTheDocument();
      unmount();
    });

    test("names a project with a blank title by its ID", async () => {
      listOf(project("untitled", " "));
      const { container, unmount } = await renderConsent(4);
      await open(container);
      expect(within(container).getByText("untitled")).toBeInTheDocument();
      await click(allSwitch(container));
      await openPanel(container);
      await click(box("untitled"));
      expect(toggleOf(container)).toHaveTextContent(/^common\.projectsuntitled$/);
      expect(removeOf(container, "untitled")).toBeInTheDocument();
      expect(within(container).getByRole("listitem")).toHaveTextContent("untitled");
      unmount();
    });

    test("puts the default project last, among the names and the picks", async () => {
      mocks.defaultProject.value = "projects/default";
      mocks.fetchProjectList.mockImplementation(async ({ filter }: { filter: { names?: string[] } }) => ({
        projects: filter.names ? [project("default", "Default")] : [project("a"), project("z")],
        nextPageToken: "",
      }));
      const { container, unmount } = await renderConsent(4);
      const listed = () =>
        within(within(container).getByRole("list", { name: "common.projects" }))
          .getAllByRole("listitem")
          .map((item) => item.textContent);
      await open(container);
      expect(listed()).toEqual(["A", "Z", "Default"]);
      await click(allSwitch(container));
      await openPanel(container);
      await click(box("Default"));
      await click(box("Z"));
      expect(listed()).toEqual(["Z", "Default"]);
      // In one row, so that no pick moves the button.
      const add = within(container).getByRole("button", { name: `${S}.add` });
      const list = within(container).getByRole("list", { name: "common.projects" });
      expect(add.compareDocumentPosition(list)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
      expect(list.parentElement).toContainElement(add);
      expect(list.parentElement).not.toContainElement(allSwitch(container));
      unmount();
    });

    test("names the default project when it is the only one available", async () => {
      mocks.defaultProject.value = "projects/default";
      mocks.fetchProjectList.mockImplementation(async ({ filter }: { filter: { names?: string[] } }) => ({
        projects: filter.names ? [project("default", "Default")] : [],
        nextPageToken: "",
      }));
      const { container, unmount } = await renderConsent(4);
      await open(container);
      expect(within(container).getByRole("listitem")).toHaveTextContent("Default");
      expect(container.textContent).not.toContain(`${S}.none-available`);
      unmount();
    });

    test("tells apart two picks with the same title", async () => {
      listOf(project("a", "Billing"), project("b", "Billing"), project("c"));
      const { container, unmount } = await renderConsent(4);
      await open(container);
      await click(allSwitch(container));
      await openPanel(container);
      const boxes = within(document.body).getAllByRole("checkbox");
      for (const checkbox of boxes) await click(checkbox);
      const labels = within(container).getByRole("list", {
        name: "common.projects",
      });
      expect(
        within(labels)
          .getAllByRole("listitem")
          .map((label) => label.textContent)
      ).toEqual(["Billing (a)", "Billing (b)", "C"]);
      await click(removeOf(container, "Billing (b)"));
      expect(posted(container)).toEqual(["projects/a", "projects/c"]);
      expect(removeOf(container, "Billing")).toBeInTheDocument();
      unmount();
    });

    test("stops at 50, the most the server takes", async () => {
      listOf(...Array.from({ length: 51 }, (_, i) => project(`p${i}`, `Project ${i}.`)));
      const { container, unmount } = await renderConsent(4);
      await open(container);
      await click(allSwitch(container));
      await openPanel(container);
      for (let i = 0; i < 49; i++) await click(box(`Project ${i}\\.`));
      expect(document.body.textContent).not.toContain(`${S}.limit`);
      expect(box("Project 50\\.")).not.toHaveAttribute("aria-disabled", "true");
      await click(box("Project 49\\."));
      expect(document.body.textContent).toContain(`${S}.limit:{"max":50}`);
      expect(box("Project 50\\.")).toHaveAttribute("aria-disabled", "true");
      expect(box("Project 0\\.")).not.toHaveAttribute("aria-disabled", "true");
      expect(posted(container)).toHaveLength(50);
      unmount();
    });

    test("says so when no project is available, and can still connect", async () => {
      const { container, unmount } = await renderConsent(4);
      await open(container);
      expect(container.textContent).toContain(`${S}.none-available`);
      expect(allowOf(container)).toBeEnabled();
      unmount();
    });

    test("a list that fails to load can be retried, and the switch still works", async () => {
      mocks.fetchProjectList.mockRejectedValueOnce(new Error("unavailable"));
      const { container, unmount } = await renderConsent(4);
      await open(container);
      expect(container.textContent).toContain(`${S}.load-failed`);
      expect(container.textContent).not.toContain(`${S}.none-available`);
      await click(allSwitch(container));
      expect(allSwitch(container)).toHaveAttribute("aria-checked", "false");
      mocks.fetchProjectList.mockRejectedValueOnce(new Error("unavailable"));
      await click(allSwitch(container));

      listOf(project("a"));
      await click(within(container).getByRole("button", { name: "common.retry" }));
      expect(container.textContent).not.toContain(`${S}.load-failed`);
      expect(within(container).getByText("A")).toBeInTheDocument();
      unmount();
    });

    test("loads the pages after the first", async () => {
      mocks.fetchProjectList
        .mockResolvedValueOnce({ projects: [project("a")], nextPageToken: "next" })
        .mockResolvedValueOnce({ projects: [project("b")], nextPageToken: "" });
      const { container, unmount } = await renderConsent(4);
      await open(container);
      await click(within(container).getByRole("button", { name: "common.load-more" }));
      expect(mocks.fetchProjectList.mock.calls[1][0]).toMatchObject({ mcpOnly: true, pageToken: "next" });
      expect(within(container).getByText("B")).toBeInTheDocument();
      expect(within(container).queryByRole("button", { name: "common.load-more" })).toBeNull();
      unmount();
    });
  });

  test("the header names the workspace and the signed-in account", async () => {
    const { container, unmount } = await renderConsent(4);
    const header = within(container).getByTestId("oauth2-consent-body").previousElementSibling;
    expect(header).toHaveTextContent("Acme Corp");
    expect(header).toHaveTextContent("oauth2.consent.account-label");
    expect(header).toHaveTextContent("dana@example.com");
    expect(header).not.toHaveTextContent("settings.mcp.policy.mode.");
    unmount();
  });

  test("the name line names the client, isolated, beside the buttons", async () => {
    const { container, unmount } = await renderConsent(4);
    const form = container.querySelector('form[method="POST"]') as HTMLElement;
    const line = within(form).getByTestId("oauth2-consent-name-line");
    expect(line).toHaveTextContent('oauth2.consent.mcp.unverified:{"clientName":"Acme"}');
    expect(line.querySelector("bdi")).toHaveTextContent(/^Acme$/);
    unmount();
  });

  test.each([
    ["read-only", 3],
    ["read-write", 4],
  ])("a %s card pins the caption, then the name line, with the buttons", async (_name, capability) => {
    const { container, unmount } = await renderConsent(capability);
    const text = container.querySelector('form[method="POST"]')?.textContent ?? "";
    const positions = [
      "oauth2.consent.mcp.caption",
      "Acme",
      "common.cancel",
      "oauth2.consent.allow-access",
    ].map((part) => text.indexOf(part));
    expect(positions).not.toContain(-1);
    expect(positions).toEqual([...positions].sort((a, b) => a - b));
    expect(container.textContent).not.toContain("settings.mcp.policy.bound");
    expect(container.textContent).not.toContain("settings.mcp.policy.audit");
    unmount();
  });

  test("the card reads who, where, permission, projects, list, caption, caution, name, then the answers", async () => {
    const { container, unmount } = await renderConsent(4);
    pick(container, READ_WRITE);
    const text = container.textContent ?? "";
    const positions = [
      "oauth2.consent.title",
      "Acme Corp",
      "dana@example.com",
      "oauth2.consent.mcp.permission.label",
      "common.projects",
      "oauth2.consent.mcp.full-list",
      "oauth2.consent.mcp.caption",
      "oauth2.consent.mcp.write-caution",
      "oauth2.consent.mcp.unverified",
      "common.cancel",
      "oauth2.consent.allow-access",
    ].map((part) => text.indexOf(part));
    expect(positions).not.toContain(-1);
    expect(positions).toEqual([...positions].sort((a, b) => a - b));
    unmount();
  });

  test("the caution moves with the buttons and describes Allow", async () => {
    const { container, unmount } = await renderConsent(4);
    pick(container, READ_WRITE);
    const form = container.querySelector('form[method="POST"]');
    const caution = form?.querySelector('[role="alert"]');
    expect(caution).toHaveTextContent("oauth2.consent.mcp.write-caution");
    expect(form?.querySelector('button[type="submit"]')).toHaveAttribute(
      "aria-describedby",
      caution?.id
    );
    unmount();
  });

  test("a read-only Allow is described by no caution", async () => {
    const { container, unmount } = await renderConsent(4);
    pick(container, READ_ONLY);
    expect(
      container.querySelector('button[type="submit"]')
    ).not.toHaveAttribute("aria-describedby");
    unmount();
  });

  test("the client's name is isolated from the title around it", async () => {
    const { container, unmount } = await renderWithCeiling({ capability: 3 });
    const heading = within(container).getByRole("heading", { level: 1 });
    expect(heading.querySelector("bdi")).toHaveTextContent(/^Acme$/);
    unmount();
  });

  // Codex, #21237: the disabled screen's only action was router.back(), so the
  // OAuth client sat waiting on a callback that never came. A deny POST returns
  // access_denied to the registered redirect_uri, which is the answer it is
  // blocked on.
  test("dismissing a disabled ceiling denies the request instead of going back", async () => {
    const { container, unmount } = await renderWithCeiling({ capability: 1 });

    const submitted: HTMLFormElement[] = [];
    const realSubmit = HTMLFormElement.prototype.submit;
    HTMLFormElement.prototype.submit = function submit(this: HTMLFormElement) {
      submitted.push(this);
    };
    try {
      const close = [...container.querySelectorAll("button")].find((b) =>
        b.textContent?.includes("common.close")
      );
      act(() => (close as HTMLButtonElement)?.click());
    } finally {
      HTMLFormElement.prototype.submit = realSubmit;
    }

    expect(mocks.routerBack).not.toHaveBeenCalled();
    expect(submitted).toHaveLength(1);
    const action = submitted[0].querySelector('input[name="action"]');
    expect((action as HTMLInputElement)?.value).toBe("deny");
    unmount();
  });

  // Codex, #21237: a SaaS user whose current workspace has MCP off could not
  // switch to one that permits it without abandoning the OAuth flow.
  test("the disabled screen keeps the workspace switcher and names the account", async () => {
    const { container, unmount } = await renderWithCeiling({ capability: 1 });
    expect(container.textContent).toContain("oauth2.consent.workspace-label");
    expect(container.textContent).toContain("dana@example.com");
    unmount();
  });

  test("a disabled ceiling offers nothing to approve", async () => {
    const { container, unmount } = await renderWithCeiling({ capability: 1 });
    expect(container.textContent).toContain("oauth2.consent.mcp.disabled.title");
    expect(container.textContent).toContain(
      "oauth2.consent.mcp.disabled.ask-admin"
    );
    // Nothing to approve and nothing to deny: the grant is not on offer.
    expect(container.textContent).not.toContain("oauth2.consent.allow-access");
    expect(container.textContent).not.toContain("common.cancel");
    unmount();
  });

  test("a disabled ceiling keeps Close and the ask-an-admin line in the footer", async () => {
    const { container, unmount } = await renderWithCeiling({ capability: 1 });
    const body = within(container).getByTestId("oauth2-consent-body");
    expect(body).toHaveTextContent("oauth2.consent.mcp.disabled.line.no-session");
    expect(body).toHaveTextContent("oauth2.consent.mcp.disabled.line.recorded");
    expect(body.previousElementSibling).toHaveTextContent(
      "oauth2.consent.mcp.disabled.policy-label"
    );
    const footer = body.nextElementSibling as HTMLElement;
    expect(footer).toContainElement(
      within(container).getByRole("button", { name: "common.close" })
    );
    expect(footer).toHaveTextContent("oauth2.consent.mcp.disabled.ask-admin");
    unmount();
  });

  // Failing closed here is load-bearing. The POST refuses a stored value
  // nothing resolves, but it refuses neither a transient failure nor a tier
  // this bundle is too old to name; in both, it reads the ceiling for itself,
  // succeeds, and issues a grant against a card that never named what it was
  // granting. A timeout arrives the same way: the client throws, and the page
  // cannot tell a deadline from a refusal.
  test("a failed policy read offers no grant and can be retried", async () => {
    mocks.currentRoute.value.query = consentQuery();
    mocks.fetchImpl.mockResolvedValue({
      ok: true,
      json: async () => ({ client_name: "Acme" }),
    });
    mocks.refreshServerInfo.mockResolvedValueOnce(undefined);

    const { container, render, unmount } = renderIntoContainer(
      <OAuth2ConsentPage />
    );
    render();
    await flushPromises();

    expect(container.textContent).toContain(
      "oauth2.consent.mcp.undisclosed.unknown.title"
    );
    // The hole: neither the grant button nor the form that carries it.
    expect(container.textContent).not.toContain("oauth2.consent.allow-access");
    expect(container.querySelector('form[method="POST"]')).toBeNull();

    const alert = within(container).getByRole("alert");
    const body = within(container).getByTestId("oauth2-consent-body");
    expect(alert.parentElement).toBe(body);
    expect(body.firstElementChild).toBe(alert);
    expect(alert.nextElementSibling).toHaveTextContent("oauth2.consent.mcp.undisclosed.policy-label");
    expect(body.previousElementSibling).toHaveTextContent("oauth2.consent.workspace-label");
    expect(body.previousElementSibling).toHaveTextContent("dana@example.com");
    const retry = within(alert).getByRole("button", {
      name: "oauth2.consent.mcp.undisclosed.unknown.retry",
    });
    expect(retry.closest('[data-slot="alert-actions"]')?.parentElement).toHaveAttribute(
      "data-slot",
      "alert-footer"
    );
    expect(retry.lastElementChild).toHaveClass("lucide-refresh-cw");
    const close = within(container).getByRole("button", { name: "common.close" });
    expect(body.nextElementSibling).toContainElement(close);

    const pending = Promise.withResolvers<{ mcpSetting: { capability: number } }>();
    mocks.refreshServerInfo.mockReturnValueOnce(pending.promise);
    act(() => retry.click());
    expect(retry).toBeDisabled();
    expect(close).toBeDisabled();
    await act(async () => {
      pending.resolve({ mcpSetting: { capability: 3 } });
    });
    await flushPromises();
    expect(container.textContent).toContain("oauth2.consent.mcp.permission.label");
    expect(container.textContent).toContain("oauth2.consent.allow-access");
    unmount();
  });

  // The guarantee, at the page: Allow reaches the screen only under a ceiling
  // this build can name. Every value it cannot name is one case — the reserved
  // 2, a tier a newer release wrote, and a row that resolved to nothing all
  // leave the page with nothing to disclose, whichever of them it is.
  //
  // The Allow assertion leads deliberately. Behind a title assertion it never
  // runs, so a regression would report a copy mismatch rather than a grant
  // offered without a disclosure.
  test.each([
    ["the reserved tier", 2],
    ["a tier a newer release wrote", 5],
    ["a value nothing could resolve", 0],
  ])("%s offers no grant and no retry", async (_name, capability) => {
    const { container, unmount } = await renderWithCeiling({ capability });
    expect(container.textContent).not.toContain("oauth2.consent.allow-access");
    expect(container.querySelector('form[method="POST"]')).toBeNull();
    expect(container.textContent).toContain(
      "oauth2.consent.mcp.undisclosed.undisclosable.title"
    );
    // Both repairs are named in the copy instead. Re-reading returns the same
    // value, and only a fresh bundle could name a newer tier, so neither
    // remedy is a button this page can press.
    expect(container.textContent).not.toContain(
      "oauth2.consent.mcp.undisclosed.undisclosable.retry"
    );
    expect(within(container).getByRole("alert").querySelector('[data-slot="alert-footer"]')).toBeNull();
    unmount();
  });

  // Same reasoning as the disabled screen: history leaves the OAuth client
  // waiting on a callback that never comes, and these states are the ones where
  // the person has nothing else to do here.
  test("dismissing an undisclosed policy denies the request", async () => {
    const { container, unmount } = await renderWithCeiling({ capability: 0 });

    const submitted: HTMLFormElement[] = [];
    const realSubmit = HTMLFormElement.prototype.submit;
    HTMLFormElement.prototype.submit = function submit(this: HTMLFormElement) {
      submitted.push(this);
    };
    try {
      const close = [...container.querySelectorAll("button")].find((b) =>
        b.textContent?.includes("common.close")
      );
      act(() => (close as HTMLButtonElement)?.click());
    } finally {
      HTMLFormElement.prototype.submit = realSubmit;
    }

    expect(mocks.routerBack).not.toHaveBeenCalled();
    expect(submitted).toHaveLength(1);
    const action = submitted[0].querySelector('input[name="action"]');
    expect((action as HTMLInputElement)?.value).toBe("deny");
    unmount();
  });
});
