import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import i18n from "@/lib/i18n";
import { useCatalogTags } from "./useCatalogTags";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT =
  true;

const mocks = vi.hoisted(() => ({
  setting: undefined as unknown,
  fetch: vi.fn(async () => undefined),
}));

vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (selector: (state: { getSettingByName: () => unknown }) => unknown) =>
      selector({ getSettingByName: () => mocks.setting }),
    { getState: () => ({ getOrFetchSettingByName: mocks.fetch }) }
  ),
}));

const catalogTags = (value: Record<string, unknown>) => ({
  value: {
    value: {
      case: "catalogTags",
      value: { semanticTypes: [], levels: [], customTags: [], ...value },
    },
  },
});

function Probe() {
  const { loaded, semanticTypes, levels } = useCatalogTags();
  return (
    <div
      data-loaded={String(loaded)}
      data-types={semanticTypes.map(({ title }) => title).join(",")}
      data-levels={levels.map(({ level }) => level).join(",")}
    />
  );
}

let container: HTMLDivElement;
let root: ReturnType<typeof createRoot>;

beforeEach(() => {
  container = document.createElement("div");
  root = createRoot(container);
  mocks.fetch.mockClear();
});

afterEach(async () => {
  act(() => root.unmount());
  await i18n.changeLanguage("en-US");
});

describe("useCatalogTags", () => {
  test("fetches the setting and is empty until it arrives", () => {
    mocks.setting = undefined;
    act(() => root.render(<Probe />));

    expect(mocks.fetch).toHaveBeenCalledWith(11, true);
    const probe = container.firstElementChild;
    expect(probe?.getAttribute("data-loaded")).toBe("false");
    expect(probe?.getAttribute("data-types")).toBe("");
  });

  test("localizes built-in titles and leaves custom titles alone", async () => {
    mocks.setting = catalogTags({
      semanticTypes: [
        { id: "bb.email", title: "Email" },
        { id: "employee_id", title: "Employee ID" },
      ],
      levels: [
        { level: 1, title: "Public" },
        { level: 2, title: "Internal" },
      ],
    });
    await act(async () => {
      await i18n.changeLanguage("zh-CN");
      root.render(<Probe />);
    });

    const probe = container.firstElementChild;
    expect(probe?.getAttribute("data-loaded")).toBe("true");
    expect(probe?.getAttribute("data-types")).toBe("电子邮箱,Employee ID");
    expect(probe?.getAttribute("data-levels")).toBe("1,2");
  });

  test("keeps the server title for a built-in without a translation", () => {
    mocks.setting = catalogTags({
      semanticTypes: [{ id: "bb.future_type", title: "Future" }],
    });
    act(() => root.render(<Probe />));

    expect(container.firstElementChild?.getAttribute("data-types")).toBe(
      "Future"
    );
  });
});
