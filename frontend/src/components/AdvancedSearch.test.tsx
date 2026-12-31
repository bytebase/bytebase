import * as stylex from "@stylexjs/stylex";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";
import { controlSizeStyle, iconButtonSizeStyle } from "@/components/ui/styles.stylex";
import { AdvancedSearch, emptySearchParams } from "./AdvancedSearch";

vi.mock("react-i18next", () => ({
  initReactI18next: {
    type: "3rdParty",
    init: vi.fn(),
  },
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}));

class ResizeObserverMock {
  observe() {}
  unobserve() {}
  disconnect() {}
}

globalThis.ResizeObserver =
  ResizeObserverMock as unknown as typeof ResizeObserver;

describe("AdvancedSearch", () => {
  test("cancels obsolete scope searches and aborts on unmount", async () => {
    vi.useFakeTimers();
    const signals: AbortSignal[] = [];
    const onSearch = vi.fn(async (_keyword: string, signal?: AbortSignal) => {
      signals.push(signal!);
      return [];
    });
    try {
      const view = render(
        <AdvancedSearch
          params={emptySearchParams()}
          scopeOptions={[{ id: "project", title: "project", onSearch }]}
          onParamsChange={vi.fn()}
        />
      );
      fireEvent.click(screen.getByRole("textbox"));
      fireEvent.click(screen.getByText("project"));
      await act(() => vi.advanceTimersByTimeAsync(1000));
      expect(signals).toHaveLength(1);
      fireEvent.change(screen.getByRole("textbox"), {
        target: { value: "project:new" },
      });
      expect(signals[0].aborted).toBe(true);
      await act(() => vi.advanceTimersByTimeAsync(1000));
      expect(signals).toHaveLength(2);
      view.unmount();
      expect(signals[1].aborted).toBe(true);
    } finally {
      vi.useRealTimers();
    }
  });

  test("renders a default placeholder when none is provided", () => {
    render(
      <AdvancedSearch
        params={emptySearchParams()}
        scopeOptions={[]}
        onParamsChange={vi.fn()}
      />
    );

    expect(screen.getByPlaceholderText("common.filter")).toBeInTheDocument();
  });

  test("renders an empty placeholder when scope values have no matches", () => {
    render(
      <AdvancedSearch
        params={emptySearchParams()}
        scopeOptions={[
          {
            id: "state",
            title: "State",
            options: [
              { value: "OPEN", keywords: ["open"] },
              { value: "CLOSED", keywords: ["closed"] },
            ],
          },
        ]}
        onParamsChange={vi.fn()}
      />
    );

    fireEvent.click(screen.getByRole("textbox"));
    fireEvent.click(screen.getByText("state"));
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "state:missing" },
    });

    expect(screen.getByText("common.search-no-result")).toBeInTheDocument();
  });

  test("the scope and value lists shrink and scroll independently of the value heading", () => {
    render(
      <AdvancedSearch
        params={emptySearchParams()}
        scopeOptions={[{
          id: "engine",
          title: "Engine",
          options: Array.from({ length: 20 }, (_, index) => ({
            value: String(index), keywords: [String(index)],
          })),
        }]}
        onParamsChange={vi.fn()}
      />
    );
    fireEvent.click(screen.getByRole("textbox"));
    const expectScrollable = (index: number) => {
      const list = document.querySelector(`[data-search-menu-option-index="${index}"]`)?.parentElement;
      expect(list?.classList.contains("overflow-y-auto")).toBe(true);
      expect(list?.classList.contains("min-h-0")).toBe(true);
      expect(list?.parentElement?.classList.contains("flex-col")).toBe(true);
    };
    expectScrollable(0);
    fireEvent.click(screen.getByText("engine"));
    expectScrollable(19);
  });

  test("renders the menu in the overlay layer and keeps it open while picking a value", () => {
    const onParamsChange = vi.fn();
    const view = render(
      <AdvancedSearch
        params={emptySearchParams()}
        scopeOptions={[
          {
            id: "state",
            title: "State",
            options: [{ value: "OPEN", keywords: ["open"] }],
          },
        ]}
        onParamsChange={onParamsChange}
      />
    );

    fireEvent.click(screen.getByRole("textbox"));
    const scope = screen.getByText("state");
    expect(view.container.contains(scope)).toBe(false);
    fireEvent.mouseDown(scope);
    fireEvent.click(scope);
    const value = screen.getByText("OPEN");
    fireEvent.mouseDown(value);
    fireEvent.click(value);

    expect(onParamsChange).toHaveBeenCalledWith({
      query: "",
      scopes: [{ id: "state", value: "OPEN" }],
    });
  });

  test("closes the menu on a press outside the search and its menu", () => {
    render(
      <AdvancedSearch
        params={emptySearchParams()}
        scopeOptions={[{ id: "state", title: "State" }]}
        onParamsChange={vi.fn()}
      />
    );

    fireEvent.click(screen.getByRole("textbox"));
    expect(screen.getByText("state")).toBeInTheDocument();
    fireEvent.mouseDown(document.body);

    expect(screen.queryByText("state")).not.toBeInTheDocument();
  });

  test("scrolls the pending value option into view when navigating by keyboard", () => {
    const scrollIntoView = vi.fn();
    const originalScrollIntoView = HTMLElement.prototype.scrollIntoView;
    let scrolledText = "";
    HTMLElement.prototype.scrollIntoView = function (
      options?: ScrollIntoViewOptions | boolean
    ) {
      scrolledText = this.textContent ?? "";
      scrollIntoView(options);
    };

    try {
      render(
        <AdvancedSearch
          params={emptySearchParams()}
          scopeOptions={[
            {
              id: "state",
              title: "State",
              options: [
                { value: "OPEN", keywords: ["open"] },
                { value: "CLOSED", keywords: ["closed"] },
                { value: "DONE", keywords: ["done"] },
              ],
            },
          ]}
          onParamsChange={vi.fn()}
        />
      );

      fireEvent.click(screen.getByRole("textbox"));
      fireEvent.click(screen.getByText("state"));

      expect(scrollIntoView).not.toHaveBeenCalled();

      fireEvent.keyDown(screen.getByRole("textbox"), { key: "ArrowDown" });

      expect(scrollIntoView).toHaveBeenCalledWith({
        block: "nearest",
        inline: "nearest",
      });
      expect(scrolledText).toContain("CLOSED");
    } finally {
      HTMLElement.prototype.scrollIntoView = originalScrollIntoView;
    }
  });

  test("renders selected scope values with fixed height and centered custom content", () => {
    render(
      <AdvancedSearch
        params={{
          query: "",
          scopes: [
            { id: "project", value: "unassigned" },
            { id: "engine", value: "COSMOSDB" },
          ],
        }}
        scopeOptions={[
          {
            id: "project",
            title: "Project",
            options: [
              {
                value: "unassigned",
                keywords: ["unassigned"],
                custom: true,
                render: () => <i>Unassigned</i>,
              },
            ],
          },
          {
            id: "engine",
            title: "Engine",
            options: [
              {
                value: "COSMOSDB",
                keywords: ["cosmosdb"],
                custom: true,
                render: () => (
                  <span>
                    <span aria-hidden>🛸</span>
                    CosmosDB
                  </span>
                ),
              },
            ],
          },
        ]}
        onParamsChange={vi.fn()}
      />
    );

    const projectTag = document.querySelector(
      '[data-search-scope-id="project"]'
    );
    const engineTag = document.querySelector(
      '[data-search-scope-id="engine"]'
    );
    expect(projectTag?.className).toContain("h-6");
    expect(engineTag?.className).toContain("h-6");
    const input = screen.getByRole("textbox");
    expect(input.parentElement).toHaveClass("field-group", "border-control-outline");
    for (const token of stylex.props(controlSizeStyle("md")).className!.split(" ")) {
      expect(input.classList.contains(token)).toBe(true);
    }
    for (const token of stylex.props(iconButtonSizeStyle("xs")).className!.split(" ")) {
      expect(engineTag?.querySelector("button")?.classList.contains(token)).toBe(true);
      expect(input.nextElementSibling?.classList.contains(token)).toBe(true);
    }

    const projectValue = projectTag?.children.item(1);
    const engineValue = engineTag?.children.item(1);
    expect(projectValue?.className).toContain("inline-flex");
    expect(projectValue?.className).toContain("items-center");
    expect(engineValue?.className).toContain("inline-flex");
    expect(engineValue?.className).toContain("items-center");
  });
});
