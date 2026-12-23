import { Diamond, Key } from "lucide-react";
import { useMemo } from "react";
import { Table } from "@/components/ui/table";
import { onFill } from "@/lib/color-contrast";
import { cn } from "@/lib/utils";
import type {
  SchemaMetadata,
  TableMetadata,
} from "@/types/proto-es/v1/database_service_pb";
import { hashCode } from "@/utils/string";
import { useGeometry, useSchemaDiagramContext } from "../common/context";
import { FocusButton } from "../common/FocusButton";
import { isIndex, isPrimaryKey } from "../common/schema";
import { isFocusedForeignTable } from "./libs/isFocusedFKTable";

interface TableNodeProps {
  schema: SchemaMetadata;
  table: TableMetadata;
}

const COLOR_LIST = [
  "#64748B",
  "#EF4444",
  "#F97316",
  "#EAB308",
  "#84CC16",
  "#22C55E",
  "#10B981",
  "#06B6D4",
  "#0EA5E9",
  "#3B82F6",
  "#6366F1",
  "#8B5CF6",
  "#A855F7",
  "#D946EF",
  "#EC4899",
  "#F43F5E",
];

/**
 * One table card with title bar, FK focus button, and a column list with
 * PK / index glyphs.
 */
export function TableNode({ schema, table }: TableNodeProps) {
  const ctx = useSchemaDiagramContext();
  const { focusedTables, foreignKeys, idOfTable, rectOfTable } = ctx;

  const tableColor = useMemo(() => {
    const index = (hashCode(table.name) & 0xfffffff) % COLOR_LIST.length;
    return COLOR_LIST[index];
  }, [table.name]);

  const tableClasses = useMemo(() => {
    if (focusedTables.size === 0) return "";
    if (focusedTables.has(table)) return "opacity-100";
    if (isFocusedForeignTable(table, focusedTables, foreignKeys)) {
      return "opacity-100";
    }
    return "opacity-20 hover:opacity-100";
  }, [table, focusedTables, foreignKeys]);

  const id = idOfTable(table);
  const rect = rectOfTable(table);

  // Register the rect so the canvas's fit-view bbox includes this table.
  useGeometry(rect);

  return (
    <div
      className={cn(
        "absolute overflow-hidden rounded-sm shadow-lg border-b border-control-border bg-background w-[16rem] divide-y divide-control-border z-10 transition-opacity",
        tableClasses
      )}
      data-bb-node-type="table"
      data-bb-node-id={id}
      style={{ left: `${rect.x}px`, top: `${rect.y}px` }}
    >
      <h3
        className="group font-medium leading-6 px-2 py-2 rounded-t-sm gap-x-1 relative text-center whitespace-pre-wrap break-words"
        style={{
          backgroundColor: tableColor,
          color: `rgb(${onFill(tableColor)})`,
        }}
      >
        <FocusButton
          table={table}
          setCenter={false}
          className="invisible group-hover:visible !absolute top-[50%] -mt-[9px] left-1 text-control group-hover:!bg-background/70 group-hover:!text-control"
          focusedClass="!text-inherit"
        />

        {schema.name !== "" && (
          <>
            <span>{schema.name}</span>
            <span>.</span>
          </>
        )}
        <span>{table.name}</span>
      </h3>

      <Table className="table-fixed">
        <tbody>
          {table.columns.map((column, i) => (
            <tr key={i} data-bb-column-name={column.name}>
              <td className="w-5 py-1.5 relative">
                {isPrimaryKey(table, column) ? (
                  <Key className="size-3 mx-auto text-warning" />
                ) : isIndex(table, column) ? (
                  <Diamond className="size-3 mx-auto text-control-light" />
                ) : null}
              </td>
              <td className="w-auto text-xs py-1.5">
                <div className="whitespace-pre-wrap break-words pr-1.5">
                  {column.name}
                </div>
              </td>
              <td className="w-24 text-xs text-control-light py-1.5 text-right">
                <div className="truncate pr-1.5">{column.type}</div>
              </td>
            </tr>
          ))}
        </tbody>
      </Table>
    </div>
  );
}
