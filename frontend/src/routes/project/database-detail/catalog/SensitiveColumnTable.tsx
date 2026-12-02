import { Trash2 } from "lucide-react";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { RouterLink } from "@/components/RouterLink";
import { SemanticTypeSelect } from "@/components/SemanticTypeSelect";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { getLevelTag, withLevelTag } from "@/lib/sensitive-data/catalogTags";
import type { MaskData } from "@/lib/sensitive-data/types";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { autoDatabaseRoute } from "@/utils";
import { EffectiveLevelHint, LevelTagSelect } from "./CatalogTagControls";

function itemKey(item: MaskData) {
  const parts = [];
  if (item.schema) {
    parts.push(item.schema);
  }
  parts.push(item.table, item.column);
  return parts.join("::");
}

export function SensitiveColumnTable({
  database,
  columnList,
  checkedColumnList,
  showSelection,
  canEdit,
  showOperation,
  getEffectiveLevel,
  onCheckedColumnListChange,
  onSemanticTypeChange,
  onLevelChange,
  onDelete,
}: {
  database: Database;
  columnList: MaskData[];
  checkedColumnList: MaskData[];
  showSelection: boolean;
  canEdit: boolean;
  showOperation: boolean;
  // The highest level across the item and its containers.
  getEffectiveLevel: (item: MaskData) => number;
  onCheckedColumnListChange: (columnList: MaskData[]) => void;
  onSemanticTypeChange: (
    item: MaskData,
    semanticTypeId: string
  ) => void | Promise<void>;
  onLevelChange: (item: MaskData, level: number) => void | Promise<void>;
  onDelete: (item: MaskData) => void;
}) {
  const { t } = useTranslation();
  const checkedKeySet = useMemo(
    () => new Set(checkedColumnList.map(itemKey)),
    [checkedColumnList]
  );
  const showSelectionColumn = showSelection && columnList.length > 0;
  const visibleSelectedCount = useMemo(
    () => columnList.filter((item) => checkedKeySet.has(itemKey(item))).length,
    [columnList, checkedKeySet]
  );
  const allSelected =
    columnList.length > 0 && visibleSelectedCount === columnList.length;
  const someSelected =
    visibleSelectedCount > 0 && visibleSelectedCount < columnList.length;

  const toggleSelection = (item: MaskData) => {
    const key = itemKey(item);
    if (checkedKeySet.has(key)) {
      onCheckedColumnListChange(
        checkedColumnList.filter(
          (selectedItem) => itemKey(selectedItem) !== key
        )
      );
      return;
    }
    onCheckedColumnListChange([...checkedColumnList, item]);
  };

  const toggleSelectAll = () => {
    if (allSelected) {
      const visibleKeySet = new Set(columnList.map(itemKey));
      onCheckedColumnListChange(
        checkedColumnList.filter((item) => !visibleKeySet.has(itemKey(item)))
      );
      return;
    }
    const next = [...checkedColumnList];
    for (const item of columnList) {
      if (!checkedKeySet.has(itemKey(item))) {
        next.push(item);
      }
    }
    onCheckedColumnListChange(next);
  };

  return (
    <div className="overflow-x-auto rounded-sm border border-block-border">
      <Table className="min-w-full">
        <TableHeader className="bg-control-bg">
          <TableRow className="hover:bg-control-bg">
            {showSelectionColumn && (
              <TableHead className="w-12">
                <Checkbox
                  aria-label={t("common.select-all")}
                  checked={someSelected ? "indeterminate" : allSelected}
                  onCheckedChange={toggleSelectAll}
                  onClick={(event) => event.stopPropagation()}
                />
              </TableHead>
            )}
            <TableHead>{t("common.table")}</TableHead>
            <TableHead>{t("database.column")}</TableHead>
            <TableHead>
              {t("settings.sensitive-data.semantic-types.table.semantic-type")}
            </TableHead>
            <TableHead>{t("database.catalog-tags.level")}</TableHead>
            {showOperation && (
              <TableHead className="w-16">{t("common.operation")}</TableHead>
            )}
          </TableRow>
        </TableHeader>
        <TableBody className="bg-background">
          {columnList.length === 0 ? (
            <TableRow>
              <TableCell
                className="py-6 text-center text-control-light"
                colSpan={
                  (showSelectionColumn ? 1 : 0) + 4 + (showOperation ? 1 : 0)
                }
              >
                {t("common.no-data")}
              </TableCell>
            </TableRow>
          ) : (
            columnList.map((item) => {
              const key = itemKey(item);
              const databaseRoute = autoDatabaseRoute(database);
              const isChecked = checkedKeySet.has(key);
              const semanticTypeDisabled =
                !canEdit || !!item.disableSemanticType;
              const levelTags = withLevelTag({}, item.level);
              const itemName = [item.schema, item.table, item.column]
                .filter(Boolean)
                .join(".");

              return (
                <TableRow
                  key={key}
                  data-state={isChecked ? "selected" : undefined}
                >
                  {showSelectionColumn && (
                    <TableCell className="w-12">
                      <Checkbox
                        aria-label={t("settings.sensitive-data.select-item", {
                          name: itemName,
                        })}
                        checked={isChecked}
                        onCheckedChange={() => toggleSelection(item)}
                        onClick={(event) => event.stopPropagation()}
                      />
                    </TableCell>
                  )}
                  <TableCell className="text-main">
                    <RouterLink
                      className="normal-link"
                      to={{
                        ...databaseRoute,
                        query: {
                          ...databaseRoute.query,
                          schema: item.schema,
                          table: item.table,
                        },
                        hash: "overview",
                      }}
                    >
                      {item.schema
                        ? `${item.schema}.${item.table}`
                        : item.table}
                    </RouterLink>
                  </TableCell>
                  <TableCell className="text-main">
                    {item.column || t("common.empty")}
                  </TableCell>
                  <TableCell>
                    <SemanticTypeSelect
                      aria-label={t(
                        "settings.sensitive-data.semantic-types.table.semantic-type"
                      )}
                      size="sm"
                      value={item.semanticTypeId}
                      disabled={semanticTypeDisabled}
                      emptyLabel={t("common.empty")}
                      className="w-full"
                      onValueChange={(semanticTypeId) =>
                        void onSemanticTypeChange(item, semanticTypeId)
                      }
                    />
                  </TableCell>
                  <TableCell>
                    {item.disableLevel ? (
                      <span className="text-control-placeholder">-</span>
                    ) : (
                      <div className="flex flex-wrap items-center gap-2">
                        <LevelTagSelect
                          tags={levelTags}
                          readonly={!canEdit}
                          onChange={(update) =>
                            onLevelChange(item, getLevelTag(update(levelTags)))
                          }
                        />
                        <EffectiveLevelHint
                          tags={levelTags}
                          effectiveLevel={getEffectiveLevel(item)}
                        />
                      </div>
                    )}
                  </TableCell>
                  {showOperation && (
                    <TableCell className="w-16">
                      <Button
                        type="button"
                        appearance="secondary"
                        size="sm"
                        onClick={() => onDelete(item)}
                        title={t(
                          "settings.sensitive-data.remove-sensitive-column-tips"
                        )}
                        aria-label={t(
                          "settings.sensitive-data.remove-sensitive-column-tips"
                        )}
                      >
                        <Trash2 className="size-4" />
                      </Button>
                    </TableCell>
                  )}
                </TableRow>
              );
            })
          )}
        </TableBody>
      </Table>
    </div>
  );
}
