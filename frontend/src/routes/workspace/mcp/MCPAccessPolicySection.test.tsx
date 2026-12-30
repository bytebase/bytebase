import type { ReactElement } from "react";
import { within } from "@testing-library/react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import {
  MCP_CAPABILITY_ROWS,
  type MCPCapabilityRowId,
  servedRows,
} from "@/components/mcp/mcpCapabilityRows";
import {
  MCP_CAPABILITY_CHOICES,
  type MCPMode,
} from "@/components/mcp/mcpPolicy";
import { State } from "@/types/proto-es/v1/common_pb";
import {
  MCPSetting_Capability,
  MCPSetting_Customized_Row,
  MCPSetting_ProjectScope,
} from "@/types/proto-es/v1/setting_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useUnsavedChangesGuard: vi.fn(),
  upsertSetting: vi.fn(),
  getOrFetchSettingByName: vi.fn(),
  fetchSettingByName: vi.fn(),
  storedSetting: { value: undefined as unknown },
  fetchProjectList: vi.fn(),
  batchGetOrFetchProjects: vi.fn(),
  getProjectByName: vi.fn(),
  loadServerInfo: vi.fn(),
  refreshServerInfo: vi.fn(),
  serverInfo: {
    value: {
      mcpSetting: { capability: 3 },
    } as
      | {
          mcpSetting?: {
            capability: MCPSetting_Capability;
            projectScope?: MCPSetting_ProjectScope;
            customized?: { allowedRows: MCPSetting_Customized_Row[] };
          };
          defaultProject?: string;
        }
      | undefined,
  },
  permissionDisabled: { value: false },
  permissionGuard: vi.fn(),
  pushNotification: vi.fn(),
}));

vi.mock("@/hooks/useUnsavedChangesGuard", () => ({
  useUnsavedChangesGuard: mocks.useUnsavedChangesGuard,
}));

vi.mock("@/components/PermissionGuard", () => ({
  PermissionGuard: ({
    permissions,
    children,
  }: {
    permissions: string[];
    children: (props: { disabled: boolean }) => ReactElement;
  }) => {
    mocks.permissionGuard(permissions);
    return children({ disabled: mocks.permissionDisabled.value });
  },
}));

vi.mock("@/stores", () => ({ pushNotification: mocks.pushNotification }));

// The real page size reads the signed-in user from the store mocked above.
vi.mock("@/utils/pagination", () => ({ getDefaultPagination: () => 50 }));

vi.mock("@/stores/app", () => {
  const state = {
    upsertSetting: mocks.upsertSetting,
    getOrFetchSettingByName: mocks.getOrFetchSettingByName,
    fetchSettingByName: mocks.fetchSettingByName,
    fetchProjectList: mocks.fetchProjectList,
    batchGetOrFetchProjects: mocks.batchGetOrFetchProjects,
    getProjectByName: mocks.getProjectByName,
    loadServerInfo: mocks.loadServerInfo,
    refreshServerInfo: mocks.refreshServerInfo,
    get settingsByName() {
      return mocks.storedSetting.value
        ? { "settings/MCP": mocks.storedSetting.value }
        : {};
    },
    get serverInfo() {
      return mocks.serverInfo.value;
    },
  };
  const useAppStore = (selector: (s: unknown) => unknown) => selector(state);
  useAppStore.getState = () => state;
  return { useAppStore };
});

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string, vars?: Record<string, string>) =>
      vars ? `${key}(${Object.values(vars).join(",")})` : key,
  }),
  initReactI18next: { type: "3rdParty", init: () => {} },
}));

let MCPAccessPolicySection: typeof import("./MCPAccessPolicySection").MCPAccessPolicySection;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  return {
    container,
    render: () => act(() => root.render(element)),
    unmount: () => act(() => root.unmount()),
  };
};

const READ_ONLY_LINE = "settings.mcp.ladder.total(6,25)";

const projectsLine = (container: HTMLElement) =>
  within(container).getByRole("button", {
    name: /^settings\.mcp\.policy\.projects\.title/,
  });

const projectTags = (container: HTMLElement) =>
  within(within(container).getByRole("list", { name: "common.projects" }))
    .getAllByRole("listitem")
    .map((tag) => tag.textContent);

const flush = () =>
  act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });

const valueOf = (id: MCPCapabilityRowId) =>
  MCP_CAPABILITY_ROWS.find((row) => row.id === id)!.value;

const storePolicy = (
  capability: MCPSetting_Capability,
  allowedProjects?: string[],
  // The stored list, which stays in the setting under any mode.
  picked?: MCPCapabilityRowId[]
) => {
  const allowedRows = picked?.map(valueOf);
  const projectScope = allowedProjects
    ? MCPSetting_ProjectScope.SELECTED_PROJECTS
    : MCPSetting_ProjectScope.ALL_PROJECTS;
  mocks.serverInfo.value = {
    mcpSetting: {
      capability,
      projectScope,
      // Server info names what is allowed now, whatever the mode.
      customized: {
        allowedRows: MCP_CAPABILITY_CHOICES.includes(capability as MCPMode)
          ? servedRows(capability as MCPMode, allowedRows).map(
              (row) => row.value
            )
          : [],
      },
    },
    defaultProject: "projects/default",
  };
  mocks.loadServerInfo.mockResolvedValue(mocks.serverInfo.value);
  mocks.refreshServerInfo.mockResolvedValue(mocks.serverInfo.value);
  mocks.storedSetting.value = {
    name: "settings/MCP",
    value: {
      value: {
        case: "mcp",
        value: {
          capability,
          projectScope,
          allowedProjects: allowedProjects ?? [],
          customized: allowedRows ? { allowedRows } : undefined,
        },
      },
    },
  };
  for (const read of [mocks.getOrFetchSettingByName, mocks.fetchSettingByName]) {
    read.mockImplementation(async () => mocks.storedSetting.value);
  }
};

const projects = [
  { name: "projects/billing", title: "Billing", state: State.ACTIVE },
  { name: "projects/catalog", title: "Catalog", state: State.ACTIVE },
];

const projectSwitch = (container: HTMLElement) =>
  [...container.querySelectorAll<HTMLElement>('[role="switch"]')].find(
    (control) =>
      document.getElementById(control.getAttribute("aria-labelledby") ?? "")
        ?.textContent === "settings.mcp.policy.projects.allow-all"
  ) ?? null;

const saveButton = (container: HTMLElement) =>
  [...container.querySelectorAll("button")].find((b) =>
    b.textContent?.includes("settings.mcp.policy.save")
  );

const clickText = (container: HTMLElement, text: string) => {
  const el = [...container.querySelectorAll("button, label")].find((n) =>
    n.textContent?.includes(text)
  );
  act(() => {
    (el as HTMLElement)?.click();
  });
};

const selectCapability = (container: HTMLElement, value: number) => {
  const capabilities = [
    MCPSetting_Capability.DISABLED,
    MCPSetting_Capability.READ_ONLY,
    MCPSetting_Capability.READ_WRITE,
    MCPSetting_Capability.CUSTOMIZED,
  ];
  const radio = container.querySelectorAll<HTMLElement>('[role="radio"]')[
    capabilities.indexOf(value)
  ];
  expect(radio).toBeTruthy();
  act(() => {
    radio!.click();
  });
};

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.permissionDisabled.value = false;
  storePolicy(MCPSetting_Capability.READ_ONLY);
  mocks.upsertSetting.mockResolvedValue(undefined);
  mocks.fetchProjectList.mockResolvedValue({ projects });
  // As the real store: a name not found resolves to one shared placeholder, and
  // the batch lookup leaves out the default project.
  mocks.getProjectByName.mockImplementation(
    (name: string) =>
      [
        ...projects,
        { name: "projects/default", title: "Default", state: State.ACTIVE },
      ].find((p) => p.name === name) ?? {
        name: "projects/-1",
        title: "",
        state: State.ACTIVE,
      }
  );
  mocks.batchGetOrFetchProjects.mockImplementation(async (names: string[]) =>
    names
      .filter((name) => name !== "projects/default")
      .map((name) => mocks.getProjectByName(name))
  );
  ({ MCPAccessPolicySection } = await import("./MCPAccessPolicySection"));
});

describe("MCPAccessPolicySection", () => {
  test("reads the displayed policy from cached actuator info", async () => {
    const { container, render, unmount } = renderIntoContainer(
      <MCPAccessPolicySection />
    );
    render();
    await flush();

    expect(mocks.loadServerInfo).toHaveBeenCalledOnce();
    expect(container.textContent).toContain(
      "settings.mcp.policy.mode.read-only.title"
    );
    expect(container.textContent).toContain(
      "settings.mcp.policy.description(settings.mcp.policy.bound,settings.mcp.policy.audit)"
    );
    unmount();
  });

  test("registers unsaved edits with the navigation guard", async () => {
    const { container, render, unmount } = renderIntoContainer(
      <MCPAccessPolicySection />
    );
    render();
    await flush();

    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);

    clickText(container, "settings.mcp.policy.edit");
    await flush();
    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);

    // Picking a different ceiling is the unsaved edit that must be guarded.
    selectCapability(container, MCPSetting_Capability.DISABLED);
    await flush();
    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(true);

    // Cancelling drops the edit, so the guard must stand down again.
    clickText(container, "common.cancel");
    await flush();
    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);

    unmount();
  });

  test("shows the policy-read failure instead of a stale policy", async () => {
    mocks.serverInfo.value = undefined;
    mocks.loadServerInfo.mockResolvedValue(undefined);
    const { container, render, unmount } = renderIntoContainer(
      <MCPAccessPolicySection />
    );
    render();
    await flush();

    expect(container.textContent).toContain(
      "settings.mcp.policy.read-failed.title"
    );
    expect(container.textContent).not.toContain(
      "settings.mcp.policy.mode.read-only.title"
    );
    unmount();
  });

  test("uses the permission wrapper to disable policy editing", async () => {
    mocks.permissionDisabled.value = true;
    const { container, render, unmount } = renderIntoContainer(
      <MCPAccessPolicySection />
    );
    render();
    await flush();

    expect(mocks.permissionGuard).toHaveBeenCalledWith(["bb.settings.set"]);
    expect(
      [...container.querySelectorAll("button")].find((button) =>
        button.textContent?.includes("settings.mcp.policy.edit")
      )
    ).toHaveProperty("disabled", true);

    unmount();
  });

  test.each([
    [MCPSetting_Capability.CAPABILITY_UNSPECIFIED, "unreadable"],
    [2 as MCPSetting_Capability, "unserved"],
  ] as const)("repairs capability %s from the %s warning", async (capability, reason) => {
    storePolicy(capability);
    const { container, render, unmount } = renderIntoContainer(
      <MCPAccessPolicySection />
    );
    render();
    await flush();

    const warning = container.querySelector('[role="alert"]');
    expect(warning).toHaveClass("bg-warning/10", "text-main");
    expect(warning?.querySelector("h5")).toHaveTextContent(`settings.mcp.policy.${reason}.title`);
    expect(warning).toHaveTextContent(`settings.mcp.policy.${reason}.description`);
    const edit = warning?.querySelector('[data-slot="alert-actions"] button');
    expect(edit).toHaveTextContent("settings.mcp.policy.edit");
    expect(edit).toHaveClass("min-h-7", "whitespace-normal");
    expect(container.textContent).not.toContain(
      "settings.mcp.policy.mode.read-only.title"
    );

    clickText(container, "settings.mcp.policy.edit");
    await flush();
    expect(container.querySelector('[role="alert"] h5')).toHaveTextContent(`settings.mcp.policy.${reason}.title`);
    expect(container.querySelector('[data-slot="alert-actions"]')).toBeNull();
    expect(container.textContent).toContain(
      "settings.mcp.policy.unreadable.pick"
    );
    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);

    selectCapability(container, MCPSetting_Capability.READ_WRITE);
    await flush();
    clickText(container, "settings.mcp.policy.save");
    await flush();

    expect(mocks.upsertSetting).toHaveBeenCalledWith(
      expect.objectContaining({
        updateMask: expect.objectContaining({
          paths: ["value.mcp.capability"],
        }),
      })
    );
    const request = mocks.upsertSetting.mock.calls.at(-1)?.[0];
    expect(request.value.value.value.capability).toBe(4);

    unmount();
  });

  test("waits for actuator info before offering policy editing", async () => {
    const pending = Promise.withResolvers<undefined>();
    mocks.serverInfo.value = undefined;
    mocks.loadServerInfo.mockReturnValue(pending.promise);

    const { container, render, unmount } = renderIntoContainer(
      <MCPAccessPolicySection />
    );
    render();
    await flush();

    expect(container.textContent).toContain("settings.mcp.policy.loading");
    expect(container.textContent).not.toContain(
      "settings.mcp.policy.mode.read-only.title"
    );
    expect(container.textContent).not.toContain("settings.mcp.policy.edit");

    unmount();
  });

  test("the Best for line is shown once and follows the selection", async () => {
    const { container, render, unmount } = renderIntoContainer(
      <MCPAccessPolicySection />
    );
    render();
    await flush();
    clickText(container, "settings.mcp.policy.edit");
    await flush();

    const radios = container.querySelectorAll('[role="radio"]');
    expect(radios).toHaveLength(4);
    expect(radios[1]).toHaveAttribute("aria-checked", "true");

    const bestForLines = () =>
      [...container.querySelectorAll("p")].filter((line) =>
        line.textContent?.includes(".best-for")
      );
    expect(bestForLines()).toHaveLength(1);
    expect(bestForLines()[0]?.textContent).toBe(
      "settings.mcp.policy.mode.read-only.best-for"
    );

    clickText(container, "settings.mcp.policy.mode.read-write.title");
    await flush();
    expect(bestForLines()).toHaveLength(1);
    expect(bestForLines()[0]?.textContent).toBe(
      "settings.mcp.policy.mode.read-write.best-for"
    );
    unmount();
  });

  test("the policy inputs are locked while a save is in flight", async () => {
    const inFlight = Promise.withResolvers<undefined>();
    mocks.upsertSetting.mockReturnValue(inFlight.promise);

    const { container, render, unmount } = renderIntoContainer(
      <MCPAccessPolicySection />
    );
    render();
    await flush();

    clickText(container, "settings.mcp.policy.edit");
    await flush();
    clickText(container, "settings.mcp.policy.mode.read-write.title");
    await flush();

    const controls = () =>
      [
        ...container.querySelectorAll('input[type="radio"]'),
      ] as HTMLInputElement[];
    expect(controls()).toHaveLength(4);
    expect(controls().every((c) => !c.disabled)).toBe(true);

    mocks.refreshServerInfo.mockClear();
    clickText(container, "settings.mcp.policy.save");
    await flush();

    // Still open, still showing the draft — and now untouchable.
    expect(controls().length).toBeGreaterThan(0);
    expect(controls().every((c) => c.disabled)).toBe(true);

    act(() => inFlight.resolve(undefined));
    await flush();
    expect(mocks.refreshServerInfo).toHaveBeenCalledOnce();
    unmount();
  });

  describe("focus and progress", () => {
    const renderInPage = async () => {
      const handle = renderIntoContainer(<MCPAccessPolicySection />);
      document.body.append(handle.container);
      handle.render();
      await flush();
      return {
        ...handle,
        unmount: () => {
          handle.unmount();
          handle.container.remove();
        },
      };
    };
    const button = (container: HTMLElement, name: string) =>
      within(container).getByRole("button", { name });
    const press = async (container: HTMLElement, name: string) => {
      const target = button(container, name);
      act(() => {
        target.focus();
        target.click();
      });
      await flush();
    };
    const EDIT = "settings.mcp.policy.edit";
    const SAVE = "settings.mcp.policy.save";

    test.each(["common.cancel", SAVE])("Edit moves the focus to the mode, and %s brings it back", async (leave) => {
      const { container, unmount } = await renderInPage();
      await press(container, EDIT);
      expect(document.activeElement).toBe(
        within(container).getByRole("radio", { checked: true })
      );
      selectCapability(container, MCPSetting_Capability.READ_WRITE);
      await flush();
      await press(container, leave);
      expect(button(container, EDIT)).toHaveFocus();
      unmount();
    });

    test("the editor takes no focus from where the person went meanwhile", async () => {
      const elsewhere = document.createElement("input");
      document.body.append(elsewhere);
      const read = Promise.withResolvers<undefined>();
      mocks.fetchSettingByName.mockReturnValue(read.promise);
      const { container, unmount } = await renderInPage();
      await press(container, EDIT);
      act(() => elsewhere.focus());
      act(() => read.resolve(undefined));
      await flush();
      expect(within(container).getAllByRole("radio")).toHaveLength(4);
      expect(elsewhere).toHaveFocus();
      unmount();
      elsewhere.remove();
    });

    test("a save that fails gives the focus back to Save", async () => {
      const sent = Promise.withResolvers<undefined>();
      mocks.upsertSetting.mockReturnValue(sent.promise);
      const { container, unmount } = await renderInPage();
      await press(container, EDIT);
      selectCapability(container, MCPSetting_Capability.READ_WRITE);
      await flush();
      await press(container, SAVE);
      // A browser takes the focus from a button that is disabled; jsdom does not.
      const elsewhere = document.createElement("input");
      document.body.append(elsewhere);
      act(() => {
        elsewhere.focus();
        elsewhere.remove();
      });
      expect(document.body).toHaveFocus();
      act(() => sent.reject(new Error("save failed")));
      await flush();
      expect(button(container, SAVE)).toBeEnabled();
      expect(button(container, SAVE)).toHaveFocus();
      unmount();
    });

    test("a button at work is told from one that is not available", async () => {
      const read = Promise.withResolvers<undefined>();
      mocks.fetchSettingByName.mockReturnValue(read.promise);
      const sent = Promise.withResolvers<undefined>();
      mocks.upsertSetting.mockReturnValue(sent.promise);
      const { container, unmount } = await renderInPage();
      const edit = button(container, EDIT);
      const status = within(container)
        .getAllByRole("status")
        .find((element) => element.textContent === "");
      expect(edit).not.toHaveAttribute("aria-busy", "true");
      await press(container, EDIT);
      expect(edit).toBeDisabled();
      expect(edit).toHaveAttribute("aria-busy", "true");
      expect(edit.querySelector("svg")).not.toBeNull();
      expect(status).toHaveTextContent("settings.mcp.policy.loading");
      act(() => read.resolve(undefined));
      await flush();

      const saveChange = button(container, SAVE);
      expect(saveChange).toBeDisabled();
      expect(saveChange).not.toHaveAttribute("aria-busy", "true");
      expect(saveChange.querySelector("svg")).toBeNull();
      expect(status).toBeEmptyDOMElement();
      selectCapability(container, MCPSetting_Capability.READ_WRITE);
      await flush();
      await press(container, SAVE);
      expect(saveChange).toHaveAttribute("aria-busy", "true");
      expect(saveChange.querySelector("svg")).not.toBeNull();
      expect(saveChange).toHaveAccessibleName(SAVE);
      expect(status).toHaveTextContent("common.updating");
      act(() => sent.resolve(undefined));
      await flush();
      unmount();
    });
  });

  // The chip is the subject of the view: it carries the mode's own glyph, so
  // the identity picked in the selector is the identity shown in force and, on
  // the consent page, the identity the person approving sees.
  test("the chip names the policy in force, not only the mode", async () => {
    const { container, render, unmount } = renderIntoContainer(
      <MCPAccessPolicySection />
    );
    render();
    await flush();

    expect(container.textContent).toContain(
      "settings.mcp.policy.current(settings.mcp.policy.mode.read-only.title)"
    );
    unmount();
  });

  test("the disclosure is collapsed by default, opens, and follows the pick", async () => {
    const { container, render, unmount } = renderIntoContainer(
      <MCPAccessPolicySection />
    );
    render();
    await flush();

    expect(container.textContent).toContain(READ_ONLY_LINE);
    expect(container.querySelectorAll("li")).toHaveLength(0);

    clickText(container, READ_ONLY_LINE);
    await flush();
    expect(container.querySelectorAll("li")).toHaveLength(6);
    act(() =>
      within(container)
        .getByRole("switch", { name: "settings.mcp.ladder.show-refused(19)" })
        .click()
    );

    // The open state and the switch carry into editing, and the list follows
    // the pick rather than the stored mode.
    const proposeRow = () =>
      [...container.querySelectorAll("li")].find((item) =>
        item.textContent?.includes("settings.mcp.ladder.row.propose.title")
      )?.textContent;
    clickText(container, "settings.mcp.policy.edit");
    await flush();
    expect(proposeRow()).toContain("settings.mcp.ladder.mark.refused");
    clickText(container, "settings.mcp.policy.mode.read-write.title");
    await flush();
    expect(proposeRow()).toContain("settings.mcp.ladder.mark.allowed");
    expect(container.textContent).toContain("settings.mcp.ladder.tier.write");
    expect(container.textContent).toContain("settings.mcp.ladder.total(25,25)");
    unmount();
  });

  test("the open state starts over when the page is reopened", async () => {
    const first = renderIntoContainer(<MCPAccessPolicySection />);
    first.render();
    await flush();
    clickText(first.container, READ_ONLY_LINE);
    await flush();
    expect(first.container.querySelectorAll("li").length).toBeGreaterThan(0);
    first.unmount();

    const second = renderIntoContainer(<MCPAccessPolicySection />);
    second.render();
    await flush();
    expect(second.container.querySelectorAll("li")).toHaveLength(0);
    clickText(second.container, READ_ONLY_LINE);
    await flush();
    expect(second.container.querySelectorAll("li").length).toBeGreaterThan(0);
    second.unmount();
  });

  test("Disabled says its one sentence in view and its static line in edit", async () => {
    storePolicy(MCPSetting_Capability.DISABLED);
    const { container, render, unmount } = renderIntoContainer(
      <MCPAccessPolicySection />
    );
    render();
    await flush();

    expect(container.textContent).toContain(
      "settings.mcp.policy.mode.disabled.description"
    );
    expect(container.textContent).not.toContain("settings.mcp.ladder.heading");
    expect(container.textContent).not.toContain(
      "settings.mcp.policy.projects.title"
    );

    clickText(container, "settings.mcp.policy.edit");
    await flush();
    expect(container.textContent).toContain("settings.mcp.ladder.disabled");
    expect(container.textContent).not.toContain("settings.mcp.ladder.heading");
    const disclosure = container.querySelector('[role="note"]');
    expect(disclosure?.textContent).toContain("settings.mcp.ladder.disabled");
    expect(disclosure?.classList.contains("px-4")).toBe(true);
    expect(disclosure?.classList.contains("py-3")).toBe(true);
    expect(disclosure).toHaveClass("text-main", "bg-error/10");
    expect(disclosure?.querySelector(":scope > svg")).toHaveClass("text-error");
    expect(container.querySelector('[role="alert"]')).toBeNull();
    unmount();
  });

  test("returning to the stored mode with no edit cannot save", async () => {
    storePolicy(MCPSetting_Capability.DISABLED);
    const { container, render, unmount } = renderIntoContainer(
      <MCPAccessPolicySection />
    );
    render();
    await flush();
    clickText(container, "settings.mcp.policy.edit");
    await flush();

    clickText(container, "settings.mcp.policy.mode.read-only.title");
    await flush();
    clickText(container, "settings.mcp.policy.mode.disabled.title");
    await flush();

    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);
    expect(
      [...container.querySelectorAll("button")].find((button) =>
        button.textContent?.includes("settings.mcp.policy.save")
      )
    ).toHaveProperty("disabled", true);
    unmount();
  });

  // The write landed but the card can no longer read it back. Closing the
  // editor would present the pre-save policy as current, so the editor stays
  // open with the pick intact and saving again is the same write.
  test("a failed re-read keeps the editor open and claims no success", async () => {
    const { container, render, unmount } = renderIntoContainer(
      <MCPAccessPolicySection />
    );
    render();
    await flush();
    clickText(container, "settings.mcp.policy.edit");
    await flush();
    clickText(container, "settings.mcp.policy.mode.read-write.title");
    await flush();

    mocks.refreshServerInfo.mockRejectedValue(new Error("read failed"));
    clickText(container, "settings.mcp.policy.save");
    await flush();

    expect(mocks.upsertSetting).toHaveBeenCalledOnce();
    expect(mocks.pushNotification).not.toHaveBeenCalled();
    expect(container.textContent).toContain("settings.mcp.policy.save");
    expect(
      [...container.querySelectorAll("button")].find((button) =>
        button.textContent?.includes("settings.mcp.policy.save")
      )
    ).toHaveProperty("disabled", false);
    unmount();
  });

  test("a failed save closes nothing and reports no success", async () => {
    mocks.upsertSetting.mockRejectedValue(new Error("write failed"));
    const { container, render, unmount } = renderIntoContainer(
      <MCPAccessPolicySection />
    );
    render();
    await flush();
    clickText(container, "settings.mcp.policy.edit");
    await flush();
    clickText(container, "settings.mcp.policy.mode.read-write.title");
    await flush();

    mocks.refreshServerInfo.mockClear();
    clickText(container, "settings.mcp.policy.save");
    await flush();

    expect(mocks.pushNotification).not.toHaveBeenCalled();
    expect(mocks.refreshServerInfo).not.toHaveBeenCalled();
    expect(container.textContent).toContain("settings.mcp.policy.save");
    unmount();
  });

  test("a pristine editor promises no save", async () => {
    storePolicy(MCPSetting_Capability.DISABLED);
    const { container, render, unmount } = renderIntoContainer(
      <MCPAccessPolicySection />
    );
    render();
    await flush();
    clickText(container, "settings.mcp.policy.edit");
    await flush();

    expect(
      [...container.querySelectorAll("button")].find((button) =>
        button.textContent?.includes("settings.mcp.policy.save")
      )
    ).toHaveProperty("disabled", true);
    unmount();
  });

  // The tightening note is about a change being made, not about the current
  // state, so it belongs to the editor; the audit fact moved to the section
  // description and must not come back as a second line under the chip.
  test("the footer shows only while editing and names the change when dirty", async () => {
    const { container, render, unmount } = renderIntoContainer(
      <MCPAccessPolicySection />
    );
    render();
    await flush();
    expect(container.textContent).not.toContain("settings.mcp.policy.tightening");
    expect(container.textContent).toContain("settings.mcp.policy.audit");

    clickText(container, "settings.mcp.policy.edit");
    await flush();
    expect(container.textContent).toContain("settings.mcp.policy.tightening");
    expect(container.textContent).not.toContain(
      "settings.mcp.policy.tightening-change"
    );

    clickText(container, "settings.mcp.policy.mode.read-write.title");
    await flush();
    expect(container.textContent).toContain(
      "settings.mcp.policy.tightening-change(settings.mcp.policy.mode.read-only.title,settings.mcp.policy.mode.read-write.title)"
    );
    unmount();
  });

  // Attached, for the project picker's pop-up and for names that come from
  // aria-labelledby.
  const render = async () => {
    const view = renderIntoContainer(<MCPAccessPolicySection />);
    document.body.appendChild(view.container);
    view.render();
    await flush();
    return {
      ...view,
      unmount: () => {
        view.unmount();
        document.body.innerHTML = "";
      },
    };
  };
  const openEditor = async (container: HTMLElement) => {
    clickText(container, "settings.mcp.policy.edit");
    await flush();
  };

  describe("Customized", () => {
    const { CUSTOMIZED, DISABLED, READ_ONLY, READ_WRITE } =
      MCPSetting_Capability;
    const READ_IDS: MCPCapabilityRowId[] = [
      "read-schemas",
      "run-queries",
      "read-changes",
      "read-workspace",
      "read-audit-log",
      "read-policies",
    ];
    const title = (id: MCPCapabilityRowId) =>
      `settings.mcp.ladder.row.${id}.title`;
    const switchOf = (container: HTMLElement, id: MCPCapabilityRowId) =>
      within(container).getByRole("switch", { name: title(id) });
    const isOn = (control: HTMLElement) =>
      control.getAttribute("aria-checked") === "true";
    const switchesOn = (container: HTMLElement) =>
      MCP_CAPABILITY_ROWS.map(({ id }) => id).filter((id) =>
        isOn(switchOf(container, id))
      );
    const flip = async (container: HTMLElement, id: MCPCapabilityRowId) => {
      act(() => switchOf(container, id).click());
      await flush();
    };
    const lineUnder = (container: HTMLElement, id: MCPCapabilityRowId) =>
      switchOf(container, id).getAttribute("aria-describedby")
        ?.split(" ")
        .map((part) => document.getElementById(part)?.textContent)
        .join("");
    const save = async (container: HTMLElement) => {
      clickText(container, "settings.mcp.policy.save");
      await flush();
      const { value, updateMask } =
        mocks.upsertSetting.mock.calls.at(-1)?.[0] ?? {};
      return {
        paths: updateMask.paths as string[],
        capability: value.value.value.capability,
        rows: value.value.value.customized?.allowedRows as
          | MCPSetting_Customized_Row[]
          | undefined,
      };
    };

    test.each([
      ["Read-only", READ_ONLY, READ_IDS],
      ["Read-write", READ_WRITE, MCP_CAPABILITY_ROWS.map(({ id }) => id)],
      ["Disabled", DISABLED, READ_IDS],
      [
        "a policy the server cannot read",
        MCPSetting_Capability.CAPABILITY_UNSPECIFIED,
        READ_IDS,
      ],
    ])("from %s, the switches start from what it allows and are saved with the mode", async (_name, stored, ids) => {
      storePolicy(stored);
      const { container, unmount } = await render();
      await openEditor(container);
      selectCapability(container, CUSTOMIZED);
      await flush();

      expect(switchesOn(container)).toEqual(ids);
      const saved = await save(container);
      expect(saved.paths).toEqual([
        "value.mcp.capability",
        "value.mcp.customized",
      ]);
      expect(saved.capability).toBe(CUSTOMIZED);
      expect([...(saved.rows ?? [])].sort()).toEqual(ids.map(valueOf).sort());
      unmount();
    });

    test("the rows are switches in three groups with a count, and the floor has none", async () => {
      storePolicy(CUSTOMIZED, undefined, ["read-workspace", "propose"]);
      const { container, unmount } = await render();
      await openEditor(container);

      expect(
        within(container)
          .getAllByRole("heading", { level: 3 })
          .map((node) => node.textContent)
      ).toEqual([
        "settings.mcp.ladder.heading settings.mcp.ladder.total(2,25)",
        "settings.mcp.policy.projects.title settings.mcp.policy.projects.all",
      ]);
      expect(
        within(container)
          .getAllByRole("heading", { level: 4 })
          .map((node) => node.textContent)
      ).toEqual([
        "settings.mcp.ladder.group.databases settings.mcp.ladder.count(0,5)",
        "settings.mcp.ladder.group.changes settings.mcp.ladder.count(1,6)",
        "settings.mcp.ladder.group.workspace settings.mcp.ladder.count(1,14)",
        "settings.mcp.ladder.floor.title",
      ]);
      expect(container.textContent).toContain("settings.mcp.ladder.floor.text");
      expect(within(container).getAllByRole("switch")).toHaveLength(26);
      expect(container.textContent).not.toContain(".best-for");
      unmount();
    });

    test("the switches start unfolded and fold like the other modes' list", async () => {
      storePolicy(READ_ONLY);
      const { container, unmount } = await render();
      await openEditor(container);
      expect(container.querySelectorAll("li")).toHaveLength(0);
      selectCapability(container, CUSTOMIZED);
      await flush();
      expect(switchesOn(container)).toEqual(READ_IDS);

      clickText(container, READ_ONLY_LINE);
      await flush();
      expect(
        within(container).queryByRole("switch", { name: title("propose") })
      ).toBeNull();
      // Folding the switches leaves the other modes' line as it was.
      selectCapability(container, READ_ONLY);
      await flush();
      expect(container.querySelectorAll("li")).toHaveLength(0);
      unmount();
    });

    test("the switches are unfolded again when the editor is reopened", async () => {
      storePolicy(CUSTOMIZED, undefined, ["read-workspace"]);
      const { container, unmount } = await render();
      await openEditor(container);
      clickText(container, "settings.mcp.ladder.total(1,25)");
      await flush();
      expect(
        within(container).queryByRole("switch", { name: title("propose") })
      ).toBeNull();
      clickText(container, "common.cancel");
      await flush();
      await openEditor(container);
      expect(switchesOn(container)).toEqual(["read-workspace"]);
      unmount();
    });

    test("a switch changes its own row only, and nothing appears or goes", async () => {
      storePolicy(CUSTOMIZED, undefined, [
        "read-schemas",
        "run-queries",
        "read-workspace",
        "export",
      ]);
      const { container, unmount } = await render();
      await openEditor(container);
      const icons = () =>
        within(container)
          .getAllByRole("button", { name: /capabilities\.about/ })
          .map((node) => node.getAttribute("aria-label"));
      const before = icons();

      await flip(container, "run-queries");
      expect(switchesOn(container)).toEqual([
        "read-schemas",
        "read-workspace",
        "export",
      ]);
      expect(lineUnder(container, "export")).toBeFalsy();
      expect(icons()).toEqual(before);
      expect(saveButton(container)).toHaveProperty("disabled", false);

      const saved = await save(container);
      expect(saved.paths).toEqual(["value.mcp.customized"]);
      expect([...(saved.rows ?? [])].sort()).toEqual(
        (["read-schemas", "read-workspace", "export"] as const)
          .map(valueOf)
          .sort()
      );
      unmount();
    });

    // With every switch on: the icons do not wait for a problem.
    test.each([
      ["export", `needs(${title("run-queries")})`],
      [
        "data-access",
        `needs-both(${title("read-changes")},${title("read-policies")})`,
      ],
      ["run-queries", `names-readable(${title("read-schemas")})`],
      ["propose", `needs(${title("read-changes")})`],
      ["propose", "own-rollout"],
    ] as const)("the icon beside %s says %s", async (id, text) => {
      storePolicy(READ_WRITE);
      const { container, unmount } = await render();
      await openEditor(container);
      selectCapability(container, CUSTOMIZED);
      await flush();
      act(() =>
        within(container)
          .getByRole("button", {
            name: `settings.mcp.policy.capabilities.about(${title(id)})`,
          })
          .click()
      );
      await flush();
      expect(document.body.textContent).toContain(
        `settings.mcp.policy.capabilities.${text}`
      );
      unmount();
    });

    test("a row that works alone has no icon", async () => {
      storePolicy(CUSTOMIZED, undefined, ["read-workspace", "saved-queries"]);
      const { container, unmount } = await render();
      await openEditor(container);
      expect(
        within(container).queryByRole("button", {
          name: `settings.mcp.policy.capabilities.about(${title("saved-queries")})`,
        })
      ).toBeNull();
      unmount();
    });

    test("workspace basics stay on, and the reason is reachable by keyboard", async () => {
      const { container, unmount } = await render();
      await openEditor(container);
      selectCapability(container, CUSTOMIZED);
      await flush();

      await flip(container, "read-workspace");
      const locked = switchOf(container, "read-workspace");
      expect(isOn(locked)).toBe(true);
      expect(locked).toHaveAttribute("aria-readonly", "true");
      expect(locked).toHaveAttribute("tabindex", "0");
      expect(lineUnder(container, "read-workspace")).toBe(
        "settings.mcp.policy.capabilities.always-on"
      );
      act(() => locked.focus());
      await flush();
      expect(
        await within(document.body).findByRole("tooltip")
      ).toHaveTextContent("settings.mcp.policy.capabilities.always-on");
      unmount();
    });

    test("the stored list comes back with the mode, and is saved as shown", async () => {
      storePolicy(READ_ONLY, undefined, ["read-workspace", "propose"]);
      const { container, unmount } = await render();
      await openEditor(container);
      selectCapability(container, CUSTOMIZED);
      await flush();
      expect(switchesOn(container)).toEqual(["read-workspace", "propose"]);

      const saved = await save(container);
      expect(saved.paths).toEqual([
        "value.mcp.capability",
        "value.mcp.customized",
      ]);
      expect(saved.rows).toEqual(
        (["read-workspace", "propose"] as const).map(valueOf)
      );
      unmount();
    });

    test("the editor starts from the policy as it is now, not as the page loaded it", async () => {
      storePolicy(READ_ONLY, undefined, ["read-workspace", "propose"]);
      const { container, unmount } = await render();
      const loaded = mocks.storedSetting.value;

      storePolicy(CUSTOMIZED, undefined, ["read-workspace", "roll-out"]);
      const { value: savedElsewhere } = mocks.serverInfo;
      mocks.serverInfo.value = {
        mcpSetting: { capability: READ_ONLY },
        defaultProject: "projects/default",
      };
      mocks.getOrFetchSettingByName.mockResolvedValue(loaded);
      mocks.refreshServerInfo.mockImplementation(async () => {
        mocks.serverInfo.value = savedElsewhere;
      });
      await openEditor(container);

      expect(switchesOn(container)).toEqual(["read-workspace", "roll-out"]);
      expect(saveButton(container)).toHaveProperty("disabled", true);
      unmount();
    });

    test("Edit opens once however often it is clicked", async () => {
      storePolicy(READ_ONLY, undefined, ["read-workspace", "propose"]);
      const { container, unmount } = await render();
      mocks.fetchSettingByName.mockClear();
      let finish = () => {};
      mocks.refreshServerInfo.mockImplementation(
        () => new Promise<void>((resolve) => (finish = resolve))
      );
      clickText(container, "settings.mcp.policy.edit");
      await flush();
      const edit = within(container).getByRole("button", {
        name: "settings.mcp.policy.edit",
      });
      expect(edit).toHaveProperty("disabled", true);
      edit.click();
      expect(mocks.fetchSettingByName).toHaveBeenCalledOnce();

      finish();
      await flush();
      expect(saveButton(container)).toBeInTheDocument();
      unmount();
    });

    test("a workspace that never saved a policy starts from its mode", async () => {
      storePolicy(READ_WRITE);
      mocks.fetchSettingByName.mockResolvedValue(undefined);
      const { container, unmount } = await render();
      await openEditor(container);
      selectCapability(container, CUSTOMIZED);
      await flush();
      expect(switchesOn(container)).toHaveLength(MCP_CAPABILITY_ROWS.length);
      expect((await save(container)).paths).toEqual([
        "value.mcp.capability",
        "value.mcp.customized",
      ]);
      unmount();
    });

    test("a workspace that never saved a policy can limit projects with the first save", async () => {
      storePolicy(READ_WRITE);
      mocks.fetchSettingByName.mockResolvedValue(undefined);
      const { container, unmount } = await render();
      await openEditor(container);
      expect(projectSwitch(container)).toHaveAttribute("aria-checked", "true");
      unmount();
    });

    test.each(["fails", "answers with the mode from before"])(
      "the switches start from the stored mode when the server info read %s",
      async (outcome) => {
        storePolicy(READ_WRITE);
        const { container, unmount } = await render();
        const { value: before } = mocks.serverInfo;
        storePolicy(READ_ONLY);
        mocks.serverInfo.value = before;
        if (outcome === "fails") {
          mocks.refreshServerInfo.mockRejectedValue(new Error("read failed"));
        } else {
          mocks.refreshServerInfo.mockResolvedValue(before);
        }
        await openEditor(container);
        expect(saveButton(container)).toHaveProperty("disabled", true);
        selectCapability(container, CUSTOMIZED);
        await flush();
        expect(switchesOn(container)).toEqual(READ_IDS);
        unmount();
      }
    );

    test("a list from before two failed reads is not editable", async () => {
      storePolicy(CUSTOMIZED, undefined, ["read-workspace", "propose"]);
      const { container, unmount } = await render();
      for (const read of [mocks.fetchSettingByName, mocks.refreshServerInfo]) {
        read.mockRejectedValue(new Error("read failed"));
      }
      await openEditor(container);
      expect(within(container).getByRole("alert")).toHaveTextContent(
        "settings.mcp.policy.capabilities.read-failed"
      );
      expect(within(container).queryAllByRole("switch")).toHaveLength(0);
      expect(saveButton(container)).toHaveProperty("disabled", true);
      // The alert asks for a reload, which the guard would stop.
      expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);
      unmount();
    });

    test("a list that could not be read is not replaced", async () => {
      storePolicy(READ_ONLY, undefined, ["read-workspace", "propose"]);
      mocks.fetchSettingByName.mockRejectedValue(new Error("read failed"));
      const { container, unmount } = await render();
      await openEditor(container);
      selectCapability(container, CUSTOMIZED);
      await flush();

      expect(within(container).getByRole("alert")).toHaveTextContent(
        "settings.mcp.policy.capabilities.read-failed"
      );
      expect(within(container).queryAllByRole("switch")).toHaveLength(0);
      expect(saveButton(container)).toHaveProperty("disabled", true);
      // The alert asks for a reload, and nothing here can be saved.
      expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);
      expect(container.textContent).not.toContain("tightening-change");

      selectCapability(container, READ_WRITE);
      await flush();
      expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(true);
      expect((await save(container)).paths).toEqual(["value.mcp.capability"]);
      unmount();
    });

    test("the list in force is editable without the setting", async () => {
      storePolicy(CUSTOMIZED, undefined, ["read-workspace", "propose"]);
      mocks.fetchSettingByName.mockRejectedValue(new Error("read failed"));
      const { container, unmount } = await render();
      await openEditor(container);
      expect(switchesOn(container)).toEqual(["read-workspace", "propose"]);
      unmount();
    });

    test("a save without the setting keeps a capability this page does not know", async () => {
      storePolicy(CUSTOMIZED, undefined, ["read-workspace", "propose"]);
      const newer = 999 as MCPSetting_Customized_Row;
      mocks.serverInfo.value?.mcpSetting?.customized?.allowedRows?.push(newer);
      mocks.fetchSettingByName.mockRejectedValue(new Error("read failed"));
      const { container, unmount } = await render();
      await openEditor(container);
      await flip(container, "roll-out");
      expect((await save(container)).rows).toContain(newer);
      unmount();
    });

    test("an empty list in force is not taken for the stored one", async () => {
      storePolicy(CUSTOMIZED, undefined, []);
      mocks.fetchSettingByName.mockRejectedValue(new Error("read failed"));
      const { container, unmount } = await render();
      await openEditor(container);
      expect(within(container).getByRole("alert")).toHaveTextContent(
        "settings.mcp.policy.capabilities.read-failed"
      );
      expect(within(container).queryAllByRole("switch")).toHaveLength(0);
      unmount();
    });

    test("each switch says whether its capability reads or writes", async () => {
      storePolicy(CUSTOMIZED, undefined, ["read-workspace"]);
      const { container, unmount } = await render();
      await openEditor(container);
      for (const { id, tier } of MCP_CAPABILITY_ROWS) {
        const field = switchOf(container, id).closest<HTMLElement>(
          '[data-slot="switch-field"]'
        );
        expect(
          within(field!).getByText(`settings.mcp.ladder.tier.${tier}`),
          id
        ).toBeInTheDocument();
      }
      unmount();
    });

    test("an edited list survives a look at another mode, which never sends it", async () => {
      storePolicy(CUSTOMIZED, undefined, ["read-workspace", "propose"]);
      const { container, unmount } = await render();
      await openEditor(container);
      await flip(container, "roll-out");
      selectCapability(container, READ_ONLY);
      await flush();
      selectCapability(container, CUSTOMIZED);
      await flush();
      expect(switchesOn(container)).toEqual([
        "read-workspace",
        "propose",
        "roll-out",
      ]);

      selectCapability(container, DISABLED);
      await flush();
      const saved = await save(container);
      expect(saved.paths).toEqual(["value.mcp.capability"]);
      expect(saved.rows).toBeUndefined();
      unmount();
    });

    test("a switch turned back leaves nothing to save", async () => {
      storePolicy(CUSTOMIZED, undefined, ["read-workspace", "propose"]);
      const { container, unmount } = await render();
      await openEditor(container);
      await flip(container, "propose");
      expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(true);
      await flip(container, "propose");
      expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);
      expect(saveButton(container)).toHaveProperty("disabled", true);
      unmount();
    });

    test("the view lists the rows the policy allows, without switches", async () => {
      mocks.permissionDisabled.value = true;
      storePolicy(CUSTOMIZED, undefined, ["read-workspace", "propose"]);
      const { container, unmount } = await render();
      expect(container.textContent).toContain(
        "settings.mcp.policy.mode.customized.title"
      );
      clickText(container, "settings.mcp.ladder.total(2,25)");
      await flush();
      expect(
        [...container.querySelectorAll("li")]
          .filter((item) =>
            item.textContent?.includes("settings.mcp.ladder.mark.allowed")
          )
          .map((item) => item.textContent)
      ).toEqual([
        expect.stringContaining(title("propose")),
        expect.stringContaining(title("read-workspace")),
      ]);
      expect(
        within(container).queryByRole("switch", { name: title("propose") })
      ).toBeNull();
      unmount();
    });
  });

  describe("projects", () => {

    test.each([
      ["every project", undefined, "all", "view-all"],
      ["no project left", [], "none", "none-left"],
    ])("the view folds %s to its count and unfolds to one sentence", async (_name, listed, count, sentence) => {
      storePolicy(MCPSetting_Capability.READ_ONLY, listed);
      const { container, unmount } = await render();
      expect(projectsLine(container)).toHaveTextContent(
        `settings.mcp.policy.projects.title settings.mcp.policy.projects.${count}`
      );
      expect(projectsLine(container).querySelector("svg")).not.toBeNull();
      expect(container.textContent).toContain(
        `settings.mcp.policy.projects.${sentence}`
      );
      act(() => projectsLine(container).click());
      await flush();
      expect(container.textContent).not.toContain(
        `settings.mcp.policy.projects.${sentence}`
      );
      unmount();
    });

    test("Disabled does not read a list it never shows", async () => {
      storePolicy(MCPSetting_Capability.DISABLED, ["projects/catalog"]);
      const { unmount } = await render();
      expect(mocks.getOrFetchSettingByName).not.toHaveBeenCalled();
      unmount();
    });

    test("the view shows the listed projects as tags without buttons", async () => {
      storePolicy(MCPSetting_Capability.READ_ONLY, [
        "projects/default",
        "projects/catalog",
        "projects/gone",
      ]);
      const { container, unmount } = await render();
      expect(projectsLine(container)).toHaveTextContent(
        "settings.mcp.policy.projects.some(3)"
      );
      expect(projectTags(container)).toEqual(["Catalog", "gone", "Default"]);
      expect(
        container.querySelector(
          '[aria-label^="settings.mcp.policy.projects.remove"]'
        )
      ).toBeNull();
      unmount();
    });

    test("the view says who chose when the reader may not see the list", async () => {
      storePolicy(MCPSetting_Capability.READ_ONLY, ["projects/catalog"]);
      mocks.getOrFetchSettingByName.mockResolvedValue(undefined);
      const { container, unmount } = await render();
      expect(projectsLine(container)).toHaveTextContent(
        "settings.mcp.policy.projects.listed"
      );
      expect(container.textContent).toContain(
        "settings.mcp.policy.projects.view-selected-unlisted"
      );
      unmount();
    });

    test("tags past two lines wait behind a button", async () => {
      storePolicy(MCPSetting_Capability.READ_ONLY, [
        "projects/catalog",
        "projects/billing",
      ]);
      const scrollHeight = vi
        .spyOn(HTMLElement.prototype, "scrollHeight", "get")
        .mockReturnValue(96);
      // Billing is past the two lines.
      const rect = vi
        .spyOn(HTMLElement.prototype, "getBoundingClientRect")
        .mockImplementation(function (this: HTMLElement) {
          const top = this.textContent === "Billing" ? 68 : 0;
          return { top, bottom: top + 62 } as DOMRect;
        });
      const unreachable = () =>
        [...container.querySelectorAll("li")]
          .filter((tag) => tag.closest("[inert]"))
          .map((tag) => tag.textContent);
      const { container, unmount } = await render();
      expect(unreachable()).toEqual(["Billing"]);
      clickText(container, "settings.mcp.policy.projects.show-all(2)");
      await flush();
      expect(unreachable()).toEqual([]);
      clickText(container, "settings.mcp.policy.projects.show-fewer");
      await flush();
      expect(unreachable()).toEqual(["Billing"]);
      expect(container.textContent).toContain(
        "settings.mcp.policy.projects.show-all(2)"
      );
      scrollHeight.mockRestore();
      rect.mockRestore();
      unmount();
    });

    test("in the editor the line counts the draft", async () => {
      storePolicy(MCPSetting_Capability.READ_ONLY, ["projects/catalog"]);
      const { container, unmount } = await render();
      await openEditor(container);
      expect(projectsLine(container)).toHaveTextContent(
        "settings.mcp.policy.projects.some(1)"
      );
      await act(async () =>
        container
          .querySelector<HTMLElement>(
            '[aria-label="settings.mcp.policy.projects.remove(Catalog)"]'
          )
          ?.click()
      );
      expect(projectsLine(container)).toHaveTextContent(
        "settings.mcp.policy.projects.none"
      );
      await act(async () => projectSwitch(container)?.click());
      expect(projectsLine(container)).toHaveTextContent(
        "settings.mcp.policy.projects.all"
      );
      unmount();
    });

    test("after a save the view lists the saved projects", async () => {
      storePolicy(MCPSetting_Capability.READ_ONLY, ["projects/catalog"]);
      // A save replaces the cached setting, as the real store does.
      mocks.upsertSetting.mockImplementation(async () => {
        storePolicy(MCPSetting_Capability.READ_ONLY, [
          "projects/catalog",
          "projects/billing",
        ]);
      });
      const { container, unmount } = await render();
      await openEditor(container);

      await act(async () =>
        [...container.querySelectorAll<HTMLElement>("button")]
          .find((b) =>
            b.textContent?.includes("settings.mcp.policy.projects.add")
          )
          ?.click()
      );
      await flush();
      await act(async () =>
        document.body
          .querySelector<HTMLElement>('[role="group"] [role="checkbox"]')
          ?.click()
      );
      clickText(container, "settings.mcp.policy.save");
      await flush();
      await flush();

      expect(projectTags(container)).toEqual(["Catalog", "Billing"]);
      unmount();
    });

    test("a changed list shows as loading, never as the list before it", async () => {
      storePolicy(MCPSetting_Capability.READ_ONLY, ["projects/catalog"]);
      let answer = () => {};
      mocks.upsertSetting.mockImplementation(async () => {
        storePolicy(MCPSetting_Capability.READ_WRITE, [
          "projects/catalog",
          "projects/billing",
        ]);
        mocks.batchGetOrFetchProjects.mockReturnValue(
          new Promise<void>((resolve) => {
            answer = resolve;
          })
        );
      });
      const { container, unmount } = await render();
      await openEditor(container);
      selectCapability(container, MCPSetting_Capability.READ_WRITE);
      clickText(container, "settings.mcp.policy.save");
      await flush();
      await flush();

      expect(container).not.toHaveTextContent("Catalog");
      expect(projectsLine(container)).not.toHaveTextContent("some(1)");
      expect(within(container).getByText("common.loading")).toHaveRole("status");
      await act(async () => answer());
      await flush();
      expect(projectTags(container)).toEqual(["Catalog", "Billing"]);
      expect(within(container).queryByText("common.loading")).toBeNull();
      unmount();
    });

    test("opening the editor seeds the list from the stored setting", async () => {
      storePolicy(MCPSetting_Capability.READ_ONLY, ["projects/catalog"]);
      const { container, unmount } = await render();
      await openEditor(container);

      expect(projectSwitch(container)?.getAttribute("aria-checked")).toBe(
        "false"
      );
      expect(
        container.querySelector(
          '[aria-label="settings.mcp.policy.projects.remove(Catalog)"]'
        )
      ).not.toBeNull();
      expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);
      unmount();
    });

    test("saving a new list sends the scope and the list, and names the change", async () => {
      const { container, unmount } = await render();
      await openEditor(container);

      await act(async () => projectSwitch(container)?.click());
      expect(saveButton(container)).toHaveProperty("disabled", true);
      expect(container.textContent).toContain(
        "settings.mcp.policy.projects.empty"
      );

      await act(async () =>
        [...container.querySelectorAll<HTMLElement>("button")]
          .find((b) => b.textContent?.includes("settings.mcp.policy.projects.add"))
          ?.click()
      );
      await flush();
      expect(document.body.querySelector('[role="group"] label')).toHaveTextContent(
        "Billing"
      );
      await act(async () =>
        document.body
          .querySelector<HTMLElement>('[role="group"] [role="checkbox"]')
          ?.click()
      );
      expect(container.textContent).toContain(
        "settings.mcp.policy.tightening-change(settings.mcp.policy.projects.all,settings.mcp.policy.projects.some(1))"
      );
      expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(true);

      clickText(container, "settings.mcp.policy.save");
      await flush();

      const request = mocks.upsertSetting.mock.calls.at(-1)?.[0];
      expect(request.updateMask.paths).toEqual([
        "value.mcp.project_scope",
        "value.mcp.allowed_projects",
      ]);
      expect(request.value.value.value.projectScope).toBe(
        MCPSetting_ProjectScope.SELECTED_PROJECTS
      );
      expect(request.value.value.value.allowedProjects).toEqual([
        "projects/billing",
      ]);
      unmount();
    });

    test("allowing every project again sends the scope alone", async () => {
      storePolicy(MCPSetting_Capability.READ_ONLY, ["projects/catalog"]);
      const { container, unmount } = await render();
      await openEditor(container);

      await act(async () => projectSwitch(container)?.click());
      clickText(container, "settings.mcp.policy.save");
      await flush();

      const request = mocks.upsertSetting.mock.calls.at(-1)?.[0];
      expect(request.updateMask.paths).toEqual(["value.mcp.project_scope"]);
      expect(request.value.value.value.projectScope).toBe(
        MCPSetting_ProjectScope.ALL_PROJECTS
      );
      expect(request.value.value.value.allowedProjects).toEqual([]);
      unmount();
    });

    test("a mode change with a list sends the mode alone", async () => {
      storePolicy(MCPSetting_Capability.READ_ONLY, ["projects/catalog"]);
      const { container, unmount } = await render();
      await openEditor(container);

      selectCapability(container, MCPSetting_Capability.READ_WRITE);
      clickText(container, "settings.mcp.policy.save");
      await flush();

      const request = mocks.upsertSetting.mock.calls.at(-1)?.[0];
      expect(request.updateMask.paths).toEqual(["value.mcp.capability"]);
      unmount();
    });

    test("a list its projects' purge left empty says so and does not block a mode change", async () => {
      storePolicy(MCPSetting_Capability.READ_ONLY, []);
      const { container, unmount } = await render();
      expect(container.textContent).toContain(
        "settings.mcp.policy.projects.none-left"
      );

      await openEditor(container);
      expect(container.textContent).toContain(
        "settings.mcp.policy.projects.none-left"
      );
      expect(saveButton(container)).toHaveProperty("disabled", true);

      selectCapability(container, MCPSetting_Capability.READ_WRITE);
      expect(saveButton(container)).toHaveProperty("disabled", false);
      clickText(container, "settings.mcp.policy.save");
      await flush();

      const request = mocks.upsertSetting.mock.calls.at(-1)?.[0];
      expect(request.updateMask.paths).toEqual(["value.mcp.capability"]);
      unmount();
    });

    test("emptying the list blocks a save even with a mode change", async () => {
      storePolicy(MCPSetting_Capability.READ_ONLY, ["projects/catalog"]);
      const { container, unmount } = await render();
      await openEditor(container);

      selectCapability(container, MCPSetting_Capability.READ_WRITE);
      await act(async () =>
        container
          .querySelector<HTMLElement>(
            '[aria-label="settings.mcp.policy.projects.remove(Catalog)"]'
          )
          ?.click()
      );
      expect(container.textContent).toContain(
        "settings.mcp.policy.projects.empty"
      );
      expect(saveButton(container)).toHaveProperty("disabled", true);
      unmount();
    });

    test("Disabled hides the field and saves the mode alone", async () => {
      storePolicy(MCPSetting_Capability.READ_ONLY, ["projects/catalog"]);
      const { container, unmount } = await render();
      await openEditor(container);
      await act(async () => projectSwitch(container)?.click());

      selectCapability(container, MCPSetting_Capability.DISABLED);
      await flush();
      expect(projectSwitch(container)).toBeNull();
      clickText(container, "settings.mcp.policy.save");
      await flush();

      const request = mocks.upsertSetting.mock.calls.at(-1)?.[0];
      expect(request.updateMask.paths).toEqual(["value.mcp.capability"]);
      unmount();
    });
  });
});
