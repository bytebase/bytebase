import { create } from "@bufbuild/protobuf";
import dayjs from "dayjs";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { AccountMultiSelect } from "@/components/AccountMultiSelect";
import { DatabaseResourceSelector } from "@/components/DatabaseResourceSelector";
import { ExprEditor } from "@/components/ExprEditor";
import { FeatureAttention } from "@/components/FeatureAttention";
import { FeatureBadge } from "@/components/FeatureBadge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { ExpirationPicker } from "@/components/ui/expiration-picker";
import { FeatureModal } from "@/components/ui/feature-modal";
import { FormControlGroup, FormField } from "@/components/ui/form";
import { HelpTooltip } from "@/components/ui/help-tooltip";
import { Input } from "@/components/ui/input";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Tooltip } from "@/components/ui/tooltip";
import {
  buildMaskingExemption,
  useMaskingExemptionExprConfig,
} from "@/lib/sensitive-data/maskingExemption";
import type { SensitiveColumn } from "@/lib/sensitive-data/types";
import { convertSensitiveColumnToDatabaseResource } from "@/lib/sensitive-data/utils";
import type { ConditionGroupExpr } from "@/modules/cel";
import {
  buildCELExpr,
  ExprType,
  emptySimpleExpr,
  resolveCELExpr,
  validateSimpleExpr,
  wrapAsGroup,
} from "@/modules/cel";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import type { DatabaseResource } from "@/types";
import type {
  Instance,
  InstanceResource,
} from "@/types/proto-es/v1/instance_service_pb";
import {
  MaskingExemptionPolicySchema,
  PolicyResourceType,
  PolicyType,
} from "@/types/proto-es/v1/org_policy_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import {
  convertFromExpr,
  stringifyConditionExpression,
} from "@/utils/issue/cel";
import { batchConvertCELStringToParsedExpr } from "@/utils/v1/cel";

type RadioValue = "ALL" | "EXPRESSION" | "SELECT";

interface GrantAccessDialogProps {
  open: boolean;
  projectName: string;
  columnList: SensitiveColumn[];
  instance?: Instance | InstanceResource;
  onDismiss: () => void;
}

const hasColumnScopedResources = (resources: DatabaseResource[]): boolean => {
  return resources.some((resource) => (resource.columns?.length ?? 0) > 0);
};

export function GrantAccessDialog({
  open,
  projectName,
  columnList,
  instance,
  onDismiss,
}: GrantAccessDialogProps) {
  const { t } = useTranslation();
  const workspaceResourceName = useAppStore((s) => s.workspaceResourceName());
  const accountParents = useMemo(
    () => [...new Set([workspaceResourceName, projectName].filter(Boolean))],
    [workspaceResourceName, projectName]
  );

  const hasRequiredFeature = useAppStore((s) =>
    s.hasInstanceFeature(PlanFeature.FEATURE_DATA_MASKING, instance)
  );

  const initialDatabaseResources = useMemo<DatabaseResource[]>(
    () => columnList.map(convertSensitiveColumnToDatabaseResource),
    [columnList]
  );
  const hasColumnScopedResource = useMemo(
    () => hasColumnScopedResources(initialDatabaseResources),
    [initialDatabaseResources]
  );
  const initialDatabaseResourceKey = useMemo(
    () =>
      initialDatabaseResources
        .map((resource) =>
          [
            resource.databaseFullName,
            resource.schema ?? "",
            resource.table ?? "",
            (resource.columns ?? []).join(","),
          ].join("|")
        )
        .sort((a, b) => a.localeCompare(b))
        .join("||"),
    [initialDatabaseResources]
  );
  const [radioValue, setRadioValue] = useState<RadioValue>("ALL");
  const [databaseResources, setDatabaseResources] = useState<
    DatabaseResource[]
  >([]);
  const [expr, setExpr] = useState<ConditionGroupExpr>(
    wrapAsGroup(emptySimpleExpr())
  );
  const [description, setDescription] = useState("");
  const [expirationTimestamp, setExpirationTimestamp] = useState<
    string | undefined
  >();
  const [memberList, setMemberList] = useState<string[]>([]);
  const [processing, setProcessing] = useState(false);
  const [modeChangeProcessing, setModeChangeProcessing] = useState(false);
  const [showFeatureModal, setShowFeatureModal] = useState(false);
  const lastInitializationKeyRef = useRef<string | undefined>(undefined);
  const modeChangeRequestIdRef = useRef(0);

  const convertToConditionGroupExpr = useCallback(
    async (resources: DatabaseResource[]) => {
      if (resources.length === 0) {
        return wrapAsGroup(emptySimpleExpr());
      }

      const expression = stringifyConditionExpression({
        databaseResources: resources,
      });

      try {
        const parsedExprs = await batchConvertCELStringToParsedExpr([
          expression,
        ]);
        const parsedExpr = parsedExprs[0];
        if (parsedExpr) {
          return wrapAsGroup(resolveCELExpr(parsedExpr));
        }
      } catch {
        // Fall through to a raw string expression so the current scope stays
        // editable/submittable even if CEL parsing is temporarily unavailable.
      }

      return wrapAsGroup({
        type: ExprType.RawString,
        content: expression,
      });
    },
    []
  );

  useEffect(() => {
    if (!open) {
      return;
    }
    if (lastInitializationKeyRef.current === initialDatabaseResourceKey) {
      return;
    }
    lastInitializationKeyRef.current = initialDatabaseResourceKey;

    if (!open) {
      return;
    }
    let cancelled = false;
    const initialize = async () => {
      if (cancelled) {
        return;
      }
      setDatabaseResources(initialDatabaseResources);
      setDescription("");
      setExpirationTimestamp(undefined);
      setMemberList([]);
      setProcessing(false);
      setShowFeatureModal(false);

      if (initialDatabaseResources.length === 0) {
        if (cancelled) {
          return;
        }
        setRadioValue("ALL");
        setExpr(wrapAsGroup(emptySimpleExpr()));
        return;
      }

      if (!hasColumnScopedResource) {
        if (cancelled) {
          return;
        }
        setRadioValue("SELECT");
        setExpr(wrapAsGroup(emptySimpleExpr()));
        return;
      }

      const nextExpr = await convertToConditionGroupExpr(
        initialDatabaseResources
      );
      if (cancelled || !nextExpr) {
        return;
      }
      setExpr(nextExpr);
      setRadioValue("EXPRESSION");
    };

    void initialize();
    return () => {
      cancelled = true;
    };
  }, [
    open,
    initialDatabaseResources,
    initialDatabaseResourceKey,
    hasColumnScopedResource,
    convertToConditionGroupExpr,
  ]);

  useEffect(() => {
    if (open) {
      return;
    }
    lastInitializationKeyRef.current = undefined;
    modeChangeRequestIdRef.current += 1;
    setModeChangeProcessing(false);
  }, [open]);

  const isValid = useMemo(() => {
    switch (radioValue) {
      case "SELECT":
        return databaseResources.length > 0;
      case "EXPRESSION":
        return validateSimpleExpr(expr);
      default:
        return true;
    }
  }, [radioValue, databaseResources, expr]);

  const submitDisabled = useMemo(
    () => memberList.length === 0 || !isValid,
    [memberList, isValid]
  );

  const { factorList, factorOperatorOverrideMap, factorOptionConfigMap } =
    useMaskingExemptionExprConfig(projectName);

  const minDatetime = dayjs().startOf("day").format("YYYY-MM-DDTHH:mm");

  const convertToDatabaseResources = useCallback(
    async (expr: ConditionGroupExpr) => {
      try {
        const parsedExpr = await buildCELExpr(expr);
        if (!parsedExpr) {
          return;
        }
        return convertFromExpr(parsedExpr)?.databaseResources;
      } catch {
        return;
      }
    },
    []
  );

  const onRadioChange = useCallback(
    async (value: RadioValue) => {
      if (!hasRequiredFeature && value !== "ALL") {
        setShowFeatureModal(true);
        return;
      }
      const requestId = modeChangeRequestIdRef.current + 1;
      modeChangeRequestIdRef.current = requestId;

      const requiresConversion =
        (value === "EXPRESSION" && radioValue === "SELECT") ||
        (value === "SELECT" && radioValue === "EXPRESSION");

      if (!requiresConversion) {
        setModeChangeProcessing(false);
        setRadioValue(value);
        return;
      }

      setModeChangeProcessing(true);
      try {
        if (value === "EXPRESSION" && radioValue === "SELECT") {
          const nextExpr = await convertToConditionGroupExpr(databaseResources);
          if (modeChangeRequestIdRef.current !== requestId) {
            return;
          }
          if (nextExpr) {
            setExpr(nextExpr);
          }
        } else if (value === "SELECT" && radioValue === "EXPRESSION") {
          const nextResources = await convertToDatabaseResources(expr);
          if (modeChangeRequestIdRef.current !== requestId) {
            return;
          }
          if (!nextResources) {
            pushNotification({
              module: "bytebase",
              style: "WARN",
              title: t("cel.condition.cannot-convert-to-selection"),
            });
            return;
          }
          setDatabaseResources(nextResources);
        }

        if (modeChangeRequestIdRef.current !== requestId) {
          return;
        }
        setRadioValue(value);
      } finally {
        if (modeChangeRequestIdRef.current === requestId) {
          setModeChangeProcessing(false);
        }
      }
    },
    [
      hasRequiredFeature,
      radioValue,
      convertToConditionGroupExpr,
      databaseResources,
      convertToDatabaseResources,
      expr,
      t,
    ]
  );

  const onDismissInternal = useCallback(() => {
    onDismiss();
  }, [onDismiss]);

  const onSubmit = useCallback(async () => {
    if (processing) return;
    setProcessing(true);

    try {
      const exemption = await buildMaskingExemption({
        radioValue,
        expr,
        databaseResources,
        memberList,
        description,
        expirationTimestamp,
      });

      const policy = await useAppStore
        .getState()
        .getOrFetchPolicyByParentAndType({
          parentPath: projectName,
          policyType: PolicyType.MASKING_EXEMPTION,
        });
      const existed =
        policy?.policy?.case === "maskingExemptionPolicy"
          ? policy.policy.value.exemptions
          : [];

      await useAppStore.getState().upsertPolicy({
        parentPath: projectName,
        policy: {
          name: policy?.name,
          type: PolicyType.MASKING_EXEMPTION,
          resourceType: PolicyResourceType.PROJECT,
          policy: {
            case: "maskingExemptionPolicy",
            value: create(MaskingExemptionPolicySchema, {
              exemptions: [...existed, exemption],
            }),
          },
        },
      });

      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.created"),
      });
      onDismissInternal();
    } catch (error) {
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: `${error}`,
      });
    } finally {
      setProcessing(false);
    }
  }, [
    processing,
    expirationTimestamp,
    radioValue,
    expr,
    databaseResources,
    memberList,
    description,
    projectName,
    t,
    onDismissInternal,
  ]);

  return (
    <>
      <Dialog
        open={open}
        onOpenChange={(nextOpen) => {
          if (!nextOpen) {
            onDismissInternal();
          }
        }}
      >
        <DialogContent className="p-6">
          <DialogTitle>{t("settings.sensitive-data.grant-access")}</DialogTitle>
          <div className="mt-4 empty:hidden">
            <FeatureAttention
              feature={PlanFeature.FEATURE_DATA_MASKING}
              instance={instance}
            />
          </div>
          <div className="mt-4 flex flex-col gap-y-8">
            <div className="w-full">
              <div className="flex items-center gap-x-1 mb-2">
                <span className="text-main">{t("common.resources")}</span>
                <span className="text-error">*</span>
              </div>

              <div className="w-full mb-2">
                <RadioGroup
                  className="flex-col items-start gap-2 sm:flex-row sm:items-center sm:gap-4"
                  value={radioValue}
                  onValueChange={(value) => onRadioChange(value as RadioValue)}
                >
                  <Tooltip content={t("issue.role-grant.all-databases-tip")}>
                    <RadioGroupItem value="ALL" disabled>
                      {t("issue.role-grant.all-databases")}
                    </RadioGroupItem>
                  </Tooltip>

                  <RadioGroupItem
                    value="EXPRESSION"
                    disabled={modeChangeProcessing}
                  >
                    <div className="flex items-center gap-x-1">
                      <FeatureBadge
                        feature={PlanFeature.FEATURE_DATA_MASKING}
                        instance={instance}
                        clickable={false}
                      />
                      <span>{t("issue.role-grant.use-cel")}</span>
                    </div>
                  </RadioGroupItem>

                  <RadioGroupItem
                    value="SELECT"
                    disabled={modeChangeProcessing}
                  >
                    <div className="flex items-center gap-x-1">
                      <FeatureBadge
                        feature={PlanFeature.FEATURE_DATA_MASKING}
                        instance={instance}
                        clickable={false}
                      />
                      <span>{t("issue.role-grant.manually-select")}</span>
                    </div>
                  </RadioGroupItem>
                </RadioGroup>
              </div>

              {radioValue === "SELECT" && (
                <DatabaseResourceSelector
                  projectName={projectName}
                  value={databaseResources}
                  includeColumns
                  readonly
                  onChange={setDatabaseResources}
                />
              )}
              {radioValue === "EXPRESSION" && (
                <ExprEditor
                  expr={expr}
                  factorList={factorList}
                  optionConfigMap={factorOptionConfigMap}
                  factorOperatorOverrideMap={factorOperatorOverrideMap}
                  readonly
                  onUpdate={setExpr}
                />
              )}
            </div>

            <FormField className="w-full" title={t("common.reason")}>
              <Input
                value={description}
                onChange={(event) => setDescription(event.target.value)}
                placeholder={t("common.description")}
              />
            </FormField>

            <FormField className="w-full" title={t("common.expiration")}>
              <FormControlGroup>
                <ExpirationPicker
                  value={expirationTimestamp}
                  onChange={setExpirationTimestamp}
                  minDate={minDatetime}
                />
                {!expirationTimestamp && (
                  <span className="textinfolabel">
                    {t("settings.sensitive-data.never-expires")}
                  </span>
                )}
              </FormControlGroup>
            </FormField>

            <FormField
              className="w-full"
              title={
                <span className="flex items-center gap-x-1">
                  {t("settings.members.select-account", { count: 2 })}
                  <span className="text-error">*</span>
                  <HelpTooltip
                    label={t("settings.members.select-account", { count: 2 })}
                    content={t("settings.members.select-account-hint")}
                  />
                </span>
              }
            >
              <AccountMultiSelect
                value={memberList}
                onChange={setMemberList}
                accountParents={accountParents}
              />
            </FormField>
          </div>

          <div className="mt-6 flex justify-end gap-x-2">
            <Button appearance="outline" onClick={onDismissInternal}>
              {t("common.cancel")}
            </Button>
            <Button disabled={submitDisabled || processing} onClick={onSubmit}>
              {t("common.confirm")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>

      {/* Feature paywall — shared FeatureModal so the dialog content is
          driven by the subscription dynamic feature copy + plan info, and
          honors the instance-missing-license path via the `instance` prop. */}
      <FeatureModal
        open={showFeatureModal}
        feature={PlanFeature.FEATURE_DATA_MASKING}
        instance={instance}
        onOpenChange={setShowFeatureModal}
      />
    </>
  );
}
