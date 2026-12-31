import { create } from "@bufbuild/protobuf";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { Engine } from "@/types/proto-es/v1/common_pb";
import { QueryRowSchema, RowValueSchema } from "@/types/proto-es/v1/sql_service_pb";
import { CopyAllButton } from "./CopyAllButton";
import { SQLResultViewProvider } from "./context";
import type { ResultTableColumn, ResultTableRow } from "./types";

const mocks = vi.hoisted(() => ({
  writeTextToClipboard: vi.fn().mockResolvedValue(true),
  notify: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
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

function renderCopy(
  engine = Engine.POSTGRES,
  disallowCopyingData = false,
  size?: "sm" | "md"
) {
  return render(
    <SQLResultViewProvider
      engine={engine}
      schema="public"
      rows={rows}
      columns={columns}
      disallowCopyingData={disallowCopyingData}
    >
      <CopyAllButton size={size} />
    </SQLResultViewProvider>
  );
}

beforeEach(() => vi.clearAllMocks());

describe("CopyAllButton", () => {
  test("copies all rows as TSV from a compact outlined command", async () => {
    renderCopy();
    const button = screen.getByRole("button", { name: "common.copy-all" });
    expect(button).toHaveClass("h-7", "px-2", "text-xs", "leading-4", "gap-1.5");
    expect(button.querySelector("svg")).toHaveAttribute("width", "14");
    const formatButton = screen.getByRole("button", {
      name: "common.copy-format",
    });
    expect(formatButton).toHaveClass("h-7", "rounded-l-none");
    expect(formatButton.querySelector("svg")).toHaveAttribute("width", "16");
    fireEvent.click(button);
    await waitFor(() => {
      expect(mocks.writeTextToClipboard).toHaveBeenCalledExactlyOnceWith(
        "index\tname\n0\tfirst\n1\tsecond"
      );
    });
  });

  test("shows progress, prevents duplicate copies and restores both actions after failure", async () => {
    let finish!: (ok: boolean) => void;
    mocks.writeTextToClipboard.mockReturnValueOnce(new Promise<boolean>((resolve) => {
      finish = resolve;
    }));
    renderCopy();
    const copy = screen.getByRole("button", { name: "common.copy-all" });
    const format = screen.getByRole("button", { name: "common.copy-format" });
    fireEvent.click(copy);
    fireEvent.click(copy);
    expect(mocks.writeTextToClipboard).toHaveBeenCalledOnce();
    expect(copy).toHaveAttribute("aria-busy", "true");
    expect(copy.querySelector(".animate-spin")).toHaveAttribute("width", "14");
    expect(format).toBeDisabled();
    finish(false);
    await waitFor(() => expect(format).toBeEnabled());
    expect(copy).not.toHaveAttribute("aria-busy");
    fireEvent.click(copy);
    expect(mocks.writeTextToClipboard).toHaveBeenCalledTimes(2);
  });

  test("uses the complete regular density when the toolbar selects md", () => {
    renderCopy(Engine.POSTGRES, false, "md");
    const button = screen.getByRole("button", { name: "common.copy-all" });
    expect(button).toHaveClass("h-8", "px-3", "text-compact", "leading-5", "gap-1.5");
    expect(button.querySelector("svg")).toHaveAttribute("width", "16");
    const formatButton = screen.getByRole("button", {
      name: "common.copy-format",
    });
    expect(formatButton).toHaveClass("h-8", "rounded-l-none");
    expect(formatButton.querySelector("svg")).toHaveAttribute("width", "16");
  });

  test.each(["sm", "md"] as const)(
    "opens %s formats without copying and copies CSV only after selection",
    async (size) => {
      renderCopy(Engine.POSTGRES, false, size);
      fireEvent.click(screen.getByRole("button", { name: "common.copy-format" }));
      const csv = await screen.findByRole("menuitem", {
        name: "sql-editor.copy-all-rows-as-csv",
      });
      expect(mocks.writeTextToClipboard).not.toHaveBeenCalled();
      expect(csv.querySelector("svg")).toHaveAttribute("width", "16");
      fireEvent.click(csv);
      await waitFor(() => {
        expect(mocks.writeTextToClipboard).toHaveBeenCalledExactlyOnceWith(
          "name\nfirst\nsecond"
        );
      });
    }
  );

  test("keeps the SQL formatter separate from TSV and CSV", async () => {
    renderCopy();
    fireEvent.click(screen.getByRole("button", { name: "common.copy-format" }));
    fireEvent.click(
      await screen.findByRole("menuitem", {
        name: "sql-editor.copy-all-rows-as-sql",
      })
    );
    await waitFor(() => {
      expect(mocks.writeTextToClipboard).toHaveBeenCalledExactlyOnceWith(
        'INSERT INTO "public"."<table_name>" ("name") VALUES\n' +
          "  ('first'),\n  ('second');"
      );
    });
  });

  test("does not offer SQL formatting for a document engine", async () => {
    renderCopy(Engine.MONGODB);
    fireEvent.click(screen.getByRole("button", { name: "common.copy-format" }));
    expect(
      await screen.findByRole("menuitem", {
        name: "sql-editor.copy-all-rows-as-csv",
      })
    ).toBeVisible();
    expect(
      screen.queryByRole("menuitem", {
        name: "sql-editor.copy-all-rows-as-sql",
      })
    ).not.toBeInTheDocument();
  });

  test.each(["sm", "md"] as const)(
    "retains the provider's copy restriction at %s density",
    (size) => {
      renderCopy(Engine.POSTGRES, true, size);
      fireEvent.click(screen.getByRole("button", { name: "common.copy-all" }));
      expect(mocks.writeTextToClipboard).not.toHaveBeenCalled();
      expect(mocks.notify).not.toHaveBeenCalled();
    }
  );
});
