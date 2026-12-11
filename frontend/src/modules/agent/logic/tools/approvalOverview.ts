import { create } from "@bufbuild/protobuf";
import { createContextValues } from "@connectrpc/connect";
import {
  projectServiceClientConnect,
  settingServiceClientConnect,
} from "@/api";
import { silentContextKey } from "@/api/context-key";
import { State } from "@/types/proto-es/v1/common_pb";
import { GetProjectRequestSchema } from "@/types/proto-es/v1/project_service_pb";
import {
  GetSettingRequestSchema,
  WorkspaceApprovalSetting_Rule_Source as Source,
  type WorkspaceApprovalSetting_Rule,
} from "@/types/proto-es/v1/setting_service_pb";
import { agentApiErrorResult } from "../apiResponse";

const SETTING_NAME = "settings/WORKSPACE_APPROVAL";
const MAX_RULES = 50;
const MAX_STEPS = 20;
const MAX_ROLE_NAME = 200;
const MAX_CONDITION = 2000;
const MAX_TEXT = 500;

function checkConfigurationHealth(rules: WorkspaceApprovalSetting_Rule[]) {
  const findings: {
    kind: "empty_condition" | "shadowed_by_catch_all" | "duplicate_condition";
    rulePosition: number;
    earlierRulePosition?: number;
  }[] = [];
  const catchAllPositions = new Map<Source, number>();
  const conditionPositions = new Map<Source, Map<string, number>>();
  let checkedRules = 0;

  for (const [index, rule] of rules.slice(0, MAX_RULES).entries()) {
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

function summarizeRule(rule: WorkspaceApprovalSetting_Rule, index: number) {
  const condition = rule.condition?.expression ?? "";
  const flow = rule.template?.flow;
  const omittedRolePositions = (flow?.roles ?? [])
    .slice(0, MAX_STEPS)
    .flatMap((role, position) =>
      role.length > MAX_ROLE_NAME ? [position + 1] : []
    );
  return {
    position: index + 1,
    source: Source[rule.source] ?? "UNKNOWN",
    title: (rule.template?.title ?? "").slice(0, MAX_TEXT),
    description: (rule.template?.description ?? "").slice(0, MAX_TEXT),
    condition: condition.slice(0, MAX_CONDITION),
    conditionTruncated: condition.length > MAX_CONDITION,
    conditionBehavior: !condition
      ? "skipped"
      : condition === "true"
        ? "catch-all"
        : "conditional",
    flow: flow
      ? {
          status: "available",
          roles: flow.roles
            .slice(0, MAX_STEPS)
            .filter((role) => role.length <= MAX_ROLE_NAME),
          totalSteps: flow.roles.length,
          partial:
            flow.roles.length > MAX_STEPS || omittedRolePositions.length > 0,
          omittedRolePositions,
          noApprovalRequired: flow.roles.length === 0,
        }
      : { status: "unavailable" },
  };
}

function unavailable(
  error?: unknown,
  fallback = "Approval configuration is unavailable."
) {
  return {
    status: "unavailable" as const,
    ...(error === undefined
      ? {}
      : JSON.parse(agentApiErrorResult(undefined, error, fallback))),
  };
}

export function createApprovalOverviewTool({
  projectName,
  isCurrent = () => true,
}: {
  projectName?: string;
  isCurrent?: () => boolean;
}) {
  return async (): Promise<string> => {
    if (
      projectName !== undefined &&
      !/^projects\/(?!-$)[A-Za-z0-9_-]+$/.test(projectName)
    ) {
      return JSON.stringify({
        error: "Select one canonical Project for approval settings.",
      });
    }
    const stale = () =>
      JSON.stringify({
        error:
          "The approval explanation scope changed. Ask again in the current chat.",
      });
    if (!isCurrent()) return stale();
    const options = {
      contextValues: createContextValues().set(silentContextKey, true),
    };
    const [settingResult, projectResult] = await Promise.allSettled([
      settingServiceClientConnect.getSetting(
        create(GetSettingRequestSchema, { name: SETTING_NAME }),
        options
      ),
      projectName
        ? projectServiceClientConnect.getProject(
            create(GetProjectRequestSchema, { name: projectName }),
            options
          )
        : Promise.resolve(undefined),
    ]);
    if (!isCurrent()) return stale();
    const setting =
      settingResult.status === "fulfilled" ? settingResult.value : undefined;
    const value = setting?.value?.value;
    const rules =
      setting?.name === SETTING_NAME && value?.case === "workspaceApproval"
        ? value.value.rules
        : undefined;
    const policy = rules
      ? {
          status: "available",
          provenance: "saved",
          totalRules: rules.length,
          partial:
            rules.length > MAX_RULES ||
            rules.some(
              (rule) =>
                (rule.condition?.expression.length ?? 0) > MAX_CONDITION ||
                (rule.template?.flow?.roles.length ?? 0) > MAX_STEPS ||
                rule.template?.flow?.roles.some(
                  (role) => role.length > MAX_ROLE_NAME
                ) ||
                (rule.template?.title.length ?? 0) > MAX_TEXT ||
                (rule.template?.description.length ?? 0) > MAX_TEXT
            ),
          rules: rules.slice(0, MAX_RULES).map(summarizeRule),
          healthCheck: checkConfigurationHealth(rules),
        }
      : unavailable(
          settingResult.status === "rejected" ? settingResult.reason : undefined
        );
    const project =
      projectResult.status === "fulfilled" ? projectResult.value : undefined;
    const projectFacet = !projectName
      ? { status: "not_selected" }
      : project?.name === projectName && project.state === State.ACTIVE
        ? {
            status: "available",
            name: project.name,
            requireIssueApproval: project.requireIssueApproval,
            requirePlanCheckNoError: project.requirePlanCheckNoError,
            allowSelfApproval: project.allowSelfApproval,
            allowLastPlanEditorApproval: project.allowLastPlanEditorApproval,
            enforceSqlReview: project.enforceSqlReview,
          }
        : unavailable(
            projectResult.status === "rejected"
              ? projectResult.reason
              : undefined,
            "Project approval settings are unavailable."
          );
    return JSON.stringify({
      observedAt: new Date().toISOString(),
      evaluation: {
        sourceSpecificBeforeFallback: true,
        firstMatchWinsWithinSource: true,
        multiTargetMatching: "any-target",
        emptyCondition: "skipped",
        catchAllCondition: "true",
        fallbackFactors: ["resource.project_id"],
        reviewerSequence: "roles-in-order-not-quorum",
        matchedRule: "not_evaluated",
        rewritesCurrentIssueFindings: false,
      },
      policy,
      project: projectFacet,
    });
  };
}
