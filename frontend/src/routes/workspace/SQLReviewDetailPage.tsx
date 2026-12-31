import { isEqual } from "lodash-es";
import { Trash2 } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { WORKSPACE_ROUTE_SQL_REVIEW } from "@/app/router/handles";
import { PermissionGuard } from "@/components/PermissionGuard";
import { AttachResourcesPanel } from "@/components/sql-review/Panels";
import { ResourceLink } from "@/components/sql-review/ResourceLink";
import { RuleTableWithFilter } from "@/components/sql-review/RuleTable";
import { TabsByEngine } from "@/components/sql-review/TabsByEngine";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import { StickyActionFooter } from "@/components/ui/sticky-action-footer";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
import {
  getRuleMapValidationErrorTitle,
  rulesToTemplate,
} from "@/lib/sql-review/utils";
import { pushNotification } from "@/stores";
import { useSQLReviewStore } from "@/stores/sqlReview";
import type { RuleTemplateV2 } from "@/types";
import {
  convertRuleMapToPolicyRuleList,
  getRuleMapByEngine,
  isBuiltinRule,
  UNKNOWN_ID,
  validateRuleMapByEngine,
  withBuiltinRules,
} from "@/types";
import type { Engine } from "@/types/proto-es/v1/common_pb";
import { SQLReviewRule_Type } from "@/types/proto-es/v1/review_config_service_pb";
import {
  hasWorkspacePermissionV2,
  setDocumentTitle,
  sqlReviewNameFromSlug,
} from "@/utils";
import { isUnconfirmed, saveAndVerify } from "@/utils/settingsSave";
import { SQLReviewCreationPage } from "./SQLReviewCreatePage";

// ============================================================
// SQLReviewDetailPage
// ============================================================

// Stable placeholder for an unresolved policy — a module constant so the
// `?? UNKNOWN_REVIEW_POLICY` fallback keeps a stable reference across renders.
const UNKNOWN_REVIEW_POLICY = {
  id: `${UNKNOWN_ID}`,
  enforce: false,
  name: "",
  ruleList: [],
  resources: [],
};

export function SQLReviewDetailPage({
  sqlReviewPolicySlug,
}: {
  sqlReviewPolicySlug: string;
}) {
  const { t } = useTranslation();
  const store = useSQLReviewStore();

  const sqlReviewName = useMemo(
    () => sqlReviewNameFromSlug(sqlReviewPolicySlug),
    [sqlReviewPolicySlug]
  );

  // Fetch policy
  useEffect(() => {
    useSQLReviewStore
      .getState()
      .getOrFetchReviewPolicyByName(sqlReviewName, false);
  }, [sqlReviewName]);

  const reviewPolicy =
    store.getReviewPolicyByName(sqlReviewName) ?? UNKNOWN_REVIEW_POLICY;

  // Set document title
  useEffect(() => {
    if (reviewPolicy.name) {
      setDocumentTitle(reviewPolicy.name);
    }
  }, [reviewPolicy.name]);

  const ruleListOfPolicy = useMemo((): RuleTemplateV2[] => {
    if (reviewPolicy.id === `${UNKNOWN_ID}`) return [];
    return rulesToTemplate(reviewPolicy).ruleList;
  }, [reviewPolicy]);

  // State
  const [editMode, setEditMode] = useState(false);
  const [editingTitle, setEditingTitle] = useState(false);
  const [showDisableModal, setShowDisableModal] = useState(false);
  const [showResourcePanel, setShowResourcePanel] = useState(false);
  const [showDeleteConfirm, setShowDeleteConfirm] = useState(false);
  const [actionAnchor, setActionAnchor] = useState<HTMLElement | null>(null);
  const [saving, setSaving] = useState(false);
  const savingRef = useRef(false);
  const [failure, setFailure] = useState("");
  const [rulesUpdated, setRulesUpdated] = useState(false);
  const [ruleMapByEngine, setRuleMapByEngine] = useState<
    Map<Engine, Map<SQLReviewRule_Type, RuleTemplateV2>>
  >(new Map());

  useUnsavedChangesGuard(rulesUpdated);
  const draftOwner = useRef(sqlReviewName);
  useEffect(() => {
    if (rulesUpdated && draftOwner.current === sqlReviewName) return;
    draftOwner.current = sqlReviewName;
    setFailure("");
    setRuleMapByEngine(withBuiltinRules(getRuleMapByEngine(ruleListOfPolicy)));
    setRulesUpdated(false);
  }, [ruleListOfPolicy, rulesUpdated, sqlReviewName]);

  // Check if attachResourcePanel query param is set
  useEffect(() => {
    const url = new URL(window.location.href);
    if (
      url.searchParams.get("attachResourcePanel") &&
      hasWorkspacePermissionV2("bb.policies.update")
    ) {
      setShowResourcePanel(true);
    }
  }, []);

  const hasUpdatePermission = hasWorkspacePermissionV2(
    "bb.reviewConfigs.update"
  );
  const canAttach = hasWorkspacePermissionV2("bb.policies.update");
  const hasDeletePermission = hasWorkspacePermissionV2(
    "bb.reviewConfigs.delete"
  );

  const pushUpdatedNotify = useCallback(() => {
    pushNotification({
      module: "bytebase",
      style: "SUCCESS",
      title: t("sql-review.policy-updated"),
    });
  }, [t]);

  const changeName = useCallback(
    async (title: string) => {
      setEditingTitle(false);
      if (title === reviewPolicy.name || !title.trim()) return;
      await store.upsertReviewPolicy({ id: reviewPolicy.id, title });
      pushUpdatedNotify();
    },
    [store, reviewPolicy.id, reviewPolicy.name, pushUpdatedNotify]
  );

  const markChange = useCallback(
    (rule: RuleTemplateV2, overrides: Partial<RuleTemplateV2>) => {
      setRuleMapByEngine((prev) => {
        const newMap = new Map(prev);
        const engineMap = new Map(newMap.get(rule.engine) || new Map());
        const existing = engineMap.get(rule.type);
        if (!existing) return prev;
        engineMap.set(rule.type, { ...existing, ...overrides });
        newMap.set(rule.engine, engineMap);
        return newMap;
      });
      setFailure("");
      setRulesUpdated(true);
    },
    []
  );

  const removeRule = useCallback((rule: RuleTemplateV2) => {
    if (isBuiltinRule(rule)) return;
    setRuleMapByEngine((prev) => {
      const newMap = new Map(prev);
      const engineMap = new Map(newMap.get(rule.engine) || new Map());
      engineMap.delete(rule.type);
      if (engineMap.size === 0) newMap.delete(rule.engine);
      else newMap.set(rule.engine, engineMap);
      return newMap;
    });
    setFailure("");
    setRulesUpdated(true);
  }, []);

  const onCancelChanges = useCallback(() => {
    setRuleMapByEngine(withBuiltinRules(getRuleMapByEngine(ruleListOfPolicy)));
    setRulesUpdated(false);
  }, [ruleListOfPolicy]);

  const onApplyChanges = useCallback(async () => {
    if (!hasUpdatePermission || savingRef.current) return;
    const validationError = validateRuleMapByEngine(ruleMapByEngine);
    if (validationError) {
      setFailure(getRuleMapValidationErrorTitle(validationError));
      return;
    }
    const ruleList = convertRuleMapToPolicyRuleList(ruleMapByEngine);
    savingRef.current = true;
    setSaving(true);
    setFailure("");
    try {
      await saveAndVerify(
        () =>
          store.upsertReviewPolicy({
            id: reviewPolicy.id,
            ruleList,
            silent: true,
          }),
        async () => {
          const current = await store.fetchReviewPolicyByName({
            name: reviewPolicy.id,
            silent: true,
          });
          return isEqual(current?.ruleList, ruleList) ? current : undefined;
        }
      );
      setRulesUpdated(false);
      pushUpdatedNotify();
    } catch (error) {
      const title = reviewPolicy.name;
      setFailure(
        isUnconfirmed(error)
          ? t("settings.general.workspace.save-unconfirmed", { title })
          : t("settings.general.workspace.failed-to-update-setting", { title })
      );
    } finally {
      setSaving(false);
      savingRef.current = false;
    }
  }, [
    store,
    hasUpdatePermission,
    t,
    reviewPolicy.id,
    reviewPolicy.name,
    ruleMapByEngine,
    pushUpdatedNotify,
  ]);

  const onArchive = useCallback(async () => {
    await store.upsertReviewPolicy({ id: reviewPolicy.id, enforce: false });
    setShowDisableModal(false);
    pushUpdatedNotify();
  }, [store, reviewPolicy.id, pushUpdatedNotify]);

  const onRestore = useCallback(async () => {
    await store.upsertReviewPolicy({ id: reviewPolicy.id, enforce: true });
    pushUpdatedNotify();
  }, [store, reviewPolicy.id, pushUpdatedNotify]);

  const onRemove = useCallback(async () => {
    await store.removeReviewPolicy(reviewPolicy.id);
    pushNotification({
      module: "bytebase",
      style: "SUCCESS",
      title: t("sql-review.policy-removed"),
    });
    router.replace({ name: WORKSPACE_ROUTE_SQL_REVIEW });
  }, [store, reviewPolicy.id, t]);

  // Edit mode: show the wizard
  if (editMode) {
    return (
      <SQLReviewCreationPage
        policy={reviewPolicy}
        name={reviewPolicy.name}
        selectedRuleList={ruleListOfPolicy}
        selectedResources={reviewPolicy.resources}
        onCancel={() => setEditMode(false)}
      />
    );
  }

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden">
      <div
        data-slot="sql-review-detail-content"
        className="min-h-0 flex-1 overflow-y-auto px-4 py-4"
      >
        {/* Disabled warning */}
        {!reviewPolicy.enforce && (
          <Alert
            variant="warning"
            className="mb-4"
            description={t("sql-review.disabled")}
          />
        )}

        {/* Header: title + actions */}
        <div className="flex flex-col gap-y-2 items-start md:items-center gap-x-2 justify-center md:flex-row">
          {editingTitle ? (
            <Input
              className="flex-1 text-2xl! font-semibold"
              defaultValue={reviewPolicy.name}
              autoFocus
              onBlur={(e) => changeName(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter")
                  changeName((e.target as HTMLInputElement).value);
              }}
            />
          ) : (
            <h1
              className="min-w-0 max-w-full flex-1 text-2xl font-semibold truncate px-0.5"
              title={reviewPolicy.name}
            >
              {hasUpdatePermission && !rulesUpdated ? (
                <Button
                  appearance="ghost"
                  type="button"
                  className="block h-auto max-w-full truncate px-0 text-left text-2xl font-semibold text-main cursor-text"
                  aria-label={`${t("common.edit")}: ${reviewPolicy.name}`}
                  onClick={() => setEditingTitle(true)}
                >
                  {reviewPolicy.name}
                </Button>
              ) : (
                reviewPolicy.name
              )}
            </h1>
          )}
          <div className="flex flex-wrap gap-2">
            <PermissionGuard permissions={["bb.reviewConfigs.update"]}>
              {reviewPolicy.enforce ? (
                <Button
                  appearance="outline"
                  disabled={!hasUpdatePermission || rulesUpdated}
                  onClick={(event) => {
                    setActionAnchor(event.currentTarget);
                    setShowDisableModal(true);
                  }}
                >
                  {t("common.disable")}
                </Button>
              ) : (
                <Button
                  appearance="outline"
                  disabled={!hasUpdatePermission || rulesUpdated}
                  onClick={() => void onRestore()}
                >
                  {t("common.enable")}
                </Button>
              )}
            </PermissionGuard>
            <PermissionGuard permissions={["bb.policies.update"]}>
              <Button
                appearance="outline"
                disabled={rulesUpdated || !canAttach}
                onClick={() => setShowResourcePanel(true)}
              >
                {t("sql-review.attach-resource.change-resources")}
              </Button>
            </PermissionGuard>
            <PermissionGuard permissions={["bb.reviewConfigs.update"]}>
              <Button
                disabled={!hasUpdatePermission || rulesUpdated}
                onClick={() => setEditMode(true)}
              >
                {t("sql-review.create.configure-rule.change-template")}
              </Button>
            </PermissionGuard>
          </div>
        </div>

        {/* Attached resources */}
        <div className="mt-4 flex flex-col gap-y-4">
          {reviewPolicy.resources.length === 0 && (
            <Alert
              variant="warning"
              description={
                <div>
                  <p className="font-medium">
                    {t("sql-review.attach-resource.no-linked-resources")}
                  </p>
                  <p className="text-sm mt-1">
                    {t("sql-review.attach-resource.label")}
                  </p>
                </div>
              }
              actions={
                canAttach && !rulesUpdated ? (
                  <AlertActions>
                    <Button
                      appearance="outline"
                      size="sm"
                      className="h-auto min-h-7 min-w-0 max-w-full justify-start gap-1.5 bg-background py-1 text-left whitespace-normal wrap-anywhere hover:bg-control-bg-hover hover:text-control-hover"
                      onClick={() => setShowResourcePanel(true)}
                    >
                      {t("sql-review.attach-resource.self")}
                    </Button>
                  </AlertActions>
                ) : undefined
              }
            />
          )}
          <div className="flex flex-wrap gap-y-2 gap-x-2">
            {reviewPolicy.resources.map((resource) => (
              <Badge key={resource} variant="default">
                <ResourceLink resource={resource} />
              </Badge>
            ))}
          </div>
        </div>

        {/* Rules by engine */}
        <div className="mt-5">
          <TabsByEngine ruleMapByEngine={ruleMapByEngine}>
            {(ruleList, engine) => (
              <RuleTableWithFilter
                engine={engine}
                ruleList={ruleList}
                editable={hasUpdatePermission && !saving}
                onRuleUpsert={markChange}
                onRuleRemove={removeRule}
              />
            )}
          </TabsByEngine>
        </div>

        <div data-slot="sql-review-detail-bottom-actions" className="mt-6">
          {/* Delete button */}
          <Separator className="mb-6" />
          <PermissionGuard permissions={["bb.reviewConfigs.delete"]}>
            <Button
              variant="destructive"
              appearance="outline"
              className="self-start"
              disabled={!hasDeletePermission || rulesUpdated}
              onClick={(event) => {
                setActionAnchor(event.currentTarget);
                setShowDeleteConfirm(true);
              }}
            >
              <Trash2 className="w-4 h-4 mr-1" />
              {t("sql-review.delete")}
            </Button>
          </PermissionGuard>
        </div>
      </div>

      {rulesUpdated && failure && (
        <Alert className="mx-4 mb-2" variant="error">
          {failure}
        </Alert>
      )}
      {rulesUpdated && (
        <StickyActionFooter
          className="shrink-0 border-control-border"
          left={
            <Button
              appearance="outline"
              disabled={saving}
              onClick={onCancelChanges}
            >
              {t("common.cancel")}
            </Button>
          }
          right={
            <Button
              disabled={saving || !hasUpdatePermission}
              onClick={onApplyChanges}
            >
              {t("common.update")}
            </Button>
          }
        />
      )}

      <ConfirmationPopover
        failureTitle={t("common.failed")}
        open={showDisableModal}
        onOpenChange={setShowDisableModal}
        anchor={actionAnchor}
        finalFocus={actionAnchor ? { current: actionAnchor } : undefined}
        title={t("sql-review.disable-policy-title", {
          name: reviewPolicy.name,
        })}
        description={t("sql-review.disable-description")}
        confirmLabel={t("common.disable")}
        onConfirm={onArchive}
      />
      <ConfirmationPopover
        failureTitle={t("common.failed")}
        open={showDeleteConfirm}
        onOpenChange={setShowDeleteConfirm}
        anchor={actionAnchor}
        finalFocus={actionAnchor ? { current: actionAnchor } : undefined}
        title={t("sql-review.delete-policy-title", { name: reviewPolicy.name })}
        description={t("sql-review.delete-description")}
        confirmLabel={t("common.delete")}
        onConfirm={onRemove}
      />

      {/* Attach resources panel */}
      <AttachResourcesPanel
        show={showResourcePanel}
        review={reviewPolicy}
        onClose={() => setShowResourcePanel(false)}
      />
    </div>
  );
}
