import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { WORKSPACE_ROUTE_GLOBAL_MASKING } from "@/app/router/handles";
import { RouterLink } from "@/components/RouterLink";
import { SemanticTypeSelect } from "@/components/SemanticTypeSelect";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button, buttonVariants } from "@/components/ui/button";
import { FormField, FormFieldGroup, FormLabel } from "@/components/ui/form";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { useAppDatabaseMetadata } from "@/hooks/useAppDatabaseMetadata";
import { updateColumnCatalog } from "@/lib/column-data-table/utils";
import { hasSemanticTypeMaskingRule } from "@/lib/sensitive-data/components-utils";
import { useAppStore } from "@/stores/app";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import {
  type Policy,
  PolicyType,
} from "@/types/proto-es/v1/org_policy_service_pb";
import type { SemanticTypeSetting_SemanticType } from "@/types/proto-es/v1/setting_service_pb";
import {
  DEFAULT_SEMANTIC_TYPE_ID,
  getSemanticTypeListWithBuiltins,
  isLegacyBuiltinSemanticTypeId,
  LEGACY_DEFAULT_SEMANTIC_TYPE_ID,
} from "@/types/semanticTypes";
import { hasWorkspacePermissionV2 } from "@/utils";

const PRESERVE_LEGACY_DEFAULT_IDS = [LEGACY_DEFAULT_SEMANTIC_TYPE_ID] as const;

interface MarkSensitiveDataSheetProps {
  database: Database;
  open: boolean;
  semanticTypeList: SemanticTypeSetting_SemanticType[];
  onOpenChange: (open: boolean) => void;
}

export function MarkSensitiveDataSheet({
  database,
  open,
  semanticTypeList,
  onOpenChange,
}: MarkSensitiveDataSheetProps) {
  const { t } = useTranslation();
  const metadata = useAppDatabaseMetadata(database.name, { autoFetch: open });
  const canReadMaskingPolicy = hasWorkspacePermissionV2(
    "bb.policies.getMaskingRulePolicy"
  );
  const [schemaIndex, setSchemaIndex] = useState("0");
  const [tableIndex, setTableIndex] = useState("");
  const [columnNames, setColumnNames] = useState<string[]>([]);
  const [semanticTypeId, setSemanticTypeId] = useState(
    DEFAULT_SEMANTIC_TYPE_ID
  );
  const [missingSemanticTypeRule, setMissingSemanticTypeRule] = useState(false);
  const userSelectedSemanticTypeRef = useRef(false);
  const [saving, setSaving] = useState(false);

  const allSemanticTypes = useMemo(
    () => getSemanticTypeListWithBuiltins(semanticTypeList, t),
    [semanticTypeList, t]
  );
  const selectedSemanticType = useMemo(
    () => allSemanticTypes.find((type) => type.id === semanticTypeId),
    [allSemanticTypes, semanticTypeId]
  );
  const selectedHasEmbeddedAlgorithm =
    isLegacyBuiltinSemanticTypeId(semanticTypeId) ||
    Boolean(selectedSemanticType?.algorithm?.mask?.case);
  const showUnmaskedWarning =
    missingSemanticTypeRule &&
    Boolean(semanticTypeId) &&
    !selectedHasEmbeddedAlgorithm;

  const selectedSchema =
    schemaIndex === "" ? undefined : metadata.schemas[Number(schemaIndex)];
  const selectedTable =
    tableIndex === "" ? undefined : selectedSchema?.tables[Number(tableIndex)];
  const canSave =
    !!selectedSchema &&
    !!selectedTable &&
    columnNames.length > 0 &&
    !!semanticTypeId &&
    !saving;

  useEffect(() => {
    if (!open) {
      setSchemaIndex("0");
      setTableIndex("");
      setColumnNames([]);
      setSemanticTypeId(DEFAULT_SEMANTIC_TYPE_ID);
      setMissingSemanticTypeRule(false);
      userSelectedSemanticTypeRef.current = false;
      setSaving(false);
      return;
    }

    if (!canReadMaskingPolicy) {
      setMissingSemanticTypeRule(false);
      return;
    }

    const appState = useAppStore.getState();
    const workspaceName = appState.workspaceResourceName?.();
    const fetchPolicy = appState.fetchPolicyByParentAndType;
    if (!workspaceName || !fetchPolicy) {
      setMissingSemanticTypeRule(false);
      return;
    }

    let cancelled = false;
    const applyPolicy = (policy: Policy | null | undefined) => {
      if (cancelled) return;
      if (policy === undefined) {
        setMissingSemanticTypeRule(false);
        return;
      }
      const rules =
        policy?.policy?.case === "maskingRulePolicy"
          ? policy.policy.value.rules
          : [];
      const unmigrated = !hasSemanticTypeMaskingRule(rules);
      setMissingSemanticTypeRule(unmigrated);
      if (!userSelectedSemanticTypeRef.current) {
        setSemanticTypeId(
          unmigrated
            ? LEGACY_DEFAULT_SEMANTIC_TYPE_ID
            : DEFAULT_SEMANTIC_TYPE_ID
        );
      }
    };

    const cached = appState.getPolicyByParentAndType?.({
      parentPath: workspaceName,
      policyType: PolicyType.MASKING_RULE,
    });
    if (cached !== undefined) {
      applyPolicy(cached);
    }

    void fetchPolicy({
      parentPath: workspaceName,
      policyType: PolicyType.MASKING_RULE,
    })
      .then(applyPolicy)
      .catch(() => {
        if (!cancelled) {
          setMissingSemanticTypeRule(false);
        }
      });

    return () => {
      cancelled = true;
    };
  }, [canReadMaskingPolicy, database.name, open]);

  const handleSave = async () => {
    if (!canSave || !selectedSchema || !selectedTable) {
      return;
    }

    setSaving(true);
    try {
      await updateColumnCatalog({
        database: database.name,
        schema: selectedSchema.name,
        table: selectedTable.name,
        column: columnNames,
        columnCatalog: {
          semanticType: semanticTypeId,
        },
        notification: t("common.updated"),
      });
      onOpenChange(false);
    } finally {
      setSaving(false);
    }
  };

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent width="standard">
        <SheetHeader>
          <SheetTitle>
            {t("settings.sensitive-data.mark-sensitive-data")}
          </SheetTitle>
          <SheetDescription>
            {t("settings.sensitive-data.mark-sensitive-data-description")}
          </SheetDescription>
        </SheetHeader>
        <SheetBody>
          <FormFieldGroup>
            <FormField>
              <FormLabel htmlFor="mark-sensitive-data-schema">
                {t("common.schema")}
              </FormLabel>
              <Select
                value={schemaIndex}
                onValueChange={(value) => {
                  setSchemaIndex(value ?? "");
                  setTableIndex("");
                  setColumnNames([]);
                }}
              >
                <SelectTrigger
                  id="mark-sensitive-data-schema"
                  className="w-full"
                >
                  <SelectValue>
                    {selectedSchema
                      ? selectedSchema.name || t("database.schema.unspecified")
                      : t("common.select")}
                  </SelectValue>
                </SelectTrigger>
                <SelectContent>
                  {metadata.schemas.map((schema, index) => (
                    <SelectItem
                      key={`${schema.name}-${index}`}
                      value={`${index}`}
                    >
                      {schema.name || t("database.schema.unspecified")}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </FormField>

            <FormField>
              <FormLabel htmlFor="mark-sensitive-data-table">
                {t("common.table")}
              </FormLabel>
              <Select
                value={tableIndex}
                disabled={!selectedSchema}
                onValueChange={(value) => {
                  setTableIndex(value ?? "");
                  setColumnNames([]);
                }}
              >
                <SelectTrigger
                  id="mark-sensitive-data-table"
                  className="w-full"
                >
                  <SelectValue>
                    {selectedTable?.name || t("common.select")}
                  </SelectValue>
                </SelectTrigger>
                <SelectContent>
                  {selectedSchema?.tables.map((table, index) => (
                    <SelectItem
                      key={`${table.name}-${index}`}
                      value={`${index}`}
                    >
                      {table.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </FormField>

            <FormField>
              <FormLabel
                id="mark-sensitive-data-column-label"
                htmlFor="mark-sensitive-data-column"
              >
                {t("settings.sensitive-data.columns-to-mask")}
              </FormLabel>
              <Select
                multiple
                value={columnNames}
                disabled={!selectedTable}
                onValueChange={setColumnNames}
              >
                <SelectTrigger
                  id="mark-sensitive-data-column"
                  aria-labelledby="mark-sensitive-data-column-label"
                  className="w-full"
                >
                  <SelectValue placeholder={t("common.select")} />
                </SelectTrigger>
                <SelectContent>
                  {selectedTable?.columns.map((column) => (
                    <SelectItem key={column.name} value={column.name}>
                      {column.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </FormField>

            <FormField
              title={
                <FormLabel htmlFor="mark-sensitive-data-semantic-type">
                  {t(
                    "settings.sensitive-data.semantic-types.table.semantic-type"
                  )}
                </FormLabel>
              }
              description={t(
                "settings.sensitive-data.semantic-type-description"
              )}
            >
              <SemanticTypeSelect
                value={semanticTypeId}
                onValueChange={(nextValue) => {
                  userSelectedSemanticTypeRef.current = true;
                  setSemanticTypeId(nextValue);
                }}
                preserveLegacyIds={
                  missingSemanticTypeRule
                    ? PRESERVE_LEGACY_DEFAULT_IDS
                    : undefined
                }
                id="mark-sensitive-data-semantic-type"
                aria-label={t(
                  "settings.sensitive-data.semantic-types.table.semantic-type"
                )}
                className="w-full"
                semanticTypeList={semanticTypeList}
              />
              {showUnmaskedWarning && (
                <Alert
                  variant="warning"
                  description={t(
                    "settings.sensitive-data.unmasked-semantic-type-warning"
                  )}
                  actions={
                    canReadMaskingPolicy ? (
                      <AlertActions>
                        <RouterLink
                          to={{ name: WORKSPACE_ROUTE_GLOBAL_MASKING }}
                          className={buttonVariants({
                            appearance: "link",
                            size: "sm",
                            className:
                              "h-auto min-h-7 min-w-0 max-w-full justify-start py-1 text-left whitespace-normal wrap-anywhere",
                          })}
                          onClick={() => onOpenChange(false)}
                        >
                          {t(
                            "settings.sensitive-data.open-global-masking-rules"
                          )}
                        </RouterLink>
                      </AlertActions>
                    ) : undefined
                  }
                />
              )}
            </FormField>
          </FormFieldGroup>
        </SheetBody>
        <SheetFooter>
          <Button
            type="button"
            appearance="outline"
            onClick={() => onOpenChange(false)}
          >
            {t("common.cancel")}
          </Button>
          <Button type="button" disabled={!canSave} onClick={handleSave}>
            {t("settings.sensitive-data.apply-masking")}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}
