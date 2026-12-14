import { fireEvent, render, screen } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { ExportGrantLookupStatus } from "./ExportGrantLookupStatus";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

test("pending lookup cannot be clicked; a failed lookup offers retry", () => {
  const retry = vi.fn();
  const { rerender } = render(<ExportGrantLookupStatus loading failed={false} onRetry={retry} />);
  expect(screen.getByRole("button").hasAttribute("disabled")).toBe(true);
  rerender(<ExportGrantLookupStatus loading={false} failed onRetry={retry} />);
  expect(screen.getByRole("alert").textContent).toContain("sql-editor.export-grant-lookup-failed");
  expect(screen.getByRole("alert")).toHaveClass("bg-error/10", "border-error/40", "text-sm");
  const command = screen.getByRole("button", {name: "sql-editor.export-grant-lookup-retry"});
  const footer = screen.getByRole("alert").querySelector('[data-slot="alert-footer"]');
  expect(footer).toContainElement(command);
  expect(command.closest('[data-slot="alert-actions"]')).toHaveClass("mt-3", "gap-2");
  expect(command).toHaveClass("border-control-border", "bg-transparent", "h-auto", "min-h-7", "gap-1.5", "whitespace-normal", "wrap-anywhere");
  fireEvent.click(command);
  expect(retry).toHaveBeenCalledOnce();
  rerender(<ExportGrantLookupStatus loading={false} failed={false} onRetry={retry} />);
  expect(screen.queryByRole("button")).toBeNull();
});
