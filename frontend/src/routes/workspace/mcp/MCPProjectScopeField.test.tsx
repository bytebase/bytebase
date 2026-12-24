import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { State } from "@/types/proto-es/v1/common_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

type FakeProject = { name: string; title: string; state: State };

const project = (id: string, title: string, state = State.ACTIVE) => ({
  name: `projects/${id}`,
  title,
  state,
});

const mocks = vi.hoisted(() => ({
  fetchProjectList: vi.fn(),
  batchGetOrFetchProjects: vi.fn(),
  getProjectByName: vi.fn(),
  defaultProject: "projects/default",
}));

vi.mock("@/stores/app", () => {
  const state = {
    fetchProjectList: mocks.fetchProjectList,
    batchGetOrFetchProjects: mocks.batchGetOrFetchProjects,
    getProjectByName: mocks.getProjectByName,
    serverInfo: { defaultProject: mocks.defaultProject },
  };
  const useAppStore = (selector: (s: unknown) => unknown) => selector(state);
  useAppStore.getState = () => state;
  return { useAppStore };
});

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string, vars?: Record<string, unknown>) =>
      vars ? `${key}(${Object.values(vars).join(",")})` : key,
  }),
  initReactI18next: { type: "3rdParty", init: () => {} },
}));

let MCPProjectScopeField: typeof import("./MCPProjectScopeField").MCPProjectScopeField;

const catalog: FakeProject[] = [
  project("billing", "Billing"),
  project("catalog", "Catalog"),
];
const defaultProject = project("default", "Default project");

let container: HTMLDivElement;
let root: ReturnType<typeof createRoot>;

const flush = () =>
  act(async () => {
    for (let i = 0; i < 5; i++) await Promise.resolve();
  });

const renderField = async (props: {
  allProjects: boolean;
  projects: string[];
  emptyStored?: boolean;
  onChange?: (next: { allProjects: boolean; projects: string[] }) => void;
}) => {
  const onChange = props.onChange ?? vi.fn();
  await act(async () => {
    root.render(
      <MCPProjectScopeField
        allProjects={props.allProjects}
        projects={props.projects}
        emptyStored={props.emptyStored}
        onChange={onChange}
      />
    );
  });
  await flush();
  return onChange;
};

const button = (text: string, scope: ParentNode = document.body) =>
  [...scope.querySelectorAll<HTMLElement>("button")].find((n) =>
    n.textContent?.includes(text)
  );

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.fetchProjectList.mockResolvedValue({ projects: catalog });
  // As the real store: a name not found resolves to one shared placeholder, and
  // the batch lookup leaves out the default project.
  mocks.getProjectByName.mockImplementation(
    (name: string) =>
      [...catalog, defaultProject, project("legacy", "Legacy reports", State.DELETED)].find(
        (p) => p.name === name
      ) ?? project("-1", "")
  );
  mocks.batchGetOrFetchProjects.mockImplementation(async (names: string[]) =>
    names
      .filter((name) => name !== "projects/default")
      .map((name) => mocks.getProjectByName(name))
  );
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
  ({ MCPProjectScopeField } = await import("./MCPProjectScopeField"));
});

afterEach(async () => {
  await act(async () => root.unmount());
  document.body.innerHTML = "";
});

describe("MCPProjectScopeField", () => {
  test("allowing all projects hides the list and says later projects are included", async () => {
    await renderField({ allProjects: true, projects: [] });

    const toggle = container.querySelector('[role="switch"]');
    expect(toggle?.getAttribute("aria-checked")).toBe("true");
    expect(container.textContent).toContain(
      "settings.mcp.policy.projects.allow-all-on"
    );
    expect(button("settings.mcp.policy.projects.add", container)).toBe(
      undefined
    );
    expect(container.querySelector("table")).toBeNull();
  });

  test("looks up the default project and a missing one only once", async () => {
    const lookup = mocks.batchGetOrFetchProjects.getMockImplementation();
    // Stops a repeating lookup, which would otherwise hang the test.
    mocks.batchGetOrFetchProjects.mockImplementation((names: string[]) =>
      mocks.batchGetOrFetchProjects.mock.calls.length > 10
        ? new Promise(() => {})
        : lookup?.(names)
    );
    await renderField({
      allProjects: false,
      projects: ["projects/default", "projects/gone"],
    });

    expect(mocks.batchGetOrFetchProjects).toHaveBeenCalledTimes(1);
    expect(
      [...container.querySelectorAll("tbody tr")].map(
        (row) => row.querySelector("td")?.textContent
      )
    ).toEqual([
      "gone",
      "Default projectsettings.mcp.policy.projects.default-description",
    ]);
  });

  test("a failed lookup leaves the project IDs", async () => {
    mocks.batchGetOrFetchProjects.mockRejectedValue(new Error("offline"));
    mocks.getProjectByName.mockReturnValue(project("-1", ""));
    await renderField({ allProjects: false, projects: ["projects/catalog"] });

    expect(mocks.batchGetOrFetchProjects).toHaveBeenCalledTimes(1);
    expect(container.querySelector("tbody td")?.textContent).toBe("catalog");
  });

  test("turning the switch off keeps the list it had", async () => {
    const onChange = await renderField({
      allProjects: true,
      projects: ["projects/catalog"],
    });

    await act(async () => {
      container.querySelector<HTMLElement>('[role="switch"]')?.click();
    });

    expect(onChange).toHaveBeenCalledWith({
      allProjects: false,
      projects: ["projects/catalog"],
    });
  });

  test("an empty list says why it cannot be saved", async () => {
    await renderField({ allProjects: false, projects: [] });

    expect(container.textContent).toContain(
      "settings.mcp.policy.projects.empty"
    );
    expect(container.querySelector("table")).toBeNull();
  });

  test("a list its projects' purge left empty says so, not that it blocks a save", async () => {
    await renderField({ allProjects: false, projects: [], emptyStored: true });

    expect(container.textContent).toContain(
      "settings.mcp.policy.projects.none-left"
    );
    expect(container.textContent).not.toContain(
      "settings.mcp.policy.projects.empty"
    );
  });

  test("lists the projects, marks an archived one, and removes a row", async () => {
    const onChange = await renderField({
      allProjects: false,
      projects: ["projects/catalog", "projects/legacy"],
    });

    const rows = [...container.querySelectorAll("tbody tr")];
    expect(rows.map((r) => r.querySelector("td")?.textContent)).toEqual([
      "Catalog",
      "Legacy reportssettings.mcp.policy.projects.archived",
    ]);
    expect(rows[0].textContent).toContain("catalog");

    await act(async () => {
      rows[0]
        .querySelector<HTMLElement>(
          '[aria-label="settings.mcp.policy.projects.remove(Catalog)"]'
        )
        ?.click();
    });

    expect(onChange).toHaveBeenCalledWith({
      allProjects: false,
      projects: ["projects/legacy"],
    });
  });

  test("names a project with a blank title by its ID", async () => {
    mocks.getProjectByName.mockReturnValue(project("untitled", " "));
    await renderField({ allProjects: false, projects: ["projects/untitled"] });
    expect(
      container.querySelector(
        '[aria-label="settings.mcp.policy.projects.remove(untitled)"]'
      )
    ).not.toBeNull();
  });

  test("adds and removes projects from the searchable list, the default project last", async () => {
    const onChange = await renderField({
      allProjects: false,
      projects: ["projects/catalog"],
    });

    await act(async () => {
      button("settings.mcp.policy.projects.add", container)?.click();
    });
    await flush();

    expect(mocks.fetchProjectList).toHaveBeenCalledWith(
      expect.objectContaining({
        // Without a state, the store lists archived projects too.
        filter: { query: "", excludeDefault: true, state: State.ACTIVE },
      })
    );
    const options = [
      ...document.body.querySelectorAll<HTMLElement>(
        '[role="group"] [role="checkbox"]'
      ),
    ];
    expect(options.map((o) => o.closest("label")?.textContent)).toEqual([
      "Billingbilling",
      "Catalogcatalog",
      "Default projectsettings.mcp.policy.projects.default-description",
    ]);
    expect(options[1].getAttribute("aria-checked")).toBe("true");

    await act(async () => options[0].click());
    expect(onChange).toHaveBeenLastCalledWith({
      allProjects: false,
      projects: ["projects/catalog", "projects/billing"],
    });

    await act(async () => options[1].click());
    expect(onChange).toHaveBeenLastCalledWith({
      allProjects: false,
      projects: [],
    });
  });

  test("the switch precedes a stable label with state-specific help", async () => {
    const field = () => {
      const control = container.querySelector(
        '[role="switch"][aria-label="settings.mcp.policy.projects.allow-all"]'
      ) as HTMLElement;
      const label = control.closest("label") as HTMLElement;
      const help = document.getElementById(
        control.getAttribute("aria-describedby") ?? ""
      );
      return {
        label: label.lastElementChild?.firstElementChild?.textContent,
        switchFirst: label.firstElementChild === control,
        help: help?.textContent,
      };
    };

    await renderField({ allProjects: true, projects: [] });
    expect(field()).toEqual({
      label: "settings.mcp.policy.projects.allow-all",
      switchFirst: true,
      help: "settings.mcp.policy.projects.allow-all-on",
    });

    await renderField({ allProjects: false, projects: ["projects/catalog"] });
    expect(field()).toEqual({
      label: "settings.mcp.policy.projects.allow-all",
      switchFirst: true,
      help: "settings.mcp.policy.projects.allow-all-off",
    });
  });

  test("lists the default project last, with what it holds", async () => {
    await renderField({
      allProjects: false,
      projects: ["projects/default", "projects/catalog"],
    });

    expect(
      [...container.querySelectorAll("tbody tr")].map(
        (r) => r.querySelector("td")?.textContent
      )
    ).toEqual([
      "Catalog",
      "Default projectsettings.mcp.policy.projects.default-description",
    ]);
  });

  test("searches on the server", async () => {
    await renderField({ allProjects: false, projects: [] });
    await act(async () => {
      button("settings.mcp.policy.projects.add", container)?.click();
    });
    await flush();

    const options = () =>
      [
        ...document.body.querySelectorAll('[role="group"] [role="checkbox"]'),
      ].map((o) => o.closest("label")?.textContent);
    expect(options().at(-1)).toContain("Default project");
    const input = document.body.querySelector<HTMLInputElement>(
      'input[placeholder="settings.mcp.policy.projects.search"]'
    );
    expect(input).toBeTruthy();
    const type = async (text: string) => {
      await act(async () => {
        const setter = Object.getOwnPropertyDescriptor(
          HTMLInputElement.prototype,
          "value"
        )?.set;
        setter?.call(input, text);
        input?.dispatchEvent(new Event("input", { bubbles: true }));
      });
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 400));
      });
    };
    mocks.fetchProjectList.mockResolvedValue({ projects: [catalog[0]] });
    await type("bill");

    expect(mocks.fetchProjectList).toHaveBeenLastCalledWith(
      expect.objectContaining({
        filter: expect.objectContaining({
          query: "bill",
          state: State.ACTIVE,
        }),
      })
    );
    expect(options()).toEqual(["Billingbilling"]);

    mocks.fetchProjectList.mockResolvedValue({ projects: [] });
    await type("DEFAULT");
    expect(options()).toEqual([
      "Default projectsettings.mcp.policy.projects.default-description",
    ]);
    expect(document.body.textContent).not.toContain("common.no-data");
  });
});
