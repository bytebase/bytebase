import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test } from "vitest";
import { Input } from "./input";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

describe("Input", () => {
  let container: HTMLDivElement;
  let root: ReturnType<typeof createRoot>;

  beforeEach(() => {
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
  });

  test("exposes invalid state to the shared field focus style", () => {
    act(() => {
      root.render(<Input aria-invalid="true" />);
    });

    const input = container.querySelector("input");
    expect(input).not.toBeNull();
    expect(input?.className).toContain("aria-invalid:border-error");
    expect(input?.getAttribute("aria-invalid")).toBe("true");
    expect(input?.classList.contains("field-focus")).toBe(true);
    expect(input).toHaveClass("border-control-outline");
    expect(input).not.toHaveClass("read-only:focus:ring-0");
  });
});
