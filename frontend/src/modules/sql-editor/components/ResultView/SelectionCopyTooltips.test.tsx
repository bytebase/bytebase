import { create } from "@bufbuild/protobuf";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { Engine } from "@/types/proto-es/v1/common_pb";
import { QueryRowSchema, RowValueSchema } from "@/types/proto-es/v1/sql_service_pb";
import { SQLResultViewProvider, useSelectionContext } from "./context";
import { SelectionCopyTooltips } from "./SelectionCopyTooltips";
import type { ResultTableColumn, ResultTableRow } from "./types";

const mocks = vi.hoisted(() => ({
  writeTextToClipboard: vi.fn().mockResolvedValue(true),
  notify: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string) =>
      key === "sql-editor.copy-selected-results"
        ? "<action></action> or <button></button>"
        : key,
  }),
}));
vi.mock("@/lib/clipboard", () => ({
  writeTextToClipboard: mocks.writeTextToClipboard,
}));
vi.mock("@/stores/app", () => ({
  useAppStore: { getState: () => ({ notify: mocks.notify }) },
}));
vi.mock("@/types", () => ({
  getDateForPbTimestampProtoEs: (ts: { seconds: bigint; nanos: number }) =>
    new Date(Number(ts.seconds) * 1000 + Math.floor((ts.nanos ?? 0) / 1e6)),
}));

const columns: ResultTableColumn[] = [
  { id: "name", name: "name", columnType: "TEXT" },
];
const rows: ResultTableRow[] = ["first", "second"].map((value, key) => ({
  key,
  item: create(QueryRowSchema, {
    values: [create(RowValueSchema, { kind: { case: "stringValue", value } })],
  }),
}));

function SelectionControls() {
  const { toggleSelectRow, toggleSelectCell, state } = useSelectionContext();
  return (
    <div className="result-scroll-buttons">
      <button type="button" onClick={() => toggleSelectRow(1)}>Select row</button>
      <button type="button" onClick={() => toggleSelectCell(1, 0)}>Select cell</button>
      <output data-testid="selection">{JSON.stringify(state)}</output>
    </div>
  );
}

function renderSelection(engine = Engine.POSTGRES, disallowCopyingData = false) {
  return render(
    <SQLResultViewProvider
      engine={engine}
      schema="public"
      rows={rows}
      columns={columns}
      disallowCopyingData={disallowCopyingData}
    >
      <SelectionControls />
      <SelectionCopyTooltips />
    </SQLResultViewProvider>
  );
}

beforeEach(() => vi.clearAllMocks());

describe("SelectionCopyTooltips", () => {
  test("keeps inline selection controls as compact as the keyboard hint", () => {
    renderSelection();
    fireEvent.click(screen.getByRole("button", { name: "Select row" }));

    const keyboardHint = screen.getByRole("button", { name: /C$/ });
    const copy = screen.getByRole("button", { name: "common.copy" });
    const format = screen.getByRole("button", { name: "common.copy-format" });
    const cancel = screen.getByRole("button", {
      name: "sql-editor.cancel-selection",
    });

    expect(keyboardHint).toBeDisabled();
    expect(cancel.parentElement).toHaveClass("flex", "items-center");
    for (const control of [keyboardHint, copy, format, cancel]) {
      expect(control).toHaveClass("h-6", "text-xs", "leading-4");
      expect(control).not.toHaveClass("h-7");
    }
    expect(copy).toHaveClass("px-1.5", "gap-1.5");
    expect(format).toHaveClass("w-6", "px-0");
    expect(copy.querySelector("svg")).toHaveAttribute("width", "14");
    expect(format.querySelector("svg")).toHaveAttribute("width", "14");
  });

  test("preserves primary emphasis for Copy and secondary emphasis for Cancel", () => {
    renderSelection();
    fireEvent.click(screen.getByRole("button", { name: "Select row" }));

    for (const name of ["common.copy", "common.copy-format"]) {
      const button = screen.getByRole("button", { name });
      expect(button).toHaveClass("bg-primary", "text-primary-text", "hover:bg-primary-hover");
      expect(button).not.toHaveClass("border-control-border");
    }
    expect(screen.getByRole("button", { name: "common.copy-format" })).toHaveClass(
      "border-l", "border-primary-text/30"
    );
    expect(screen.getByRole("button", { name: "sql-editor.cancel-selection" })).toHaveClass(
      "text-control", "hover:bg-control-bg"
    );
  });

  test("copies a selected cell without clearing selection", async () => {
    renderSelection();
    expect(screen.queryByRole("button", { name: "common.copy" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Select cell" }));
    const button = screen.getByRole("button", { name: "common.copy" });
    expect(button).toHaveClass("h-6", "text-xs", "leading-4", "gap-1.5");
    expect(button.querySelector("svg")).toHaveAttribute("width", "14");
    fireEvent.click(button);
    await waitFor(() => {
      expect(mocks.writeTextToClipboard).toHaveBeenCalledExactlyOnceWith("second");
    });
    expect(screen.getByTestId("selection")).toHaveTextContent(
      '{"rows":[1],"columns":[0]}'
    );
  });

  test("opens formats without copying and copies only selected rows as CSV", async () => {
    renderSelection();
    fireEvent.click(screen.getByRole("button", { name: "Select row" }));
    fireEvent.click(screen.getByRole("button", { name: "common.copy-format" }));
    const csv = await screen.findByRole("menuitem", {
      name: "sql-editor.copy-selected-rows-as-csv",
    });
    expect(mocks.writeTextToClipboard).not.toHaveBeenCalled();
    expect(csv.querySelector("svg")).toHaveAttribute("width", "16");
    fireEvent.click(csv);
    await waitFor(() => {
      expect(mocks.writeTextToClipboard).toHaveBeenCalledExactlyOnceWith(
        "name\nsecond"
      );
    });
  });

  test("retains the document-engine SQL option gate", async () => {
    renderSelection(Engine.MONGODB);
    fireEvent.click(screen.getByRole("button", { name: "Select row" }));
    fireEvent.click(screen.getByRole("button", { name: "common.copy-format" }));
    expect(
      await screen.findByRole("menuitem", {
        name: "sql-editor.copy-selected-rows-as-csv",
      })
    ).toBeVisible();
    expect(
      screen.queryByRole("menuitem", {
        name: "sql-editor.copy-selected-rows-as-sql",
      })
    ).not.toBeInTheDocument();
  });

  test("copies only the selected rows as SQL", async () => {
    renderSelection();
    fireEvent.click(screen.getByRole("button", { name: "Select row" }));
    fireEvent.click(screen.getByRole("button", { name: "common.copy-format" }));
    fireEvent.click(
      await screen.findByRole("menuitem", {
        name: "sql-editor.copy-selected-rows-as-sql",
      })
    );
    await waitFor(() => {
      expect(mocks.writeTextToClipboard).toHaveBeenCalledExactlyOnceWith(
        'INSERT INTO "public"."<table_name>" ("name") VALUES\n' +
          "  ('second');"
      );
    });
  });

  test("cancels selection without copying", () => {
    renderSelection();
    fireEvent.click(screen.getByRole("button", { name: "Select row" }));
    fireEvent.click(screen.getByRole("button", { name: "sql-editor.cancel-selection" }));
    expect(screen.queryByRole("button", { name: "common.copy" })).toBeNull();
    expect(mocks.writeTextToClipboard).not.toHaveBeenCalled();
  });

  test("does not create selection when copying is restricted", () => {
    renderSelection(Engine.POSTGRES, true);
    fireEvent.click(screen.getByRole("button", { name: "Select row" }));
    expect(screen.queryByRole("button", { name: "common.copy" })).toBeNull();
    expect(mocks.writeTextToClipboard).not.toHaveBeenCalled();
  });
});
