import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, test, vi } from "vitest";
import { DEBOUNCE_SEARCH_DELAY } from "@/types/common";
import { Combobox } from "./combobox";
import { Dialog, DialogContent } from "./dialog";
import { LAYER_BACKDROP_CLASS, LAYER_SURFACE_CLASS } from "./layer";
import { overlaySurfaceClassName } from "./styles.stylex";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string) =>
      key === "common.load-more" ? "Load more" : key,
  }),
}));

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

describe("Combobox", () => {
  afterEach(() => {
    vi.useRealTimers();
    document.body.innerHTML = "";
  });

  test("mounts the dropdown into the overlay surface layer above the dialog surface", () => {
    const container = document.createElement("div");
    document.body.appendChild(container);
    const root = createRoot(container);
    const triggerRef = vi.fn();

    act(() => {
      root.render(
        <Dialog open>
          <DialogContent className="dialog-surface">
            <div>Dialog body</div>
            <Combobox
              className="test-combobox"
              triggerRef={triggerRef}
              value=""
              onChange={() => {}}
              options={[{ value: "alpha", label: "Alpha" }]}
              placeholder="Pick one"
            />
          </DialogContent>
        </Dialog>
      );
    });

    const overlayRoot = document.getElementById("bb-react-layer-overlay");
    expect(overlayRoot).toBeInstanceOf(HTMLDivElement);

    const trigger = overlayRoot?.querySelector(".test-combobox > div");
    expect(trigger).toBeInstanceOf(HTMLDivElement);
    expect(triggerRef).toHaveBeenCalledWith(trigger);

    act(() => {
      trigger?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    const dialogSurface = overlayRoot?.querySelector(".dialog-surface");
    expect(dialogSurface).toBeInstanceOf(HTMLDivElement);
    expect(dialogSurface?.className).toContain(LAYER_SURFACE_CLASS);

    expect(overlayRoot?.innerHTML).toContain(LAYER_BACKDROP_CLASS);

    const dropdown = Array.from(
      overlayRoot?.querySelectorAll("div") ?? []
    ).find(
      (element) =>
        element.className.includes(overlaySurfaceClassName) &&
        element.textContent?.includes("Alpha")
    ) as HTMLDivElement | undefined;
    expect(dropdown).toBeInstanceOf(HTMLDivElement);
    expect(dropdown?.textContent).toContain("Alpha");
    expect(dropdown?.className).toContain(overlaySurfaceClassName);
    expect(dropdown?.closest("." + LAYER_SURFACE_CLASS)).toBeTruthy();
    expect(overlayRoot?.lastElementChild?.contains(dropdown!)).toBe(true);
    expect(dropdown?.querySelector("input")?.style.paddingInlineStart).toBe(
      "2rem"
    );
    const option = dropdown?.querySelector('[role="option"]');
    // The option sits in a group inside the listbox, inside the padded body.
    expect(option?.closest("[role='listbox']")?.parentElement?.className).toContain(
      "px-2"
    );

    act(() => {
      root.unmount();
    });
  });

  test("focuses search from the keyboard and returns to the trigger on Escape or selection", async () => {
    const onChange = vi.fn();
    const view = render(
      <Combobox
        placeholder="Pick one"
        value=""
        onChange={onChange}
        options={[
          { value: "alpha", label: "Alpha" },
          { value: "beta", label: "Beta" },
        ]}
      />
    );
    const trigger = screen.getByText("Pick one").parentElement!;
    expect(trigger.tabIndex).toBe(0);
    trigger.focus();
    const open = async () => {
      fireEvent.keyDown(trigger, { key: "Enter" });
      const input = await screen.findByRole("combobox", { name: "common.type-to-search" });
      await waitFor(() => expect(document.activeElement).toBe(input));
      return input;
    };
    const input = await open();
    fireEvent.change(input, { target: { value: "bet" } });
    fireEvent.keyDown(input, { key: "Escape" });
    await waitFor(() => expect(document.activeElement).toBe(trigger));
    expect(onChange).not.toHaveBeenCalled();
    const reopened = await open();
    expect(screen.getAllByRole("option")).toHaveLength(2);
    fireEvent.keyDown(reopened, { key: "ArrowDown" });
    fireEvent.keyDown(reopened, { key: "Enter" });
    expect(onChange).toHaveBeenCalledWith("alpha");
    await waitFor(() => expect(document.activeElement).toBe(trigger));
    view.unmount();
  });

  test("preserves chip labels and order without adding off-page values to search results", async () => {
    const onChange = vi.fn();
    const props = {
      multiple: true as const,
      value: ["b", "a", "missing"],
      onChange,
      placeholder: "Targets",
    };
    const a = { value: "a", label: "East / orders" };
    const b = { value: "b", label: "West / orders" };
    const view = render(<Combobox {...props} options={[a, b]} />);
    view.rerender(
      <Combobox
        {...props}
        options={[
          { ...a, selectedOnly: true },
          { value: "c", label: "North / inventory" },
        ]}
      />
    );
    const trigger = screen.getByLabelText("Targets");
    expect(trigger.textContent).toBe("West / ordersEast / ordersmissing");
    const remove = screen.getByRole("button", {
      name: "common.remove West / orders",
    });
    fireEvent.pointerDown(remove);
    fireEvent.click(remove);
    expect(onChange).toHaveBeenCalledWith(["a", "missing"]);
    expect(document.activeElement).toBe(trigger);
    expect(screen.queryByRole("listbox")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "common.clear-all" }));
    expect(onChange).toHaveBeenLastCalledWith([]);
    expect(document.activeElement).toBe(trigger);
    fireEvent.keyDown(trigger, { key: "Enter" });
    const option = await screen.findByRole("option");
    expect(option.textContent).toBe("North / inventory");
    expect(option).toHaveClass("aria-selected:bg-choice-bg", "data-highlighted:inset-ring-indicator");
    expect(option.querySelector('[data-slot="multi-select-indicator"]')).toHaveClass(
      "group-aria-selected/option:bg-choice", "group-aria-selected/option:text-choice-text"
    );
    expect(
      option.querySelector('[data-slot="multi-select-indicator"]')
    ).toHaveAttribute("aria-hidden", "true");
    expect(option.querySelector('button, input, [role="checkbox"]')).toBeNull();
    fireEvent.click(option);
    expect(onChange).toHaveBeenLastCalledWith(["b", "a", "missing", "c"]);
    expect(screen.getByRole("listbox")).toBeTruthy();
    view.unmount();
  });

  test.each([{ disabled: true }, { readOnly: true }])(
    "locks chip actions for %o",
    (state) => {
      const onChange = vi.fn();
      const view = render(
        <Combobox
          {...state}
          multiple
          value={["a"]}
          options={[]}
          onChange={onChange}
          aria-label="Targets"
        />
      );
      const trigger = screen.getByLabelText("Targets");
      expect(trigger.querySelector("button")).toBeNull();
      fireEvent.click(trigger);
      expect(screen.queryByRole("listbox")).toBeNull();
      expect(onChange).not.toHaveBeenCalled();
      view.unmount();
    }
  );

  test("separates loading, empty, no matches and failed search with retry", async () => {
    const onSearch = vi.fn();
    const props = {
      placeholder: "Teams",
      options: [],
      onSearch,
      value: "team-1",
      onChange: vi.fn(),
    };
    const view = render(<Combobox {...props} loading />);
    fireEvent.keyDown(screen.getByLabelText("Teams"), { key: "Enter" });
    expect(await screen.findByText("common.loading")).toBeVisible();
    view.rerender(<Combobox {...props} />);
    expect(screen.getByText("common.no-data")).toBeVisible();
    fireEvent.change(
      screen.getByRole("combobox", { name: "common.type-to-search" }),
      { target: { value: "eng" } }
    );
    expect(await screen.findByText("common.search-no-result")).toBeVisible();
    view.rerender(
      <Combobox
        {...props}
        loadError="search"
        options={[{ value: "old", label: "Old result" }]}
      />
    );
    expect(screen.queryByRole("option")).toBeNull();
    expect(screen.getByRole("alert")).toHaveTextContent(
      "common.load-options-failed"
    );
    onSearch.mockClear();
    fireEvent.click(screen.getByRole("button", { name: "common.retry" }));
    expect(onSearch).toHaveBeenCalledWith("eng");
    expect(props.onChange).not.toHaveBeenCalled();
    view.unmount();
  });

  test("debounces remote searches and cancels pending queries on dismissal", () => {
    vi.useFakeTimers();
    const onSearch = vi.fn();
    const view = render(
      <Combobox
        value=""
        options={[]}
        placeholder="Pick one"
        onSearch={onSearch}
        onChange={vi.fn()}
      />
    );
    fireEvent.click(screen.getByText("Pick one"));
    const input = screen.getByRole("combobox", { name: "common.type-to-search" });
    fireEvent.change(input, { target: { value: "a" } });
    fireEvent.change(input, { target: { value: "alpha" } });
    expect(onSearch.mock.calls).toEqual([[""]]);
    act(() => {
      vi.advanceTimersByTime(DEBOUNCE_SEARCH_DELAY);
    });
    fireEvent.change(input, { target: { value: "beta" } });
    fireEvent.keyDown(input, { key: "Escape" });
    act(() => {
      vi.advanceTimersByTime(DEBOUNCE_SEARCH_DELAY);
    });
    expect(onSearch.mock.calls).toEqual([[""], ["alpha"]]);
    view.unmount();
  });

  test("renders and invokes the load-more action", () => {
    const container = document.createElement("div");
    document.body.appendChild(container);
    const root = createRoot(container);
    const onLoadMore = vi.fn();

    act(() => {
      root.render(
        <Combobox
          value=""
          onChange={() => {}}
          options={[{ value: "alpha", label: "Alpha" }]}
          hasMore
          onLoadMore={onLoadMore}
        />
      );
    });

    act(() => {
      container.firstElementChild?.firstElementChild
        ?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    expect(document.body.textContent).toContain("Load more");

    const loadMoreButton = Array.from(document.body.querySelectorAll("button")).find(
      (button) => button.textContent === "Load more"
    );
    act(() => loadMoreButton?.click());
    expect(onLoadMore).toHaveBeenCalledOnce();

    act(() => {
      root.unmount();
    });
  });

  test("passes the search query to custom option renderers", () => {
    vi.useFakeTimers();
    const container = document.createElement("div");
    document.body.appendChild(container);
    const root = createRoot(container);

    act(() => {
      root.render(
        <Combobox
          value=""
          onChange={() => {}}
          options={[
            {
              value: "bytebase",
              label: "bytebase",
              render: (keyword) => (
                <span data-testid="custom-option">{keyword}</span>
              ),
            },
          ]}
        />
      );
    });

    act(() => {
      container.firstElementChild?.firstElementChild
        ?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    const input = document.body.querySelector('input[role="combobox"]');
    act(() => {
      if (!input) return;
      const valueSetter = Object.getOwnPropertyDescriptor(
        HTMLInputElement.prototype,
        "value"
      )?.set;
      valueSetter?.call(input, "byte");
      input.dispatchEvent(new Event("input", { bubbles: true }));
      vi.advanceTimersByTime(300);
    });

    expect(
      document.body.querySelector('[data-testid="custom-option"]')?.textContent
    ).toBe("byte");

    act(() => root.unmount());
  });
});
