import type {
  ButtonHTMLAttributes,
  InputHTMLAttributes,
  ReactNode,
} from "react";
import { fireEvent, within } from "@testing-library/react";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { PlanType } from "@/types/proto-es/v1/subscription_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const {
  mockUseProductIntro,
  mockPushNotification,
  mockUpdateProjectIamPolicy,
  mockPatchWorkspaceIamPolicy,
  owner,
  maximumRoleExpirationSeconds,
  maximumRequestExpirationSeconds,
  accountSelectProps,
  roleList,
  memberBindingList,
  conditionByExpression,
} = vi.hoisted(() => ({
  mockUseProductIntro: vi.fn(),
  mockPushNotification: vi.fn(),
  mockUpdateProjectIamPolicy: vi.fn(),
  mockPatchWorkspaceIamPolicy: vi.fn(),
  owner: {
    userName: "users/me@example.com",
    email: "me@example.com",
    workspaceName: "workspaces/default",
    subscriptionUnavailable: false,
    plan: undefined as PlanType | undefined,
    projectPermission: true,
    workspacePermission: true,
    projectState: 1,
    defaultProject: false,
    projectPolicyLoaded: true,
  },
  maximumRoleExpirationSeconds: { value: undefined as number | undefined },
  maximumRequestExpirationSeconds: { value: undefined as number | undefined },
  accountSelectProps: { value: undefined as { accountParents: string[] } | undefined },
  roleList: {
    value: [{ name: "roles/sqlEditorUser", permissions: [] }] as Array<{
      name: string;
      permissions: string[];
    }>,
  },
  memberBindingList: { value: [] as unknown[] },
  // What convertFromExpr reads from a binding's parsed condition, keyed by
  // the condition's expression.
  conditionByExpression: { value: {} as Record<string, unknown> },
}));

vi.mock("@/components/AccountMultiSelect", () => ({
  AccountMultiSelect: ({
    onChange,
    accountParents,
  }: {
    onChange: (members: string[]) => void;
    accountParents: string[];
  }) => {
    accountSelectProps.value = { accountParents };
    return createElement(
      "button",
      {
        "data-testid": "account-select",
        onClick: () => onChange(["user:dev1@example.com"]),
      },
      "select account"
    );
  },
}));

vi.mock("@/components/DatabaseResourceSelector", () => ({
  DatabaseResourceSelector: () =>
    createElement("div", { "data-testid": "database-resource-selector" }),
}));

vi.mock("@/components/EnvironmentSelect", async () =>
  (await import("@/test-utils/environmentSelectStub")).environmentSelectStub()
);

vi.mock("@/components/ExprEditor", () => ({
  ExprEditor: () => createElement("div", { "data-testid": "expr-editor" }),
}));

vi.mock("@/components/FeatureBadge", () => ({
  FeatureBadge: () => createElement("span", {}),
}));

vi.mock("@/components/LearnMoreLink", () => ({
  LearnMoreLink: () => createElement("a", {}),
}));

vi.mock("@/components/PermissionGuard", () => ({
  PermissionGuard: ({
    children,
  }: {
    children: (args: { disabled: boolean }) => ReactNode;
  }) => createElement("div", {}, children({ disabled: false })),
}));

vi.mock("@/components/RoleSelect", () => ({
  RoleSelect: ({
    value,
    onChange,
  }: {
    value: string[];
    onChange: (roles: string[]) => void;
  }) =>
    createElement("input", {
      "data-testid": "role-select",
      value: value[0] ?? "",
      onChange: (e: React.ChangeEvent<HTMLInputElement>) =>
        onChange(e.target.value ? [e.target.value] : []),
    }),
}));

vi.mock("@/components/role-grant/DirectExecutionCallout", () => ({
  DirectExecutionCallout: ({
    lead,
    scope,
  }: {
    lead: string;
    scope: { type: string; environments?: string[] };
  }) =>
    createElement("div", {
      "data-testid": "direct-execution-callout",
      "data-lead": lead,
      "data-scope": scope.type,
      "data-envs": scope.environments?.join(",") ?? "",
    }),
}));

vi.mock("@/lib/role", () => ({
  displayRoleTitleFromList: (role: string) => role,
  displayRoleDescriptionFromList: (role: string) => `DESC(${role})`,
}));

vi.mock("@/components/UserCell", () => ({
  UserCell: () => createElement("span", {}),
}));

vi.mock("@/components/ui/alert", () => ({
  AlertActions: () => null,
  Alert: ({
    children,
    description,
    title,
  }: {
    children?: ReactNode;
    description?: ReactNode;
    title?: ReactNode;
  }) => createElement("div", {}, title, description, children),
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
    variant: _variant,
    size: _size,
    ...props
  }: ButtonHTMLAttributes<HTMLButtonElement> & {
    size?: string;
    variant?: string;
  }) => createElement("button", { ...props, disabled, onClick }, children),
}));

vi.mock("@/lib/productIntro", () => ({
  GRANT_ACCESS_PRODUCT_INTRO: "grant-access",
  useProductIntro: mockUseProductIntro,
}));

vi.mock("@/components/ui/checkbox", () => ({
  Checkbox: ({
    checked,
    disabled,
    onCheckedChange,
  }: {
    checked?: boolean;
    disabled?: boolean;
    onCheckedChange?: () => void;
  }) =>
    createElement("input", {
      type: "checkbox",
      checked,
      disabled,
      onChange: onCheckedChange,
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

vi.mock("@/components/ui/sheet", () => ({
  Sheet: ({ children, open }: { children: ReactNode; open: boolean }) =>
    open ? createElement("div", { "data-testid": "sheet" }, children) : null,
  SheetBody: ({ children }: { children: ReactNode }) =>
    createElement("div", {}, children),
  SheetContent: ({ children }: { children: ReactNode }) =>
    createElement("div", {}, children),
  SheetFooter: ({ children }: { children: ReactNode }) =>
    createElement("div", {}, children),
  SheetHeader: ({ children }: { children: ReactNode }) =>
    createElement("div", {}, children),
  SheetTitle: ({ children }: { children: ReactNode }) =>
    createElement("h2", {}, children),
}));

vi.mock("@/components/ui/table", () => ({
  Table: ({
    children,
    className,
  }: {
    children: ReactNode;
    className?: string;
  }) => createElement("table", { className }, children),
  TableBody: ({ children }: { children: ReactNode }) =>
    createElement("tbody", {}, children),
  TableCell: ({ children }: { children: ReactNode }) =>
    createElement("td", {}, children),
  TableHead: ({ children }: { children: ReactNode }) =>
    createElement("th", {}, children),
  TableHeader: ({ children }: { children: ReactNode }) =>
    createElement("thead", {}, children),
  TableRow: ({ children }: { children: ReactNode }) =>
    createElement("tr", {}, children),
}));

vi.mock("@/components/ui/tabs", () => ({
  Tabs: ({ children }: { children: ReactNode }) =>
    createElement("div", {}, children),
  TabsList: ({ children }: { children: ReactNode }) =>
    createElement("div", {}, children),
  TabsPanel: ({ children }: { children: ReactNode }) =>
    createElement("div", {}, children),
  TabsTrigger: ({ children }: { children: ReactNode }) =>
    createElement("button", {}, children),
}));

vi.mock("@/components/ui/tooltip", () => ({
  Tooltip: ({ children, render }: { children: ReactNode; render?: ReactNode }) =>
    render ?? createElement("span", {}, children),
  BlockTooltip: ({ children }: { children: ReactNode }) =>
    createElement("span", {}, children),
}));

vi.mock("@/hooks/useEscapeKey", () => ({
  useEscapeKey: () => {},
}));

vi.mock("@/lib/project-member/utils", () => ({
  getRoleEnvironmentLimitationKind: vi.fn(() => undefined),
  getRolesEnvironmentLimitationKind: vi.fn(() => undefined),
  roleHasDatabaseLimitation: vi.fn((role: string) =>
    role.includes("sqlEditor")
  ),
}));

vi.mock("@/app/router", () => ({
  useNavigate: () => vi.fn(),
  WORKSPACE_ROUTE_GROUPS: "groups",
}));

vi.mock("@/modules/cel", () => ({
  buildCELExpr: vi.fn(),
  emptySimpleExpr: () => ({}),
  validateSimpleExpr: () => true,
  wrapAsGroup: (expr: unknown) => expr,
}));

vi.mock("@/types", () => ({
  ALL_USERS_USER_EMAIL: "allUsers",
  isDefaultProject: () => owner.defaultProject,
  PresetRoleType: { PROJECT_OWNER: "roles/projectOwner" },
  userBindingPrefix: "user:",
}));

vi.mock("@/types/proto-es/google/type/expr_pb", () => ({
  ExprSchema: {},
}));

vi.mock("@/types/proto-es/v1/common_pb", () => ({
  State: { ACTIVE: 1, DELETED: 2 },
}));

vi.mock("@/types/proto-es/v1/iam_policy_pb", () => ({
  BindingSchema: {},
}));

vi.mock("@/types/proto-es/v1/setting_service_pb", () => ({
  Setting_SettingName: { EMAIL: 1 },
}));

vi.mock("@/types/v1/user", () => ({
  AccountType: { USER: "USER" },
  getAccountTypeByEmail: () => "USER",
}));

vi.mock("@/utils", () => ({
  batchConvertParsedExprToCELString: vi.fn(),
  displayRoleTitle: (role: string) => role,
  formatAbsoluteDateTime: () => "",
  getDatabaseNameOptionConfig: () => ({ options: [] }),
  hasProjectPermissionV2: () => owner.projectPermission,
  hasWorkspacePermissionV2: () => owner.workspacePermission,
  isBindingPolicyExpired: () => false,
  sortRoles: (roles: string[]) => roles,
}));

vi.mock("@/utils/cel-attributes", () => ({
  CEL_ATTRIBUTE_RESOURCE_DATABASE: "resource.database",
  CEL_ATTRIBUTE_RESOURCE_SCHEMA_NAME: "resource.schema_name",
  CEL_ATTRIBUTE_RESOURCE_TABLE_NAME: "resource.table_name",
}));

vi.mock("@/utils/issue/cel", () => ({
  buildConditionExpr: (args: Record<string, unknown>) => ({ ...args }),
  convertFromExpr: (expr?: { expression?: string }) =>
    conditionByExpression.value[expr?.expression ?? ""] ?? {},
  readableCondition: (expr?: { expression?: string }) =>
    conditionByExpression.value[expr?.expression ?? ""] ?? {},
  stringifyConditionExpression: () => "",
}));

vi.mock("@/lib/memberBindings", () => ({
  getMemberBindings: () => memberBindingList.value,
  groupProjectRoleBindings: () => [],
}));

vi.mock("@bufbuild/protobuf", () => ({
  create: (_schema: unknown, init?: Record<string, unknown>) => ({ ...init }),
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({
    t: (key: string, options?: { count?: number }) =>
      key === "settings.members.show-more-accounts"
        ? `Show ${options?.count} more`
        : key,
  }),
}));

const projectIamPolicy = { bindings: [] as unknown[] };

vi.mock("@/stores", () => ({
  pushNotification: mockPushNotification,
}));

vi.mock("@/hooks/useAppState", () => ({
  useCurrentUser: () => ({
    email: owner.email,
    name: owner.userName,
  }),
  useEnvironmentList: () => [],
  usePlanFeature: () => true,
}));

vi.mock("@/stores/app", () => {
  const buildState = () => ({
    batchGetOrFetchUsers: vi.fn(async () => []),
    roleList: roleList.value,
    workspacePolicy: { bindings: [] },
    patchWorkspaceIamPolicy: mockPatchWorkspaceIamPolicy,
    currentUser: { name: owner.userName, email: owner.email },
    findWorkspaceRolesByMember: () => [],
    fetchWorkspaceIamPolicy: vi.fn(async () => undefined),
    // MembersPage now subscribes to projectPoliciesByName directly so it
    // re-renders when loadProjectIamPolicy() resolves. The getter form is
    // still used inside async handlers.
    projectPoliciesByName: owner.projectPolicyLoaded
      ? { "projects/sample-project": projectIamPolicy }
      : {},
    getProjectIamPolicy: () => projectIamPolicy,
    updateProjectIamPolicy: mockUpdateProjectIamPolicy,
    loadProjectIamPolicy: vi.fn(async () => undefined),
    projectsByName: {},
    getProjectByName: (name: string) => ({
      allowRequestRole: true,
      name,
      permissions: ["bb.projects.setIamPolicy"],
      state: owner.projectState,
    }),
    isSaaSMode: () => false,
    workspaceResourceName: () => owner.workspaceName,
    userCountInIam: () => 1,
    subscription: { plan: owner.plan },
    userCountLimit: () => owner.subscriptionUnavailable ? 0 : owner.plan ? 1 : 10,
    subscriptionUnavailable: () => owner.subscriptionUnavailable,
    hasFeature: () => true,
    settingsByName: {},
    getOrFetchSettingByName: vi.fn(),
    getSettingByName: () => undefined,
    getWorkspaceProfile: () => ({
      maximumRoleExpiration:
        maximumRoleExpirationSeconds.value === undefined
          ? undefined
          : { seconds: BigInt(maximumRoleExpirationSeconds.value) },
      maximumRequestExpiration:
        maximumRequestExpirationSeconds.value === undefined
          ? undefined
          : { seconds: BigInt(maximumRequestExpirationSeconds.value) },
    }),
  });
  const useAppStore = (selector?: (state: unknown) => unknown) =>
    selector ? selector(buildState()) : buildState();
  useAppStore.getState = () => buildState();
  return { useAppStore };
});

vi.mock("./MemberDatabaseResourceName", () => ({
  MemberDatabaseResourceName: () => null,
}));

vi.mock("@/components/HumanizeTs", () => ({
  HumanizeTs: ({ tsMs }: { tsMs: number }) =>
    createElement("time", {}, new Date(tsMs).toISOString()),
}));

vi.mock("@/modules/access-control/RequestRoleSheet", () => ({
  RequestRoleSheet: () => null,
}));

import { buildCELExpr } from "@/modules/cel";
import {
  getRoleEnvironmentLimitationKind,
  getRolesEnvironmentLimitationKind,
} from "@/lib/project-member/utils";
import { directExecutionDriver } from "@/test-utils/directExecutionDriver";
import { nativeChange } from "@/test-utils/nativeChange";
import { MembersPage } from "./MembersPage";

let container: HTMLDivElement;
let root: ReturnType<typeof createRoot>;

beforeEach(() => {
  vi.clearAllMocks();
  mockUpdateProjectIamPolicy.mockReset().mockResolvedValue(undefined);
  mockPatchWorkspaceIamPolicy.mockReset().mockResolvedValue(undefined);
  Object.assign(owner, {
    subscriptionUnavailable: false,
    plan: undefined,
    userName: "users/me@example.com",
    email: "me@example.com",
    workspaceName: "workspaces/default",
    projectPermission: true,
    workspacePermission: true,
    projectState: 1,
    defaultProject: false,
    projectPolicyLoaded: true,
  });
  maximumRoleExpirationSeconds.value = undefined;
  maximumRequestExpirationSeconds.value = undefined;
  accountSelectProps.value = undefined;
  roleList.value = [{ name: "roles/sqlEditorUser", permissions: [] }];
  memberBindingList.value = [];
  conditionByExpression.value = {};
  projectIamPolicy.bindings = [];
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
    root.render(createElement(MembersPage, { projectId: "sample-project" }));
    await Promise.resolve();
  });
}

async function renderWorkspacePage(): Promise<void> {
  await act(async () => {
    root.render(createElement(MembersPage));
    await Promise.resolve();
  });
}

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

it("does not recommend an upgrade when the workspace seat limit is unknown", async () => {
  owner.subscriptionUnavailable = true;
  await renderWorkspacePage();
  expect(container.textContent).toContain("subscription.load-failed");
  expect(container.textContent).not.toContain("subscription.usage.user-count");
});

it("shows Cloud seat usage without an upgrade prompt", async () => {
  owner.plan = PlanType.CLOUD;
  await renderWorkspacePage();
  expect(container).toHaveTextContent("subscription.usage.user-count.runoutof");
  expect(container).not.toHaveTextContent("subscription.usage.user-count.upgrade");
});

describe("MembersPage bulk revocation confirmation", () => {
  const a = "user:member-a@example.com";
  const b = "user:member-b@example.com";

  function setMembers(members = [a, b]) {
    const binding = { role: "roles/sqlEditorUser", members };
    projectIamPolicy.bindings = [binding];
    memberBindingList.value = members.map((member) => ({
      type: "users",
      title: member,
      binding: member,
      user: { email: member.slice(5), name: `users/${member.slice(5)}` },
      workspaceLevelRoles: new Set(),
      projectRoleBindings: [binding],
    }));
  }

  function memberCheckbox(index: number) {
    return container.querySelectorAll<HTMLInputElement>(
      'tbody input[type="checkbox"]'
    )[index];
  }

  async function openReview() {
    act(() => fireEvent.click(memberCheckbox(0)));
    return reviewSelection();
  }

  async function reviewSelection() {
    const trigger = Array.from(
      container.querySelectorAll<HTMLButtonElement>("button")
    ).find((button) => button.textContent === "settings.members.revoke-access")!;
    act(() => trigger.click());
    await flush();
    const popup = document.querySelector<HTMLElement>('[role="dialog"]')!;
    expect(popup).not.toBeNull();
    return popup;
  }

  function confirm(popup: HTMLElement) {
    Array.from(popup.querySelectorAll<HTMLButtonElement>("button"))
      .find((button) => button.textContent === "settings.members.revoke-access")!
      .click();
  }

  it("shows three accounts without an expansion action", async () => {
    setMembers([a, b, "user:member-c@example.com"]);
    await renderPage();
    act(() => fireEvent.click(container.querySelector("thead input")!));
    const popup = await reviewSelection();
    expect(within(popup).getAllByRole("listitem")).toHaveLength(3);
    expect(popup.querySelector("[aria-expanded]")).toBeNull();
  });

  it("previews three accounts but revokes the entire reviewed selection", async () => {
    const members = Array.from({ length: 24 }, (_, i) => `user:person-${i}@example.com`);
    setMembers(members);
    await renderWorkspacePage();
    act(() => fireEvent.click(container.querySelector("thead input")!));
    const popup = await reviewSelection();
    const review = within(popup);
    const toggle = review.getByRole("button", { name: "Show 21 more" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(review.getAllByRole("listitem")).toHaveLength(3);
    expect(popup).not.toHaveTextContent("person-23@example.com");
    act(() => fireEvent.click(toggle));
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(toggle).toHaveTextContent("common.show-less");
    expect(review.getAllByRole("listitem")).toHaveLength(24);
    expect(popup).toHaveTextContent("person-23@example.com");
    act(() => fireEvent.click(toggle));
    expect(review.getAllByRole("listitem")).toHaveLength(3);
    act(() => fireEvent.click(toggle));
    act(() => fireEvent.click(review.getByRole("button", { name: "common.cancel" })));
    await flush();
    expect(mockPatchWorkspaceIamPolicy).not.toHaveBeenCalled();
    const reopened = await reviewSelection();
    expect(within(reopened).getAllByRole("listitem")).toHaveLength(3);
    await act(async () => confirm(reopened));
    expect(mockPatchWorkspaceIamPolicy).toHaveBeenCalledWith(
      members.map((member) => ({ member, roles: [] }))
    );
  });

  it("keeps the All users warning visible even when the target is outside the preview", async () => {
    setMembers([a, b, "user:member-c@example.com", "allUsers"]);
    await renderWorkspacePage();
    act(() => fireEvent.click(container.querySelector("thead input")!));
    const popup = await reviewSelection();
    expect(popup).toHaveTextContent("Show 1 more");
    expect(popup).toHaveTextContent("settings.members.revoke-allusers-alert");
  });

  it("does not offer workspace actions while the project policy is unavailable", async () => {
    owner.projectPolicyLoaded = false;
    owner.workspacePermission = true;
    await renderPage();
    const grant = Array.from(container.querySelectorAll("button")).find(button => button.textContent?.includes("settings.members.grant-access"));
    expect(grant).toBeDisabled();
    expect(container.querySelector("button[aria-label='common.edit-target']")).toBeNull();
  });

  it("retries reviewed members against the current policy without revoking the changed selection", async () => {
    setMembers();
    let rejectFirst!: (error: Error) => void;
    mockUpdateProjectIamPolicy.mockImplementationOnce(
      () => new Promise<void>((_, reject) => { rejectFirst = reject; })
    );
    await renderPage();
    const popup = await openReview();
    await act(async () => confirm(popup));
    await act(async () => confirm(popup));
    expect(popup).toHaveAttribute("aria-busy", "true");
    expect(mockUpdateProjectIamPolicy).toHaveBeenCalledTimes(1);
    expect(mockUpdateProjectIamPolicy.mock.calls[0][1].bindings[0].members).toEqual([b]);
    act(() => {
      for (const index of [0, 1]) {
        fireEvent.pointerDown(memberCheckbox(index));
        fireEvent.pointerUp(memberCheckbox(index));
        fireEvent.click(memberCheckbox(index));
      }
    });
    expect(memberCheckbox(0)).not.toBeChecked();
    expect(memberCheckbox(1)).toBeChecked();
    expect(popup).toHaveTextContent("account-list.project-scope");
    expect(popup).toHaveTextContent("member-a@example.com");
    expect(popup).not.toHaveTextContent("member-b@example.com");
    expect(popup).toHaveAttribute("aria-busy", "true");
    const c = "user:member-c@example.com";
    projectIamPolicy.bindings = [{ role: "roles/sqlEditorUser", members: [a, b, c] }];
    await act(async () => rejectFirst(new Error("Unavailable")));
    expect(popup).toHaveTextContent("common.failed");
    await act(async () => confirm(popup));
    expect(mockUpdateProjectIamPolicy.mock.calls[1][1].bindings[0].members).toEqual([b, c]);
    expect(memberCheckbox(1)).toBeChecked();
    expect(mockPatchWorkspaceIamPolicy).not.toHaveBeenCalled();
  });

  it("retries only the reviewed workspace members after the live selection changes", async () => {
    setMembers();
    let rejectFirst!: (error: Error) => void;
    mockPatchWorkspaceIamPolicy.mockImplementationOnce(
      () => new Promise<void>((_, reject) => { rejectFirst = reject; })
    );
    await renderWorkspacePage();
    const popup = await openReview();
    expect(popup).toHaveTextContent("account-list.workspace-scope");
    expect(popup).toHaveTextContent("member-a@example.com");
    await act(async () => confirm(popup));
    act(() => {
      for (const index of [0, 1]) fireEvent.click(memberCheckbox(index));
    });
    await act(async () => rejectFirst(new Error("Unavailable")));
    expect(popup).toHaveTextContent("Unavailable");
    await act(async () => confirm(popup));
    expect(mockPatchWorkspaceIamPolicy).toHaveBeenNthCalledWith(1, [{ member: a, roles: [] }]);
    expect(mockPatchWorkspaceIamPolicy).toHaveBeenNthCalledWith(2, [{ member: a, roles: [] }]);
    expect(mockUpdateProjectIamPolicy).not.toHaveBeenCalled();
    expect(memberCheckbox(1)).toBeChecked();
  });

  it.each(["workspace", "another project"])(
    "does not apply a project review after changing scope to %s",
    async (scope) => {
      setMembers();
      await renderPage();
      const popup = await openReview();
      await act(async () => {
        root.render(createElement(MembersPage, {
          projectId: scope === "workspace" ? undefined : "another-project",
        }));
      });
      await act(async () => confirm(popup));
      expect(mockUpdateProjectIamPolicy).not.toHaveBeenCalled();
      expect(mockPatchWorkspaceIamPolicy).not.toHaveBeenCalled();
    }
  );

  it.each(["user", "email", "workspace", "permission", "archived project", "default project", "unloaded policy"])(
    "does not submit a reviewed project revocation after its %s changes",
    async (change) => {
      setMembers();
      await renderPage();
      const popup = await openReview();
      if (change === "user") owner.userName = "users/another@example.com";
      if (change === "email") owner.email = "another@example.com";
      if (change === "workspace") owner.workspaceName = "workspaces/another";
      if (change === "permission") owner.projectPermission = false;
      if (change === "archived project") owner.projectState = 2;
      if (change === "default project") owner.defaultProject = true;
      if (change === "unloaded policy") owner.projectPolicyLoaded = false;
      await act(async () => confirm(popup));
      expect(mockUpdateProjectIamPolicy).not.toHaveBeenCalled();
      expect(mockPatchWorkspaceIamPolicy).not.toHaveBeenCalled();
    }
  );

  it("does not retry in a different owner after a pending request fails", async () => {
    setMembers();
    let rejectFirst!: (error: Error) => void;
    mockUpdateProjectIamPolicy.mockImplementationOnce(
      () => new Promise<void>((_, reject) => { rejectFirst = reject; })
    );
    await renderPage();
    const popup = await openReview();
    await act(async () => confirm(popup));
    owner.workspaceName = "workspaces/another";
    await act(async () => rejectFirst(new Error("Unavailable")));
    await act(async () => confirm(popup));
    expect(mockUpdateProjectIamPolicy).toHaveBeenCalledTimes(1);
    expect(mockPatchWorkspaceIamPolicy).not.toHaveBeenCalled();
  });

  it("rechecks workspace revocation permission before submitting", async () => {
    setMembers();
    await renderWorkspacePage();
    const popup = await openReview();
    owner.workspacePermission = false;
    await act(async () => confirm(popup));
    expect(mockPatchWorkspaceIamPolicy).not.toHaveBeenCalled();
  });

  it("retains the All Users warning when the live selection changes", async () => {
    setMembers(["allUsers", b]);
    let finish!: () => void;
    mockPatchWorkspaceIamPolicy.mockImplementationOnce(
      () => new Promise<void>((resolve) => { finish = resolve; })
    );
    await renderWorkspacePage();
    const popup = await openReview();
    expect(popup).toHaveTextContent("settings.members.revoke-allusers-alert");
    await act(async () => confirm(popup));
    act(() => fireEvent.click(memberCheckbox(0)));
    expect(popup).toHaveAttribute("aria-busy", "true");
    expect(popup).toHaveTextContent("settings.members.revoke-allusers-alert");
    await act(async () => finish());
  });

  it("prevents revoking the current member from a reviewed selection", async () => {
    setMembers([`user:${owner.email}`, b]);
    await renderPage();
    const popup = await openReview();
    await act(async () => confirm(popup));
    expect(mockUpdateProjectIamPolicy).not.toHaveBeenCalled();
    expect(popup).toHaveTextContent("settings.members.cannot-revoke-self");
    expect(mockPushNotification).toHaveBeenCalledWith(expect.objectContaining({
      title: "settings.members.cannot-revoke-self",
    }));
  });
});

describe("MembersPage project role grant drawer", () => {
  it("provides workspace and project parents to the account selector", async () => {
    await renderPage();

    const grantButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "settings.members.grant-access"
    ) as HTMLButtonElement;
    await act(async () => {
      grantButton.click();
    });
    await flush();

    expect(accountSelectProps.value?.accountParents).toEqual([
      "workspaces/default",
      "projects/sample-project",
    ]);
  });

  it("uses maximum role expiration instead of request expiration for direct role grants", async () => {
    maximumRequestExpirationSeconds.value = 30 * 24 * 60 * 60;

    await renderPage();

    const grantButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "settings.members.grant-access"
    ) as HTMLButtonElement;
    await act(async () => {
      grantButton.click();
    });
    await flush();

    const roleInput = container.querySelector(
      "[data-testid='role-select']"
    ) as HTMLInputElement;
    await act(async () => {
      nativeChange(roleInput, "roles/sqlEditorUser");
    });
    await flush();

    expect(container.textContent).not.toContain(
      "common.expiration-max-hint"
    );

    maximumRoleExpirationSeconds.value = 7 * 24 * 60 * 60;
    maximumRequestExpirationSeconds.value = undefined;

    await renderPage();
    await act(async () => {
      (
        [...container.querySelectorAll("button")].find(
          (button) => button.textContent === "settings.members.grant-access"
        ) as HTMLButtonElement
      ).click();
    });
    await flush();

    const roleInputWithRoleCap = container.querySelector(
      "[data-testid='role-select']"
    ) as HTMLInputElement;
    await act(async () => {
      nativeChange(roleInputWithRoleCap, "roles/sqlEditorUser");
    });
    await flush();

    expect(container.textContent).toContain(
      "common.expiration-max-hint"
    );
  });

  it("uses the graphical expression editor for database CEL scope", async () => {
    await renderPage();

    const grantButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "settings.members.grant-access"
    ) as HTMLButtonElement;
    await act(async () => {
      grantButton.click();
    });
    await flush();

    const accountButton = container.querySelector(
      "[data-testid='account-select']"
    ) as HTMLButtonElement;
    await act(async () => {
      accountButton.click();
    });

    const roleInput = container.querySelector(
      "[data-testid='role-select']"
    ) as HTMLInputElement;
    await act(async () => {
      nativeChange(roleInput, "roles/sqlEditorUser");
    });
    await flush();

    const expressionRadio = [
      ...container.querySelectorAll<HTMLElement>('[role="radio"]'),
    ].find(
      (radio) => radio.parentElement?.textContent === "CEL Expression"
    ) as HTMLElement;
    await act(async () => {
      expressionRadio.click();
    });
    await flush();

    expect(
      container.querySelector("[data-testid='expr-editor']")
    ).not.toBeNull();
    expect(
      container.querySelector(
        "textarea[placeholder='e.g. resource.database_name.startsWith(\"employee_\")']"
      )
    ).toBeNull();
  });

  it("shows an error when CEL expression parsing fails", async () => {
    vi.mocked(buildCELExpr).mockRejectedValueOnce(new Error("parse failed"));

    await renderPage();

    const grantButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "settings.members.grant-access"
    ) as HTMLButtonElement;
    await act(async () => {
      grantButton.click();
    });
    await flush();

    const accountButton = container.querySelector(
      "[data-testid='account-select']"
    ) as HTMLButtonElement;
    await act(async () => {
      accountButton.click();
    });

    const roleInput = container.querySelector(
      "[data-testid='role-select']"
    ) as HTMLInputElement;
    await act(async () => {
      nativeChange(roleInput, "roles/sqlEditorUser");
    });
    await flush();

    const expressionRadio = [
      ...container.querySelectorAll<HTMLElement>('[role="radio"]'),
    ].find(
      (radio) => radio.parentElement?.textContent === "CEL Expression"
    ) as HTMLElement;
    await act(async () => {
      expressionRadio.click();
    });
    await flush();

    const createButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.create"
    ) as HTMLButtonElement;
    await act(async () => {
      createButton.click();
    });
    await flush();

    expect(mockPushNotification).toHaveBeenCalledWith({
      module: "bytebase",
      style: "CRITICAL",
      title: "project.members.request-role.failed-to-build-expression",
    });
    expect(mockUpdateProjectIamPolicy).not.toHaveBeenCalled();
  });
});

describe("MembersPage direct DDL/DML execution", () => {
  const isDdlRole = (role: string) =>
    role === "roles/sqlEditorUser" ? "DDL/DML" : undefined;
  beforeEach(() => {
    vi.mocked(getRoleEnvironmentLimitationKind).mockImplementation(isDdlRole);
    vi.mocked(getRolesEnvironmentLimitationKind).mockImplementation(
      (roles: string[]) =>
        roles.map(isDdlRole).find((kind) => kind !== undefined)
    );
  });
  afterEach(() => {
    // Back to the module mock's `() => undefined`.
    vi.mocked(getRoleEnvironmentLimitationKind).mockReset();
    vi.mocked(getRolesEnvironmentLimitationKind).mockReset();
  });
  async function clickGrantAccess(): Promise<void> {
    const grantButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "settings.members.grant-access"
    ) as HTMLButtonElement;
    await act(async () => {
      grantButton.click();
    });
    await flush();
  }
  async function openGrantDrawerWithRole(role: string): Promise<void> {
    await renderPage();
    await clickGrantAccess();
    await act(async () => {
      (
        container.querySelector(
          "[data-testid='account-select']"
        ) as HTMLButtonElement
      ).click();
    });
    await selectRole(role);
  }
  const field = directExecutionDriver(flush);
  async function selectRole(role: string): Promise<void> {
    await act(async () => {
      nativeChange(
        container.querySelector(
          "[data-testid='role-select']"
        ) as HTMLInputElement,
        role
      );
    });
    await flush();
  }
  function getCreateButton(): HTMLButtonElement {
    return [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.create"
    ) as HTMLButtonElement;
  }
  async function clickCreate(): Promise<void> {
    await act(async () => {
      getCreateButton().click();
    });
    await flush();
  }
  function savedEnvironments(): string[] | undefined {
    expect(mockUpdateProjectIamPolicy).toHaveBeenCalledTimes(1);
    const policy = mockUpdateProjectIamPolicy.mock.calls[0][1] as {
      bindings: { condition: { environments?: string[] } }[];
    };
    return policy.bindings.at(-1)?.condition.environments;
  }

  it("shows the role's description under the select", async () => {
    await openGrantDrawerWithRole("roles/sqlEditorUser");
    expect(container.textContent).toContain("DESC(roles/sqlEditorUser)");
  });

  it("off by default hands the condition builder the empty list, as the old empty picker did", async () => {
    await openGrantDrawerWithRole("roles/sqlEditorUser");
    expect(field.getSwitch().getAttribute("aria-checked")).toBe("false");
    expect(container.textContent).toContain(
      "project.members.direct-execution.none"
    );
    expect(container.querySelector("[data-testid='env-multi-select']")).toBeNull();
    await clickCreate();
    expect(savedEnvironments()).toEqual([]);
  });

  it("on with nothing picked cannot be created", async () => {
    await openGrantDrawerWithRole("roles/sqlEditorUser");
    await field.toggle();
    expect(container.textContent).toContain(
      "project.members.direct-execution.environment-required"
    );
    expect(getCreateButton().disabled).toBe(true);
  });

  it("on with a pick writes the picked list and shows the grant lead", async () => {
    await openGrantDrawerWithRole("roles/sqlEditorUser");
    await field.toggle();
    await field.pickStaging();
    const callout = container.querySelector(
      "[data-testid='direct-execution-callout']"
    ) as HTMLElement;
    expect(callout.getAttribute("data-lead")).toBe("grant");
    expect(callout.getAttribute("data-envs")).toBe("environments/staging");
    expect(getCreateButton().disabled).toBe(false);
    await clickCreate();
    expect(savedEnvironments()).toEqual(["environments/staging"]);
  });

  it("a role change turns the switch off", async () => {
    await openGrantDrawerWithRole("roles/sqlEditorUser");
    await field.toggle();
    expect(field.getSwitch().getAttribute("aria-checked")).toBe("true");
    await selectRole("roles/projectOwner");
    expect(field.getSwitch()).toBeNull();
    await selectRole("roles/sqlEditorUser");
    expect(field.getSwitch().getAttribute("aria-checked")).toBe("false");
    expect(container.textContent).not.toContain(
      "project.members.direct-execution.environment-required"
    );
  });

  it("the workspace sheet says an unscoped grant runs everywhere, for a role that carries the permission", async () => {
    await renderWorkspacePage();
    await clickGrantAccess();
    const callout = () =>
      container.querySelector("[data-testid='direct-execution-callout']");
    expect(callout()).toBeNull();
    await selectRole("roles/projectViewer");
    expect(callout()).toBeNull();
    await selectRole("roles/sqlEditorUser");
    expect(callout()?.getAttribute("data-lead")).toBe("binding");
    expect(callout()?.getAttribute("data-scope")).toBe("all");
  });
});

describe("MembersPage onboarding intro", () => {
  it("binds Grant Access only on the editable workspace page", async () => {
    await renderWorkspacePage();

    expect(mockUseProductIntro).toHaveBeenCalledWith({
      id: "grant-access",
      title: "workspace-setup-guide.intro.grant-access-title",
      description: "workspace-setup-guide.intro.grant-access-description",
      disabled: false,
    });
    const grantButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "settings.members.grant-access"
    );
    expect(grantButton).toHaveAttribute(
      "data-product-intro-target",
      "grant-access"
    );

    mockUseProductIntro.mockClear();
    await renderPage();
    expect(mockUseProductIntro).toHaveBeenCalledWith(
      expect.objectContaining({ id: "grant-access", disabled: true })
    );
  });
});

describe("MembersPage workspace role grant drawer", () => {
  it("shows the selected roles' permissions", async () => {
    roleList.value = [
      {
        name: "roles/workspaceDBA",
        permissions: ["bb.instances.get", "bb.instances.list"],
      },
    ];
    await renderWorkspacePage();

    const grantButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "settings.members.grant-access"
    ) as HTMLButtonElement;
    await act(async () => {
      grantButton.click();
    });
    await flush();

    const roleInput = container.querySelector(
      "[data-testid='role-select']"
    ) as HTMLInputElement;
    await act(async () => {
      nativeChange(roleInput, "roles/workspaceDBA");
    });
    await flush();

    expect(container.textContent).toContain("common.permissions");
    expect(container.textContent).toContain("bb.instances.get");
    expect(container.textContent).toContain("bb.instances.list");
  });
});

describe("MembersPage member drawer", () => {
  const member = "user:dev1@example.com";

  async function openMemberDrawer(binding = member): Promise<void> {
    const email = binding.replace(/^user:/, "");
    memberBindingList.value = [
      {
        type: "users",
        title: "Dev One",
        binding,
        user: { email, name: `users/${email}` },
        workspaceLevelRoles: new Set(),
        projectRoleBindings: projectIamPolicy.bindings,
      },
    ];
    await renderPage();
    const editButton = container.querySelector(
      "button[aria-label='common.edit-target']"
    ) as HTMLButtonElement;
    await act(async () => {
      editButton.click();
    });
    await flush();
  }

  it.each(["allUsers", "user:allUsers", member])(
    "warns about shared access only for an All users role removal: %s",
    async (principal) => {
      projectIamPolicy.bindings = [
        { role: "roles/sqlEditorUser", members: [principal] },
      ];
      await openMemberDrawer(principal);
      act(() => container.querySelector<HTMLButtonElement>(
        "button[aria-label='common.delete-target']"
      )!.click());
      await flush();
      const popup = document.querySelector<HTMLElement>('[role="dialog"]')!;
      expect(popup).toHaveTextContent("project.members.revoke-role-from-member");
      expect(popup).not.toHaveTextContent("settings.members.revoke-access-alert");
      const warning = "settings.members.revoke-allusers-role-alert";
      if (principal === member) {
        expect(popup).not.toHaveTextContent(warning);
      } else {
        expect(popup).toHaveTextContent(warning);
      }
    }
  );

  it("does not revoke from an open member drawer after losing permission", async () => {
    projectIamPolicy.bindings = [{ role: "roles/projectDeveloper", members: [member] }];
    await openMemberDrawer();
    const revoke = (parent: ParentNode) =>
      Array.from(parent.querySelectorAll("button")).find(
        (button) => button.textContent === "settings.members.revoke-access"
      )!;
    act(() => revoke(container.querySelector('[data-testid="sheet"]')!).click());
    await flush();
    owner.projectPermission = false;
    await act(async () => revoke(document.querySelector('[role="dialog"]')!).click());
    expect(mockUpdateProjectIamPolicy).not.toHaveBeenCalled();
  });

  it("shows each binding's expiration once, in its card header, not as a column", async () => {
    projectIamPolicy.bindings = [
      { role: "roles/projectDeveloper", members: [member] },
      {
        role: "roles/sqlEditorUser",
        members: [member],
        parsedExpr: { expression: "scoped" },
      },
    ];
    conditionByExpression.value = {
      scoped: {
        expiredTime: "2099-01-01T00:00:00.000Z",
        databaseResources: [
          { databaseFullName: "instances/prod/databases/hr", table: "a" },
          { databaseFullName: "instances/prod/databases/hr", table: "b" },
        ],
      },
    };
    await openMemberDrawer();

    const headers = [...container.querySelectorAll("th")].map(
      (th) => th.textContent
    );
    expect(headers).not.toContain("common.expiration");
    expect(container.textContent).toContain(
      "common.expirationproject.members.never-expires"
    );
    expect(
      container.textContent?.split("2099-01-01T00:00:00.000Z").length
    ).toBe(2);
  });

  it("shows the full CEL for a pattern scope instead of an all-resource table", async () => {
    const expression = 'resource.table_name.contains("archive")';
    projectIamPolicy.bindings = [
      {
        role: "roles/sqlEditorUser",
        members: [member],
        condition: { expression },
        parsedExpr: { expression: "pattern" },
      },
    ];
    conditionByExpression.value = {
      pattern: { expiredTime: "2099-01-01T00:00:00.000Z" },
    };
    await openMemberDrawer();

    expect(container.querySelector("pre")?.textContent).toBe(expression);
    expect(container.querySelector('[data-testid="sheet"] table')).toBeNull();
    expect(container.textContent).toContain("2099-01-01T00:00:00.000Z");
  });

  it("drops every card of a revoked role, even when the policy holds the same binding twice", async () => {
    const duplicate = { role: "roles/sqlEditorUser", members: [member] };
    const kept = { role: "roles/projectDeveloper", members: [member] };
    projectIamPolicy.bindings = [duplicate, { ...duplicate }, kept];
    await openMemberDrawer();
    const cardDeleteButtons = () =>
      container.querySelectorAll("button[aria-label='common.delete-target']");
    expect(cardDeleteButtons()).toHaveLength(3);
    for (const button of cardDeleteButtons()) {
      expect(button.querySelector("svg")).toHaveAttribute("width", "16");
    }

    projectIamPolicy.bindings = [kept];
    await renderPage();
    await flush();

    expect(cardDeleteButtons()).toHaveLength(1);
  });

  it("renders empty member results outside the horizontal scroll table without a forced minimum width", async () => {
    memberBindingList.value = [
      {
        type: "users",
        title: "Dev One",
        binding: member,
        user: { email: "dev1@example.com", name: "users/dev1@example.com" },
        workspaceLevelRoles: new Set(),
        projectRoleBindings: [
          { role: "roles/projectDeveloper", members: [member] },
        ],
      },
    ];
    await renderPage();
    await flush();

    const populatedTable = container.querySelector("table");
    expect(populatedTable?.className).toContain("min-w-150");

    memberBindingList.value = [];
    await renderPage();
    await flush();

    const emptyTable = container.querySelector("table");
    expect(emptyTable?.className ?? "").not.toContain("min-w-150");
    const emptyState = Array.from(container.querySelectorAll("div")).find(
      (el) => el.textContent === "common.no-data"
    );
    expect(emptyState).toBeTruthy();
    expect(emptyState?.closest("table")).toBeNull();
    expect(emptyState?.closest(".overflow-x-auto")).toBeNull();
  });
});
