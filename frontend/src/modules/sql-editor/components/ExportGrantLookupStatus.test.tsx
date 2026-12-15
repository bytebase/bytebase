import { fireEvent, render, screen } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import {
  ExportGrantLookupGroup,
  ExportGrantLookupStatus,
  ExportGrantResultActiveContext,
} from "./ExportGrantLookupStatus";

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

test("one batch alert retries both failures and only the remaining failed check after partial recovery", () => {
  const batch = vi.fn();
  const result = vi.fn();
  const statuses = (batchFailed: boolean, resultFailed: boolean) => (
    <ExportGrantLookupGroup>
      <ExportGrantLookupStatus
        batch
        loading={false}
        failed={batchFailed}
        onRetry={batch}
      />
      <ExportGrantLookupStatus
        loading={false}
        failed={resultFailed}
        onRetry={result}
      />
    </ExportGrantLookupGroup>
  );
  const { rerender } = render(statuses(true, true));
  expect(screen.getByRole("alert")).toHaveTextContent("sql-editor.batch-export.lookup-failed");
  fireEvent.click(screen.getByRole("button"));
  expect(batch).toHaveBeenCalledOnce();
  expect(result).toHaveBeenCalledOnce();

  rerender(statuses(false, true));
  expect(screen.getByRole("alert")).toHaveTextContent("sql-editor.export-grant-lookup-failed");
  fireEvent.click(screen.getByRole("button"));
  expect(batch).toHaveBeenCalledOnce();
  expect(result).toHaveBeenCalledTimes(2);

  rerender(statuses(true, false));
  expect(screen.getByRole("alert")).toHaveTextContent("sql-editor.batch-export.lookup-failed");
  fireEvent.click(screen.getByRole("button"));
  expect(batch).toHaveBeenCalledTimes(2);
  expect(result).toHaveBeenCalledTimes(2);
});

test.each(["before", "after"])(
  "batch Retry keeps the selected result when the outgoing tab fails %s the new tab",
  (timing) => {
    const batch = vi.fn();
    const outgoing = vi.fn();
    const selected = vi.fn();
    const statuses = (phase: "initial" | "switch" | "late" | "settled") => (
      <ExportGrantLookupGroup>
        <ExportGrantLookupStatus batch loading={false} failed onRetry={batch} />
        {phase !== "settled" && (
          <ExportGrantResultActiveContext.Provider value={phase === "initial"}>
            <ExportGrantLookupStatus
              loading={timing === "after" && phase !== "late"}
              failed={timing === "before" || phase === "late"}
              onRetry={outgoing}
            />
          </ExportGrantResultActiveContext.Provider>
        )}
        {phase !== "initial" && (
          <ExportGrantLookupStatus loading={false} failed onRetry={selected} />
        )}
      </ExportGrantLookupGroup>
    );
    const { rerender } = render(statuses("initial"));
    rerender(statuses("switch"));
    rerender(statuses("late"));
    rerender(statuses("settled"));
    fireEvent.click(screen.getByRole("button"));
    expect(batch).toHaveBeenCalledOnce();
    expect(selected).toHaveBeenCalledOnce();
    expect(outgoing).not.toHaveBeenCalled();
  }
);
