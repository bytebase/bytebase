import { describe, expect, test } from "vitest";
import { TableBody, TableCell, TableEmptyView, TableHead, TableHeader, TableRow } from "./table";

describe("table primitives", () => {
  test("uses caption labels above body-sized values", () => {
    const header = TableHead({ children: "Name", sortable: true });
    const cell = TableCell({ children: "Sample Project" });
    expect(header.props.className.split(" ")).toEqual(
      expect.arrayContaining(["text-xs", "font-medium"])
    );
    expect(cell.props.className.split(" ")).toContain("text-sm");
  });

  test("tints the header and separates plain body rows with dividers", () => {
    expect(TableHeader({}).props.className).toContain("bg-control-bg");
    expect(TableBody({}).props.className).not.toContain("nth-child");
    expect(TableRow({}).props.className).toContain("border-b");
  });

  test("selected rows keep their leading edge while hovered", () => {
    expect(TableRow({}).props.className.split(" ")).toEqual(
      expect.arrayContaining([
        "data-[state=selected]:!bg-choice-bg",
        "data-[state=selected]:hover:!bg-choice-hover",
        "data-[state=selected]:[&>td:first-child]:inset-shadow-choice",
      ])
    );
  });

  test("optional stripes leave hovered rows to the row interaction styles", () => {
    const element = TableBody({ striped: true });
    expect(element.props.className).toContain("nth-child(even):not(:hover)");
    expect(TableBody({ striped: false }).props.className).not.toContain("nth-child");
  });

  test("TableRow can opt out of striping", () => {
    const element = TableRow({ children: null, striped: false });

    expect(element.props["data-striped"]).toBe("false");
    expect(element.props.className).not.toContain("!bg-transparent");
    expect(TableBody({ striped: true }).props.className).toContain(":not([data-striped=false])");
  });

  test("TableEmptyView renders a full-span centered placeholder", () => {
    const element = TableEmptyView({
      colSpan: 4,
      children: "No data",
      contentClassName: "sticky left-0",
      contentStyle: { width: 640 },
      contentTestId: "table-empty",
    });

    expect(element.type).toBe(TableRow);
    const cell = element.props.children;
    expect(cell.props.colSpan).toBe(4);
    expect(cell.props.className).toContain("text-center");
    expect(cell.props.className).toContain("text-control-placeholder");

    const content = cell.props.children;
    expect(content.props["data-testid"]).toBe("table-empty");
    expect(content.props.className).toContain("flex");
    expect(content.props.className).toContain("items-center");
    expect(content.props.className).toContain("justify-center");
    expect(content.props.className).toContain("sticky left-0");
    expect(content.props.style).toEqual({ width: 640 });
    expect(content.props.children).toBe("No data");
  });
});
