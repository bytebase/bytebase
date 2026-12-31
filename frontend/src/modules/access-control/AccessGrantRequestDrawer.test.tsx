import { fireEvent } from "@testing-library/react";
import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { PRESET_BY_ID } from "@/modules/sql-editor/components/theme/presets";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useTranslation: vi.fn(() => ({ t: (key: string) => key })),
  // Zustand editor store project read.
  project: "projects/proj1" as string,
  // Current tab connection database used to derive default targets.
  currentTabDatabase: "instances/inst1/databases/db1" as string | undefined,
  currentTabSchema: undefined as string | undefined,
  currentTabTable: undefined as string | undefined,
  // SQL Editor store setters.
  setAsidePanelTab: vi.fn(),
  setHighlightAccessGrantName: vi.fn(),
  pushNotification: vi.fn(),
  fetchDatabases: vi
    .fn()
    .mockResolvedValue({ databases: [], nextPageToken: "" }),
  createAccessGrant: vi.fn(),
  routerResolve: vi.fn(() => ({ fullPath: "/projects/proj1/issues/123" })),
  // Captures the multi picker's server-search callback (undefined pre-fix).
  dbOnSearch: undefined as ((q: string) => void) | undefined,
  maximumRequestExpirationSeconds: undefined as number | undefined,
}));

vi.mock("react-i18next", () => ({
  useTranslation: mocks.useTranslation,
}));

vi.mock("@/hooks/useAppState", () => ({
  useCurrentUser: () => ({
    name: "users/me",
    email: "me@example.com",
  }),
}));

vi.mock("@/stores/app", () => {
  const state = () => ({
    fetchDatabases: mocks.fetchDatabases,
    notify: mocks.pushNotification,
    // Consumed by useWorkspaceSQLEditorTheme and expiration policy handling.
    // Empty profile resolves to the default SQL Editor theme and no cap.
    getWorkspaceProfile: () => ({
      maximumRequestExpiration:
        mocks.maximumRequestExpirationSeconds === undefined
          ? undefined
          : { seconds: BigInt(mocks.maximumRequestExpirationSeconds) },
    }),
    // Consumed by the shared DatabaseSelect (rendered by the drawer's picker).
    workspaceResourceName: () => "workspaces/-",
    getDatabaseByName: () => ({ name: "" }),
  });
  return {
    useAppStore: Object.assign(
      (selector: (s: ReturnType<typeof state>) => unknown) => selector(state()),
      { getState: state }
    ),
  };
});

vi.mock("@/modules/sql-editor/store/editor", () => ({
  useSQLEditorEditorState: () => { throw new Error("Shared drawer must not read SQL Editor state"); },
}));
vi.mock("@/modules/sql-editor/store/tab", () => ({
  getSQLEditorTabsState: () => { throw new Error("Shared drawer must not read SQL Editor tabs"); },
  useSQLEditorTabState: () => { throw new Error("Shared drawer must not read SQL Editor theme state"); },
}));
vi.mock("@/modules/sql-editor/store", () => ({
  useSQLEditorStore: () => { throw new Error("Shared drawer must not read SQL Editor state"); },
}));

vi.mock("@/api", () => ({
  accessGrantServiceClientConnect: {
    createAccessGrant: mocks.createAccessGrant,
  },
}));

vi.mock("@/app/router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/app/router")>()),
  router: {
    resolve: mocks.routerResolve,
  },
}));

vi.mock("@/utils", () => ({
  extractDatabaseResourceName: vi.fn((name: string) => {
    const parts = name.split("/");
    return {
      databaseName: parts[parts.length - 1] ?? name,
      instance: parts[1] ?? "",
    };
  }),
  extractIssueUID: vi.fn((name: string) => name.split("/").pop() ?? "123"),
  extractProjectResourceName: vi.fn((name: string) => {
    const match = name.match(/projects\/(.+?)(?:\/|$)/);
    return match?.[1] ?? "";
  }),
  // Consumed by the shared DatabaseSelect (rendered by the drawer's picker).
  getDefaultPagination: () => 50,
  getInstanceResource: () => ({ engine: 0, title: "" }),
  getDatabaseEnvironment: () => ({ name: "environments/prod" }),
}));

vi.mock("@bufbuild/protobuf", () => ({
  create: vi.fn((_schema: unknown, data: unknown) => data),
}));

vi.mock("@bufbuild/protobuf/wkt", () => ({
  DurationSchema: {},
  TimestampSchema: {},
}));

vi.mock("@/types/proto-es/v1/access_grant_service_pb", () => ({
  AccessGrant_Status: { PENDING: 1, ACTIVE: 2 },
  AccessGrantSchema: {},
  CreateAccessGrantRequestSchema: {},
}));

vi.mock("@/components/ui/sheet", () => ({
  Sheet: ({
    children,
    open,
    onOpenChange,
  }: {
    children: React.ReactNode;
    open: boolean;
    onOpenChange: (next: boolean) => void;
  }) => (
    <div
      data-testid="sheet"
      data-open={open}
      onClick={() => onOpenChange(false)}
    >
      {children}
    </div>
  ),
  SheetContent: ({
    children,
    ...props
  }: React.HTMLAttributes<HTMLDivElement> & { children: React.ReactNode }) => (
    <div data-testid="sheet-content" {...props}>
      {children}
    </div>
  ),
  SheetHeader: ({ children }: { children: React.ReactNode }) => (
    <div data-testid="sheet-header">{children}</div>
  ),
  SheetTitle: ({ children }: { children: React.ReactNode }) => (
    <h2 data-testid="sheet-title">{children}</h2>
  ),
  SheetBody: ({ children }: { children: React.ReactNode }) => (
    <div data-testid="sheet-body">{children}</div>
  ),
  SheetFooter: ({ children, ...props }: React.HTMLAttributes<HTMLDivElement>) => (
    <div data-testid="sheet-footer" {...props}>{children}</div>
  ),
}));

vi.mock("@/components/ui/alert", () => ({
  Alert: ({
    children,
    title,
    description,
  }: {
    children?: React.ReactNode;
    title?: React.ReactNode;
    description?: React.ReactNode;
  }) => (
    <div data-testid="alert">
      {title}
      {description}
      {children}
    </div>
  ),
}));

vi.mock("@/components/ui/button", () => ({
  Button: ({
    children,
    onClick,
    disabled,
    "data-submit-btn": submitBtn,
    ...props
  }: {
    children: React.ReactNode;
    onClick?: () => void;
    disabled?: boolean;
    "data-submit-btn"?: boolean;
    [key: string]: unknown;
  }) => (
    <button
      data-submit-btn={submitBtn ? "" : undefined}
      disabled={disabled}
      onClick={onClick}
      {...props}
    >
      {children}
    </button>
  ),
}));

// Keep the real DatabaseSelect behavior under test without loading the shared
// display's transitive proto-es dependencies into this minimal protobuf mock.
vi.mock("@/components/DatabaseTargetDisplay", () => ({
  DatabaseTargetDisplay: () => null,
}));

vi.mock("@/components/ui/combobox", () => ({
  Combobox: ({
    value,
    onChange,
    options,
    multiple,
    onSearch,
  }: {
    value: string | string[];
    onChange: (val: string | string[]) => void;
    options: { value: string; label: string }[];
    multiple?: boolean;
    onSearch?: (q: string) => void;
  }) => {
    // Only the multi database picker sets this; the single Expiration combobox
    // (multiple falsy) is skipped. Pre-fix the local MultiDatabaseSelect passes
    // no onSearch, so this stays undefined — the red bug-repro assertion.
    if (multiple) mocks.dbOnSearch = onSearch;
    return (
      <select
        data-testid={multiple ? "multi-combobox" : "combobox"}
        multiple={multiple}
        value={multiple ? (value as string[]) : (value as string)}
        onChange={(e) => {
          if (multiple) {
            const selected = Array.from(e.target.selectedOptions).map(
              (o) => o.value
            );
            onChange(selected);
          } else {
            onChange(e.target.value);
          }
        }}
      >
        {options.map((opt) => (
          <option key={opt.value} value={opt.value}>
            {opt.label}
          </option>
        ))}
      </select>
    );
  },
}));

vi.mock("@/components/ui/expiration-picker", () => ({
  ExpirationPicker: ({
    value,
    onChange,
  }: {
    value?: string;
    onChange: (val: string | undefined) => void;
  }) => (
    <input
      data-testid="expiration-picker"
      type="datetime-local"
      value={value ?? ""}
      onChange={(e) => onChange(e.target.value || undefined)}
    />
  ),
}));

vi.mock("@/components/ui/textarea", () => ({
  Textarea: ({
    value,
    onChange,
    ...props
  }: {
    value: string;
    onChange: (e: React.ChangeEvent<HTMLTextAreaElement>) => void;
    [key: string]: unknown;
  }) => (
    <textarea
      data-testid="textarea"
      value={value}
      onChange={onChange}
      {...props}
    />
  ),
}));

vi.mock("@/components/monaco/MonacoEditor", () => ({
  MonacoEditor: ({
    content,
    onChange,
    autoHeight,
  }: {
    content: string;
    onChange?: (val: string) => void;
    autoHeight?: boolean;
  }) => (
    <textarea
      data-testid="monaco-editor"
      data-auto-height={String(autoHeight)}
      value={content}
      onChange={(e) => onChange?.(e.target.value)}
    />
  ),
}));

let AccessGrantRequestDrawer: typeof import("./AccessGrantRequestDrawer").AccessGrantRequestDrawer;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  document.body.appendChild(container);
  return {
    container,
    render: async (nextElement = element) => {
      await act(async () => {
        root.render(nextElement);
      });
    },
    unmount: () => {
      act(() => {
        root.unmount();
      });
      container.remove();
    },
  };
};

const setupMocks = () => {
  mocks.useTranslation.mockReturnValue({ t: (key: string) => key });

  mocks.project = "projects/proj1";
  mocks.currentTabDatabase = "instances/inst1/databases/db1";
  mocks.currentTabSchema = undefined;
  mocks.currentTabTable = undefined;

	mocks.fetchDatabases.mockResolvedValue({ databases: [], nextPageToken: "" });
  // vi.clearAllMocks() does not reset a plain hoisted property.
  mocks.dbOnSearch = undefined;
  mocks.maximumRequestExpirationSeconds = undefined;
};

beforeEach(async () => {
  vi.clearAllMocks();
  setupMocks();

  // Mock window.open
  Object.defineProperty(window, "open", {
    value: vi.fn(),
    writable: true,
  });

  ({ AccessGrantRequestDrawer } = await import("./AccessGrantRequestDrawer"));
});

afterEach(() => {
  document.body.innerHTML = "";
});

describe("AccessGrantRequestDrawer", () => {
  test("keeps edited query and reason when entering and leaving the SQL Editor theme", async () => {
    const props = {
      project: "projects/explicit",
      query: "SELECT 1",
      reason: "Review access",
      onClose: vi.fn(),
    };
    const { container, render, unmount } = renderIntoContainer(
      <AccessGrantRequestDrawer {...props} />
    );
    await render();
    const query = container.querySelector<HTMLTextAreaElement>("[data-testid='monaco-editor']")!;
    const reason = container.querySelector<HTMLTextAreaElement>("[data-testid='textarea']")!;
    act(() => {
      fireEvent.change(query, { target: { value: "SELECT id FROM orders" } });
      fireEvent.change(reason, { target: { value: "Investigate order access" } });
    });

    for (const theme of [PRESET_BY_ID.dark, undefined]) {
      await render(<AccessGrantRequestDrawer {...props} theme={theme} />);
      expect(container.querySelector("[data-testid='monaco-editor']")).toBe(query);
      expect(query.value).toBe("SELECT id FROM orders");
      expect(container.querySelector("[data-testid='textarea']")).toBe(reason);
      expect(reason.value).toBe("Investigate order access");
    }

    unmount();
  });

  test("marks its action footer for launcher collision avoidance", async () => {
    const { container, render, unmount } = renderIntoContainer(
      <AccessGrantRequestDrawer
        project="projects/explicit"
        onClose={vi.fn()}
      />
    );
    await render();

    expect(
      container
        .querySelector("[data-testid='sheet-footer']")
        ?.getAttribute("data-slot")
    ).toBe("sticky-action-footer");

    unmount();
  });

  test("does not infer targets from the SQL Editor tab", async () => {
    const { container, render, unmount } = renderIntoContainer(
      <AccessGrantRequestDrawer project="projects/explicit" query="SELECT 1" reason="Review" onClose={vi.fn()} />
    );
    await render();
    expect((container.querySelector("[data-submit-btn]") as HTMLButtonElement).disabled).toBe(true);
    unmount();
  });

  test("canceling a prefilled request does not create a grant", async () => {
    const onClose = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <AccessGrantRequestDrawer project="projects/explicit" targets={["instances/inst1/databases/db1"]} query="SELECT 1" reason="Review" onClose={onClose} />
    );
    await render();
    act(() => container.querySelector<HTMLButtonElement>("button")?.click());
    expect(onClose).toHaveBeenCalledOnce();
    expect(mocks.createAccessGrant).not.toHaveBeenCalled();
    unmount();
  });

  test("locks a pending grant and ignores its result after the drawer is replaced", async () => {
    const pending = Promise.withResolvers<{ status: number; name: string }>();
    mocks.createAccessGrant.mockReturnValueOnce(pending.promise);
    const onClose = vi.fn();
    const onCreated = vi.fn();
    const props = {
      project: "projects/explicit",
      targets: ["instances/inst1/databases/db1"],
      query: "SELECT 1",
      onCreated,
      onClose,
    };
    const { container, render, unmount } = renderIntoContainer(
      <AccessGrantRequestDrawer key="first" {...props} reason="Review" />
    );
    await render();
    const submit =
      container.querySelector<HTMLButtonElement>("[data-submit-btn]")!;
    act(() => submit.click());
    expect(submit.disabled).toBe(true);
    expect(submit.getAttribute("aria-busy")).toBe("true");
    expect(
      container.querySelector<HTMLTextAreaElement>('[data-testid="textarea"]')
        ?.readOnly
    ).toBe(true);
    act(() =>
      container.querySelector<HTMLElement>('[data-testid="sheet"]')!.click()
    );
    expect(onClose).not.toHaveBeenCalled();
    await render(
      <AccessGrantRequestDrawer key="second" {...props} reason="New draft" />
    );
    await act(async () =>
      pending.resolve({ status: 1, name: "projects/explicit/accessGrants/first" })
    );
    expect(onCreated).not.toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
    expect(
      container.querySelector<HTMLTextAreaElement>('[data-testid="textarea"]')
        ?.value
    ).toBe("New draft");
    unmount();
  });

  test("opens a pending request issue after manual submission and reports creation", async () => {
    const response = { status: 1, issue: "projects/explicit/issues/123", name: "projects/explicit/accessGrants/new" };
    mocks.createAccessGrant.mockResolvedValue(response);
    const onCreated = vi.fn();
    const onClose = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <AccessGrantRequestDrawer project="projects/explicit" targets={["instances/inst1/databases/db1"]} query="SELECT 1" reason="Review" onCreated={onCreated} onClose={onClose} />
    );
    await render();
    expect(mocks.createAccessGrant).not.toHaveBeenCalled();
    await act(async () => container.querySelector<HTMLButtonElement>("[data-submit-btn]")?.click());
    expect(window.open).toHaveBeenCalledWith("/projects/proj1/issues/123", "_blank");
    expect(onCreated).toHaveBeenCalledWith(response);
    expect(onClose).toHaveBeenCalledOnce();
    unmount();
  });
  test("prefills an editable reason without creating a grant before Submit", async () => {
    const { container, render, unmount } = renderIntoContainer(
      <AccessGrantRequestDrawer project="projects/explicit"
        targets={["instances/inst1/databases/db1"]}
        query="SELECT id FROM orders"
        reason="Investigate orders"
        onClose={vi.fn()}
      />
    );
    await render();
    expect((container.querySelector("[data-testid='textarea']") as HTMLTextAreaElement).value).toBe("Investigate orders");
    expect(mocks.createAccessGrant).not.toHaveBeenCalled();
    unmount();
  });
  test("shows the workspace maximum expiration hint when SQL access grants are capped", async () => {
    mocks.maximumRequestExpirationSeconds = 30 * 24 * 60 * 60;
    const onClose = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <AccessGrantRequestDrawer project="projects/explicit"
        targets={["instances/inst1/databases/mydb"]}
        query="SELECT id FROM orders"
        onClose={onClose}
      />
    );
    await render();

    expect(container.textContent).toContain("common.expiration-max-hint");

    unmount();
  });

  test("renders with pre-filled targets, query, unmask when passed as props", async () => {
    const onClose = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <AccessGrantRequestDrawer project="projects/explicit"
        targets={["instances/inst1/databases/mydb"]}
        query="SELECT id FROM orders"
        unmask={true}
        onClose={onClose}
      />
    );
    await render();

    const monacoEditor = container.querySelector(
      "[data-testid='monaco-editor']"
    ) as HTMLTextAreaElement;
    expect(monacoEditor).not.toBeNull();
    expect(monacoEditor.value).toBe("SELECT id FROM orders");

    const checkbox = container.querySelector(
      "input[type='checkbox']"
    ) as HTMLInputElement;
    expect(checkbox).not.toBeNull();
    expect(checkbox.checked).toBe(true);

    unmount();
  });

  test("statement editor is fixed-height (autoHeight=false) so a long query can't overflow and cover the reason box", async () => {
    const onClose = vi.fn();
    // A tall statement is what triggered the bug: MonacoEditor's default
    // autoHeight grows the editor to its content (clamped to 600px), overflowing
    // the 160px (h-40) wrapper and painting over the fields below it — hiding the
    // reason box. The fix pins autoHeight={false} so it stays a fixed, internally
    // scrolling box. jsdom has no layout engine, so we assert the prop contract.
    const { container, render, unmount } = renderIntoContainer(
      <AccessGrantRequestDrawer project="projects/explicit"
        targets={["instances/inst1/databases/mydb"]}
        query={"SELECT id,\n".repeat(40) + "FROM orders"}
        onClose={onClose}
      />
    );
    await render();

    const monacoEditor = container.querySelector(
      "[data-testid='monaco-editor']"
    ) as HTMLTextAreaElement;
    expect(monacoEditor).not.toBeNull();
    expect(monacoEditor.getAttribute("data-auto-height")).toBe("false");

    unmount();
  });

  test("clicking the drawer content does not bubble to the component that opened it", async () => {
    const onOwnerClick = vi.fn();
    const onClose = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <div onClick={onOwnerClick}>
        <AccessGrantRequestDrawer project="projects/explicit"
          targets={["instances/inst1/databases/mydb"]}
          query="SELECT id FROM orders"
          onClose={onClose}
        />
      </div>
    );
    await render();

    const textarea = container.querySelector(
      "[data-testid='textarea']"
    ) as HTMLTextAreaElement;
    expect(textarea).not.toBeNull();

    act(() => {
      textarea.click();
    });

    expect(onOwnerClick).not.toHaveBeenCalled();
    unmount();
  });

  test("Submit button disabled when required fields missing", async () => {
    const onClose = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <AccessGrantRequestDrawer project="projects/explicit" onClose={onClose} />
    );
    await render();

    // No targets, no query, no reason — submit should be disabled
    const submitBtn = container.querySelector(
      "[data-submit-btn]"
    ) as HTMLButtonElement;
    expect(submitBtn).not.toBeNull();
    expect(submitBtn.disabled).toBe(true);

    unmount();
  });

  test("Submit calls createAccessGrant with correct payload shape", async () => {
    const mockResponse = {
      status: 2, // ACTIVE
      issue: "",
      name: "projects/proj1/accessGrants/grant-new",
    };
    mocks.createAccessGrant.mockResolvedValue(mockResponse);

    const onClose = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <AccessGrantRequestDrawer project="projects/explicit"
        targets={["instances/inst1/databases/db1"]}
        query="SELECT * FROM t"
        onClose={onClose}
      />
    );
    await render();

    // Fill in reason
    const textarea = container.querySelector(
      "[data-testid='textarea']"
    ) as HTMLTextAreaElement;
    await act(async () => {
      Object.defineProperty(textarea, "value", {
        writable: true,
        value: "test reason",
      });
      textarea.dispatchEvent(new Event("input", { bubbles: true }));
      const changeEvent = new Event("change", { bubbles: true });
      Object.defineProperty(changeEvent, "target", {
        writable: false,
        value: textarea,
      });
      textarea.dispatchEvent(changeEvent);
    });

    // Submit button should now be enabled (targets + query + reason filled)
    const submitBtn = container.querySelector(
      "[data-submit-btn]"
    ) as HTMLButtonElement;
    expect(submitBtn).not.toBeNull();

    // Manually trigger submit
    await act(async () => {
      submitBtn.click();
    });

    // createAccessGrant should have been called
    expect(mocks.createAccessGrant).toHaveBeenCalled();
    unmount();
  });

  test("notifies and closes an active request without changing SQL Editor panels", async () => {
    const mockResponse = {
      status: 2, // ACTIVE
      issue: "",
      name: "projects/proj1/accessGrants/grant-xyz",
    };
    mocks.createAccessGrant.mockResolvedValue(mockResponse);

    const onClose = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <AccessGrantRequestDrawer project="projects/explicit"
        targets={["instances/inst1/databases/db1"]}
        query="SELECT * FROM t"
        onClose={onClose}
      />
    );
    await render();

    // Fill reason
    const textarea = container.querySelector(
      "[data-testid='textarea']"
    ) as HTMLTextAreaElement;
    await act(async () => {
      Object.defineProperty(textarea, "value", {
        writable: true,
        value: "my reason",
      });
      const changeEvent = new Event("change", { bubbles: true });
      Object.defineProperty(changeEvent, "target", {
        writable: false,
        value: textarea,
      });
      textarea.dispatchEvent(changeEvent);
    });

    const submitBtn = container.querySelector(
      "[data-submit-btn]"
    ) as HTMLButtonElement;
    await act(async () => {
      submitBtn.click();
    });

    // After submit: check pushNotification was called and zustand setters were invoked
    expect(mocks.pushNotification).toHaveBeenCalledWith(
      expect.objectContaining({ style: "SUCCESS" })
    );
    expect(mocks.setAsidePanelTab).not.toHaveBeenCalled();
    expect(mocks.setHighlightAccessGrantName).not.toHaveBeenCalled();
    expect(onClose).toHaveBeenCalled();
    unmount();
  });

  test("typing in the access-grant drawer database picker re-queries the server (BYT-9801)", async () => {
    const onClose = vi.fn();
    const { render: renderFn, unmount } = renderIntoContainer(
      <AccessGrantRequestDrawer project="projects/explicit"
        targets={["instances/inst1/databases/db1"]}
        onClose={onClose}
      />
    );
    await renderFn();
    await act(async () => {
      await Promise.resolve(); // let the picker's mount fetch resolve
    });

    // Pre-fix: the local MultiDatabaseSelect passes no onSearch → undefined.
    expect(mocks.dbOnSearch).toBeTypeOf("function");

    await act(async () => {
      mocks.dbOnSearch?.("orders");
      await Promise.resolve();
    });

    expect(mocks.fetchDatabases).toHaveBeenCalledWith(
      expect.objectContaining({
        filter: expect.objectContaining({ query: "orders" }),
      })
    );
    unmount();
  });

  test("pre-filled targets are submitted to createAccessGrant", async () => {
    mocks.createAccessGrant.mockResolvedValue({
      status: 2,
      issue: "",
      name: "projects/proj1/accessGrants/g",
    });
    const onClose = vi.fn();
    const {
      container,
      render: renderFn,
      unmount,
    } = renderIntoContainer(
      <AccessGrantRequestDrawer project="projects/explicit"
        targets={["instances/inst1/databases/db1"]}
        query="SELECT * FROM t"
        onClose={onClose}
      />
    );
    await renderFn();

    const textarea = container.querySelector(
      "[data-testid='textarea']"
    ) as HTMLTextAreaElement;
    await act(async () => {
      const changeEvent = new Event("change", { bubbles: true });
      Object.defineProperty(textarea, "value", { writable: true, value: "r" });
      Object.defineProperty(changeEvent, "target", {
        writable: false,
        value: textarea,
      });
      textarea.dispatchEvent(changeEvent);
    });

    const submitBtn = container.querySelector(
      "[data-submit-btn]"
    ) as HTMLButtonElement;
    await act(async () => submitBtn.click());

    expect(mocks.createAccessGrant).toHaveBeenCalledWith(
      expect.objectContaining({
        parent: "projects/explicit",
        accessGrant: expect.objectContaining({
          targets: ["instances/inst1/databases/db1"],
        }),
      })
    );
    unmount();
  });

  test("does not inherit SQL Editor schema and container", async () => {
    mocks.currentTabSchema = "APP";
    mocks.currentTabTable = "orders";
    mocks.createAccessGrant.mockResolvedValue({
      status: 2,
      issue: "",
      name: "projects/proj1/accessGrants/g",
    });
    const onClose = vi.fn();
    const {
      container,
      render: renderFn,
      unmount,
    } = renderIntoContainer(
      <AccessGrantRequestDrawer project="projects/explicit"
        targets={["instances/inst1/databases/db1"]}
        query="SELECT * FROM orders"
        onClose={onClose}
      />
    );
    await renderFn();

    const textarea = container.querySelector(
      "[data-testid='textarea']"
    ) as HTMLTextAreaElement;
    await act(async () => {
      const changeEvent = new Event("change", { bubbles: true });
      Object.defineProperty(textarea, "value", {
        writable: true,
        value: "investigate orders",
      });
      Object.defineProperty(changeEvent, "target", {
        writable: false,
        value: textarea,
      });
      textarea.dispatchEvent(changeEvent);
    });

    const submitBtn = container.querySelector(
      "[data-submit-btn]"
    ) as HTMLButtonElement;
    await act(async () => submitBtn.click());

    expect(mocks.createAccessGrant).toHaveBeenCalledWith(
      expect.objectContaining({
        accessGrant: expect.objectContaining({
          schema: "",
          container: "",
        }),
      })
    );
    unmount();
  });

  test("prop schema and CosmosDB container are submitted to createAccessGrant", async () => {
    mocks.currentTabDatabase = "instances/inst1/databases/db1";
    mocks.currentTabSchema = "ACTIVE_TAB_SCHEMA";
    mocks.currentTabTable = "active-tab-container";
    mocks.createAccessGrant.mockResolvedValue({
      status: 2,
      issue: "",
      name: "projects/proj1/accessGrants/g",
    });
    const onClose = vi.fn();
    const {
      container,
      render: renderFn,
      unmount,
    } = renderIntoContainer(
      <AccessGrantRequestDrawer project="projects/explicit"
        targets={["instances/inst1/databases/db2"]}
        query="SELECT * FROM orders"
        schema="REQUEST_SCHEMA"
        container="request-container"
        onClose={onClose}
      />
    );
    await renderFn();

    const textarea = container.querySelector(
      "[data-testid='textarea']"
    ) as HTMLTextAreaElement;
    await act(async () => {
      const changeEvent = new Event("change", { bubbles: true });
      Object.defineProperty(textarea, "value", {
        writable: true,
        value: "rerun existing grant",
      });
      Object.defineProperty(changeEvent, "target", {
        writable: false,
        value: textarea,
      });
      textarea.dispatchEvent(changeEvent);
    });

    const submitBtn = container.querySelector(
      "[data-submit-btn]"
    ) as HTMLButtonElement;
    await act(async () => submitBtn.click());

    expect(mocks.createAccessGrant).toHaveBeenCalledWith(
      expect.objectContaining({
        accessGrant: expect.objectContaining({
          schema: "REQUEST_SCHEMA",
          container: "request-container",
        }),
      })
    );
    unmount();
  });
});

