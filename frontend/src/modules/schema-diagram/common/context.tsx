import Emittery from "emittery";
import { uniqueId } from "lodash-es";
import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import type {
  Database,
  DatabaseMetadata,
  TableMetadata,
} from "@/types/proto-es/v1/database_service_pb";
import type {
  ForeignKey,
  Geometry,
  Point,
  Rect,
  SchemaDiagramContext,
  SchemaDiagramEvents,
} from "../types";

const Context = createContext<SchemaDiagramContext | null>(null);

interface SchemaDiagramProviderProps {
  database: Database;
  databaseMetadata: DatabaseMetadata;
  children: ReactNode;
}

const DEFAULT_RECT: Rect = { x: 0, y: 0, width: 0, height: 0 };

/**
 * Per-instance React context for SchemaDiagram. Owns the Emittery event
 * bus + reactive state used by Navigator / Canvas / ER children. Mounted
 * once per `<SchemaDiagram>` instance.
 */
export function SchemaDiagramProvider({
  database,
  databaseMetadata,
  children,
}: SchemaDiagramProviderProps) {
  // Stable singletons for this instance.
  const events = useMemo(() => new Emittery<SchemaDiagramEvents>(), []);
  const geometriesRef = useRef<Set<Geometry>>(new Set());
  // `WeakMap` (not `Map`) so old `TableMetadata` objects can be garbage
  // collected when the user switches databases or refreshes metadata.
  // A regular `Map` would pin every table object ever seen for the
  // lifetime of the page, leaking memory in long SQL editor sessions.
  const tableIdsRef = useRef<WeakMap<TableMetadata, string>>(new WeakMap());

  // Reactive state.
  const [zoom, setZoom] = useState(1);
  const [position, setPosition] = useState<Point>({ x: 0, y: 0 });
  const [panning, setPanning] = useState(false);
  const [busy, setBusy] = useState(false);
  const [selectedSchemaNames, setSelectedSchemaNames] = useState<string[]>([]);
  const [focusedTables, setFocusedTables] = useState<Set<TableMetadata>>(
    () => new Set()
  );
  const [tableRects, setTableRects] = useState<Map<string, Rect>>(
    () => new Map()
  );
  // Bumped by `addGeometry` / `removeGeometry` so consumers that read
  // the live Set get a fresh render after each mutation.
  const [, setGeometryVersion] = useState(0);

  // Initialize selected schemas to the full list whenever metadata changes.
  useEffect(() => {
    setSelectedSchemaNames(databaseMetadata.schemas.map((s) => s.name));
  }, [databaseMetadata]);

  const selectedSchemas = useMemo(() => {
    const set = new Set(selectedSchemaNames);
    return databaseMetadata.schemas.filter((s) => set.has(s.name));
  }, [databaseMetadata, selectedSchemaNames]);

  const foreignKeys = useMemo<ForeignKey[]>(() => {
    // Iterate ONLY `selectedSchemas` for both endpoints. If a user
    // deselects a schema, FK edges that reference it are dropped.
    // Otherwise ELK gets edges whose endpoints aren't in the node list,
    // which destabilizes layout.
    const out: ForeignKey[] = [];
    for (const schema of selectedSchemas) {
      for (const table of schema.tables) {
        for (const fk of table.foreignKeys) {
          if (fk.columns.length === 0) continue;
          const referencedSchema = selectedSchemas.find(
            (s) => s.name === fk.referencedSchema
          );
          if (!referencedSchema) continue;
          const referencedTable = referencedSchema.tables.find(
            (t) => t.name === fk.referencedTable
          );
          if (!referencedTable) continue;
          for (let i = 0; i < fk.columns.length; i++) {
            const column = fk.columns[i];
            const referencedColumn = fk.referencedColumns[i] ?? "";
            out.push({
              from: { schema, table, column },
              to: {
                schema: referencedSchema,
                table: referencedTable,
                column: referencedColumn,
              },
              metadata: fk,
            });
          }
        }
      }
    }
    return out;
  }, [selectedSchemas]);

  const idOfTable = useCallback((table: TableMetadata) => {
    let id = tableIdsRef.current.get(table);
    if (!id) {
      id = uniqueId("bb-table-");
      tableIdsRef.current.set(table, id);
    }
    return id;
  }, []);

  const rectOfTable = useCallback(
    (table: TableMetadata) => {
      const id = idOfTable(table);
      return tableRects.get(id) ?? DEFAULT_RECT;
    },
    [idOfTable, tableRects]
  );

  const mergeTableRects = useCallback((rects: Map<string, Rect>) => {
    setTableRects((prev) => {
      const next = new Map(prev);
      for (const [id, rect] of rects) {
        next.set(id, rect);
      }
      return next;
    });
  }, []);

  const addGeometry = useCallback((g: Geometry) => {
    geometriesRef.current.add(g);
    setGeometryVersion((v) => v + 1);
  }, []);
  const removeGeometry = useCallback((g: Geometry) => {
    geometriesRef.current.delete(g);
    setGeometryVersion((v) => v + 1);
  }, []);

  const value = useMemo<SchemaDiagramContext>(
    () => ({
      database,
      databaseMetadata,
      foreignKeys,
      busy,
      zoom,
      position,
      panning,
      geometries: geometriesRef.current,
      focusedTables,
      selectedSchemaNames,
      selectedSchemas,
      setZoom,
      setPosition,
      setPanning,
      setBusy,
      setSelectedSchemaNames,
      setFocusedTables,
      addGeometry,
      removeGeometry,
      mergeTableRects,
      idOfTable,
      rectOfTable,
      events,
    }),
    [
      database,
      databaseMetadata,
      foreignKeys,
      busy,
      zoom,
      position,
      panning,
      focusedTables,
      selectedSchemaNames,
      selectedSchemas,
      addGeometry,
      removeGeometry,
      mergeTableRects,
      idOfTable,
      rectOfTable,
      events,
    ]
  );

  return <Context value={value}>{children}</Context>;
}

export function useSchemaDiagramContext(): SchemaDiagramContext {
  const ctx = useContext(Context);
  if (!ctx) {
    throw new Error(
      "useSchemaDiagramContext must be called inside <SchemaDiagramProvider>"
    );
  }
  return ctx;
}

/**
 * Register a geometry with the parent SchemaDiagram so the canvas can
 * include it when computing the bbox for `fit-view`.
 */
export function useGeometry(geometry: Geometry) {
  const ctx = useSchemaDiagramContext();
  const addGeometry = ctx.addGeometry;
  const removeGeometry = ctx.removeGeometry;
  useEffect(() => {
    addGeometry(geometry);
    return () => {
      removeGeometry(geometry);
    };
  }, [geometry, addGeometry, removeGeometry]);
}
