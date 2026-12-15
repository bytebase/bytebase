import {
  WorkspaceApprovalSetting_Rule_Source as Source,
  type WorkspaceApprovalSetting_Rule,
} from "@/types/proto-es/v1/setting_service_pb";

export const MAX_APPROVAL_HEALTH_RULES = 50;
const MAX_RULE_TITLE = 500;

export interface ApprovalRuleHealthFinding {
  kind: "empty_condition" | "shadowed_by_catch_all" | "duplicate_condition";
  rulePosition: number;
  earlierRulePosition?: number;
}

export interface ApprovalRuleDraftHealthWarning
  extends ApprovalRuleHealthFinding {
  ruleTitle: string;
  earlierRuleTitle?: string;
}

export interface ApprovalRuleDraftHealthCheck {
  warnings: ApprovalRuleDraftHealthWarning[];
  checkedRules: number;
  partial: boolean;
  candidateChecked: boolean;
}

export function checkApprovalConfigurationHealth(
  rules: readonly WorkspaceApprovalSetting_Rule[]
) {
  const findings: ApprovalRuleHealthFinding[] = [];
  const catchAllPositions = new Map<Source, number>();
  const conditionPositions = new Map<Source, Map<string, number>>();
  let checkedRules = 0;

  for (const [index, rule] of rules
    .slice(0, MAX_APPROVAL_HEALTH_RULES)
    .entries()) {
    if (Source[rule.source] === undefined) continue;
    checkedRules++;
    const rulePosition = index + 1;
    const condition = rule.condition?.expression ?? "";
    if (condition === "") {
      findings.push({ kind: "empty_condition", rulePosition });
      continue;
    }

    const catchAllPosition = catchAllPositions.get(rule.source);
    const earlierRulePosition = conditionPositions
      .get(rule.source)
      ?.get(condition);
    if (catchAllPosition !== undefined) {
      findings.push({
        kind: "shadowed_by_catch_all",
        rulePosition,
        earlierRulePosition: catchAllPosition,
      });
    } else if (earlierRulePosition !== undefined) {
      findings.push({
        kind: "duplicate_condition",
        rulePosition,
        earlierRulePosition,
      });
    } else {
      const positions =
        conditionPositions.get(rule.source) ?? new Map<string, number>();
      positions.set(condition, rulePosition);
      conditionPositions.set(rule.source, positions);
      if (condition === "true")
        catchAllPositions.set(rule.source, rulePosition);
    }
  }

  return {
    checks: ["empty_condition", "shadowed_by_catch_all", "duplicate_condition"],
    checkedRules,
    partial: checkedRules < rules.length,
    findings,
  };
}

export function getApprovalRuleDraftHealthCheck(
  before: readonly WorkspaceApprovalSetting_Rule[],
  proposed: readonly WorkspaceApprovalSetting_Rule[],
  ruleIndex: number
): ApprovalRuleDraftHealthCheck {
  const baselineHealth = checkApprovalConfigurationHealth(before);
  const proposedHealth = checkApprovalConfigurationHealth(proposed);
  const emptyPositions = new Set<number>();
  const blockedPositions = new Set<number>();
  for (const finding of baselineHealth.findings) {
    if (finding.kind === "empty_condition") {
      emptyPositions.add(finding.rulePosition);
    } else {
      blockedPositions.add(finding.rulePosition);
    }
  }
  const warnings = proposedHealth.findings
    .filter((finding) =>
      finding.kind === "empty_condition"
        ? !emptyPositions.has(finding.rulePosition)
        : !blockedPositions.has(finding.rulePosition)
    )
    .map((finding) => ({
      ...finding,
      ruleTitle: (
        proposed[finding.rulePosition - 1].template?.title ?? ""
      ).slice(0, MAX_RULE_TITLE),
      ...(finding.earlierRulePosition === undefined
        ? {}
        : {
            earlierRuleTitle: (
              proposed[finding.earlierRulePosition - 1].template?.title ?? ""
            ).slice(0, MAX_RULE_TITLE),
          }),
    }));
  const candidate = proposed[ruleIndex];
  const candidateChecked =
    Number.isInteger(ruleIndex) &&
    ruleIndex >= 0 &&
    ruleIndex < MAX_APPROVAL_HEALTH_RULES &&
    candidate !== undefined &&
    Source[candidate.source] !== undefined;

  return {
    warnings,
    checkedRules: proposedHealth.checkedRules,
    partial:
      baselineHealth.partial || proposedHealth.partial || !candidateChecked,
    candidateChecked,
  };
}
