import { ConnectError } from "@connectrpc/connect";
import { Loader2, Plus, ShieldCheck } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { FeatureAttention } from "@/components/FeatureAttention";
import { FeatureBadge } from "@/components/FeatureBadge";
import { PermissionGuard } from "@/components/PermissionGuard";
import { Alert } from "@/components/ui/alert";
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { FeatureModal } from "@/components/ui/feature-modal";
import { FormField, FormLabel } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { useCatalogTags } from "@/hooks/useCatalogTags";
import { useDatabaseCatalog } from "@/hooks/useDatabaseCatalog";
import {
  mutateDatabaseCatalog,
  updateDatabaseTags,
} from "@/lib/column-data-table/utils";
import {
  MARK_SENSITIVE_DATA_PRODUCT_INTRO,
  useProductIntro,
} from "@/lib/productIntro";
import {
  type CatalogTags,
  getEffectiveLevel,
  getLevelTag,
  getSemanticTypeTag,
  withLevelTag,
  withSemanticTypeTag,
} from "@/lib/sensitive-data/catalogTags";
import type { MaskData } from "@/lib/sensitive-data/types";
import { getMaskDataIdentifier } from "@/lib/sensitive-data/utils";
import { AgentPageHelpButton } from "@/modules/agent/components/AgentPageHelpButton";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import type { Permission } from "@/types";
import type {
  DatabaseCatalog,
  ObjectSchema,
} from "@/types/proto-es/v1/database_catalog_service_pb";
import { ObjectSchema_Type } from "@/types/proto-es/v1/database_catalog_service_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import {
  getDatabaseProject,
  getInstanceResource,
  hasProjectPermissionV2,
  instanceV1MaskingForNoSQL,
} from "@/utils";
import {
  type CatalogTagsUpdate,
  CustomTagSelect,
  LevelTagSelect,
  useCatalogTagFeature,
} from "../catalog/CatalogTagControls";
import { GrantAccessDialog } from "../catalog/GrantAccessDialog";
import { MarkSensitiveDataSheet } from "../catalog/MarkSensitiveDataSheet";
import { SensitiveColumnTable } from "../catalog/SensitiveColumnTable";

const GRANT_ACCESS_PERMISSIONS: Permission[] = [
  "bb.policies.createMaskingExemptionPolicy",
  "bb.policies.updateMaskingExemptionPolicy",
  "bb.databaseCatalogs.get",
];

const flattenObjectSchema = (
  parentPath: string,
  objectSchema: ObjectSchema
): {
  column: string;
  semanticTypeId: string;
  target: ObjectSchema;
}[] => {
  switch (objectSchema.type) {
    case ObjectSchema_Type.OBJECT: {
      const result: {
        column: string;
        semanticTypeId: string;
        target: ObjectSchema;
      }[] = [];
      if (objectSchema.kind?.case === "structKind") {
        for (const [key, schema] of Object.entries(
          objectSchema.kind.value.properties ?? {}
        )) {
          result.push(
            ...flattenObjectSchema(
              [parentPath, key].filter((item) => item).join("."),
              schema
            )
          );
        }
      }
      return result;
    }
    case ObjectSchema_Type.ARRAY:
      if (
        objectSchema.kind?.case === "arrayKind" &&
        objectSchema.kind.value.kind
      ) {
        return flattenObjectSchema(parentPath, objectSchema.kind.value.kind);
      }
      return [];
    default:
      return [
        {
          column: parentPath,
          semanticTypeId: objectSchema.semanticType,
          target: objectSchema,
        },
      ];
  }
};

// Lists the catalog objects that carry a semantic type or a level: tagged
// columns, tagged tables, and the leaf fields of document schemas.
const flattenSensitiveColumnList = (catalog?: DatabaseCatalog): MaskData[] => {
  if (!catalog) {
    return [];
  }

  const result: MaskData[] = [];

  for (const schema of catalog.schemas) {
    for (const table of schema.tables) {
      if (table.kind?.case === "columns") {
        for (const column of table.kind.value.columns ?? []) {
          const semanticTypeId = getSemanticTypeTag(column.tags);
          const level = getLevelTag(column.tags);
          if (!semanticTypeId && !level) {
            continue;
          }
          result.push({
            schema: schema.name,
            table: table.name,
            column: column.name,
            semanticTypeId,
            level,
            target: column,
          });
        }
      }

      if (table.kind?.case === "objectSchema") {
        const flattened = flattenObjectSchema("", table.kind.value);
        result.push(
          ...flattened.map((item) => ({
            ...item,
            schema: schema.name,
            table: table.name,
            level: 0,
            disableLevel: true,
          }))
        );
      }

      const tableLevel = getLevelTag(table.tags);
      if (tableLevel) {
        result.push({
          schema: schema.name,
          table: table.name,
          column: "",
          semanticTypeId: "",
          disableSemanticType: true,
          level: tableLevel,
          target: table,
        });
      }
    }
  }

  return result;
};

const itemKey = (item: MaskData) => {
  return getMaskDataIdentifier(item);
};

// Applies change to the item's target in the latest stored catalog.
const updateItemTarget = (
  database: string,
  item: MaskData,
  change: {
    semanticTypeId?: string;
    level?: number;
  }
) =>
  mutateDatabaseCatalog(database, (pending) => {
    const target = flattenSensitiveColumnList(pending).find(
      (candidate) => itemKey(candidate) === itemKey(item)
    )?.target;
    if (!target) {
      return false;
    }
    if ("tags" in target) {
      let tags: CatalogTags = target.tags;
      if (change.semanticTypeId !== undefined && !item.disableSemanticType) {
        tags = withSemanticTypeTag(tags, change.semanticTypeId);
      }
      if (change.level !== undefined) {
        tags = withLevelTag(tags, change.level);
      }
      target.tags = tags;
    } else if (change.semanticTypeId !== undefined) {
      target.semanticType = change.semanticTypeId;
    }
  });

export function DatabaseCatalogPanel({ database }: { database: Database }) {
  const { t } = useTranslation();

  const catalog = useDatabaseCatalog(database.name, false);
  const project = getDatabaseProject(database);
  const instance = getInstanceResource(database);
  const isMaskingForNoSQL = instanceV1MaskingForNoSQL(instance);
  const hasUpdateCatalogPermission = hasProjectPermissionV2(
    project,
    "bb.databaseCatalogs.update"
  );
  const hasGrantAccessPermission = GRANT_ACCESS_PERMISSIONS.every(
    (permission) => hasProjectPermissionV2(project, permission)
  );
  useProductIntro({
    id: MARK_SENSITIVE_DATA_PRODUCT_INTRO,
    title: t("workspace-setup-guide.intro.mark-sensitive-data-title"),
    description: t(
      "workspace-setup-guide.intro.mark-sensitive-data-description"
    ),
    disabled: !hasUpdateCatalogPermission || isMaskingForNoSQL,
  });

  const { semanticTypes, customTags } = useCatalogTags();
  const hasTagFeature = useCatalogTagFeature();
  const hasMaskingFeature = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_DATA_MASKING)
  );
  const canEditTags = hasUpdateCatalogPermission && hasTagFeature;

  const [searchText, setSearchText] = useState("");
  const [checkedColumnList, setCheckedColumnList] = useState<MaskData[]>([]);
  const [pendingFeatureAction, setPendingFeatureAction] = useState<
    "mark-sensitive-data" | "grant-access"
  >();
  const [showMarkSensitiveDataSheet, setShowMarkSensitiveDataSheet] =
    useState(false);
  const [showGrantAccessDialog, setShowGrantAccessDialog] = useState(false);
  const [pendingDeleteItem, setPendingDeleteItem] = useState<MaskData | null>(
    null
  );
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState("");

  useEffect(() => {
    setSearchText("");
    setCheckedColumnList([]);
    setPendingFeatureAction(undefined);
    setShowMarkSensitiveDataSheet(false);
    setShowGrantAccessDialog(false);
    setPendingDeleteItem(null);
    setDeleteError("");
  }, [database.name]);

  const columnList = useMemo(
    () => flattenSensitiveColumnList(catalog),
    [catalog]
  );
  const filteredColumnList = useMemo(() => {
    const keyword = searchText.trim().toLowerCase();
    if (!keyword) {
      return columnList;
    }
    return columnList.filter((item) => {
      return (
        item.schema.toLowerCase().includes(keyword) ||
        item.table.toLowerCase().includes(keyword) ||
        item.column.toLowerCase().includes(keyword)
      );
    });
  }, [columnList, searchText]);
  const grantAccessColumnList = useMemo(
    () =>
      checkedColumnList.map((maskData) => ({
        database,
        maskData,
      })),
    [checkedColumnList, database]
  );
  const openGrantAccessDialog =
    showGrantAccessDialog && checkedColumnList.length > 0;

  const getItemEffectiveLevel = (item: MaskData) => {
    if (!catalog || item.disableLevel) {
      return 0;
    }
    const schema = catalog.schemas.find((s) => s.name === item.schema);
    const table = schema?.tables.find((t) => t.name === item.table);
    return Math.max(
      item.level,
      getEffectiveLevel(catalog.tags, schema?.tags, table?.tags)
    );
  };

  const handleDelete = async (item: MaskData) => {
    await updateItemTarget(database.name, item, {
      semanticTypeId: "",
      level: 0,
    });
    setCheckedColumnList((current) =>
      current.filter(
        (selectedColumn) => itemKey(selectedColumn) !== itemKey(item)
      )
    );
    pushNotification({
      module: "bytebase",
      style: "SUCCESS",
      title: t("common.removed"),
    });
  };

  const handleSemanticTypeChange = async (
    item: MaskData,
    semanticTypeId: string
  ) => {
    await updateItemTarget(database.name, item, { semanticTypeId });
    pushNotification({
      module: "bytebase",
      style: "SUCCESS",
      title: t("common.updated"),
    });
  };

  const handleLevelChange = async (item: MaskData, level: number) => {
    await updateItemTarget(database.name, item, { level });
    pushNotification({
      module: "bytebase",
      style: "SUCCESS",
      title: t("common.updated"),
    });
  };

  const handleDatabaseTagsChange = async (update: CatalogTagsUpdate) => {
    await updateDatabaseTags({
      database: database.name,
      tags: update,
      notification: t("common.updated"),
    });
  };

  const handleGrantAccessClick = () => {
    if (!hasMaskingFeature) {
      setPendingFeatureAction("grant-access");
      return;
    }
    setShowGrantAccessDialog(true);
  };

  const handleMarkSensitiveDataClick = () => {
    if (!hasTagFeature) {
      setPendingFeatureAction("mark-sensitive-data");
      return;
    }
    setShowMarkSensitiveDataSheet(true);
  };

  const closeGrantAccessDialog = () => {
    setShowGrantAccessDialog(false);
    setCheckedColumnList([]);
  };

  const handleFeatureUnlocked = () => {
    const action = pendingFeatureAction;
    setPendingFeatureAction(undefined);
    if (action === "mark-sensitive-data") {
      setShowMarkSensitiveDataSheet(true);
    } else if (action === "grant-access") {
      setShowGrantAccessDialog(true);
    }
  };

  const closeDeleteDialog = () => {
    if (deleting) {
      return;
    }
    setPendingDeleteItem(null);
    setDeleteError("");
  };

  const handleDeleteConfirmed = async () => {
    if (!pendingDeleteItem || deleting) {
      return;
    }
    setDeleting(true);
    setDeleteError("");
    try {
      await handleDelete(pendingDeleteItem);
      setPendingDeleteItem(null);
    } catch (error) {
      setDeleteError(ConnectError.from(error).rawMessage);
    } finally {
      setDeleting(false);
    }
  };

  return (
    <div className="flex flex-col gap-y-4">
      <FeatureAttention feature={PlanFeature.FEATURE_DATA_CLASSIFICATION} />

      <section
        aria-labelledby="database-catalog-tags-title"
        className="flex flex-col gap-y-4"
      >
        <div className="flex flex-col gap-y-2">
          <h3
            id="database-catalog-tags-title"
            className="text-base font-semibold text-main"
          >
            {t("database.catalog-tags.database-tags")}
          </h3>
          <p className="text-sm text-control-light">
            {t("database.catalog-tags.database-tags-description")}
          </p>
        </div>
        <div className="flex flex-wrap items-start gap-4">
          <FormField>
            <FormLabel htmlFor="database-catalog-level">
              {t("database.catalog-tags.level")}
            </FormLabel>
            <LevelTagSelect
              id="database-catalog-level"
              size="md"
              tags={catalog?.tags}
              readonly={!canEditTags}
              onChange={handleDatabaseTagsChange}
            />
          </FormField>
          {customTags.map((tag) => {
            const id = `database-catalog-tag-${tag.key}`;
            return (
              <FormField key={tag.key}>
                <FormLabel htmlFor={id}>{tag.title || tag.key}</FormLabel>
                <CustomTagSelect
                  id={id}
                  size="md"
                  tag={tag}
                  tags={catalog?.tags}
                  readonly={!canEditTags}
                  onChange={handleDatabaseTagsChange}
                />
              </FormField>
            );
          })}
        </div>
      </section>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex w-full flex-wrap items-center gap-3 sm:w-auto">
          <Input
            value={searchText}
            onChange={(event) => setSearchText(event.target.value)}
            aria-label={t("common.search")}
            placeholder={t("common.search")}
            className="w-full max-w-sm"
          />
        </div>

        <div className="flex w-full flex-col items-stretch gap-2 sm:w-auto sm:flex-row">
          <AgentPageHelpButton className="w-full sm:w-auto" />
          {hasUpdateCatalogPermission && !isMaskingForNoSQL && (
            <Button
              type="button"
              className="w-full sm:w-auto"
              data-product-intro-target={MARK_SENSITIVE_DATA_PRODUCT_INTRO}
              onClick={handleMarkSensitiveDataClick}
            >
              {hasTagFeature ? (
                <Plus className="size-4" />
              ) : (
                <FeatureBadge
                  feature={PlanFeature.FEATURE_DATA_CLASSIFICATION}
                  clickable={false}
                  className="inline-flex text-accent-text"
                />
              )}
              {t("settings.sensitive-data.mark-sensitive-data")}
            </Button>
          )}

          {!isMaskingForNoSQL && (
            <PermissionGuard
              permissions={GRANT_ACCESS_PERMISSIONS}
              project={project}
            >
              {({ disabled }) => (
                <Button
                  type="button"
                  appearance="outline"
                  className="w-full sm:w-auto"
                  disabled={
                    disabled ||
                    !hasGrantAccessPermission ||
                    checkedColumnList.length === 0
                  }
                  onClick={handleGrantAccessClick}
                >
                  {hasMaskingFeature ? (
                    <ShieldCheck className="size-4" />
                  ) : (
                    <FeatureBadge
                      feature={PlanFeature.FEATURE_DATA_MASKING}
                      clickable={false}
                    />
                  )}
                  {checkedColumnList.length > 0
                    ? t("settings.sensitive-data.grant-access-count", {
                        count: checkedColumnList.length,
                      })
                    : t("settings.sensitive-data.grant-access")}
                </Button>
              )}
            </PermissionGuard>
          )}
        </div>
      </div>

      <SensitiveColumnTable
        database={database}
        columnList={filteredColumnList}
        checkedColumnList={checkedColumnList}
        showSelection={!isMaskingForNoSQL}
        canEdit={canEditTags}
        showOperation={canEditTags}
        getEffectiveLevel={getItemEffectiveLevel}
        onCheckedColumnListChange={(columnList) =>
          setCheckedColumnList(columnList)
        }
        onSemanticTypeChange={handleSemanticTypeChange}
        onLevelChange={handleLevelChange}
        onDelete={(item) => setPendingDeleteItem(item)}
      />

      <FeatureModal
        open={!!pendingFeatureAction}
        feature={
          pendingFeatureAction === "grant-access"
            ? PlanFeature.FEATURE_DATA_MASKING
            : PlanFeature.FEATURE_DATA_CLASSIFICATION
        }
        onOpenChange={(open) => {
          if (!open) setPendingFeatureAction(undefined);
        }}
        onFeatureUnlocked={handleFeatureUnlocked}
      />

      <MarkSensitiveDataSheet
        database={database}
        open={showMarkSensitiveDataSheet}
        semanticTypeList={semanticTypes}
        onOpenChange={setShowMarkSensitiveDataSheet}
      />

      <GrantAccessDialog
        open={openGrantAccessDialog}
        projectName={database.project}
        columnList={grantAccessColumnList}
        onDismiss={closeGrantAccessDialog}
      />

      <AlertDialog
        open={pendingDeleteItem !== null}
        onOpenChange={(open) => {
          if (!open) {
            closeDeleteDialog();
          }
        }}
      >
        <AlertDialogContent>
          <AlertDialogTitle>{t("common.warning")}</AlertDialogTitle>
          <AlertDialogDescription>
            {t("settings.sensitive-data.remove-sensitive-column-tips")}
          </AlertDialogDescription>
          <div className="mt-4 flex flex-col gap-2 text-sm text-main">
            {pendingDeleteItem ? (
              <div className="rounded-xs border border-control-border px-3 py-2">
                {pendingDeleteItem.schema
                  ? `${pendingDeleteItem.schema}.${pendingDeleteItem.table}`
                  : pendingDeleteItem.table}
                {pendingDeleteItem.column ? `.${pendingDeleteItem.column}` : ""}
              </div>
            ) : null}
          </div>
          {deleteError && (
            <Alert variant="error" className="mt-4">
              {deleteError}
            </Alert>
          )}
          <AlertDialogFooter>
            <Button
              type="button"
              appearance="outline"
              disabled={deleting}
              onClick={closeDeleteDialog}
            >
              {t("common.cancel")}
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={deleting}
              onClick={() => void handleDeleteConfirmed()}
            >
              {deleting && <Loader2 className="size-4 animate-spin" />}
              {t("common.delete")}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
