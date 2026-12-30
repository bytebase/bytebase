import { useTranslation } from "react-i18next";
import { FeatureAttention } from "@/components/FeatureAttention";
import { Badge } from "@/components/ui/badge";
import {
  WorkspacePageInfo,
  WorkspacePageLayout,
} from "@/components/WorkspacePageLayout";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";

export function RiskAssessmentPage() {
  const { t } = useTranslation();

  return (
    <WorkspacePageLayout className="gap-y-6 text-sm">
      <FeatureAttention feature={PlanFeature.FEATURE_RISK_ASSESSMENT} />

      <WorkspacePageInfo description={t("custom-approval.risk.description")} />

      <div className="flex flex-col gap-6">
        <div>
          <h2 className="text-base font-semibold text-main mb-2">
            {t("custom-approval.risk.how-it-works")}
          </h2>
          <p className="text-control-light">
            {t("custom-approval.risk.how-it-works-description")}
          </p>
        </div>

        <div>
          <h2 className="text-base font-semibold text-main mb-3">
            {t("custom-approval.risk.risk-levels")}
          </h2>
          <div className="grid grid-cols-[auto_1fr] gap-3 items-start justify-items-start">
            <div className="contents">
              <Badge variant="destructive">
                {t("custom-approval.risk-rule.risk.risk-level.high")}
              </Badge>
              <p className="text-control-light">
                {t("custom-approval.risk.risk-level-high")}
              </p>
            </div>
            <div className="contents">
              <Badge variant="warning">
                {t("custom-approval.risk-rule.risk.risk-level.moderate")}
              </Badge>
              <p className="text-control-light">
                {t("custom-approval.risk.risk-level-moderate")}
              </p>
            </div>
            <div className="contents">
              <Badge>
                {t("custom-approval.risk-rule.risk.risk-level.low")}
              </Badge>
              <p className="text-control-light">
                {t("custom-approval.risk.risk-level-low")}
              </p>
            </div>
          </div>
        </div>

        <div>
          <h2 className="text-base font-semibold text-main mb-2">
            {t("custom-approval.risk.integration")}
          </h2>
          <p className="text-control-light">
            {t("custom-approval.risk.integration-description")}
          </p>
        </div>
      </div>
    </WorkspacePageLayout>
  );
}
