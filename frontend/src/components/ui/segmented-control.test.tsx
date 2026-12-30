import { act, createElement, type ReactElement, useState } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, test, vi } from "vitest";
import { SegmentedControl } from "./segmented-control";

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

const providerOptions = [
  { value: "password", label: "Password" },
  { value: "vault", label: "HashiCorp Vault" },
  { value: "aws", label: "AWS Secrets Manager" },
  { value: "gcp", label: "Google Secret Manager" },
  { value: "azure", label: "Azure Key Vault", disabled: true },
];

describe("SegmentedControl", () => {
  afterEach(() => {
    document.body.innerHTML = "";
  });

  test("keeps the selected fill and a separate keyboard indicator when segments wrap", () => {
    const { container, unmount } = renderIntoContainer(
      createElement(SegmentedControl, {
        ariaLabel: "Password source",
        "aria-describedby": "password-source-description",
        value: "password",
        onValueChange: () => undefined,
        options: providerOptions,
      })
    );

    const group = container.querySelector('[role="radiogroup"]');
    expect(group?.className).toContain("flex-wrap");
    expect(group?.className).toContain("gap-1");
    expect(group).toHaveClass("rounded-sm", "bg-control-bg-hover");
    expect(group?.getAttribute("aria-describedby")).toBe(
      "password-source-description"
    );

    const segments = [...container.querySelectorAll("label")];
    expect(segments).toHaveLength(providerOptions.length);
    expect(segments.every((segment) => segment.className.includes("flex-auto"))).toBe(
      true
    );
    expect(segments.every((segment) => !segment.className.includes("border-l"))).toBe(
      true
    );
    expect(segments[0]).toHaveClass(
      "bg-background",
      "text-main",
      "inset-ring-control-border",
      "has-focus-visible:outline-indicator"
    );
    expect(segments[1]).toHaveClass("bg-transparent", "text-control-light", "hover:text-main");
    expect(segments[1].lastElementChild).toHaveClass("wrap-anywhere");
    expect(segments[4]?.className).toContain("cursor-not-allowed");
    expect(segments[4]?.className).toContain("opacity-50");

    unmount();
  });

  test("keeps radio semantics and ignores disabled segments", () => {
    const onValueChange = vi.fn();
    function ControlledSegmentedControl() {
      const [value, setValue] = useState("password");
      return (
        <SegmentedControl
          ariaLabel="Password source"
          value={value}
          onValueChange={(nextValue) => {
            onValueChange(nextValue);
            setValue(nextValue);
          }}
          options={providerOptions}
        />
      );
    }

    const { container, unmount } = renderIntoContainer(
      createElement(ControlledSegmentedControl)
    );
    const radios = [
      ...container.querySelectorAll<HTMLElement>('[role="radio"]'),
    ];

    expect(radios).toHaveLength(providerOptions.length);
    expect(radios[0]?.getAttribute("aria-checked")).toBe("true");
    act(() => {
      radios[2]?.click();
    });
    expect(onValueChange).toHaveBeenLastCalledWith("aws");
    expect(radios[2]?.getAttribute("aria-checked")).toBe("true");
    expect(radios[0].closest("label")).toHaveClass("bg-transparent");
    expect(radios[2].closest("label")).toHaveClass("bg-background", "text-main");

    act(() => {
      radios[4]?.click();
    });
    expect(onValueChange).toHaveBeenCalledTimes(1);
    expect(radios[4]?.getAttribute("aria-disabled")).toBe("true");

    unmount();
  });

  test("does not replace a selected disabled segment background on hover", () => {
    const { container, unmount } = renderIntoContainer(
      createElement(SegmentedControl, {
        ariaLabel: "Result layout",
        appearance: "soft",
        value: "azure",
        onValueChange: () => undefined,
        options: providerOptions,
      })
    );

    const selectedDisabledSegment = container.querySelectorAll("label")[4];
    expect(selectedDisabledSegment).toHaveClass(
      "bg-background",
      "after:bg-primary",
      "opacity-50"
    );
    expect(selectedDisabledSegment.className).not.toContain("hover:");

    unmount();
  });
});
