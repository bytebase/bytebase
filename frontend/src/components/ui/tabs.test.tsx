import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { SectionTabs } from "./section-tabs";
import { TabScroller } from "./tab-scroller";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

const items = ["One", "Two", "Three", "Four"].map((label) => ({
  label,
  value: label,
}));
const labels = () => screen.getAllByRole("tab").map((tab) => tab.textContent);

function setSizes(available: number) {
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(available);
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(
    function (this: Element) {
      const label = this.getAttribute("data-label");
      return new DOMRect(0, 0, label?.includes("common.more") ? 80 : 60, 28);
    }
  );
}

test.each([
  [288, "16px"],
  [252, "4px"],
])("fits all tabs at %ipx before offering a menu", (width, gap) => {
  setSizes(width);
  render(<SectionTabs items={items} value="One" onValueChange={vi.fn()} />);
  expect(labels()).toEqual(items.map((item) => item.label));
  expect(screen.getByRole("tablist").style.columnGap).toBe(gap);
  expect(screen.queryByRole("button")).toBeNull();
});

test("reserves the selected section, preserving order and a disabled menu item", async () => {
  setSizes(220);
  const onChange = vi.fn();
  render(
    <SectionTabs
      items={items.map((item) => ({ ...item, disabled: item.value === "Two" }))}
      value="Four"
      onValueChange={onChange}
    />
  );
  expect(labels()).toEqual(["One", "Four"]);
  expect(screen.getByRole("tab", { selected: true })).toHaveTextContent("Four");
  fireEvent.click(screen.getByRole("button", { name: "common.more (2)" }));
  const disabled = await screen.findByRole("menuitem", { name: "Two" });
  expect(disabled).toHaveAttribute("aria-disabled", "true");
  fireEvent.click(disabled);
  expect(onChange).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("menuitem", { name: "Three" }));
  expect(onChange).toHaveBeenCalledWith("Three");
});

test("a custom filter does not implicitly select the first visible preset", () => {
  setSizes(160);
  const onChange = vi.fn();
  render(<SectionTabs items={items} value={null} onValueChange={onChange} />);
  expect(labels()).toEqual(["One"]);
  expect(screen.queryByRole("tab", { selected: true })).toBeNull();
  expect(onChange).not.toHaveBeenCalled();
});

test("ordered tabs expose only reachable directions without moving or hiding items", () => {
  const { getByTestId } = render(
    <TabScroller>
      <div role="tablist">
        {items.map((item) => (
          <button
            key={item.value}
            type="button"
            role="tab"
            aria-selected={item.value === "One"}
          >
            {item.label}
          </button>
        ))}
      </div>
    </TabScroller>
  );
  const viewport = getByTestId("tab-viewport");
  const host = viewport.parentElement!;
  const left = () =>
    screen.queryByRole("button", { name: "common.scroll-tabs-left" });
  const right = () =>
    screen.queryByRole("button", { name: "common.scroll-tabs-right" });
  expect(right()).toBeNull();
  Object.defineProperty(host, "clientWidth", {
    configurable: true,
    value: 240,
  });
  Object.defineProperties(viewport, {
    clientWidth: { value: 212 },
    scrollWidth: { value: 540 },
  });
  fireEvent.scroll(viewport);
  expect(left()).toBeNull();
  expect(right()).toBeVisible();
  viewport.scrollLeft = 150;
  fireEvent.scroll(viewport);
  expect(left()).toBeVisible();
  expect(right()).toBeVisible();
  viewport.scrollLeft = 328;
  fireEvent.scroll(viewport);
  expect(right()).toBeNull();
  expect(labels()).toEqual(items.map((item) => item.label));
  expect(screen.getByRole("tab", { selected: true })).toHaveTextContent("One");
  Object.defineProperty(host, "clientWidth", { value: 540 });
  fireEvent.scroll(viewport);
  expect(left()).toBeNull();
  expect(right()).toBeNull();
});
