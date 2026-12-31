import { act, useState } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import type { Project } from "@/types/proto-es/v1/project_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  fetchProjectList: vi.fn(),
  // Answers whether the default project is available.
  fetchDefault: vi.fn(),
  serverInfo: { defaultProject: "projects/default" },
}));

const project = (id: string) => ({ name: `projects/${id}`, title: id });

vi.mock("@/stores/app", () => {
  const state = {
    fetchProjectList: (params: { filter: { names?: string[] } }) =>
      params.filter.names
        ? mocks.fetchDefault(params)
        : mocks.fetchProjectList(params),
    getProjectByName: () => ({ name: "projects/default", title: "Default" }),
    serverInfo: mocks.serverInfo,
  };
  return {
    useAppStore: Object.assign(
      (selector: (s: unknown) => unknown) => selector(state),
      { getState: () => state }
    ),
  };
});

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
  initReactI18next: { type: "3rdParty", init: () => {} },
}));

const P = "settings.mcp.policy.projects";
let MCPProjectPicker: typeof import("./MCPProjectPicker").MCPProjectPicker;
let root: ReturnType<typeof createRoot>;

const flush = () =>
  act(async () => {
    for (let i = 0; i < 5; i++) await Promise.resolve();
  });
const button = (text: string) =>
  [...document.body.querySelectorAll<HTMLElement>("button")].find((n) =>
    n.textContent?.includes(text)
  );
const click = async (text: string) => {
  await act(async () => button(text)?.click());
  await flush();
};
const searchFor = async (text: string) => {
  const input = document.body.querySelector<HTMLInputElement>("input");
  await act(async () => {
    Object.getOwnPropertyDescriptor(
      HTMLInputElement.prototype,
      "value"
    )?.set?.call(input, text);
    input?.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 400));
  });
};
const rows = () =>
  [...document.body.querySelectorAll('[role="checkbox"]')].map(
    (box) => box.closest("label")?.querySelector(".truncate")?.textContent
  );

function Harness({ available, max }: { available: boolean; max?: number }) {
  const [selected, setSelected] = useState<string[]>([]);
  return (
    <MCPProjectPicker
      available={available}
      max={max}
      selected={selected}
      onToggle={({ name }: Project) => setSelected([...selected, name])}
    />
  );
}

const openPanel = async (available: boolean, max?: number) => {
  await act(async () =>
    root.render(<Harness available={available} max={max} />)
  );
  await click(`${P}.add`);
};

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.serverInfo.defaultProject = "projects/default";
  mocks.fetchProjectList.mockResolvedValue({ projects: [project("a")] });
  mocks.fetchDefault.mockResolvedValue({ projects: [] });
  const container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
  ({ MCPProjectPicker } = await import("./MCPProjectPicker"));
});

afterEach(async () => {
  await act(async () => root.unmount());
  document.body.innerHTML = "";
});

describe("MCPProjectPicker", () => {
  test("offers every project, the default one last", async () => {
    await openPanel(false);
    expect(mocks.fetchProjectList.mock.lastCall?.[0]).toMatchObject({
      mcpOnly: false,
      filter: { excludeDefault: true },
    });
    expect(mocks.fetchDefault).not.toHaveBeenCalled();
    expect(rows()).toEqual(["a", "Default"]);
  });

  const DEFAULT = { name: "projects/default", title: "Default" };

  test("leaves no project out while the default one is not known", async () => {
    mocks.serverInfo.defaultProject = "";
    await openPanel(false);
    expect(mocks.fetchProjectList.mock.lastCall?.[0]).toMatchObject({
      filter: { excludeDefault: false },
    });
  });

  test.each([
    { available: false },
    { available: true },
  ])("the default one goes with the other rows while a search is not answered, available $available", async ({ available }) => {
    mocks.fetchDefault.mockResolvedValue({ projects: [DEFAULT] });
    await openPanel(available);
    expect(rows()).toEqual(["a", "Default"]);
    let fail: (error: Error) => void = () => {};
    mocks.fetchProjectList.mockReturnValueOnce(
      new Promise((_, reject) => {
        fail = reject;
      })
    );
    await searchFor("def");
    expect(rows()).toEqual([]);
    await act(async () => fail(new Error("unavailable")));
    await flush();
    expect(document.body.textContent).toContain(`${P}.load-failed`);
    expect(rows()).toEqual([]);
  });

  test("at the most picks, only the picked rows can be changed", async () => {
    await openPanel(false, 1);
    const box = document.body.querySelector<HTMLElement>('[role="checkbox"]');
    await act(async () => box?.click());
    expect(
      [...document.body.querySelectorAll("label")].map((row) =>
        row.hasAttribute("data-disabled")
      )
    ).toEqual([false, true]);
  });

  describe("with only the available projects", () => {

    test("the default one is last, before every page is loaded", async () => {
      mocks.fetchDefault.mockResolvedValue({ projects: [DEFAULT] });
      mocks.fetchProjectList.mockResolvedValueOnce({
        projects: [project("a")],
        nextPageToken: "2",
      });
      await openPanel(true);
      expect(mocks.fetchProjectList.mock.lastCall?.[0]).toMatchObject({
        mcpOnly: true,
        filter: { excludeDefault: true },
      });
      expect(mocks.fetchDefault.mock.lastCall?.[0]).toMatchObject({
        mcpOnly: true,
        filter: { names: ["projects/default"] },
      });
      expect(rows()).toEqual(["a", "Default"]);
      mocks.fetchProjectList.mockResolvedValue({ projects: [project("z")] });
      await click("common.load-more");
      expect(rows()).toEqual(["a", "z", "Default"]);
    });

    test("the default one is left out when it is not available", async () => {
      await openPanel(true);
      expect(mocks.fetchDefault).toHaveBeenCalled();
      expect(rows()).toEqual(["a"]);
    });

    test("the default one can be the only one, and a search can leave it out", async () => {
      mocks.fetchDefault.mockResolvedValue({ projects: [DEFAULT] });
      mocks.fetchProjectList.mockResolvedValue({ projects: [] });
      await openPanel(true);
      expect(rows()).toEqual(["Default"]);
      expect(document.body.textContent).not.toContain(`${P}.none-available`);
      await searchFor("DEF");
      expect(rows()).toEqual(["Default"]);
      await searchFor("zzz");
      expect(rows()).toEqual([]);
      expect(document.body.textContent).toContain("common.no-data");
    });

    test("not learning whether the default one is available is a failed load", async () => {
      mocks.fetchDefault.mockRejectedValueOnce(new Error("unavailable"));
      await openPanel(true);
      expect(document.body.textContent).toContain(`${P}.load-failed`);
      mocks.fetchDefault.mockResolvedValue({ projects: [DEFAULT] });
      await click("common.retry");
      expect(rows()).toEqual(["a", "Default"]);
    });
  });

  test("a search with no match can be cleared", async () => {
    await openPanel(true);
    mocks.fetchProjectList.mockResolvedValue({ projects: [] });
    await searchFor("zzz");
    expect(document.body.textContent).toContain("common.no-data");
    expect(document.body.textContent).not.toContain(`${P}.none-available`);

    mocks.fetchProjectList.mockResolvedValue({ projects: [project("a")] });
    await click(`${P}.clear-search`);
    expect(document.body.querySelector("input")?.value).toBe("");
    expect(rows()).toEqual(["a"]);
  });

  test("says when no project is available, with no search to clear", async () => {
    mocks.fetchProjectList.mockResolvedValue({ projects: [] });
    await openPanel(true);
    expect(document.body.textContent).toContain(`${P}.none-available`);
    expect(button(`${P}.clear-search`)).toBeUndefined();
    await searchFor("  ");
    expect(document.body.textContent).toContain(`${P}.none-available`);
    expect(button(`${P}.clear-search`)).toBeUndefined();
  });

  test("a failed load says so and is retried with the same search", async () => {
    await openPanel(true);
    mocks.fetchProjectList.mockRejectedValueOnce(new Error("unavailable"));
    await searchFor("b");
    expect(document.body.textContent).toContain(`${P}.load-failed`);
    expect(rows()).toEqual([]);

    mocks.fetchProjectList.mockResolvedValue({ projects: [project("b")] });
    await click("common.retry");
    expect(mocks.fetchProjectList.mock.lastCall?.[0].filter.query).toBe("b");
    expect(document.body.textContent).not.toContain(`${P}.load-failed`);
    expect(rows()).toEqual(["b"]);
  });

  test("a new search drops the rows of the previous one at once", async () => {
    await openPanel(true);
    let answer: (page: { projects: unknown[] }) => void = () => {};
    mocks.fetchProjectList.mockReturnValueOnce(
      new Promise((resolve) => {
        answer = resolve;
      })
    );
    await searchFor("b");
    expect(rows()).toEqual([]);
    expect(document.body.querySelector('[role="status"]')).not.toBeNull();
    expect(document.body.textContent).not.toContain("common.no-data");
    await act(async () => answer({ projects: [project("b")] }));
    await flush();
    expect(rows()).toEqual(["b"]);
  });

  test("a failed next page keeps the rows and is retried", async () => {
    mocks.fetchProjectList.mockResolvedValueOnce({
      projects: [project("a")],
      nextPageToken: "2",
    });
    await openPanel(true);
    mocks.fetchProjectList.mockRejectedValueOnce(new Error("unavailable"));
    await click("common.load-more");
    expect(document.body.textContent).toContain(`${P}.load-failed`);
    expect(rows()).toEqual(["a"]);

    mocks.fetchProjectList.mockResolvedValue({ projects: [project("b")] });
    await click("common.retry");
    expect(mocks.fetchProjectList.mock.lastCall?.[0].pageToken).toBe("2");
    expect(rows()).toEqual(["a", "b"]);
  });

  test("names a project with a blank title by its ID", async () => {
    mocks.fetchProjectList.mockResolvedValue({
      projects: [{ name: "projects/untitled", title: " " }],
    });
    await openPanel(true);
    expect(rows()).toEqual(["untitled"]);
  });
});
