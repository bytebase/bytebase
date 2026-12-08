import { create } from "@bufbuild/protobuf";
import { Plus, ShieldCheck } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { FeatureAttention } from "@/components/FeatureAttention";
import { FeatureBadge } from "@/components/FeatureBadge";
import { PermissionGuard } from "@/components/PermissionGuard";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import { FeatureModal } from "@/components/ui/feature-modal";
import { Input } from "@/components/ui/input";
import { useDatabaseCatalog } from "@/hooks/useDatabaseCatalog";
import { useSemanticTypes } from "@/hooks/useSemanticTypes";
import {
  MARK_SENSITIVE_DATA_PRODUCT_INTRO,
  useProductIntro,
} from "@/lib/productIntro";
import type { MaskData, MaskDataTarget } from "@/lib/sensitive-data/types";
import {
  getMaskDataIdentifier,
  isCurrentColumnException,
} from "@/lib/sensitive-data/utils";
import { AgentPageHelpButton } from "@/modules/agent/components/AgentPageHelpButton";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import type { Permission } from "@/types";
import type {
  ColumnCatalog,
  DatabaseCatalog,
  ObjectSchema,
  TableCatalog,
} from "@/types/proto-es/v1/database_catalog_service_pb";
import { ObjectSchema_Type } from "@/types/proto-es/v1/database_catalog_service_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import {
  MaskingExemptionPolicySchema,
  PolicyType,
} from "@/types/proto-es/v1/org_policy_service_pb";
import { Setting_SettingName } from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import {
  getDatabaseProject,
  getInstanceResource,
  hasProjectPermissionV2,
  instanceV1MaskingForNoSQL,
} from "@/utils";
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

const flattenSensitiveColumnList = (catalog?: DatabaseCatalog): MaskData[] => {
  if (!catalog) {
    return [];
  }

  const result: MaskData[] = [];

  for (const schema of catalog.schemas) {
    for (const table of schema.tables) {
      if (table.kind?.case === "columns") {
        for (const column of table.kind.value.columns ?? []) {
          if (!column.semanticType && !column.classification) {
            continue;
          }
          result.push({
            schema: schema.name,
            table: table.name,
            column: column.name,
            semanticTypeId: column.semanticType,
            classificationId: column.classification,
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
            classificationId: "",
            disableClassification: true,
          }))
        );
      }

      if (table.classification) {
        result.push({
          schema: schema.name,
          table: table.name,
          column: "",
          semanticTypeId: "",
          disableSemanticType: true,
          classificationId: table.classification,
          target: table,
        });
      }
    }
  }

  return result;
};

const hasSemanticType = (
  target: MaskDataTarget
): target is ColumnCatalog | ObjectSchema => {
  return "semanticType" in target;
};

const hasClassificationType = (
  target: MaskDataTarget
): target is ColumnCatalog | TableCatalog => {
  return "classification" in target;
};

const itemKey = (item: MaskData) => {
  return getMaskDataIdentifier(item);
};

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

  const { semanticTypes } = useSemanticTypes();
  const classificationConfig = useAppStore((s) =>
    s.getProjectClassification(project.dataClassificationConfigId ?? "")
  );
  const hasSensitiveDataFeature = useAppStore((s) =>
    s.hasInstanceFeature(PlanFeature.FEATURE_DATA_MASKING, instance)
  );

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
  const [deleteAnchor, setDeleteAnchor] = useState<HTMLElement | null>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [catalogRemoved, setCatalogRemoved] = useState(false);
  const deletionRef = useRef<{
    databaseName: string;
    item: MaskData;
    catalogApplied: boolean;
  } | null>(null);

  useEffect(() => {
    const store = useAppStore.getState();
    void store.getOrFetchSettingByName(
      Setting_SettingName.SEMANTIC_TYPES,
      true
    );
    void store.getOrFetchSettingByName(
      Setting_SettingName.DATA_CLASSIFICATION,
      true
    );
  }, []);

  useEffect(() => {
    setSearchText("");
    setCheckedColumnList([]);
    setPendingFeatureAction(undefined);
    setShowMarkSensitiveDataSheet(false);
    setShowGrantAccessDialog(false);
    setPendingDeleteItem(null);
    setDeleteOpen(false);
    setCatalogRemoved(false);
    deletionRef.current = null;
  }, [database.name]);

  const classificationOptions = useMemo(
    () =>
      Object.values(classificationConfig?.classification ?? {}).map(
        (classification) => ({
          label: classification.title || classification.id,
          value: classification.id,
        })
      ),
    [classificationConfig]
  );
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

  const removeMaskingExceptions = async (sensitiveColumn: MaskData) => {
    const policy = await useAppStore
      .getState()
      .getOrFetchPolicyByParentAndType({
        parentPath: database.project,
        policyType: PolicyType.MASKING_EXEMPTION,
      });
    if (!policy) {
      return;
    }

    const exemptions = (
      policy.policy?.case === "maskingExemptionPolicy"
        ? policy.policy.value.exemptions
        : []
    ).filter(
      (exception) =>
        !isCurrentColumnException(exception, {
          database,
          maskData: sensitiveColumn,
        })
    );

    await useAppStore.getState().upsertPolicy({
      parentPath: database.project,
      policy: {
        ...policy,
        policy: {
          case: "maskingExemptionPolicy",
          value: create(MaskingExemptionPolicySchema, { exemptions }),
        },
      },
    });
  };

  const handleDelete = async (
    deletion: NonNullable<typeof deletionRef.current>
  ) => {
    const { item } = deletion;
    if (!deletion.catalogApplied) {
      const previousSemanticType = item.semanticTypeId;
      const previousClassification = item.classificationId;
      if (hasSemanticType(item.target)) {
        item.target.semanticType = "";
        item.semanticTypeId = "";
      }
      if (hasClassificationType(item.target)) {
        item.target.classification = "";
        item.classificationId = "";
      }
      try {
        await useAppStore.getState().updateDatabaseCatalog(catalog);
      } catch (error) {
        if (hasSemanticType(item.target)) {
          item.target.semanticType = previousSemanticType;
          item.semanticTypeId = previousSemanticType;
        }
        if (hasClassificationType(item.target)) {
          item.target.classification = previousClassification;
          item.classificationId = previousClassification;
        }
        throw error;
      }
      deletion.catalogApplied = true;
      setCatalogRemoved(true);
      setDeleteAnchor(searchRef.current);
    }
    await removeMaskingExceptions(item);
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
    if (!hasSemanticType(item.target)) {
      return;
    }
    item.target.semanticType = semanticTypeId;
    item.semanticTypeId = semanticTypeId;
    await useAppStore.getState().updateDatabaseCatalog(catalog);
    pushNotification({
      module: "bytebase",
      style: "SUCCESS",
      title: t("common.updated"),
    });
  };

  const handleClassificationChange = async (
    item: MaskData,
    classificationId: string
  ) => {
    if (!hasClassificationType(item.target)) {
      return;
    }
    item.target.classification = classificationId;
    item.classificationId = classificationId;
    await useAppStore.getState().updateDatabaseCatalog(catalog);
    pushNotification({
      module: "bytebase",
      style: "SUCCESS",
      title: t("common.updated"),
    });
  };

  const handleGrantAccessClick = () => {
    if (!hasSensitiveDataFeature) {
      setPendingFeatureAction("grant-access");
      return;
    }
    setShowGrantAccessDialog(true);
  };

  const handleMarkSensitiveDataClick = () => {
    if (!hasSensitiveDataFeature) {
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

  const handleDeleteConfirmed = async () => {
    const deletion = deletionRef.current;
    if (
      !deletion ||
      deletion.databaseName !== database.name ||
      !hasUpdateCatalogPermission
    )
      return false;
    await handleDelete(deletion);
    setPendingDeleteItem(null);
    setCatalogRemoved(false);
    setDeleteOpen(false);
    deletionRef.current = null;
  };

  return (
    <div className="flex flex-col gap-y-4">
      <FeatureAttention
        feature={PlanFeature.FEATURE_DATA_MASKING}
        instance={instance}
      />

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex w-full flex-wrap items-center gap-3 sm:w-auto">
          <Input
            ref={searchRef}
            value={searchText}
            onChange={(event) => setSearchText(event.target.value)}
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
              {hasSensitiveDataFeature ? (
                <Plus className="size-4" />
              ) : (
                <FeatureBadge
                  feature={PlanFeature.FEATURE_DATA_MASKING}
                  instance={instance}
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
                  {hasSensitiveDataFeature ? (
                    <ShieldCheck className="size-4" />
                  ) : (
                    <FeatureBadge
                      feature={PlanFeature.FEATURE_DATA_MASKING}
                      instance={instance}
                      clickable={false}
                    />
                  )}
                  {t("settings.sensitive-data.grant-access")}
                </Button>
              )}
            </PermissionGuard>
          )}
        </div>
      </div>

      {catalogRemoved && !deleteOpen && (
        <Alert
          variant="warning"
          description={t("settings.sensitive-data.catalog-cleanup-pending", {
            target: pendingDeleteItem
              ? [
                  pendingDeleteItem.schema,
                  pendingDeleteItem.table,
                  pendingDeleteItem.column,
                ]
                  .filter(Boolean)
                  .join(".")
              : "",
          })}
        >
          <Button appearance="outline" onClick={() => setDeleteOpen(true)}>
            {t("common.retry")}
          </Button>
        </Alert>
      )}

      <SensitiveColumnTable
        database={database}
        columnList={filteredColumnList}
        checkedColumnList={checkedColumnList}
        showSelection={!isMaskingForNoSQL}
        canEdit={hasUpdateCatalogPermission && hasSensitiveDataFeature}
        showOperation={
          hasUpdateCatalogPermission &&
          hasSensitiveDataFeature &&
          !catalogRemoved
        }
        classificationOptions={classificationOptions}
        onCheckedColumnListChange={(columnList) =>
          setCheckedColumnList(columnList)
        }
        onSemanticTypeChange={handleSemanticTypeChange}
        onClassificationChange={handleClassificationChange}
        onDelete={(item, anchor) => {
          deletionRef.current = {
            databaseName: database.name,
            item: { ...item },
            catalogApplied: false,
          };
          setDeleteAnchor(anchor);
          setPendingDeleteItem({ ...item });
          setCatalogRemoved(false);
          setDeleteOpen(true);
        }}
      />

      <FeatureModal
        open={!!pendingFeatureAction}
        feature={PlanFeature.FEATURE_DATA_MASKING}
        instance={instance}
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
        instance={instance}
        onDismiss={closeGrantAccessDialog}
      />

      <ConfirmationPopover
        anchor={deleteAnchor}
        open={deleteOpen}
        onOpenChange={(open) => {
          if (!open) {
            setDeleteOpen(false);
            if (!deletionRef.current?.catalogApplied) {
              setPendingDeleteItem(null);
              deletionRef.current = null;
            }
          }
        }}
        title={t("settings.sensitive-data.remove-sensitive-column-tips")}
        description={
          catalogRemoved
            ? t("settings.sensitive-data.catalog-cleanup-pending", {
                target: pendingDeleteItem
                  ? [
                      pendingDeleteItem.schema,
                      pendingDeleteItem.table,
                      pendingDeleteItem.column,
                    ]
                      .filter(Boolean)
                      .join(".")
                  : "",
              })
            : t("settings.sensitive-data.remove-sensitive-column-scope", {
                target: pendingDeleteItem
                  ? [
                      pendingDeleteItem.schema,
                      pendingDeleteItem.table,
                      pendingDeleteItem.column,
                    ]
                      .filter(Boolean)
                      .join(".")
                  : "",
              })
        }
        confirmLabel={t(catalogRemoved ? "common.retry" : "common.delete")}
        onConfirm={handleDeleteConfirmed}
      />
    </div>
  );
}
