import { act, createElement, type ReactElement } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, test, vi } from "vitest";
import { Checkbox, CheckboxLabel } from "./checkbox";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  act(() => {
    root.render(element);
  });
  return {
    container,
    rerender: (next: ReactElement) => {
      act(() => {
        root.render(next);
      });
    },
    unmount: () =>
      act(() => {
        root.unmount();
        container.remove();
      }),
  };
};

const getCheckbox = (container: HTMLElement) => {
  const cb = container.querySelector('[role="checkbox"]');
  if (!cb) throw new Error("checkbox not found");
  return cb as HTMLElement;
};

describe("Checkbox", () => {
  afterEach(() => {
    document.body.innerHTML = "";
  });

  test("an acknowledgment starts unchecked and its label toggles it only once", () => {
    const onCheckedChange = vi.fn();
    const { container, unmount } = renderIntoContainer(
      <CheckboxLabel checked={false} onCheckedChange={onCheckedChange}>
        Proceed despite the listed warnings
      </CheckboxLabel>
    );
    expect(getCheckbox(container)).toHaveAccessibleName("Proceed despite the listed warnings");
    expect(getCheckbox(container)).toHaveAttribute("aria-checked", "false");
    act(() => container.querySelector("label")!.click());
    expect(onCheckedChange).toHaveBeenCalledExactlyOnceWith(true);
    unmount();
  });

  test.each([true, "indeterminate"] as const)("keeps %s selection separate from focus and disabled fills", (checked) => {
    const { container, unmount } = renderIntoContainer(
      <Checkbox checked={checked} aria-label="Select projects" />
    );
    const control = getCheckbox(container);
    const state = checked === true ? "checked" : "indeterminate";
    expect(control).toHaveAttribute(`data-${state}`);
    expect(control).toHaveClass(
      `data-[${state}]:bg-choice`,
      `data-[${state}]:border-choice`,
      `data-disabled:data-[${state}]:bg-control-light`,
      "focus-visible:ring-indicator"
    );
    expect(control.querySelector("span")).toHaveClass("text-choice-text");
    unmount();
  });

  test("renders unchecked by default", () => {
    const { container, unmount } = renderIntoContainer(
      createElement(Checkbox, { checked: false, "aria-label": "cb" })
    );
    expect(getCheckbox(container).getAttribute("aria-checked")).toBe("false");
    unmount();
  });

  test("renders checked", () => {
    const { container, unmount } = renderIntoContainer(
      createElement(Checkbox, { checked: true, "aria-label": "cb" })
    );
    expect(getCheckbox(container).getAttribute("aria-checked")).toBe("true");
    unmount();
  });

  test("renders indeterminate", () => {
    const { container, unmount } = renderIntoContainer(
      createElement(Checkbox, { checked: "indeterminate", "aria-label": "cb" })
    );
    expect(getCheckbox(container).getAttribute("aria-checked")).toBe("mixed");
    unmount();
  });

  test("click on unchecked emits true", () => {
    const onCheckedChange = vi.fn();
    const { container, unmount } = renderIntoContainer(
      createElement(Checkbox, {
        checked: false,
        onCheckedChange,
        "aria-label": "cb",
      })
    );
    act(() => {
      getCheckbox(container).dispatchEvent(
        new MouseEvent("click", { bubbles: true })
      );
    });
    expect(onCheckedChange).toHaveBeenCalledWith(true);
    unmount();
  });

  test("clicking an associated label emits true", () => {
    const onCheckedChange = vi.fn();
    const { container, unmount } = renderIntoContainer(
      createElement(
        "div",
        undefined,
        createElement(Checkbox, {
          checked: false,
          id: "show-inactive",
          onCheckedChange,
        }),
        createElement(
          "label",
          { htmlFor: "show-inactive" },
          "Show inactive accounts"
        )
      )
    );

    act(() => {
      container.querySelector("label")?.click();
    });

    expect(onCheckedChange).toHaveBeenCalledWith(true);
    unmount();
  });

  test("click on checked emits false", () => {
    const onCheckedChange = vi.fn();
    const { container, unmount } = renderIntoContainer(
      createElement(Checkbox, {
        checked: true,
        onCheckedChange,
        "aria-label": "cb",
      })
    );
    act(() => {
      getCheckbox(container).dispatchEvent(
        new MouseEvent("click", { bubbles: true })
      );
    });
    expect(onCheckedChange).toHaveBeenCalledWith(false);
    unmount();
  });

  test("click on indeterminate emits true", () => {
    const onCheckedChange = vi.fn();
    const { container, unmount } = renderIntoContainer(
      createElement(Checkbox, {
        checked: "indeterminate",
        onCheckedChange,
        "aria-label": "cb",
      })
    );
    act(() => {
      getCheckbox(container).dispatchEvent(
        new MouseEvent("click", { bubbles: true })
      );
    });
    expect(onCheckedChange).toHaveBeenCalledWith(true);
    unmount();
  });

  test("disabled blocks onCheckedChange", () => {
    const onCheckedChange = vi.fn();
    const { container, unmount } = renderIntoContainer(
      createElement(Checkbox, {
        checked: false,
        disabled: true,
        onCheckedChange,
        "aria-label": "cb",
      })
    );
    act(() => {
      getCheckbox(container).dispatchEvent(
        new MouseEvent("click", { bubbles: true })
      );
    });
    expect(onCheckedChange).not.toHaveBeenCalled();
    unmount();
  });

  test("size md renders size-4 class", () => {
    const { container, unmount } = renderIntoContainer(
      createElement(Checkbox, { checked: false, "aria-label": "cb" })
    );
    expect(getCheckbox(container).className).toContain("size-4");
    unmount();
  });

  test("size sm renders size-3.5 class", () => {
    const { container, unmount } = renderIntoContainer(
      createElement(Checkbox, {
        checked: false,
        size: "sm",
        "aria-label": "cb",
      })
    );
    expect(getCheckbox(container).className).toContain("size-3.5");
    unmount();
  });

  test("enabled checkbox uses pointer cursor", () => {
    const { container, unmount } = renderIntoContainer(
      createElement(Checkbox, { checked: false, "aria-label": "cb" })
    );
    expect(getCheckbox(container).className).toContain("cursor-pointer");
    unmount();
  });

  test("onClick prop is forwarded", () => {
    const onClick = vi.fn();
    const { container, unmount } = renderIntoContainer(
      createElement(Checkbox, {
        checked: false,
        onClick,
        "aria-label": "cb",
      })
    );
    act(() => {
      getCheckbox(container).dispatchEvent(
        new MouseEvent("click", { bubbles: true })
      );
    });
    expect(onClick).toHaveBeenCalled();
    unmount();
  });
});
