export type { RebuildMetadataEditReset } from "./core/algorithm";
export type { EditStatus, EditTarget, TabContext } from "./core/types";

import type {
  ColumnMetadata,
  Database,
  DatabaseMetadata,
  FunctionMetadata,
  ProcedureMetadata,
  SchemaMetadata,
  TableMetadata,
  TablePartitionMetadata,
  ViewMetadata,
} from "@/types/proto-es/v1/database_service_pb";
import type { RebuildMetadataEditReset } from "./core/algorithm";
import type {
  CoreTabContext,
  EditStatus,
  EditTarget,
  TabContext,
} from "./core/types";

export type SchemaResourceMetadata = {
  schema: SchemaMetadata;
  table?: TableMetadata;
  column?: ColumnMetadata;
  partition?: TablePartitionMetadata;
  procedure?: ProcedureMetadata;
  function?: FunctionMetadata;
  view?: ViewMetadata;
};

// Tabs context
export type TabsContext = {
  tabList: TabContext[];
  currentTabId: string;
  currentTab: TabContext | undefined;
  addTab: (coreTab: CoreTabContext, setAsCurrentTab?: boolean) => void;
  setCurrentTab: (id: string) => void;
  closeTab: (id: string) => void;
  findTab: (target: CoreTabContext) => TabContext | undefined;
  clearTabs: () => void;
};

// Edit status context
export type EditStatusContext = {
  /**
   * Monotonic counter that bumps on any mutation (mark / remove / clear).
   * Use as a memo / effect dependency to react to in-place metadata edits
   * that React cannot otherwise observe.
   */
  version: number;
  markEditStatus: (
    database: Database,
    metadata: SchemaResourceMetadata,
    status: EditStatus
  ) => void;
  markEditStatusByKey: (key: string, status: EditStatus) => void;
  getEditStatusByKey: (key: string) => EditStatus | undefined;
  removeEditStatus: (
    database: Database,
    metadata: SchemaResourceMetadata,
    recursive: boolean
  ) => void;
  clearEditStatus: () => void;
  getSchemaStatus: (
    database: Database,
    metadata: { schema: SchemaMetadata }
  ) => EditStatus;
  getTableStatus: (
    database: Database,
    metadata: { schema: SchemaMetadata; table: TableMetadata }
  ) => EditStatus;
  getColumnStatus: (
    database: Database,
    metadata: {
      schema: SchemaMetadata;
      table: TableMetadata;
      column: ColumnMetadata;
    }
  ) => EditStatus;
  getPartitionStatus: (
    database: Database,
    metadata: {
      schema: SchemaMetadata;
      table: TableMetadata;
      partition: TablePartitionMetadata;
    }
  ) => EditStatus;
  getProcedureStatus: (
    database: Database,
    metadata: { schema: SchemaMetadata; procedure: ProcedureMetadata }
  ) => EditStatus;
  getFunctionStatus: (
    database: Database,
    metadata: { schema: SchemaMetadata; function: FunctionMetadata }
  ) => EditStatus;
  getViewStatus: (
    database: Database,
    metadata: { schema: SchemaMetadata; view: ViewMetadata }
  ) => EditStatus;
};

// Combined context value
export type SchemaEditorContextValue = {
  // Props
  targets: EditTarget[];

  // Rebuild signal — bumped by rebuildTree() so memos can invalidate
  treeBuildVersion: number;

  // Sub-contexts
  tabs: TabsContext;
  editStatus: EditStatusContext;

  // Callbacks (replacing Emittery events)
  rebuildTree: () => void;
  rebuildEditStatus: (resets: RebuildMetadataEditReset[]) => void;
};

// Props for the top-level component
export type SchemaEditorProps = {
  targets?: EditTarget[];
  loading?: boolean;
};

// Imperative handle exposed via ref
export type SchemaEditorHandle = {
  applyMetadataEdit: (
    database: Database,
    metadata: DatabaseMetadata
  ) => { metadata: DatabaseMetadata };
};
