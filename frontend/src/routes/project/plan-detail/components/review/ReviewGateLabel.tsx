import { Trans, useTranslation } from "react-i18next";
import type { AutomatedReviewRow } from "../../utils/planGates";
import { reviewerLabel } from "../../utils/reviewLabels";
import { PriorityCounts } from "./PriorityCounts";

// A held reviewer as a line of what the rollout waits on.
export function ReviewGateLabel({ row }: { row: AutomatedReviewRow }) {
  const { t } = useTranslation();
  const reviewer = reviewerLabel(t, row.reviewer);
  switch (row.conclusion) {
    case "open":
      return (
        <Trans
          components={{ findings: <PriorityCounts findings={row.findings} /> }}
          i18nKey="plan.deploy-waiting.reviewer-findings"
          t={t}
          values={{ reviewer }}
        />
      );
    case "failed":
      return t("plan.deploy-waiting.reviewer-failed", { reviewer });
    case "outdated":
      return t("plan.deploy-waiting.reviewer-outdated", { reviewer });
    case "not-run":
      return t("plan.deploy-waiting.reviewer-not-run", { reviewer });
    default:
      return t("plan.deploy-waiting.reviewer-running", { reviewer });
  }
}
