import type {
  ButtonHTMLAttributes,
  InputHTMLAttributes,
  ReactNode,
} from "react";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { BeforeEachGuardOptions } from "@/app/router";
import { nativeChange } from "@/test-utils/nativeChange";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

type CapturedBeforeEachGuard = (
  to: { fullPath: string },
  from: { fullPath: string },
  next: (target?: boolean) => void,
  options?: BeforeEachGuardOptions
) => void;

const mocks = vi.hoisted(() => ({
  beforeEachGuard: undefined as CapturedBeforeEachGuard | undefined,
  deleteGroup: vi.fn(),
  domains: ['example.com'],
  canConfigure: true,
  isSaaSMode: true,
  pagedGroups: [] as Array<{
    email: string;
    members: Array<{ member: string; role: number }>;
    name: string;
    source: string;
    title: string;
  }>,
  routerPush: vi.fn(),
  routerReplace: vi.fn(),
}));

vi.mock("@/components/ComponentPermissionGuard", () => ({
  ComponentPermissionGuard: ({ children }: { children: ReactNode }) =>
    createElement("div", {}, children),
}));

vi.mock("@/components/FeatureBadge", () => ({
  FeatureBadge: ({
    fallback,
  }: {
    clickable?: boolean;
    fallback?: ReactNode;
    feature?: unknown;
  }) => createElement("span", {}, fallback),
}));

vi.mock("@/components/HighlightLabelText", () => ({
  HighlightLabelText: ({ text }: { text: string }) =>
    createElement("span", {}, text),
}));

vi.mock("@/components/UserCell", () => ({
  UserCell: ({ user }: { user?: { email?: string } }) =>
    createElement("span", {}, user?.email ?? ""),
}));

vi.mock("@/components/UserSelect", () => ({
  UserSelect: ({
    disabled,
    onChange,
    value,
  }: {
    disabled?: boolean;
    onChange: (value: string) => void;
    value: string;
  }) =>
    createElement("input", {
      "data-testid": "user-select",
      disabled,
      onChange: (e: React.ChangeEvent<HTMLInputElement>) =>
        onChange(e.target.value),
      value,
    }),
}));

vi.mock("@/components/ui/alert", () => ({
  Alert: ({
    actions,
    children,
    description,
  }: {
    actions?: ReactNode;
    children?: ReactNode;
    description?: ReactNode;
  }) => createElement("div", { role: "note" }, description, children, actions),
  AlertActions: ({ children }: { children?: ReactNode }) =>
    createElement("div", {}, children),
  alertActionLinkClassName: () => "",
}));

vi.mock("@/components/ui/dialog", () => ({
  Dialog: ({
    children,
    open,
  }: {
    children: ReactNode;
    onOpenChange?: (open: boolean) => void;
    open: boolean;
  }) =>
    open
      ? createElement("div", { "data-testid": "discard-dialog" }, children)
      : null,
  DialogContent: ({ children }: { children: ReactNode }) =>
    createElement("div", {}, children),
  DialogFooter: ({ children }: { children: ReactNode }) =>
    createElement("div", {}, children),
  DialogTitle: ({ children }: { children: ReactNode }) =>
    createElement("h3", {}, children),
}));

vi.mock("@/components/ui/badge", () => ({
  Badge: ({ children }: { children?: ReactNode }) =>
    createElement("span", {}, children),
}));

vi.mock("@/components/ui/button", () => ({
  Button: ({
    children,
    disabled,
    onClick,
    "aria-label": label,
    "aria-describedby": describedBy,
    variant: _variant,
    size: _size,
  }: ButtonHTMLAttributes<HTMLButtonElement> & {
    size?: string;
    variant?: string;
  }) => createElement("button", { disabled, onClick, "aria-label": label, "aria-describedby": describedBy }, children),
}));

vi.mock("@/components/ui/copy-button", () => ({
  CopyButton: ({ content }: { content: string }) =>
    createElement("button", {
      "data-content": content,
      "data-testid": "copy-group-email",
      type: "button",
    }),
}));

vi.mock("@/components/ui/input", () => ({
  Input: (props: InputHTMLAttributes<HTMLInputElement>) =>
    createElement("input", props),
}));

vi.mock("@/components/ui/search-input", () => ({
  SearchInput: ({
    wrapperClassName: _wrapperClassName,
    ...props
  }: InputHTMLAttributes<HTMLInputElement> & {
    wrapperClassName?: string;
  }) => createElement("input", props),
}));

vi.mock("@/components/ui/select", () => ({
  Select: ({
    children,
    disabled,
  }: {
    children: ReactNode;
    disabled?: boolean;
    onValueChange?: (value: string | null) => void;
    value?: string | number;
  }) => createElement("div", { "aria-disabled": disabled }, children),
  SelectContent: ({ children }: { children: ReactNode }) =>
    createElement("div", {}, children),
  SelectItem: ({ children }: { children: ReactNode; value: unknown }) =>
    createElement("div", {}, children),
  SelectTrigger: ({ children }: { children: ReactNode }) =>
    createElement("button", { type: "button" }, children),
  SelectValue: ({ children }: { children?: ReactNode }) =>
    createElement("span", {}, typeof children === "function" ? null : children),
}));

vi.mock("@/components/ui/sheet", () => ({
  Sheet: ({ children, onOpenChange, open }: { children: ReactNode; onOpenChange?: (open: boolean) => void; open: boolean }) =>
    open ? createElement("div", { "data-testid": "sheet" }, children, createElement("button", { onClick: () => onOpenChange?.(false) }, "Request sheet dismissal")) : null,
  SheetBody: ({ children }: { children: ReactNode }) =>
    createElement("div", {}, children),
  SheetContent: ({ children }: { children: ReactNode }) =>
    createElement("div", {}, children),
  SheetFooter: ({ children }: { children: ReactNode }) =>
    createElement("div", {}, children),
  SheetHeader: ({ children, closeDisabled }: { children: ReactNode; closeDisabled?: boolean }) =>
    createElement("div", {}, children, createElement("button", { disabled: closeDisabled }, "Header close")),
  SheetTitle: ({ children }: { children: ReactNode }) =>
    createElement("h2", {}, children),
}));

vi.mock("@/components/ui/table", () => ({
  Table: ({ children }: { children: ReactNode }) =>
    createElement("table", {}, children),
  TableBody: ({ children }: { children: ReactNode }) =>
    createElement("tbody", {}, children),
  TableCell: ({ children }: { children?: ReactNode }) =>
    createElement("td", {}, children),
  TableHead: ({ children }: { children?: ReactNode }) =>
    createElement("th", {}, children),
  TableHeader: ({ children }: { children: ReactNode }) =>
    createElement("thead", {}, children),
  TableRow: ({ children, onClick }: { children?: ReactNode; onClick?: () => void }) =>
    createElement("tr", { onClick }, children),
}));

vi.mock("@/components/ui/tooltip", () => ({
  Tooltip: ({ children, render }: { children: ReactNode; render?: ReactNode }) =>
    render ?? createElement("span", {}, children),
}));

vi.mock("@/hooks/useAppState", () => ({
  useCurrentUser: () => ({
    email: "me@example.com",
    name: "users/me@example.com",
  }),
}));

vi.mock("@/hooks/usePagedData", () => ({
  PagedTableFooter: () => null,
  usePagedData: () => ({
    dataList: mocks.pagedGroups,
    hasMore: false,
    isFetchingMore: false,
    isLoading: false,
    loadMore: vi.fn(),
    onPageSizeChange: vi.fn(),
    pageSize: 10,
    pageSizeOptions: [10],
    removeCache: vi.fn(),
    updateCache: vi.fn(),
  }),
}));

vi.mock("@/app/router", () => ({
  SETTING_ROUTE_WORKSPACE_GENERAL: "workspace-general",
  router: {
    afterEach: () => vi.fn(),
    beforeEach: (guard: CapturedBeforeEachGuard) => {
      mocks.beforeEachGuard = guard;
      return vi.fn();
    },
    currentRoute: { value: { query: {} } },
    push: mocks.routerPush,
    replace: mocks.routerReplace,
    resolve: () => ({ href: "/settings/general" }),
  },
}));

vi.mock("@/app/router/handles", () => ({
  SETTING_ROUTE_WORKSPACE_GENERAL: "workspace-general",
}));

vi.mock("@/stores/app", () => {
  const storeState = {
    batchGetOrFetchUsers: vi.fn(async () => []),
    createGroup: vi.fn(),
    deleteGroup: mocks.deleteGroup,
    fetchGroup: vi.fn(),
    getOrFetchUserByIdentifier: vi.fn(),
    getWorkspaceProfile: () => ({ domains: mocks.domains }),
    hasFeature: () => true,
    isSaaSMode: () => mocks.isSaaSMode,
    listGroups: vi.fn(async () => ({ groups: [], nextPageToken: "" })),
    updateGroup: vi.fn(),
  };
  const useAppStore = (selector?: (state: typeof storeState) => unknown) =>
    selector ? selector(storeState) : storeState;
  useAppStore.getState = () => storeState;
  return { useAppStore };
});

vi.mock("@/stores", () => ({
  pushNotification: vi.fn(),
}));

vi.mock("@/stores/modules/v1/common", () => ({
  extractUserEmail: (name: string) => name.replace(/^users\//, ""),
  groupNamePrefix: "groups/",
}));

vi.mock("@/types", () => ({
  UNKNOWN_USER_NAME: "users/unknown",
}));

vi.mock("@/types/proto-es/v1/subscription_service_pb", () => ({
  PlanFeature: {
    FEATURE_DIRECTORY_SYNC: 1,
    FEATURE_USER_GROUPS: 2,
  },
}));

vi.mock("@/utils", () => ({
  hasWorkspacePermissionV2: (permission: string) => permission !== "bb.settings.setWorkspaceProfile" || mocks.canConfigure,
  isValidEmail: (email: string) => email.includes("@"),
}));

vi.mock("./shared/AADSyncSheet", () => ({
  AADSyncSheet: () => null,
}));

vi.mock("@bufbuild/protobuf", () => ({
  create: (_schema: unknown, init?: Record<string, unknown>) => ({ ...init }),
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

import { GroupsPage } from "./GroupsPage";

let container: HTMLDivElement;
let root: ReturnType<typeof createRoot>;

beforeEach(() => {
  vi.clearAllMocks();
  mocks.deleteGroup.mockReset();
  mocks.domains = ["example.com"];
  mocks.canConfigure = true;
  mocks.beforeEachGuard = undefined;
  mocks.isSaaSMode = true;
  mocks.pagedGroups = [];
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => {
    root.unmount();
  });
  document.body.removeChild(container);
});

async function renderPage(): Promise<void> {
  await act(async () => {
    root.render(createElement(GroupsPage));
    await Promise.resolve();
  });
}

describe("GroupsPage directory sync", () => {
  it.each([
    { isSaaSMode: true, visible: false },
    { isSaaSMode: false, visible: true },
  ])(
    "shows the setup button only when self-hosted (SaaS: $isSaaSMode)",
    async ({ isSaaSMode, visible }) => {
      mocks.isSaaSMode = isSaaSMode;
      await renderPage();
      expect(
        container.textContent?.includes("settings.members.entra-sync.self")
      ).toBe(visible);
    }
  );
});

describe("GroupsPage create group sheet", () => {
  it.each([true,false])("shows the missing domain reason without hover (can configure: %s)",async canConfigure=>{
    mocks.domains = [];
    mocks.canConfigure = canConfigure;
    await renderPage();
    const create=screen.getByRole("button",{name:"common.create"});
    expect(create).toBeDisabled();
    expect(create).toHaveAccessibleDescription("settings.members.groups.workspace-domain-required");
    expect(screen.getByText("settings.members.groups.workspace-domain-required")).toBeVisible();
    const link=screen.queryByRole("link",{name:"common.configure"});
    if(canConfigure){
      expect(link).toHaveAttribute("href","/settings/general");
      await act(async()=>link?.click());
      expect(mocks.routerPush).toHaveBeenCalledWith(expect.objectContaining({hash:"#domain-restriction"}));
    } else expect(link).toBeNull();
    mocks.domains = ["example.com"];
    await renderPage();
    expect(create).toBeEnabled();
    expect(create).not.toHaveAttribute("aria-describedby");
    expect(screen.queryByText("settings.members.groups.workspace-domain-required")).toBeNull();
  });

  it("renders the title-required error under the title field", async () => {
    await renderPage();

    const createButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.create"
    ) as HTMLButtonElement;
    await act(async () => {
      createButton.click();
    });

    const sheet = container.querySelector(
      "[data-testid='sheet']"
    ) as HTMLDivElement;
    const titleInput = sheet.querySelector(
      "input[maxlength='200']"
    ) as HTMLInputElement;
    const titleField = titleInput.closest('[data-slot="form-field"]');
    const titleMessage = titleField?.querySelector('[data-slot="form-error"]');

    expect(titleMessage?.getAttribute("role")).toBe("alert");
    expect(titleMessage?.textContent).toBe(
      "settings.members.groups.form.title common.is-required"
    );
  });

  it("asks for explicit confirmation before closing with unsaved changes", async () => {
    await renderPage();

    const createButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.create"
    ) as HTMLButtonElement;
    await act(async () => {
      createButton.click();
    });

    const titleInput = container.querySelector(
      "input[maxlength='200']"
    ) as HTMLInputElement;
    await act(async () => {
      nativeChange(titleInput, "Developers");
      await Promise.resolve();
    });

    const cancelButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.cancel"
    ) as HTMLButtonElement;
    await act(async () => {
      cancelButton.click();
    });

    expect(container.querySelector("[data-testid='sheet']")).not.toBeNull();
    expect(
      container.querySelector("[data-testid='discard-dialog']")
    ).not.toBeNull();
    expect(container.textContent).toContain("common.leave-without-saving");

    const discardButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.discard-changes"
    ) as HTMLButtonElement;
    await act(async () => {
      discardButton.click();
    });

    expect(container.querySelector("[data-testid='sheet']")).toBeNull();
  });

  it("closes without a discard dialog after creating a modified group", async () => {
    await renderPage();

    const createButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.create"
    ) as HTMLButtonElement;
    await act(async () => {
      createButton.click();
    });

    const sheet = container.querySelector(
      "[data-testid='sheet']"
    ) as HTMLDivElement;
    const emailInput = sheet.querySelector(
      "input:not([data-testid='user-select']):not([maxlength])"
    ) as HTMLInputElement;
    const titleInput = sheet.querySelector(
      "input[maxlength='200']"
    ) as HTMLInputElement;
    await act(async () => {
      nativeChange(emailInput, "developers");
      nativeChange(titleInput, "Developers");
      await Promise.resolve();
    });

    const submitButton = [...container.querySelectorAll("button")]
      .filter((button) => button.textContent === "common.create")
      .at(-1) as HTMLButtonElement;
    await act(async () => {
      submitButton.click();
      await Promise.resolve();
    });

    expect(container.querySelector("[data-testid='discard-dialog']")).toBeNull();
    expect(container.querySelector("[data-testid='sheet']")).toBeNull();
  });

  it("replays a blocked sidebar push with its visit state after discarding changes", async () => {
    await renderPage();

    const createButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.create"
    ) as HTMLButtonElement;
    await act(async () => {
      createButton.click();
    });

    const titleInput = container.querySelector(
      "input[maxlength='200']"
    ) as HTMLInputElement;
    await act(async () => {
      nativeChange(titleInput, "Developers");
      await Promise.resolve();
    });

    let blocked = false;
    await act(async () => {
      mocks.beforeEachGuard?.(
        { fullPath: "/settings/users" },
        { fullPath: "/settings/groups" },
        (target?: boolean) => {
          blocked = target === false;
        },
        { historyAction: "PUSH", state: { sidebarPath: "/settings/users" } }
      );
      await Promise.resolve();
    });

    expect(blocked).toBe(true);
    expect(
      container.querySelector("[data-testid='discard-dialog']")
    ).not.toBeNull();

    const discardButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.discard-changes"
    ) as HTMLButtonElement;
    await act(async () => {
      discardButton.click();
      await Promise.resolve();
    });

    expect(mocks.routerPush).toHaveBeenCalledWith("/settings/users", {
      state: { sidebarPath: "/settings/users" },
    });
    expect(mocks.routerReplace).not.toHaveBeenCalled();
  });

  it("resets blocked route navigation after canceling the discard dialog", async () => {
    await renderPage();

    const createButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.create"
    ) as HTMLButtonElement;
    await act(async () => {
      createButton.click();
    });

    const titleInput = container.querySelector(
      "input[maxlength='200']"
    ) as HTMLInputElement;
    await act(async () => {
      nativeChange(titleInput, "Developers");
      await Promise.resolve();
    });

    const reset = vi.fn();
    let blocked = false;
    await act(async () => {
      mocks.beforeEachGuard?.(
        { fullPath: "/settings/users" },
        { fullPath: "/settings/groups" },
        (target?: boolean) => {
          blocked = target === false;
        },
        { historyAction: "PUSH", reset }
      );
      await Promise.resolve();
    });

    expect(blocked).toBe(true);
    expect(
      container.querySelector("[data-testid='discard-dialog']")
    ).not.toBeNull();

    const alertDialog = container.querySelector(
      "[data-testid='discard-dialog']"
    ) as HTMLDivElement;
    const cancelButton = [...alertDialog.querySelectorAll("button")].find(
      (button) => button.textContent === "common.cancel"
    ) as HTMLButtonElement;
    await act(async () => {
      cancelButton.click();
      await Promise.resolve();
    });

    expect(reset).toHaveBeenCalledTimes(1);
    expect(container.querySelector("[data-testid='sheet']")).not.toBeNull();
    expect(container.querySelector("[data-testid='discard-dialog']")).toBeNull();
    expect(mocks.routerPush).not.toHaveBeenCalled();
    expect(mocks.routerReplace).not.toHaveBeenCalled();
  });

  it("retries blocked pop navigation after discarding changes", async () => {
    await renderPage();

    const createButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.create"
    ) as HTMLButtonElement;
    await act(async () => {
      createButton.click();
    });

    const titleInput = container.querySelector(
      "input[maxlength='200']"
    ) as HTMLInputElement;
    await act(async () => {
      nativeChange(titleInput, "Developers");
      await Promise.resolve();
    });

    const retry = vi.fn();
    let blocked = false;
    await act(async () => {
      mocks.beforeEachGuard?.(
        { fullPath: "/settings/users" },
        { fullPath: "/settings/groups" },
        (target?: boolean) => {
          blocked = target === false;
        },
        { historyAction: "POP", retry }
      );
      await Promise.resolve();
    });

    expect(blocked).toBe(true);
    expect(
      container.querySelector("[data-testid='discard-dialog']")
    ).not.toBeNull();

    const discardButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.discard-changes"
    ) as HTMLButtonElement;
    await act(async () => {
      discardButton.click();
      await Promise.resolve();
    });

    expect(retry).toHaveBeenCalledTimes(1);
    expect(mocks.routerPush).not.toHaveBeenCalled();
    expect(mocks.routerReplace).not.toHaveBeenCalled();
  });
});

describe("GroupsPage group table", () => {
  async function openPendingDelete() {
    let finish!: () => void;
    mocks.deleteGroup.mockImplementationOnce(() => new Promise<void>((resolve) => { finish = resolve; }));
    mocks.pagedGroups = [
      { email: "", name: "groups/first", title: "First group", members: [], source: "" },
      { email: "", name: "groups/second", title: "Second group", members: [], source: "" },
    ];
    await renderPage();
    await act(async () => screen.getByText("First group").click());
    const sheet = screen.getByTestId("sheet");
    await act(async () => within(sheet).getByRole("button", { name: "common.delete" }).click());
    const dialog = screen.getByRole("dialog", { name: "settings.members.groups.delete-title" });
    await act(async () => within(dialog).getByRole("button", { name: "common.delete" }).click());
    expect(mocks.deleteGroup).toHaveBeenCalledExactlyOnceWith("groups/first");
    return { sheet, finish };
  }

  it("blocks close gestures, Cancel, and route changes until the group deletion settles", async () => {
    const { sheet, finish } = await openPendingDelete();
    expect(within(sheet).getByRole("button", { name: "common.cancel" })).toBeDisabled();
    expect(within(sheet).getByRole("button", { name: "Header close" })).toBeDisabled();
    await act(async () => within(sheet).getByRole("button", { name: "Request sheet dismissal" }).click());
    expect(screen.getByTestId("sheet")).toBe(sheet);
    const next = vi.fn();
    await act(async () => mocks.beforeEachGuard?.({ fullPath: "/settings/users" }, { fullPath: "/settings/groups" }, next));
    expect(next).toHaveBeenCalledWith(false);
    await act(async () => finish());
    expect(screen.queryByTestId("sheet")).toBeNull();
  });

  it("does not close a different group sheet when the previous deletion completes", async () => {
    const { finish } = await openPendingDelete();
    await act(async () => screen.getByText("Second group").click());
    expect(within(screen.getByTestId("sheet")).getByDisplayValue("Second group")).toBeInTheDocument();
    await act(async () => finish());
    expect(within(screen.getByTestId("sheet")).getByDisplayValue("Second group")).toBeInTheDocument();
  });

  it("keeps the row delete glyph at its original compact size", async () => {
    mocks.pagedGroups = [
      {
        email: "",
        members: [],
        name: "groups/example",
        source: "",
        title: "Example group",
      },
    ];
    await renderPage();
    const action = container.querySelector("button[aria-label='common.delete-target']");
    expect(action?.querySelector("svg.lucide-trash-2")).toHaveAttribute("width", "16");
  });

  it("renders a copy action for a group name", async () => {
    mocks.pagedGroups = [
      {
        email: "developers+dba@bytebase.com",
        members: [],
        name: "groups/developers+dba@bytebase.com",
        source: "",
        title: "Bytebase Developers",
      },
    ];

    await renderPage();

    expect(
      container.querySelector("[data-testid='copy-group-email']")
    ).toHaveAttribute("data-content", "groups/developers+dba@bytebase.com");
  });

  it("renders a copy action for a non-email group", async () => {
    mocks.pagedGroups = [
      {
        email: "",
        members: [],
        name: "groups/0b354368-73b8-439f-b207-d4df282d3cc7",
        source: "",
        title: "Non-email Group",
      },
    ];

    await renderPage();

    expect(
      container.querySelector("[data-testid='copy-group-email']")
    ).toHaveAttribute(
      "data-content",
      "groups/0b354368-73b8-439f-b207-d4df282d3cc7"
    );
  });
});
