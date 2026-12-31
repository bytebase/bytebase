import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { SectionTabs } from "./section-tabs";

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
