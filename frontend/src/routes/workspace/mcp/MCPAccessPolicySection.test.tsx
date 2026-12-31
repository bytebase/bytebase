import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { State } from "@/types/proto-es/v1/common_pb";
import {
  MCPSetting_Capability,
  MCPSetting_ProjectScope,
} from "@/types/proto-es/v1/setting_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useUnsavedChangesGuard: vi.fn(),
  upsertSetting: vi.fn(),
  getOrFetchSettingByName: vi.fn(),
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

const flush = () =>
  act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });

const storePolicy = (
  capability: MCPSetting_Capability,
  allowedProjects?: string[]
) => {
  const projectScope = allowedProjects
    ? MCPSetting_ProjectScope.SELECTED_PROJECTS
    : MCPSetting_ProjectScope.ALL_PROJECTS;
  mocks.serverInfo.value = {
    mcpSetting: { capability, projectScope },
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
        },
      },
    },
  };
  mocks.getOrFetchSettingByName.mockImplementation(
    async () => mocks.storedSetting.value
  );
};

const projects = [
  { name: "projects/billing", title: "Billing", state: State.ACTIVE },
  { name: "projects/catalog", title: "Catalog", state: State.ACTIVE },
];

const projectSwitch = (container: HTMLElement) =>
  container.querySelector<HTMLElement>(
    '[role="switch"][aria-label="settings.mcp.policy.projects.allow-all"]'
  );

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
    expect(radios).toHaveLength(3);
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
    expect(controls()).toHaveLength(3);
    expect(controls().every((c) => !c.disabled)).toBe(true);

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

    expect(container.textContent).toContain(
      "settings.mcp.ladder.summary.read-only"
    );
    expect(container.querySelectorAll("li")).toHaveLength(0);

    clickText(container, "settings.mcp.ladder.summary.read-only");
    await flush();
    expect(container.querySelectorAll("li").length).toBeGreaterThan(0);

    // The open state carries into editing, and the list follows the pick
    // rather than the stored mode.
    const proposeRow = () =>
      [...container.querySelectorAll("li")].find((item) =>
        item.textContent?.includes("settings.mcp.ladder.row.propose.title")
      )?.textContent;
    clickText(container, "settings.mcp.policy.edit");
    await flush();
    expect(container.textContent).toContain("settings.mcp.ladder.heading");
    expect(proposeRow()).toContain("settings.mcp.ladder.mark.refused");
    clickText(container, "settings.mcp.policy.mode.read-write.title");
    await flush();
    expect(proposeRow()).toContain("settings.mcp.ladder.mark.allowed");
    expect(container.textContent).toContain("settings.mcp.ladder.tier.write");
    unmount();
  });

  test("the open state starts over when the page is reopened", async () => {
    const first = renderIntoContainer(<MCPAccessPolicySection />);
    first.render();
    await flush();
    clickText(first.container, "settings.mcp.ladder.summary.read-only");
    await flush();
    expect(first.container.querySelectorAll("li").length).toBeGreaterThan(0);
    first.unmount();

    const second = renderIntoContainer(<MCPAccessPolicySection />);
    second.render();
    await flush();
    expect(second.container.querySelectorAll("li")).toHaveLength(0);
    clickText(second.container, "settings.mcp.ladder.summary.read-only");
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
    expect(container.textContent).not.toContain("settings.mcp.ladder.summary");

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

  describe("projects", () => {
    // Attached, since the project picker's pop-up opens only from a trigger
    // in the document.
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

    test("the view names the scope, and the listed projects when readable", async () => {
      let view = await render();
      expect(view.container.textContent).toContain(
        "settings.mcp.policy.projects.view-all"
      );
      view.unmount();

      storePolicy(MCPSetting_Capability.READ_ONLY, [
        "projects/default",
        "projects/catalog",
        "projects/gone",
      ]);
      view = await render();
      expect(view.container.textContent).toContain(
        "settings.mcp.policy.projects.view-selected(Catalog, gone, Default)"
      );
      view.unmount();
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

      expect(container.textContent).toContain(
        "settings.mcp.policy.projects.view-selected(Catalog, Billing)"
      );
      unmount();
    });

    test("opening the editor seeds the list from the stored setting", async () => {
      storePolicy(MCPSetting_Capability.READ_ONLY, ["projects/catalog"]);
      const { container, unmount } = await render();
      await openEditor(container);

      expect(projectSwitch(container)?.getAttribute("aria-checked")).toBe(
        "false"
      );
      expect(container.querySelector("tbody")?.textContent).toContain(
        "Catalog"
      );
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
      expect(container.textContent).not.toContain(
        "settings.mcp.policy.projects.view-selected"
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
