import { act, createElement, type ReactElement } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, test, vi } from "vitest";
import { RadioGroup, RadioGroupItem } from "./radio-group";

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
    unmount: () =>
      act(() => {
        root.unmount();
        container.remove();
      }),
  };
};

const getRadio = (container: HTMLElement) => {
  const radio = container.querySelector('[role="radio"]');
  if (!radio) throw new Error("radio not found");
  return radio as HTMLElement;
};

describe("RadioGroupItem", () => {
  afterEach(() => {
    document.body.innerHTML = "";
  });

  test("the whole card selects once and exposes its caption and reason separately", () => {
    const change = vi.fn();
    const { container, unmount } = renderIntoContainer(
      <RadioGroup aria-label="Access policy" defaultValue="off" onValueChange={change}>
        <RadioGroupItem card value="off">Disabled</RadioGroupItem>
        <RadioGroupItem card value="read" description="Explore and query">Read-only</RadioGroupItem>
        <RadioGroupItem card value="write" disabled description="Administrator required">Read-write</RadioGroupItem>
      </RadioGroup>
    );
    const [, read, write] = container.querySelectorAll<HTMLElement>('[role="radio"]');
    expect(read).toHaveAccessibleName("Read-only");
    expect(read).toHaveAccessibleDescription("Explore and query");
    expect(write).toHaveAccessibleDescription("Administrator required");
    const card = read!.closest("label")!;
    expect(card).toHaveClass("rounded-sm", "p-3", "border");
    expect(card).toHaveClass(
      "has-[>[data-checked]]:border-choice",
      "has-[>[data-checked]]:bg-choice-bg",
      "has-[>[role=radio]:focus-visible]:outline-indicator"
    );
    expect(read).not.toHaveClass("sr-only");
    act(() => card.click());
    expect(read).toHaveAttribute("aria-checked", "true");
    act(() => card.click());
    act(() => write!.closest("label")!.click());
    expect(change).toHaveBeenCalledTimes(1);
    expect(read).toHaveAttribute("aria-checked", "true");
    unmount();
  });

  test("a disabled selection leaves the first enabled peer reachable by Tab", () => {
    const { container, unmount } = renderIntoContainer(
      <RadioGroup aria-label="Mode" defaultValue="locked">
        <RadioGroupItem value="locked" disabled>Locked</RadioGroupItem>
        <RadioGroupItem value="read">Read</RadioGroupItem>
        <RadioGroupItem value="write">Write</RadioGroupItem>
      </RadioGroup>
    );
    const radios = container.querySelectorAll<HTMLElement>('[role="radio"]');
    expect([...radios].map((radio) => radio.tabIndex)).toEqual([-1, 0, -1]);
    unmount();
  });

  test("prevents the radio control from shrinking in long option labels", () => {
    const { container, unmount } = renderIntoContainer(
      createElement(
        RadioGroup,
        { value: "workspace", onValueChange: () => undefined },
        createElement(
          RadioGroupItem,
          { value: "workspace" },
          createElement(
            "span",
            null,
            "Use issue to request, review, rollout, and version database changes"
          )
        )
      )
    );

    expect(getRadio(container).className).toContain("size-4");
    expect(getRadio(container).className).toContain("shrink-0");

    unmount();
  });

  test("separates the empty boundary, checked indicator and focus ring", () => {
    const { container, unmount } = renderIntoContainer(
      createElement(
        RadioGroup,
        { value: "workspace", onValueChange: () => undefined },
        createElement(RadioGroupItem, { value: "workspace" }, "Workspace")
      )
    );

    expect(getRadio(container)).toHaveClass(
      "border-control-outline", "data-[checked]:border-choice", "focus-visible:ring-indicator"
    );

    unmount();
  });

  test("allows the radio control to be offset for rich labels", () => {
    const { container, unmount } = renderIntoContainer(
      createElement(
        RadioGroup,
        { value: "workspace", onValueChange: () => undefined },
        createElement(
          RadioGroupItem,
          { value: "workspace", radioClassName: "mt-1" },
          createElement("div", null, "Workspace")
        )
      )
    );

    expect(getRadio(container).className).toContain("mt-1");

    unmount();
  });

  // The cursor follows the radio's resolved disabled state rather than this
  // component's own prop, because Base UI resolves that state from the group
  // too. Asserted on the attribute the CSS selects: `[data-disabled]` on the
  // radio, as a direct child of the label.
  test.each([
    ["the option's own prop", { group: false }],
    ["the group's disabled state", { group: true }],
  ])("a not-allowed cursor follows %s", (_label, { group }) => {
    const { container, unmount } = renderIntoContainer(
      createElement(
        RadioGroup,
        {
          value: "workspace",
          onValueChange: () => undefined,
          ...(group ? { disabled: true } : {}),
        },
        createElement(
          RadioGroupItem,
          { value: "workspace", ...(group ? {} : { disabled: true }) },
          "Workspace"
        )
      )
    );

    expect(container.querySelector("label > [data-disabled]")).not.toBeNull();

    unmount();
  });

  // The selector is scoped to the direct child because an item may wrap a
  // disabled control of its own — InstanceFormBody's "Custom" option holds a
  // number input that is disabled until that option is picked.
  test("a disabled control inside an option does not disable the option", () => {
    const { container, unmount } = renderIntoContainer(
      createElement(
        RadioGroup,
        { value: "default", onValueChange: () => undefined },
        createElement(
          RadioGroupItem,
          { value: "custom" },
          createElement("input", { type: "number", disabled: true })
        )
      )
    );

    expect(container.querySelector("input:disabled")).not.toBeNull();
    expect(container.querySelector("label > [data-disabled]")).toBeNull();

    unmount();
  });
});
