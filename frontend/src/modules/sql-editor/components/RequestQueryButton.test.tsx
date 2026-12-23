import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useTranslation: vi.fn(() => ({ t: (key: string) => key })),
  projectData: {
    name: "projects/proj1",
    allowJustInTimeAccess: false,
    allowRequestRole: true,
  } as {
    name: string;
    allowJustInTimeAccess: boolean;
    allowRequestRole: boolean;
  },
  roleList: [] as Array<{ name: string; permissions: string[] }>,
  hasFeature: vi.fn(() => true),
  loadSubscription: vi.fn(),
  hasInstanceFeature: vi.fn(() => true),
  appHasFeature: vi.fn((_feature: number) => true),
  parseStringToResource: vi.fn((s: string) => ({
    databaseFullName: s,
    databaseName: s,
  })),
}));

vi.mock("react-i18next", () => ({
  useTranslation: mocks.useTranslation,
}));

// RequestDrawerHost (imported transitively for `useRequestDrawerHost`) now pulls
// in the active-theme hook, which reaches the editor/app stores + i18n. This
// test only exercises button behavior, so stub the hook to keep the module graph
// light (the drawers themselves are already mocked below).
vi.mock("./theme/useActiveSQLEditorTheme", () => ({
  useActiveSQLEditorTheme: () => ({
    id: "light",
    name: "Default Light",
    monacoBase: "vs",
    tokens: {},
  }),
}));

vi.mock("@/stores", () => ({
  hasFeature: mocks.hasFeature,
}));

vi.mock("@/hooks/useAppProject", () => ({
  useAppProject: () => mocks.projectData,
}));

vi.mock("@/stores/app", () => {
  // Build the state object lazily on every read so per-test reassignments
  // like `mocks.roleList = [...]` are reflected. Capturing at module init
  // would freeze the empty default and break the role-selection cases.
  const buildState = () => ({
    roleList: mocks.roleList,
    loadSubscription: mocks.loadSubscription,
    hasInstanceFeature: mocks.hasInstanceFeature,
    hasFeature: mocks.appHasFeature,
  });
  type State = ReturnType<typeof buildState>;
  return {
    useAppStore: Object.assign(
      (selector: (s: State) => unknown) => selector(buildState()),
      { getState: buildState }
    ),
  };
});

vi.mock("@/utils/v1/databaseResource", () => ({
  parseStringToResource: mocks.parseStringToResource,
}));

vi.mock("@/types", () => ({
  PRESET_ROLES: ["roles/sqlEditorReadUser", "roles/sqlEditorUser"],
  PresetRoleType: {
    SQL_EDITOR_READ_USER: "roles/sqlEditorReadUser",
    SQL_EDITOR_USER: "roles/sqlEditorUser",
  },
}));

vi.mock("@/types/proto-es/v1/subscription_service_pb", () => ({
  PlanFeature: {
    FEATURE_CUSTOM_ROLES: 47,
    FEATURE_JIT: 5,
    FEATURE_REQUEST_ROLE_WORKFLOW: 6,
  },
}));

vi.mock("@/components/FeatureBadge", () => ({
  FeatureBadge: () => <span data-testid="feature-badge" />,
}));

vi.mock("@/components/PermissionGuard", () => ({
  PermissionGuard: ({
    children,
  }: {
    children: (props: { disabled: boolean }) => React.ReactNode;
  }) => <>{children({ disabled: false })}</>,
}));

vi.mock("@/components/ui/button", () => ({
  Button: ({
    children,
    onClick,
    disabled,
    ...rest
  }: {
    children: React.ReactNode;
    onClick?: (e: React.MouseEvent) => void;
    disabled?: boolean;
    [key: string]: unknown;
  }) => (
    <button disabled={disabled} onClick={onClick as () => void} {...rest}>
      {children}
    </button>
  ),
}));

vi.mock("@/modules/access-control/RequestRoleSheet", () => ({
  RequestRoleSheet: ({
    open,
    onClose,
    initialRole,
  }: {
    open: boolean;
    onClose: () => void;
    initialRole: string;
  }) =>
    open ? (
      <div data-testid="request-role-sheet" data-role={initialRole}>
        <button data-close-btn onClick={onClose}>
          Close
        </button>
      </div>
    ) : null,
}));

vi.mock("./AccessGrantRequestDrawer", () => ({
  AccessGrantRequestDrawer: ({ onClose }: { onClose: () => void }) => (
    <div data-testid="access-grant-drawer">
      <button data-close-btn onClick={onClose}>
        Close
      </button>
    </div>
  ),
}));

// Stub ResizeObserver
globalThis.ResizeObserver = class ResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
};

let RequestQueryButton: typeof import("./RequestQueryButton").RequestQueryButton;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  document.body.appendChild(container);
  return {
    container,
    render: () => {
      act(() => {
        root.render(element);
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

const makePermissionDeniedDetail = (overrides?: {
  allowJustInTimeAccess?: boolean;
  requiredPermissions?: string[];
  resources?: string[];
}) =>
  ({
    requiredPermissions: overrides?.requiredPermissions ?? ["bb.sql.select"],
    resources: overrides?.resources ?? ["instances/inst1/databases/db1"],
  }) as unknown as import("@/types/proto-es/v1/common_pb").PermissionDeniedDetail;

const setupDefaultMocks = (allowJIT = false, allowRequestRole = true) => {
  mocks.useTranslation.mockReturnValue({ t: (key: string) => key });
  mocks.projectData = {
    name: "projects/proj1",
    allowJustInTimeAccess: allowJIT,
    allowRequestRole,
  };
  mocks.roleList = [
    {
      name: "roles/sqlEditorUser",
      permissions: ["bb.sql.select", "bb.sql.dml", "bb.sql.explain"],
    },
    {
      name: "roles/queryOnly",
      permissions: ["bb.sql.select"],
    },
    {
      name: "roles/sqlEditorReadUser",
      permissions: ["bb.sql.select", "bb.sql.explain"],
    },
  ];
  mocks.hasInstanceFeature.mockReturnValue(false);
  mocks.appHasFeature.mockReturnValue(true);
};

beforeEach(async () => {
  vi.clearAllMocks();
  setupDefaultMocks();
  ({ RequestQueryButton } = await import("./RequestQueryButton"));
});

afterEach(() => {
  document.body.innerHTML = "";
});

describe("RequestQueryButton", () => {
  test("renders nothing when allowRequestRole is false", () => {
    setupDefaultMocks(false, false);
    const { container, render, unmount } = renderIntoContainer(
      <RequestQueryButton
        text={false}
        permissionDeniedDetail={makePermissionDeniedDetail()}
      />
    );
    render();
    // Should not show a button
    expect(container.querySelector("button")).toBeNull();
    unmount();
  });

  test("renders the Request role label in non-JIT mode", () => {
    setupDefaultMocks(false, true);
    const { container, render, unmount } = renderIntoContainer(
      <RequestQueryButton
        text={false}
        permissionDeniedDetail={makePermissionDeniedDetail({
          requiredPermissions: ["bb.sql.select"],
        })}
      />
    );
    render();
    expect(container.textContent).toContain("issue.title.request-role");
    unmount();
  });

  test("renders the Request query label in JIT mode", () => {
    setupDefaultMocks(true, true);
    const { container, render, unmount } = renderIntoContainer(
      <RequestQueryButton
        text={false}
        permissionDeniedDetail={makePermissionDeniedDetail({
          requiredPermissions: ["bb.sql.select"],
        })}
      />
    );
    render();
    expect(container.textContent).toContain("sql-editor.request-query");
    unmount();
  });

  test("keeps connection tree requests on one line", () => {
    const { container, render, unmount } = renderIntoContainer(
      <RequestQueryButton
        size="sm"
        text
        permissionDeniedDetail={makePermissionDeniedDetail()}
      />
    );
    render();
    expect(container.querySelector("button")).not.toHaveClass(
      "whitespace-normal"
    );
    expect(container.querySelector("svg")).toHaveClass("size-4");
    unmount();
  });

  test("bb.sql.info-only denial also takes the JIT path", () => {
    setupDefaultMocks(true, true);
    const { container, render, unmount } = renderIntoContainer(
      <RequestQueryButton
        text={false}
        permissionDeniedDetail={makePermissionDeniedDetail({
          requiredPermissions: ["bb.sql.info"],
        })}
      />
    );
    render();
    expect(container.textContent).toContain("sql-editor.request-query");
    unmount();
  });

  test.each([
    ["data write", ["bb.sql.dml"]],
    ["schema write", ["bb.sql.ddl"]],
    ["mixed read and data write", ["bb.sql.select", "bb.sql.dml"]],
  ])(
    "%s uses Request Role when both workflows are enabled",
    (_, requiredPermissions) => {
      setupDefaultMocks(true, true);
      const { container, render, unmount } = renderIntoContainer(
        <RequestQueryButton
          permissionDeniedDetail={makePermissionDeniedDetail({
            requiredPermissions,
          })}
        />
      );
      render();
      expect(container.textContent).toContain("issue.title.request-role");
      expect(container.textContent).not.toContain("sql-editor.request-query");
      unmount();
    }
  );

  test("does not offer a write request when only JIT is enabled", () => {
    setupDefaultMocks(true, false);
    const { container, render, unmount } = renderIntoContainer(
      <RequestQueryButton
        permissionDeniedDetail={makePermissionDeniedDetail({
          requiredPermissions: ["bb.sql.dml"],
        })}
      />
    );
    render();
    expect(container.querySelector("button")).toBeNull();
    unmount();
  });

  test("does not switch to Request Role when the JIT feature is unavailable", () => {
    setupDefaultMocks(true, true);
    mocks.appHasFeature.mockImplementation(
      (feature) => feature !== PlanFeature.FEATURE_JIT
    );
    const { container, render, unmount } = renderIntoContainer(
      <RequestQueryButton
        permissionDeniedDetail={makePermissionDeniedDetail()}
      />
    );
    render();
    expect(container.textContent).toContain("sql-editor.request-query");
    expect(container.querySelector("button")?.disabled).toBe(true);
    expect(
      container.querySelector("[data-testid='feature-badge']")
    ).not.toBeNull();
    unmount();
  });

  test("click in non-JIT mode opens RequestRoleSheet", async () => {
    setupDefaultMocks(false, true);
    const { container, render, unmount } = renderIntoContainer(
      <RequestQueryButton
        size="sm"
        permissionDeniedDetail={makePermissionDeniedDetail({
          requiredPermissions: ["bb.issues.create"],
        })}
      />
    );
    render();

    expect(
      container.querySelector("[data-testid='request-role-sheet']")
    ).toBeNull();

    const btn = container.querySelector("button") as HTMLButtonElement;
    expect(btn).toHaveClass("min-h-7", "whitespace-normal", "wrap-anywhere");
    expect(btn.querySelector("svg")).toHaveClass("size-3.5");
    await act(async () => {
      btn.click();
    });

    expect(
      container.querySelector("[data-testid='request-role-sheet']")
    ).not.toBeNull();
    unmount();
  });

  test("non-JIT role request defaults to least-permission SQL select role", async () => {
    setupDefaultMocks(false, true);
    const { container, render, unmount } = renderIntoContainer(
      <RequestQueryButton
        text={false}
        permissionDeniedDetail={makePermissionDeniedDetail({
          requiredPermissions: ["bb.sql.select"],
        })}
      />
    );
    render();

    const btn = container.querySelector("button") as HTMLButtonElement;
    await act(async () => {
      btn.click();
    });

    expect(
      container
        .querySelector("[data-testid='request-role-sheet']")
        ?.getAttribute("data-role")
    ).toBe("roles/sqlEditorReadUser");
    unmount();
  });

  test("non-JIT role request defaults to role covering denied permission", async () => {
    setupDefaultMocks(false, true);
    const { container, render, unmount } = renderIntoContainer(
      <RequestQueryButton
        text={false}
        permissionDeniedDetail={makePermissionDeniedDetail({
          requiredPermissions: ["bb.sql.dml"],
        })}
      />
    );
    render();

    const btn = container.querySelector("button") as HTMLButtonElement;
    await act(async () => {
      btn.click();
    });

    expect(
      container
        .querySelector("[data-testid='request-role-sheet']")
        ?.getAttribute("data-role")
    ).toBe("roles/sqlEditorUser");
    unmount();
  });

  test("non-JIT role request ignores custom roles when feature is disabled", async () => {
    setupDefaultMocks(false, true);
    const { container, render, unmount } = renderIntoContainer(
      <RequestQueryButton
        text={false}
        permissionDeniedDetail={makePermissionDeniedDetail({
          requiredPermissions: ["bb.sql.select"],
        })}
      />
    );
    render();

    const btn = container.querySelector("button") as HTMLButtonElement;
    await act(async () => {
      btn.click();
    });

    expect(
      container
        .querySelector("[data-testid='request-role-sheet']")
        ?.getAttribute("data-role")
    ).toBe("roles/sqlEditorReadUser");
    unmount();
  });

  test("non-JIT role request can default to custom role when feature is enabled", async () => {
    setupDefaultMocks(false, true);
    mocks.hasInstanceFeature.mockReturnValue(true);
    const { container, render, unmount } = renderIntoContainer(
      <RequestQueryButton
        text={false}
        permissionDeniedDetail={makePermissionDeniedDetail({
          requiredPermissions: ["bb.sql.select"],
        })}
      />
    );
    render();

    const btn = container.querySelector("button") as HTMLButtonElement;
    await act(async () => {
      btn.click();
    });

    expect(
      container
        .querySelector("[data-testid='request-role-sheet']")
        ?.getAttribute("data-role")
    ).toBe("roles/queryOnly");
    unmount();
  });

  test("non-JIT role request works without Array.prototype.toSorted", async () => {
    setupDefaultMocks(false, true);
    const descriptor = Object.getOwnPropertyDescriptor(
      Array.prototype,
      "toSorted"
    );
    Object.defineProperty(Array.prototype, "toSorted", {
      configurable: true,
      value: undefined,
    });

    try {
      const { container, render, unmount } = renderIntoContainer(
        <RequestQueryButton
          text={false}
          permissionDeniedDetail={makePermissionDeniedDetail({
            requiredPermissions: ["bb.sql.select"],
          })}
        />
      );
      render();

      const btn = container.querySelector("button") as HTMLButtonElement;
      await act(async () => {
        btn.click();
      });

      expect(
        container
          .querySelector("[data-testid='request-role-sheet']")
          ?.getAttribute("data-role")
      ).toBe("roles/sqlEditorReadUser");
      unmount();
    } finally {
      if (descriptor) {
        Object.defineProperty(Array.prototype, "toSorted", descriptor);
      }
    }
  });

  test("click in JIT mode opens AccessGrantRequestDrawer", async () => {
    setupDefaultMocks(true, true);
    const { container, render, unmount } = renderIntoContainer(
      <RequestQueryButton
        size="sm"
        statement="SELECT 1"
        permissionDeniedDetail={makePermissionDeniedDetail({
          requiredPermissions: ["bb.sql.select"],
        })}
      />
    );
    render();

    expect(
      container.querySelector("[data-testid='access-grant-drawer']")
    ).toBeNull();

    const btn = container.querySelector("button") as HTMLButtonElement;
    expect(btn).toHaveClass("min-h-7", "whitespace-normal", "wrap-anywhere");
    expect(btn.querySelector("svg")).toHaveClass("size-3.5");
    await act(async () => {
      btn.click();
    });

    expect(
      container.querySelector("[data-testid='access-grant-drawer']")
    ).not.toBeNull();
    unmount();
  });
});
