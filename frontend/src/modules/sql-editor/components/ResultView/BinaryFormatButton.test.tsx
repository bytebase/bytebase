import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, test, vi } from "vitest";
import { BinaryFormatButton } from "./BinaryFormatButton";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

afterEach(cleanup);

describe("BinaryFormatButton", () => {
  test("retains the compact circular control inside table cells", () => {
    render(<BinaryFormatButton format={undefined} onFormatChange={vi.fn()} />);

    const button = screen.getByRole("button");
    expect(button).toHaveClass("h-6", "w-6", "rounded-full", "ml-1");
    expect(button.querySelector("svg")).toHaveClass("size-3");
  });

  test.each([undefined, "HEX"] as const)(
    "matches the detail toolbar's square control contract with format %s",
    (format) => {
      render(
        <BinaryFormatButton
          context="toolbar"
          format={format}
          onFormatChange={vi.fn()}
        />
      );

      const button = screen.getByRole("button");
      expect(button).toHaveClass("h-7", "rounded-xs");
      expect(button).not.toHaveClass("ml-1", "w-6", "rounded-full");
      expect(button.querySelector("svg")).toHaveAttribute("width", "16");
      expect(button.querySelector("svg")).toHaveAttribute("height", "16");
      expect(button).toHaveAttribute("aria-label", "sql-editor.column-display-format");
      expect(button).toHaveClass(format ? "bg-choice-bg" : "border-control-border");
    }
  );

  test.each(["inline", "toolbar"] as const)(
    "preserves format selection and row-click isolation in the %s context",
    async (context) => {
      const onFormatChange = vi.fn();
      const onRowClick = vi.fn();
      render(
        <div onClick={onRowClick}>
          <BinaryFormatButton
            context={context}
            format={undefined}
            onFormatChange={onFormatChange}
          />
        </div>
      );

      fireEvent.click(screen.getByRole("button"));
      expect(onRowClick).not.toHaveBeenCalled();
      fireEvent.click(await screen.findByRole("radio", { name: "sql-editor.hex-format" }));
      expect(onFormatChange).toHaveBeenCalledExactlyOnceWith("HEX");
    }
  );
});
