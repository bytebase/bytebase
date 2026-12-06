import { Loader2 } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { RulesSection } from "@/components/CustomApproval/RulesSection";
import { APPROVAL_SOURCES } from "@/components/CustomApproval/utils";
import { FeatureAttention } from "@/components/FeatureAttention";
import { usePermissionCheck } from "@/components/PermissionGuard";
import { Alert, AlertActions } from "@/components/ui/alert";
import {
  WorkspacePageInfo,
  WorkspacePageLayout,
} from "@/components/WorkspacePageLayout";
import { useAgentDiagnosticHelpAvailable } from "@/modules/agent/components/AgentDiagnosticHelpButton";
import { AgentHelpButton } from "@/modules/agent/components/AgentHelpButton";
import {
  APPROVAL_REVIEWER_PERMISSIONS,
  startApprovalReviewerHelp,
} from "@/modules/agent/logic/approvalReviewerHelp";
import { useAppStore } from "@/stores/app";
import {
  useWorkspaceApprovalSettingStore,
  type WorkspaceApprovalSettingState,
} from "@/stores/workspaceApprovalSetting";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { hasWorkspacePermissionV2 } from "@/utils";

export function CustomApprovalPage() {
  const { t } = useTranslation();
  const store = useWorkspaceApprovalSettingStore();
  const featureAttentionRef = useRef<HTMLDivElement>(null);

  const [ready, setReady] = useState(false);
  const [helpError, setHelpError] = useState(false);
  const workspaceName = useAppStore((state) => state.workspaceResourceName());
  const userName = useAppStore((state) => state.currentUser?.name);
  const [canReadReviewers] = usePermissionCheck(APPROVAL_REVIEWER_PERMISSIONS);
  const agentAvailable = useAgentDiagnosticHelpAvailable();

  const hasFeature = useAppStore((s) =>
    s.hasInstanceFeature(PlanFeature.FEATURE_APPROVAL_WORKFLOW)
  );
  const allowAdmin = hasWorkspacePermissionV2("bb.settings.set");

  const handleReviewerHelp = () => {
    if (!userName || !workspaceName) return;
    setHelpError(
      !startApprovalReviewerHelp(
        { userName, workspaceName },
        t("custom-approval.reviewers.help-prompt")
      )
    );
  };

  const handleShowFeatureModal = useCallback(() => {
    featureAttentionRef.current?.scrollIntoView({ behavior: "smooth" });
  }, []);

  useEffect(() => {
    store
      .fetchConfig()
      .then(() => setReady(true))
      .catch(() => setReady(true));
  }, []);

  return (
    <WorkspacePageLayout className="gap-y-4 text-sm">
      <div ref={featureAttentionRef} className="empty:hidden">
        <FeatureAttention feature={PlanFeature.FEATURE_APPROVAL_WORKFLOW} />
      </div>

      {hasFeature && (
        <WorkspacePageInfo
          actions={
            ready && canReadReviewers && agentAvailable ? (
              <AlertActions className="flex-col items-start">
                <AgentHelpButton
                  appearance="outline"
                  size="md"
                  onClick={handleReviewerHelp}
                >
                  {t("custom-approval.reviewers.ask-agent")}
                </AgentHelpButton>
                {helpError && (
                  <Alert appearance="caption" variant="error">
                    {t("custom-approval.reviewers.help-unavailable")}
                  </Alert>
                )}
              </AlertActions>
            ) : undefined
          }
        >
          <ul className="flex flex-col gap-y-1 list-disc pl-5">
            <li>
              {t(
                "custom-approval.rule.approval-rule-matching.evaluation-order"
              )}
            </li>
            <li>
              {t("custom-approval.rule.approval-rule-matching.multi-target")}
            </li>
            <li>{t("custom-approval.rule.approval-rule-matching.priority")}</li>
          </ul>
        </WorkspacePageInfo>
      )}

      {!ready ? (
        <div className="flex justify-center py-8">
          <Loader2 className="animate-spin" />
        </div>
      ) : (
        <div className="flex flex-col gap-y-6">
          {APPROVAL_SOURCES.map((source) => (
            <SourceSection
              key={source}
              source={source}
              store={store}
              allowAdmin={allowAdmin}
              hasFeature={hasFeature}
              onShowFeatureModal={handleShowFeatureModal}
            />
          ))}
        </div>
      )}
    </WorkspacePageLayout>
  );
}

function SourceSection({
  source,
  store,
  allowAdmin,
  hasFeature,
  onShowFeatureModal,
}: {
  source: (typeof APPROVAL_SOURCES)[number];
  store: WorkspaceApprovalSettingState;
  allowAdmin: boolean;
  hasFeature: boolean;
  onShowFeatureModal: () => void;
}) {
  // getRulesBySource returns a fresh filtered array each call, so memoize on
  // the store + source to keep a stable reference.
  const rules = useMemo(() => store.getRulesBySource(source), [store, source]);

  return (
    <RulesSection
      source={source}
      rules={rules}
      allowAdmin={allowAdmin}
      hasFeature={hasFeature}
      onShowFeatureModal={onShowFeatureModal}
    />
  );
}
