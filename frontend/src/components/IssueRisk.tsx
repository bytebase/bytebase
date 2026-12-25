import { OctagonAlert, Shield, TriangleAlert } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Tooltip } from "@/components/ui/tooltip";
import { RiskLevel } from "@/types/proto-es/v1/common_pb";

function riskPresentation(
  riskLevel: RiskLevel,
  t: ReturnType<typeof useTranslation>["t"]
) {
  switch (riskLevel) {
    case RiskLevel.LOW:
      return {
        icon: Shield,
        color: "text-control-light",
        name: t("issue.risk-level.low-risk"),
      };
    case RiskLevel.MODERATE:
      return {
        icon: TriangleAlert,
        color: "text-warning",
        name: t("issue.risk-level.moderate-risk"),
      };
    case RiskLevel.HIGH:
      return {
        icon: OctagonAlert,
        color: "text-error",
        name: t("issue.risk-level.high-risk"),
      };
    default:
      return null;
  }
}

export function IssueRisk({
  riskLevel,
  presentation,
  title,
}: {
  riskLevel: RiskLevel;
  presentation: "list" | "approval" | "review";
  title?: string;
}) {
  const { t } = useTranslation();
  const level = riskPresentation(riskLevel, t);
  if (!level || (presentation === "list" && riskLevel === RiskLevel.LOW))
    return null;
  const { icon: Icon, color, name } = level;

  if (presentation === "review") {
    return (
      <span className="inline-flex items-center gap-1 rounded-xs border px-1.5 py-0.5 text-xs font-medium text-control">
        <Icon aria-hidden="true" size={14} className={color} />
        {name}
      </span>
    );
  }
  return (
    <Tooltip
      content={
        <>
          {name}
          {title && <div>{title}</div>}
        </>
      }
    >
      <span
        role="img"
        aria-label={title ? `${name}. ${title}` : name}
        className="inline-flex shrink-0"
      >
        <Icon aria-hidden="true" size={16} className={color} />
      </span>
    </Tooltip>
  );
}
