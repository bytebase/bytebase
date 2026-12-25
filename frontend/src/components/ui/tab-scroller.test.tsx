import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { TabScroller } from "./tab-scroller";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

afterEach(() => {
  cleanup();
});

const items = ["One", "Two", "Three", "Four"].map((label) => ({
  label,
  value: label,
}));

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
  Object.defineProperty(left()!, "clientWidth", { value: 28 });
  Object.defineProperty(right()!, "clientWidth", { value: 28 });
  right()!.focus();
  viewport.scrollLeft = 327;
  fireEvent.scroll(viewport);
  expect(right()).toHaveFocus();
  viewport.scrollLeft = 328;
  fireEvent.scroll(viewport);
  expect(right()).toBeNull();
  expect(left()).toHaveFocus();
  expect(screen.getAllByRole("tab").map((tab) => tab.textContent)).toEqual(
    items.map((item) => item.label)
  );
  expect(screen.getByRole("tab", { selected: true })).toHaveTextContent("One");
  Object.defineProperty(host, "clientWidth", { value: 540 });
  fireEvent.scroll(viewport);
  expect(left()).toBeNull();
  expect(right()).toBeNull();
  expect(screen.getByRole("tab", { selected: true })).toHaveFocus();
});
