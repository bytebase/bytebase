import { create, fromJsonString, toJsonString } from "@bufbuild/protobuf";
import { cloneDeep } from "lodash-es";
import { X } from "lucide-react";
import type { MouseEvent, ReactNode } from "react";
import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { SemanticTypePicker } from "@/components/SemanticTypeSelect";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { FormLabel } from "@/components/ui/form";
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
  type CatalogTagsUpdate,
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

function SummaryItem({
  children,
  htmlFor,
  label,
  valueClassName,
}: {
  children: ReactNode;
  htmlFor?: string;
  label: string;
  valueClassName?: string;
}) {
  const labelClassName = "text-sm font-medium text-control-light";
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      {htmlFor ? (
        <FormLabel htmlFor={htmlFor} className={labelClassName}>
          {label}
        </FormLabel>
      ) : (
        <div className={labelClassName}>{label}</div>
      )}
      <div className={cn("min-w-0 text-sm text-main", valueClassName)}>
        {children}
      </div>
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
  const { semanticTypes: semanticTypeList } = useCatalogTags();
  const semanticTypeTitle = getSemanticTypeTitle(
    semanticTypeId,
    semanticTypeList
  );

  return (
    <div className="flex min-w-0 items-center gap-x-1">
      <span className="min-w-0 truncate">
        {semanticTypeTitle || (
          <span className="text-control-placeholder">-</span>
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
  // Keep the last table while closing so the body stays put during the close
  // animation; the key remounts the body when another table opens.
  const stableTableRef = useRef(table);
  if (table) {
    stableTableRef.current = table;
  }

  const stableTable = stableTableRef.current;
  if (!stableTable) {
    return null;
  }

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent width="huge">
        <TableDetailSheetBody
          key={`${stableTable.database?.name ?? ""}.${stableTable.schema ?? ""}.${stableTable.tableName ?? stableTable.name}`}
          table={stableTable}
        />
      </SheetContent>
    </Sheet>
  );
}

function TableDetailSheetBody({ table }: { table: TableDetailSheetData }) {
  const { t } = useTranslation();
  const [columnSearchKeyword, setColumnSearchKeyword] = useState("");

  const filteredColumns = useMemo(() => {
    const keyword = columnSearchKeyword.trim().toLowerCase();
    if (!keyword) {
      return table.columns;
    }

    return table.columns.filter((column) =>
      column.name.toLowerCase().includes(keyword)
    );
  }, [columnSearchKeyword, table.columns]);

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
  const tagsReadonly =
    !table.tagsEditable || !table.database || !table.tableName;
  // The level every column inherits: the table's own or its containers'.
  const tableEffectiveLevel = Math.max(
    table.containerLevel ?? 0,
    getEffectiveLevel(table.tableTags)
  );
  const partitionRows = flattenPartitionRows(table.partitions ?? []);

  const handleTableTagsApply = async (update: CatalogTagsUpdate) => {
    if (!table.database || !table.tableName) {
      return;
    }

    await updateTableCatalog({
      database: table.database.name,
      schema: table.schema ?? "",
      table: table.tableName,
      tableCatalog: (current) => ({ tags: update(current.tags) }),
      notification: t("common.updated"),
    });
  };

  const handleColumnTagsApply = async (
    columnName: string,
    update: CatalogTagsUpdate,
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
      columnCatalog: (current) => ({ tags: update(current.tags) }),
      notification,
    });
  };

  return (
    <>
      <SheetHeader>
        <SheetTitle>{table.name}</SheetTitle>
      </SheetHeader>
      <SheetBody>
        <div className="grid gap-4 sm:grid-cols-3">
          {showTags && (
            <SummaryItem
              label={t("database.catalog-tags.level")}
              htmlFor={tagsReadonly ? undefined : "table-detail-level"}
              valueClassName="flex flex-wrap items-center gap-2"
            >
              <LevelTagSelect
                id="table-detail-level"
                size="md"
                tags={table.tableTags}
                readonly={tagsReadonly}
                onChange={handleTableTagsApply}
              />
              <EffectiveLevelHint
                tags={table.tableTags}
                effectiveLevel={tableEffectiveLevel}
              />
            </SummaryItem>
          )}
          {showTags &&
            customTags.map((tag) => {
              const id = `table-detail-tag-${toTestId(tag.key)}`;
              return (
                <SummaryItem
                  key={tag.key}
                  label={tag.title || tag.key}
                  htmlFor={tagsReadonly ? undefined : id}
                >
                  <CustomTagSelect
                    id={id}
                    size="md"
                    tag={tag}
                    tags={table.tableTags}
                    readonly={tagsReadonly}
                    onChange={handleTableTagsApply}
                  />
                </SummaryItem>
              );
            })}
          {table.showEngine && (
            <SummaryItem label={t("database.engine")}>
              {table.engine || "-"}
            </SummaryItem>
          )}
          <SummaryItem
            label={t("database.row-count-estimate")}
            valueClassName="tabular-nums"
          >
            {table.rowCount || "-"}
          </SummaryItem>
          <SummaryItem
            label={t("database.data-size")}
            valueClassName="tabular-nums"
          >
            {table.dataSize || "-"}
          </SummaryItem>
          {table.showIndexSize && (
            <SummaryItem
              label={t("database.index-size")}
              valueClassName="tabular-nums"
            >
              {table.indexSize || "-"}
            </SummaryItem>
          )}
          {showSummaryCollation && (
            <SummaryItem label={t("db.collation")}>
              {table.collation || "-"}
            </SummaryItem>
          )}
        </div>

        {showPartitionTables && (
          <DetailSection title={t("database.partition-tables")}>
            <div className="overflow-x-auto rounded-sm border border-block-border">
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
                      <TableCell>{partition.type || "-"}</TableCell>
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
                aria-label={t("common.filter-by-name")}
                placeholder={t("common.filter-by-name")}
                value={columnSearchKeyword}
                onChange={(event) => setColumnSearchKeyword(event.target.value)}
              />
            </div>
            <div className="overflow-x-auto rounded-sm border border-block-border">
              <Table className="min-w-full">
                <TableHeader className="bg-control-bg">
                  <TableRow className="hover:bg-control-bg">
                    <TableHead>{t("common.name")}</TableHead>
                    {showSemanticTypeColumn && (
                      <TableHead>
                        {t(
                          "settings.sensitive-data.semantic-types.table.semantic-type"
                        )}
                      </TableHead>
                    )}
                    {showTags && (
                      <TableHead>{t("database.catalog-tags.level")}</TableHead>
                    )}
                    {showTags &&
                      customTags.map((tag) => (
                        <TableHead key={tag.key}>
                          {tag.title || tag.key}
                        </TableHead>
                      ))}
                    <TableHead>{t("common.type")}</TableHead>
                    <TableHead>{t("common.default")}</TableHead>
                    <TableHead>{t("database.nullable")}</TableHead>
                    {showCharacterSetColumn && (
                      <TableHead>{t("db.character-set")}</TableHead>
                    )}
                    {showColumnCollation && (
                      <TableHead>{t("db.collation")}</TableHead>
                    )}
                    <TableHead>{t("common.comment")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody className="bg-background">
                  {filteredColumns.map((column) => (
                    <TableRow key={column.name}>
                      <TableCell className="text-main">{column.name}</TableCell>
                      {showSemanticTypeColumn && (
                        <TableCell>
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
                        </TableCell>
                      )}
                      {showTags && (
                        <TableCell>
                          <div className="flex flex-wrap items-center gap-2">
                            <LevelTagSelect
                              tags={column.tags}
                              readonly={tagsReadonly}
                              onChange={(update) =>
                                handleColumnTagsApply(
                                  column.name,
                                  update,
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
                        </TableCell>
                      )}
                      {showTags &&
                        customTags.map((tag) => (
                          <TableCell key={tag.key}>
                            <CustomTagSelect
                              tag={tag}
                              tags={column.tags}
                              readonly={tagsReadonly}
                              onChange={(update) =>
                                handleColumnTagsApply(
                                  column.name,
                                  update,
                                  t("common.updated")
                                )
                              }
                            />
                          </TableCell>
                        ))}
                      <TableCell>{column.type || "-"}</TableCell>
                      <TableCell>{column.defaultValue || "-"}</TableCell>
                      <TableCell>
                        <Checkbox
                          checked={column.nullable}
                          disabled
                          aria-label={t("database.nullable")}
                        />
                      </TableCell>
                      {showCharacterSetColumn && (
                        <TableCell>{column.characterSet || "-"}</TableCell>
                      )}
                      {showColumnCollation && (
                        <TableCell>{column.collation || "-"}</TableCell>
                      )}
                      <TableCell>{column.comment || "-"}</TableCell>
                    </TableRow>
                  ))}
                  {filteredColumns.length === 0 && (
                    <TableRow>
                      <TableCell
                        className="py-6 text-center text-control-light"
                        colSpan={
                          5 +
                          (showSemanticTypeColumn ? 1 : 0) +
                          (showTags ? 1 + customTags.length : 0) +
                          (showCharacterSetColumn ? 1 : 0) +
                          (showColumnCollation ? 1 : 0)
                        }
                      >
                        {t("common.no-data")}
                      </TableCell>
                    </TableRow>
                  )}
                </TableBody>
              </Table>
            </div>
          </DetailSection>
        )}

        {table.showIndexes && table.indexes.length > 0 && (
          <DetailSection title={t("database.indexes")}>
            {table.indexes.map((index) => (
              <div
                key={index.name}
                className="overflow-x-auto rounded-sm border border-block-border"
              >
                <div className="border-b border-block-border px-4 py-3 text-base font-medium text-main">
                  {index.name}
                </div>
                <Table className="min-w-full">
                  <TableHeader className="bg-control-bg">
                    <TableRow className="hover:bg-control-bg">
                      <TableHead>{t("database.expression")}</TableHead>
                      <TableHead>{t("database.unique")}</TableHead>
                      {showIndexVisibleColumn && (
                        <TableHead>{t("database.visible")}</TableHead>
                      )}
                      {showIndexCommentColumn && (
                        <TableHead>{t("common.comment")}</TableHead>
                      )}
                    </TableRow>
                  </TableHeader>
                  <TableBody className="bg-background">
                    <TableRow>
                      <TableCell>
                        {index.expressions.join(", ") || "-"}
                      </TableCell>
                      <TableCell>{String(index.unique)}</TableCell>
                      {showIndexVisibleColumn && (
                        <TableCell>
                          {index.visible === undefined
                            ? "-"
                            : String(index.visible)}
                        </TableCell>
                      )}
                      {showIndexCommentColumn && (
                        <TableCell>{index.comment || "-"}</TableCell>
                      )}
                    </TableRow>
                  </TableBody>
                </Table>
              </div>
            ))}
          </DetailSection>
        )}

        {showTriggers && (
          <DetailSection title={t("db.triggers")}>
            <div className="overflow-x-auto rounded-sm border border-block-border">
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
    </>
  );
}
