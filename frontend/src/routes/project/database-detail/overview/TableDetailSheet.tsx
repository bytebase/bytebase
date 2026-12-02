import { create, fromJsonString, toJsonString } from "@bufbuild/protobuf";
import { cloneDeep } from "lodash-es";
import { X } from "lucide-react";
import type { MouseEvent, ReactNode } from "react";
import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { SemanticTypePicker } from "@/components/SemanticTypeSelect";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import { useCatalogTags } from "@/hooks/useCatalogTags";
import { useDatabaseCatalog } from "@/hooks/useDatabaseCatalog";
import { useSemanticTypes } from "@/hooks/useSemanticTypes";
import {
  updateColumnCatalog,
  updateTableCatalog,
} from "@/lib/column-data-table/utils";
import {
  type CatalogTags,
  getEffectiveLevel,
  getSemanticTypeTag,
  withSemanticTypeTag,
} from "@/lib/sensitive-data/catalogTags";
import { cn } from "@/lib/utils";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { getTableCatalog } from "@/stores/app/databaseCatalog";
import {
  SchemaCatalogSchema,
  TableCatalogSchema,
} from "@/types/proto-es/v1/database_catalog_service_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import type { CatalogTagSetting_SemanticType } from "@/types/proto-es/v1/setting_service_pb";
import {
  getInstanceResource,
  hasWorkspacePermissionV2,
  instanceV1MaskingForNoSQL,
} from "@/utils";
import {
  CustomTagSelect,
  EffectiveLevelHint,
  LevelTagSelect,
} from "../catalog/CatalogTagControls";

interface TableColumnDetail {
  characterSet?: string;
  collation?: string;
  comment?: string;
  defaultValue: string;
  name: string;
  nullable: boolean;
  // The tags attached to the column in the database catalog.
  tags?: CatalogTags;
  type: string;
}

interface TablePartitionDetail {
  children: TablePartitionDetail[];
  expression: string;
  name: string;
  type: string;
}

interface TriggerDetail {
  body: string;
  event: string;
  name: string;
  sqlMode?: string;
  timing: string;
}

export interface TableDetailSheetData {
  columns: TableColumnDetail[];
  // The highest level attached to the table's database and schema.
  containerLevel?: number;
  collation?: string;
  dataSize: string;
  database?: Database;
  editable?: boolean;
  engine?: string;
  indexes: {
    comment?: string;
    expressions: string[];
    name: string;
    unique: boolean;
    visible?: boolean;
  }[];
  indexSize: string;
  name: string;
  rowCount: string;
  schema?: string;
  showCharacterSet?: boolean;
  showColumnCollation?: boolean;
  showColumns?: boolean;
  showCollation?: boolean;
  showEngine?: boolean;
  showIndexComment?: boolean;
  showIndexes?: boolean;
  showIndexSize?: boolean;
  showIndexVisible?: boolean;
  showPartitionTables?: boolean;
  showSemanticType?: boolean;
  // Shows the level and custom tag columns.
  showTags?: boolean;
  showTriggers?: boolean;
  tableName?: string;
  // The tags attached to the table in the database catalog.
  tableTags?: CatalogTags;
  // Whether catalog tags may be edited; `editable` covers the raw catalog.
  tagsEditable?: boolean;
  partitions?: TablePartitionDetail[];
  triggers?: TriggerDetail[];
}

function toTestId(value: string) {
  return value.replace(/[^a-zA-Z0-9_-]/g, "-");
}

function getSemanticTypeTitle(
  semanticTypeId: string | undefined,
  semanticTypeList: CatalogTagSetting_SemanticType[]
) {
  if (!semanticTypeId) {
    return "";
  }

  if (!hasWorkspacePermissionV2("bb.settings.get")) {
    return semanticTypeId;
  }

  return (
    semanticTypeList.find((semanticType) => semanticType.id === semanticTypeId)
      ?.title || semanticTypeId
  );
}

function MiniActionButton({
  ariaLabel,
  children,
  className,
  dataTestId,
  disabled,
  onClick,
}: {
  ariaLabel: string;
  children: ReactNode;
  className?: string;
  dataTestId?: string;
  disabled?: boolean;
  onClick: (event: MouseEvent<HTMLButtonElement>) => void;
}) {
  return (
    <Button
      type="button"
      aria-label={ariaLabel}
      data-testid={dataTestId}
      appearance="secondary"
      size="xs"
      className={cn("w-6 px-0", className)}
      disabled={disabled}
      onKeyDown={(event) => {
        if (event.key === "Enter" || event.key === " ") {
          event.stopPropagation();
        }
      }}
      onMouseDown={(event) => event.stopPropagation()}
      onPointerDown={(event) => event.stopPropagation()}
      onClick={onClick}
    >
      {children}
    </Button>
  );
}

function DetailSection({
  children,
  title,
}: {
  children: ReactNode;
  title: string;
}) {
  return (
    <div className="mt-6 flex flex-col gap-y-4">
      <div className="text-sm font-medium text-control-light">{title}</div>
      {children}
    </div>
  );
}

function NoSQLCatalogEditor({
  database,
  readonly,
  schema,
  tableName,
}: {
  database: Database;
  readonly: boolean;
  schema: string;
  tableName: string;
}) {
  const { t } = useTranslation();
  const catalog = useDatabaseCatalog(database.name, false);
  const [catalogText, setCatalogText] = useState("{}");
  const [isUploading, setIsUploading] = useState(false);

  const initialCatalogText = useMemo(() => {
    return toJsonString(
      TableCatalogSchema,
      getTableCatalog(catalog, schema, tableName) ??
        create(TableCatalogSchema, {
          name: tableName,
        }),
      {
        prettySpaces: 2,
      }
    );
  }, [catalog, schema, tableName]);

  useEffect(() => {
    setCatalogText(initialCatalogText);
  }, [initialCatalogText]);

  const hasChanges = catalogText !== initialCatalogText;

  const handleUpload = async () => {
    const nextTableCatalog = fromJsonString(TableCatalogSchema, catalogText);
    if (nextTableCatalog.name !== tableName) {
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("common.error"),
        description: `catalog name must be ${tableName}`,
      });
      return;
    }

    setIsUploading(true);
    try {
      const pendingCatalog = cloneDeep(catalog);
      const schemaCatalog = pendingCatalog.schemas.find(
        (schemaCatalog) => schemaCatalog.name === schema
      );
      if (schemaCatalog) {
        const tableIndex = schemaCatalog.tables.findIndex(
          (tableCatalog) => tableCatalog.name === tableName
        );
        if (tableIndex >= 0) {
          schemaCatalog.tables[tableIndex] = nextTableCatalog;
        } else {
          schemaCatalog.tables.push(nextTableCatalog);
        }
      } else {
        pendingCatalog.schemas.push(
          create(SchemaCatalogSchema, {
            name: schema,
            tables: [nextTableCatalog],
          })
        );
      }

      await useAppStore.getState().updateDatabaseCatalog(pendingCatalog);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.updated"),
      });
    } finally {
      setIsUploading(false);
    }
  };

  return (
    <DetailSection title={t("common.catalog")}>
      <div className="text-sm text-control-light">
        {t("db.catalog.description")}{" "}
        <a
          className="normal-link"
          href="https://api.bytebase.com/#tag/databasecatalogservice/PATCH/v1/instances/{instance}/databases/{database}/catalog"
          rel="noreferrer"
          target="_blank"
        >
          {t("common.view-doc")}
        </a>
      </div>
      <Textarea
        data-testid="nosql-catalog-editor"
        className="min-h-80 font-mono"
        disabled={readonly}
        value={catalogText}
        onChange={(event) => setCatalogText(event.target.value)}
      />
      <div className="flex justify-end gap-x-2">
        <Button
          data-testid="nosql-catalog-upload"
          disabled={readonly || !hasChanges || isUploading}
          onClick={() => void handleUpload()}
        >
          {isUploading ? t("common.updating") : t("common.upload")}
        </Button>
      </div>
    </DetailSection>
  );
}

function flattenPartitionRows(
  partitions: TablePartitionDetail[],
  depth = 0
): Array<{ depth: number; partition: TablePartitionDetail }> {
  return partitions.flatMap((partition) => [
    { depth, partition },
    ...flattenPartitionRows(partition.children, depth + 1),
  ]);
}

function EditableSemanticTypeCell({
  onApply,
  readonly = false,
  semanticTypeId,
  testIdPrefix,
}: {
  onApply: (semanticTypeId: string) => Promise<void> | void;
  readonly?: boolean;
  semanticTypeId?: string;
  testIdPrefix: string;
}) {
  const { t } = useTranslation();
  const { semanticTypes: semanticTypeList } = useSemanticTypes();
  const semanticTypeTitle = getSemanticTypeTitle(
    semanticTypeId,
    semanticTypeList
  );

  return (
    <div className="flex min-w-0 items-center gap-x-1">
      <span className="min-w-0 truncate">
        {semanticTypeTitle || (
          <span className="text-control-placeholder italic">N/A</span>
        )}
      </span>
      {!readonly && semanticTypeId && (
        <MiniActionButton
          ariaLabel={t("common.remove")}
          dataTestId={`${testIdPrefix}-remove`}
          onClick={(event) => {
            event.stopPropagation();
            void onApply("");
          }}
        >
          <X className="size-3" />
        </MiniActionButton>
      )}
      {!readonly && (
        <SemanticTypePicker
          testId={`${testIdPrefix}-edit`}
          onSelect={(nextSemanticTypeId) => {
            void onApply(nextSemanticTypeId);
          }}
        />
      )}
    </div>
  );
}

export function TableDetailSheet({
  table,
  open,
  onOpenChange,
}: {
  table?: TableDetailSheetData;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const stableTableRef = useRef(table);
  if (table) {
    stableTableRef.current = table;
  }

  const stableTable = stableTableRef.current;
  if (!stableTable) {
    return null;
  }

  return (
    <TableDetailSheetContent
      key={`${stableTable.database?.name ?? ""}.${stableTable.schema ?? ""}.${stableTable.tableName ?? stableTable.name}`}
      table={stableTable}
      open={open}
      onOpenChange={onOpenChange}
    />
  );
}

function TableDetailSheetContent({
  table,
  open,
  onOpenChange,
}: {
  table: TableDetailSheetData;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation();
  const [columnSearchKeyword, setColumnSearchKeyword] = useState("");

  const filteredColumns = useMemo(() => {
    if (!table) {
      return [];
    }

    const keyword = columnSearchKeyword.trim().toLowerCase();
    if (!keyword) {
      return table.columns;
    }

    return table.columns.filter((column) =>
      column.name.toLowerCase().includes(keyword)
    );
  }, [columnSearchKeyword, table?.columns]);

  useEffect(() => {
    setColumnSearchKeyword("");
  }, [table?.name]);

  const { customTags } = useCatalogTags();

  const showCharacterSetColumn = table.showCharacterSet;
  const showTags = table.showTags;
  const showColumnCollation = table.showColumnCollation;
  const showColumns = table.showColumns ?? true;
  const showNoSQLCatalog =
    !!table.database &&
    instanceV1MaskingForNoSQL(getInstanceResource(table.database));
  const showIndexCommentColumn = table.showIndexComment;
  const showIndexVisibleColumn = table.showIndexVisible;
  const showPartitionTables =
    table.showPartitionTables && (table.partitions?.length ?? 0) > 0;
  const showSemanticTypeColumn = table.showSemanticType;
  const showSummaryCollation = table.showCollation;
  const showTriggers = table.showTriggers && (table.triggers?.length ?? 0) > 0;
  const readonly = !table.editable;
  const tagsReadonly = !table.tagsEditable;
  // The level every column inherits: the table's own or its containers'.
  const tableEffectiveLevel = Math.max(
    table.containerLevel ?? 0,
    getEffectiveLevel(table.tableTags)
  );
  const partitionRows = flattenPartitionRows(table.partitions ?? []);

  const handleTableTagsApply = async (tags: CatalogTags) => {
    if (!table.database || !table.tableName) {
      return;
    }

    await updateTableCatalog({
      database: table.database.name,
      schema: table.schema ?? "",
      table: table.tableName,
      tableCatalog: { tags },
      notification: t("common.updated"),
    });
  };

  const handleColumnTagsApply = async (
    columnName: string,
    tags: (current: CatalogTags) => CatalogTags,
    notification: string
  ) => {
    if (!table.database || !table.tableName) {
      return;
    }

    await updateColumnCatalog({
      database: table.database.name,
      schema: table.schema ?? "",
      table: table.tableName,
      column: columnName,
      columnCatalog: (current) => ({ tags: tags(current.tags) }),
      notification,
    });
  };

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent width="huge">
        <SheetHeader>
          <SheetTitle>{table.name}</SheetTitle>
        </SheetHeader>
        <SheetBody>
          <div className="grid gap-4 sm:grid-cols-3">
            {showTags && (
              <div>
                <div className="text-sm font-medium text-control-light">
                  {t("database.catalog-tags.level")}
                </div>
                <div className="mt-1 flex flex-wrap items-center gap-2 text-sm text-main">
                  <LevelTagSelect
                    tags={table.tableTags}
                    readonly={tagsReadonly}
                    onChange={handleTableTagsApply}
                  />
                  <EffectiveLevelHint
                    tags={table.tableTags}
                    effectiveLevel={tableEffectiveLevel}
                  />
                </div>
              </div>
            )}
            {showTags &&
              customTags.map((tag) => (
                <div key={tag.key}>
                  <div className="text-sm font-medium text-control-light">
                    {tag.title || tag.key}
                  </div>
                  <div className="mt-1 text-sm text-main">
                    <CustomTagSelect
                      tag={tag}
                      tags={table.tableTags}
                      readonly={tagsReadonly}
                      onChange={handleTableTagsApply}
                    />
                  </div>
                </div>
              ))}
            {table.showEngine && (
              <div>
                <div className="text-sm font-medium text-control-light">
                  {t("database.engine")}
                </div>
                <div className="mt-1 text-sm text-main">
                  {table.engine || "-"}
                </div>
              </div>
            )}
            <div>
              <div className="text-sm font-medium text-control-light">
                {t("database.row-count-estimate")}
              </div>
              <div className="mt-1 text-sm text-main">{table.rowCount}</div>
            </div>
            <div>
              <div className="text-sm font-medium text-control-light">
                {t("database.data-size")}
              </div>
              <div className="mt-1 text-sm text-main">{table.dataSize}</div>
            </div>
            {table.showIndexSize && (
              <div>
                <div className="text-sm font-medium text-control-light">
                  {t("database.index-size")}
                </div>
                <div className="mt-1 text-sm text-main">{table.indexSize}</div>
              </div>
            )}
            {showSummaryCollation && (
              <div>
                <div className="text-sm font-medium text-control-light">
                  {t("db.collation")}
                </div>
                <div className="mt-1 text-sm text-main">
                  {table.collation || "-"}
                </div>
              </div>
            )}
          </div>

          {showPartitionTables && (
            <DetailSection title={t("database.partition-tables")}>
              <div className="rounded-sm border border-block-border">
                <Table className="min-w-full">
                  <TableHeader className="bg-control-bg">
                    <TableRow className="hover:bg-control-bg">
                      <TableHead>{t("common.name")}</TableHead>
                      <TableHead>{t("common.type")}</TableHead>
                      <TableHead>{t("database.expression")}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody className="bg-background">
                    {partitionRows.map(({ depth, partition }) => (
                      <TableRow key={`${partition.name}-${depth}`}>
                        <TableCell className="text-main">
                          <span style={{ paddingLeft: `${depth * 16}px` }}>
                            {partition.name}
                          </span>
                        </TableCell>
                        <TableCell>{partition.type}</TableCell>
                        <TableCell>{partition.expression || "-"}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
            </DetailSection>
          )}

          {showColumns && (
            <DetailSection title={t("database.columns")}>
              <div className="flex items-center justify-between gap-3">
                <Input
                  className="w-full max-w-sm"
                  placeholder={t("common.filter-by-name")}
                  value={columnSearchKeyword}
                  onChange={(event) =>
                    setColumnSearchKeyword(event.target.value)
                  }
                />
              </div>
              <div className="rounded-sm border border-block-border">
                <Table className="min-w-full divide-y divide-block-border">
                  <thead className="bg-control-bg">
                    <tr className="text-left text-sm text-control-light">
                      <th className="px-4 py-2 font-medium">
                        {t("common.name")}
                      </th>
                      {showSemanticTypeColumn && (
                        <th className="px-4 py-2 font-medium">
                          {t(
                            "settings.sensitive-data.semantic-types.table.semantic-type"
                          )}
                        </th>
                      )}
                      {showTags && (
                        <th className="px-4 py-2 font-medium">
                          {t("database.catalog-tags.level")}
                        </th>
                      )}
                      {showTags &&
                        customTags.map((tag) => (
                          <th key={tag.key} className="px-4 py-2 font-medium">
                            {tag.title || tag.key}
                          </th>
                        ))}
                      <th className="px-4 py-2 font-medium">
                        {t("common.type")}
                      </th>
                      <th className="px-4 py-2 font-medium">
                        {t("common.default")}
                      </th>
                      <th className="px-4 py-2 font-medium">
                        {t("database.nullable")}
                      </th>
                      {showCharacterSetColumn && (
                        <th className="px-4 py-2 font-medium">
                          {t("db.character-set")}
                        </th>
                      )}
                      {showColumnCollation && (
                        <th className="px-4 py-2 font-medium">
                          {t("db.collation")}
                        </th>
                      )}
                      <th className="px-4 py-2 font-medium">
                        {t("common.comment")}
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-block-border bg-background">
                    {filteredColumns.map((column) => (
                      <tr key={column.name}>
                        <td className="px-4 py-3 text-sm text-main">
                          {column.name}
                        </td>
                        {showSemanticTypeColumn && (
                          <td className="px-4 py-3 text-sm text-control">
                            {table.database ? (
                              <EditableSemanticTypeCell
                                readonly={tagsReadonly}
                                semanticTypeId={getSemanticTypeTag(column.tags)}
                                testIdPrefix={`column-semantic-type-${toTestId(column.name)}`}
                                onApply={(semanticTypeId) =>
                                  handleColumnTagsApply(
                                    column.name,
                                    (tags) =>
                                      withSemanticTypeTag(tags, semanticTypeId),
                                    !semanticTypeId
                                      ? t("common.removed")
                                      : t("common.updated")
                                  )
                                }
                              />
                            ) : (
                              getSemanticTypeTag(column.tags) || "-"
                            )}
                          </td>
                        )}
                        {showTags && (
                          <td className="px-4 py-3 text-sm text-control">
                            <div className="flex flex-wrap items-center gap-2">
                              <LevelTagSelect
                                tags={column.tags}
                                readonly={tagsReadonly}
                                onChange={(tags) =>
                                  handleColumnTagsApply(
                                    column.name,
                                    () => tags,
                                    t("common.updated")
                                  )
                                }
                              />
                              <EffectiveLevelHint
                                tags={column.tags}
                                effectiveLevel={Math.max(
                                  tableEffectiveLevel,
                                  getEffectiveLevel(column.tags)
                                )}
                              />
                            </div>
                          </td>
                        )}
                        {showTags &&
                          customTags.map((tag) => (
                            <td
                              key={tag.key}
                              className="px-4 py-3 text-sm text-control"
                            >
                              <CustomTagSelect
                                tag={tag}
                                tags={column.tags}
                                readonly={tagsReadonly}
                                onChange={(tags) =>
                                  handleColumnTagsApply(
                                    column.name,
                                    () => tags,
                                    t("common.updated")
                                  )
                                }
                              />
                            </td>
                          ))}
                        <td className="px-4 py-3 text-sm text-control">
                          {column.type}
                        </td>
                        <td className="px-4 py-3 text-sm text-control">
                          {column.defaultValue}
                        </td>
                        <td className="px-4 py-3 text-sm text-control">
                          <Checkbox checked={column.nullable} disabled />
                        </td>
                        {showCharacterSetColumn && (
                          <td className="px-4 py-3 text-sm text-control">
                            {column.characterSet || "-"}
                          </td>
                        )}
                        {showColumnCollation && (
                          <td className="px-4 py-3 text-sm text-control">
                            {column.collation || "-"}
                          </td>
                        )}
                        <td className="px-4 py-3 text-sm text-control">
                          {column.comment || "-"}
                        </td>
                      </tr>
                    ))}
                    {filteredColumns.length === 0 && (
                      <tr>
                        <td
                          className="px-4 py-6 text-center text-sm text-control-light"
                          colSpan={
                            5 +
                            (showSemanticTypeColumn ? 1 : 0) +
                            (showTags ? 1 + customTags.length : 0) +
                            (showCharacterSetColumn ? 1 : 0) +
                            (showColumnCollation ? 1 : 0)
                          }
                        >
                          {t("common.no-data")}
                        </td>
                      </tr>
                    )}
                  </tbody>
                </Table>
              </div>
            </DetailSection>
          )}

          {table.showIndexes && table.indexes.length > 0 && (
            <DetailSection title={t("database.indexes")}>
              {table.indexes.map((index) => (
                <div
                  key={index.name}
                  className="rounded-sm border border-block-border"
                >
                  <div className="border-b border-block-border px-4 py-3 text-base font-medium text-main">
                    {index.name}
                  </div>
                  <Table className="min-w-full divide-y divide-block-border">
                    <thead className="bg-control-bg">
                      <tr className="text-left text-sm text-control-light">
                        <th className="px-4 py-2 font-medium">
                          {t("database.expression")}
                        </th>
                        <th className="px-4 py-2 font-medium">
                          {t("database.unique")}
                        </th>
                        {showIndexVisibleColumn && (
                          <th className="px-4 py-2 font-medium">
                            {t("database.visible")}
                          </th>
                        )}
                        {showIndexCommentColumn && (
                          <th className="px-4 py-2 font-medium">
                            {t("common.comment")}
                          </th>
                        )}
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-block-border bg-background">
                      <tr>
                        <td className="px-4 py-3 text-sm text-control">
                          {index.expressions.join(", ") || "-"}
                        </td>
                        <td className="px-4 py-3 text-sm text-control">
                          {String(index.unique)}
                        </td>
                        {showIndexVisibleColumn && (
                          <td className="px-4 py-3 text-sm text-control">
                            {String(index.visible)}
                          </td>
                        )}
                        {showIndexCommentColumn && (
                          <td className="px-4 py-3 text-sm text-control">
                            {index.comment || "-"}
                          </td>
                        )}
                      </tr>
                    </tbody>
                  </Table>
                </div>
              ))}
            </DetailSection>
          )}

          {showTriggers && (
            <DetailSection title={t("db.triggers")}>
              <div className="rounded-sm border border-block-border">
                <Table className="min-w-full">
                  <TableHeader className="bg-control-bg">
                    <TableRow className="hover:bg-control-bg">
                      <TableHead>{t("common.name")}</TableHead>
                      <TableHead>{t("db.trigger.event")}</TableHead>
                      <TableHead>{t("db.trigger.timing")}</TableHead>
                      <TableHead>{t("db.trigger.body")}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody className="bg-background">
                    {table.triggers?.map((trigger) => (
                      <TableRow key={trigger.name}>
                        <TableCell className="text-main">
                          {trigger.name}
                        </TableCell>
                        <TableCell>{trigger.event || "-"}</TableCell>
                        <TableCell>{trigger.timing || "-"}</TableCell>
                        <TableCell className="max-w-xl whitespace-pre-wrap break-all">
                          {trigger.body || trigger.sqlMode || "-"}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
            </DetailSection>
          )}

          {showNoSQLCatalog && table.database && table.tableName && (
            <NoSQLCatalogEditor
              database={table.database}
              readonly={readonly}
              schema={table.schema ?? ""}
              tableName={table.tableName}
            />
          )}
        </SheetBody>
      </SheetContent>
    </Sheet>
  );
}
