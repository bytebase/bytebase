import { create } from "@bufbuild/protobuf";
import { type ReactNode, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { StandardRuleSwitches } from "@/components/sql-review/StandardRuleSwitches";
import {
  effectiveWorkspaceRules,
  sameStandardRules,
} from "@/components/sql-review/standardRules";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { FormSection } from "@/components/ui/form";
import { useWorkspaceResourceName } from "@/hooks/useAppState";
import { useAppStore } from "@/stores/app";
import {
  PolicyResourceType,
  PolicyType,
  ReviewRulePolicySchema,
} from "@/types/proto-es/v1/org_policy_service_pb";
import type { ReviewRuleType } from "@/types/proto-es/v1/review_rule_pb";
import { hasWorkspacePermissionV2 } from "@/utils";
import { saveReviewPolicy } from "@/utils/settingsSave";

export interface WorkspaceStandardRules {
  // The rules in force; undefined until read, or when the read failed.
  rules: ReviewRuleType[] | undefined;
  readFailed: boolean;
  reload: () => void;
  // Whether this user may save. Every workspace gets a review rule policy
  // row by default, so a save is an update.
  canEdit: boolean;
  setRules: (rules: ReviewRuleType[]) => void;
  isDirty: boolean;
  saving: boolean;
  revert: () => void;
  save: (onError?: (error: unknown) => void) => Promise<boolean>;
}

// The page owns the draft so its sticky footer can sit at the end of the page,
// below the SQL review policy list.
export function useWorkspaceStandardRules(
  enabled: boolean
): WorkspaceStandardRules {
  const workspace = useWorkspaceResourceName();
  const policy = useAppStore((state) =>
    state.getPolicyByParentAndType({
      parentPath: workspace,
      policyType: PolicyType.REVIEW_RULE,
    })
  );
  const [attempt, setAttempt] = useState(0);
  const [readFailed, setReadFailed] = useState(false);
  const [draft, setDraft] = useState<ReviewRuleType[]>();
  useEffect(() => {
    if (!enabled || !workspace) return;
    let active = true;
    setDraft(undefined);
    setReadFailed(false);
    void useAppStore
      .getState()
      .fetchPolicyByParentAndType({
        parentPath: workspace,
        policyType: PolicyType.REVIEW_RULE,
        refresh: attempt > 0,
      })
      .then((policy) => {
        if (active && policy === undefined) setReadFailed(true);
      });
    return () => {
      active = false;
    };
  }, [enabled, workspace, attempt]);

  const stored = effectiveWorkspaceRules(policy);
  const [saving, setSaving] = useState(false);
  const isDirty =
    draft !== undefined &&
    stored !== undefined &&
    !sameStandardRules(draft, stored);

  const save = async (onError?: (error: unknown) => void) => {
    if (!draft) return true;
    setSaving(true);
    try {
      await saveReviewPolicy(useAppStore.getState(), {
        parentPath: workspace,
        policy: {
          type: PolicyType.REVIEW_RULE,
          resourceType: PolicyResourceType.WORKSPACE,
          enforce: true,
          policy: {
            case: "reviewRulePolicy",
            value: create(ReviewRulePolicySchema, { rules: draft }),
          },
        },
      });
      setDraft(undefined);
      return true;
    } catch (error) {
      onError?.(error);
      return false;
    } finally {
      setSaving(false);
    }
  };

  return {
    rules: draft ?? stored,
    readFailed,
    reload: () => setAttempt((n) => n + 1),
    canEdit: hasWorkspacePermissionV2("bb.policies.update"),
    setRules: setDraft,
    isDirty,
    saving,
    revert: () => setDraft(undefined),
    save,
  };
}

export function SQLReviewStandardRulesSection({
  standardRules,
  titleSuffix,
  action,
}: {
  standardRules: WorkspaceStandardRules;
  titleSuffix?: ReactNode;
  action?: ReactNode;
}) {
  const { t } = useTranslation();
  const workspace = useWorkspaceResourceName();

  return (
    <FormSection
      layout="single-column"
      padding="none"
      title={
        titleSuffix !== undefined ? (
          <div className="flex flex-wrap items-center gap-3">
            <span>{t("sql-review.standard-rules.self")}</span> {titleSuffix}
          </div>
        ) : (
          t("sql-review.standard-rules.self")
        )
      }
      description={t("sql-review.standard-rules.description")}
      action={action}
    >
      {standardRules.readFailed && (
        <Alert
          variant="error"
          description={t("sql-review.standard-rules.load-failed")}
          actions={
            <AlertActions>
              <AlertRetryButton onClick={standardRules.reload}>
                {t("sql-review.standard-rules.retry")}
              </AlertRetryButton>
            </AlertActions>
          }
        />
      )}
      {standardRules.rules && (
        <StandardRuleSwitches
          // The rules remembered while SYNTAX is off belong to one workspace.
          key={workspace}
          rules={standardRules.rules}
          onChange={standardRules.setRules}
          disabled={!standardRules.canEdit || standardRules.saving}
        />
      )}
    </FormSection>
  );
}
