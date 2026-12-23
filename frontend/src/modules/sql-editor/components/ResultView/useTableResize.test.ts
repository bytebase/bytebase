import { act, fireEvent, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import type { TableResizeOptions } from "./useTableResize";
import { useTableResize } from "./useTableResize";

const options: TableResizeOptions = {
  columns: [
    { id: "first", name: "first", columnType: "TEXT" },
    { id: "second", name: "second", columnType: "TEXT" },
  ],
  rows: [],
  containerWidth: 800,
  minWidth: 64,
  maxWidth: 640,
  getRowCellContent: () => "x".repeat(200),
};

beforeEach(() => {
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({
    measureText: (text: string) => ({ width: text.length * 8 }),
  } as CanvasRenderingContext2D);
});

afterEach(() => {
  fireEvent.pointerUp(document);
  vi.restoreAllMocks();
});

function startResize(
  onResizeStart: ReturnType<typeof useTableResize>["onResizeStart"],
  columnIndex: number,
  clientX: number
) {
  act(() => {
    onResizeStart(
      columnIndex,
      new MouseEvent("pointerdown", {
        clientX,
      }) as unknown as React.PointerEvent
    );
  });
}

function moveResize(clientX: number) {
  fireEvent(document, new MouseEvent("pointermove", { clientX }));
}

describe("useTableResize", () => {
  test("reserves the divider without clipping a measured sample", () => {
    const sizedOptions = {
      ...options,
      getRowCellContent: () => "x".repeat(20),
    };
    const { result } = renderHook(() => useTableResize(sizedOptions));
    expect(result.current.widths).toEqual([40, 177, 176]);
  });

  test.each([
    { before: ["a,b", "c"], after: ["a", "b,c"], name: "first" },
    { before: ["0", "1"], after: ["0", "1"], name: "renamed" },
  ])(
    "resets manual widths for a new schema with IDs $before -> $after",
    ({ before, after, name }) => {
      const columns = (ids: string[], firstName = "first") =>
        options.columns.map((column, i) => ({
          ...column,
          id: ids[i],
          name: i === 0 ? firstName : column.name,
        }));
      const { result, rerender } = renderHook(
        (columns) => useTableResize({ ...options, columns }),
        { initialProps: columns(before) }
      );
      startResize(result.current.onResizeStart, 1, 640);
      moveResize(880);
      fireEvent.pointerUp(document);
      rerender(columns(before));
      expect(result.current.widths[1]).toBe(880);
      rerender(columns(after, name));
      expect(result.current.widths[1]).toBe(640);
    }
  );

  test("refreshes automatic widths after font swap without shrinking a dragged column", () => {
    const previous = Object.getOwnPropertyDescriptor(document, "fonts");
    const fonts = new EventTarget();
    Object.defineProperty(document, "fonts", {
      configurable: true,
      value: fonts,
    });
    try {
      const { result, unmount } = renderHook(() => useTableResize(options));
      startResize(result.current.onResizeStart, 1, 640);
      moveResize(880);
      fireEvent.pointerUp(document);
      vi.mocked(HTMLCanvasElement.prototype.getContext).mockReturnValue({
        measureText: (text: string) => ({ width: text.length * 3 }),
      } as CanvasRenderingContext2D);
      act(() => {
        fonts.dispatchEvent(new Event("loadingdone"));
      });
      expect(result.current.widths).toEqual([35, 880, 616]);
      act(result.current.reset);
      expect(result.current.widths).toEqual([35, 617, 616]);
      unmount();
    } finally {
      if (previous) Object.defineProperty(document, "fonts", previous);
      else Reflect.deleteProperty(document, "fonts");
    }
  });

  test.each([1, 2])(
    "widens long-value column %i beyond its initial maximum",
    (columnIndex) => {
      const { result } = renderHook(() => useTableResize(options));

      expect(result.current.getColumnWidth(columnIndex)).toBe(640);

      startResize(result.current.onResizeStart, columnIndex, 640);
      moveResize(880);

      expect(result.current.getColumnWidth(columnIndex)).toBe(880);
      expect(result.current.effectiveWidth).toBe(1560);
    }
  );

  test("widens a single data column beyond the container without snapping smaller", () => {
    const singleColumnOptions = {
      ...options,
      columns: options.columns.slice(0, 1),
    };
    const { result } = renderHook(() => useTableResize(singleColumnOptions));

    expect(result.current.getColumnWidth(1)).toBe(799);

    startResize(result.current.onResizeStart, 1, 799);
    moveResize(1039);

    expect(result.current.getColumnWidth(1)).toBe(1039);
  });

  test("keeps the minimum width and ends resizing on pointer release", () => {
    const { result } = renderHook(() => useTableResize(options));

    startResize(result.current.onResizeStart, 1, 640);
    moveResize(0);

    expect(result.current.getColumnWidth(1)).toBe(64);

    fireEvent.pointerUp(document);
    moveResize(1000);

    expect(result.current.getColumnWidth(1)).toBe(64);
    expect(document.body).not.toHaveClass("cursor-col-resize");
  });
});
