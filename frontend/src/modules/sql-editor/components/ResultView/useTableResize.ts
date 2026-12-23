import { sum } from "lodash-es";
import { useCallback, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { ResultTableColumn, ResultTableRow } from "./types";

export interface TableResizeOptions {
  columns: ResultTableColumn[];
  rows: ResultTableRow[];
  containerWidth: number;
  minWidth: number;
  maxWidth: number;
  /**
   * Plain-text view of cell at (rowIndex 0..2, columnIndex). Used to size
   * the first few sample rows so columns roughly fit their actual content.
   */
  getRowCellContent: (columnIndex: number) => string | undefined;
}

interface DragState {
  colIndex: number;
  startX: number;
  startWidth: number;
}

// Reserved width inside the header for everything other than the title:
// px-3 padding (24, both sides) + gap-x-1 (4) + sort icon size-3.5 (14) +
// gap-x-1 (4) + binary-format button size-5 (20) + a few px breathing
// room. We assume the worst case (binary button present) so columns
// without one have a small slack at the trailing edge — better than
// short titles being clipped behind the sort icon.
const HEADER_EXTRA = 72;
const CELL_PADDING = 16; // px-2 cell padding × 2

const textMeasurer = (element: HTMLElement | null) => {
  const ctx = document.createElement("canvas").getContext("2d");
  if (ctx && element) {
    const style = getComputedStyle(element);
    ctx.font = `${style.fontWeight} ${style.fontSize} ${style.fontFamily}`;
    ctx.letterSpacing =
      style.letterSpacing === "normal" ? "0px" : style.letterSpacing;
  }
  return (text: string) => Math.ceil(ctx?.measureText(text).width ?? 0);
};

/**
 * Measures and tracks per-column widths for the virtualized result-table
 * grid. Returns widths inclusive of the leading index column at slot 0.
 */
export function useTableResize({
  columns,
  rows,
  containerWidth,
  minWidth,
  maxWidth,
  getRowCellContent,
}: TableResizeOptions) {
  const indexRef = useRef<HTMLDivElement>(null);
  const headerRef = useRef<HTMLDivElement>(null);
  const cellRef = useRef<HTMLDivElement>(null);
  const manualWidths = useRef(new Map<number, number>());
  const computeInitialWidths = useCallback((): number[] => {
    const measureIndex = textMeasurer(indexRef.current);
    const measureHeader = textMeasurer(headerRef.current);
    const measureCell = textMeasurer(cellRef.current);
    // Index column: enough to fit the largest row number.
    const indexWidth = measureIndex(String(rows.length || 1)) + 32;

    // Data columns: max(header text, sample content rows) clamped to [min, max].
    const dataWidths = columns.map((col, idx) => {
      const headerText = String(col.name ?? "");
      const headerWidth = measureHeader(headerText) + HEADER_EXTRA;

      let bestSample = 0;
      const sample = getRowCellContent(idx);
      if (sample !== undefined && sample.length > 0) {
        const divider = idx < columns.length - 1 ? 1 : 0;
        bestSample = measureCell(sample) + CELL_PADDING + divider;
      }
      const candidate = Math.max(headerWidth, bestSample);
      if (columns.length === 1) {
        return Math.max(minWidth, Math.min(containerWidth - 1, candidate));
      }
      return Math.max(minWidth, Math.min(maxWidth, candidate));
    });

    return [indexWidth, ...dataWidths];
  }, [
    columns,
    rows.length,
    containerWidth,
    minWidth,
    maxWidth,
    getRowCellContent,
  ]);

  const [widths, setWidths] = useState<number[]>([]);
  const dragRef = useRef<DragState | null>(null);

  const reset = useCallback(() => {
    manualWidths.current.clear();
    setWidths(computeInitialWidths());
  }, [computeInitialWidths]);

  // Agent previews use positional IDs, and SQL column names can contain commas.
  const columnsKey = useMemo(
    () =>
      JSON.stringify(
        columns.map(({ id, name, columnType }) => [id, name, columnType])
      ),
    [columns]
  );
  useLayoutEffect(() => {
    manualWidths.current.clear();
  }, [columnsKey]);

  useLayoutEffect(() => {
    const measure = () => {
      setWidths(
        computeInitialWidths().map(
          (width, index) => manualWidths.current.get(index) ?? width
        )
      );
    };
    measure();
    document.fonts?.addEventListener("loadingdone", measure);
    return () => document.fonts?.removeEventListener("loadingdone", measure);
  }, [computeInitialWidths]);

  const onResizeStart = useCallback(
    (colIndex: number, e: React.PointerEvent) => {
      e.preventDefault();
      e.stopPropagation();
      const startWidth = widths[colIndex];
      if (startWidth === undefined) return;
      dragRef.current = {
        colIndex,
        startX: e.clientX,
        startWidth,
      };

      const handleMove = (ev: PointerEvent) => {
        const drag = dragRef.current;
        if (!drag) return;
        const offset = ev.clientX - drag.startX;
        const next = Math.max(minWidth, drag.startWidth + offset);
        manualWidths.current.set(drag.colIndex, next);
        setWidths((prev) => {
          const out = [...prev];
          out[drag.colIndex] = next;
          return out;
        });
      };
      const handleUp = () => {
        dragRef.current = null;
        document.removeEventListener("pointermove", handleMove);
        document.removeEventListener("pointerup", handleUp);
        document.body.classList.remove("cursor-col-resize");
      };
      document.addEventListener("pointermove", handleMove);
      document.addEventListener("pointerup", handleUp);
      document.body.classList.add("cursor-col-resize");
    },
    [widths, minWidth]
  );

  const totalWidth = sum(widths);
  const effectiveWidth = Math.max(totalWidth, containerWidth);

  /**
   * Pixel width for the column at this index. The last column absorbs any
   * extra space between totalWidth and containerWidth so the row never has
   * a trailing gap.
   */
  const getColumnWidth = useCallback(
    (index: number): number => {
      const w = widths[index];
      if (w === undefined) return 0;
      const isLast = index === widths.length - 1;
      const extra = Math.max(0, containerWidth - totalWidth);
      return isLast ? w + extra : w;
    },
    [widths, containerWidth, totalWidth]
  );

  return {
    indexRef,
    headerRef,
    cellRef,
    widths,
    totalWidth,
    effectiveWidth,
    onResizeStart,
    reset,
    getColumnWidth,
  };
}
