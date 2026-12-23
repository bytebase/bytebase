import type {
  Database,
  DatabaseMetadata,
  FunctionMetadata,
  ProcedureMetadata,
  SchemaMetadata,
  TableMetadata,
  ViewMetadata,
} from "@/types/proto-es/v1/database_service_pb";

export type EditTarget = {
  database: Database;
  metadata: DatabaseMetadata;
  baselineMetadata: DatabaseMetadata;
};

export type TabType = "database" | "table" | "view" | "procedure" | "function";

export type CommonTabContext = {
  id: string;
  type: TabType;
};

// Tab context for editing database.
type DatabaseTabContext = CommonTabContext & {
  type: "database";
  database: Database;
  metadata: {
    database: DatabaseMetadata;
  };
  selectedSchema?: string;
};

// Tab context for editing table.
export type TableTabContext = CommonTabContext & {
  type: "table";
  database: Database;
  metadata: {
    database: DatabaseMetadata;
    schema: SchemaMetadata;
    table: TableMetadata;
  };
};

export type ViewTabContext = CommonTabContext & {
  type: "view";
  database: Database;
  metadata: {
    database: DatabaseMetadata;
    schema: SchemaMetadata;
    view: ViewMetadata;
  };
};

export type ProcedureTabContext = CommonTabContext & {
  type: "procedure";
  database: Database;
  metadata: {
    database: DatabaseMetadata;
    schema: SchemaMetadata;
    procedure: ProcedureMetadata;
  };
};

export type FunctionTabContext = CommonTabContext & {
  type: "function";
  database: Database;
  metadata: {
    database: DatabaseMetadata;
    schema: SchemaMetadata;
    function: FunctionMetadata;
  };
};

export type TabContext =
  | DatabaseTabContext
  | TableTabContext
  | ViewTabContext
  | ProcedureTabContext
  | FunctionTabContext;

export type CoreTabContext =
  | Omit<DatabaseTabContext, "id">
  | Omit<TableTabContext, "id">
  | Omit<ViewTabContext, "id">
  | Omit<ProcedureTabContext, "id">
  | Omit<FunctionTabContext, "id">;

export type EditStatus = "normal" | "created" | "dropped" | "updated";
