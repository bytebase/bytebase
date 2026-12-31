import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test } from "vitest";
import { Textarea } from "./textarea";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

describe("Textarea", () => {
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

  test.each([
    ["reason", 2, "field-sizing-content"],
    ["description", 4, "resize-y"],
    ["code", 8, "font-mono"],
  ] as const)(
    "uses the writing task rather than density for %s",
    (usage, rows, style) => {
      for (const size of ["xs", "lg"] as const) {
        act(() => root.render(<Textarea size={size} usage={usage} />));
        const field = container.querySelector("textarea");
        expect(field?.rows).toBe(rows);
        expect(field).toHaveClass(style);
        expect(field).not.toHaveClass("min-h-25");
      }
    }
  );

  test("leaves explicit row counts and editor sizing intact", () => {
    act(() => root.render(<Textarea rows={1} className="resize-none" />));
    const field = container.querySelector("textarea");
    expect(field?.rows).toBe(1);
    expect(field).toHaveClass("resize-none");
    expect(field?.style.maxHeight).toBe("");
  });

  test("exposes invalid state to the shared field focus style", () => {
    act(() => {
      root.render(<Textarea aria-invalid="true" />);
    });

    const textarea = container.querySelector("textarea");
    expect(textarea).not.toBeNull();
    expect(textarea?.className).toContain("aria-invalid:border-error");
    expect(textarea?.getAttribute("aria-invalid")).toBe("true");
    expect(textarea?.classList.contains("field-focus")).toBe(true);
    expect(textarea).toHaveClass("border-control-outline");
  });
});
