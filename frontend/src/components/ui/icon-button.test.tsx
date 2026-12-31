import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { X } from "lucide-react";
import { createRef } from "react";
import { afterEach, describe, expect, test, vi } from "vitest";
import { IconButton } from "./icon-button";

afterEach(cleanup);

describe("IconButton", () => {
  test.each([
    ["xs", "h-6", 14],
    ["sm", "h-7", 16],
    ["md", "h-8", 16],
    ["lg", "h-10", 20],
  ] as const)("uses the %s control and glyph contract", (size, height, iconSize) => {
    render(<IconButton icon={X} size={size} aria-label="Close" />);
    const button = screen.getByRole("button", { name: "Close" });
    expect(button).toHaveClass(height, "text-control", "hover:bg-control-bg");
    expect(button).toHaveClass(
      "focus-visible:ring-indicator",
      "focus-visible:ring-offset-background"
    );
    const icon = button.querySelector("svg")!;
    expect(icon).toHaveAttribute("width", String(iconSize));
    expect(icon).toHaveAttribute("height", String(iconSize));
    expect(icon).toHaveAttribute("aria-hidden", "true");
  });

  test("sizes a composite glyph without exposing its text as a second label", () => {
    render(<IconButton icon={<span>123</span>} aria-label="Sequences" />);
    const button = screen.getByRole("button", { name: "Sequences" });
    const glyph = button.querySelector('[aria-hidden="true"]');
    expect(glyph).toHaveTextContent("123");
    expect(glyph).toHaveStyle({ width: "16px", height: "16px" });
    expect(button).toHaveClass("h-7");
  });

  test("forwards the ref and click handler without dispatching when disabled", () => {
    const ref = createRef<HTMLButtonElement>();
    const onClick = vi.fn();
    const view = render(<IconButton icon={X} aria-label="Close" ref={ref} onClick={onClick} />);
    expect(ref.current).toBe(screen.getByRole("button", { name: "Close" }));
    fireEvent.click(ref.current!);
    expect(onClick).toHaveBeenCalledOnce();
    view.rerender(<IconButton icon={X} aria-label="Close" ref={ref} onClick={onClick} disabled />);
    fireEvent.click(ref.current!);
    expect(onClick).toHaveBeenCalledOnce();
  });
});
