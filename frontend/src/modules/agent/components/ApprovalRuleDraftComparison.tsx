import { isEqual } from "lodash-es";
import { ChevronRight } from "lucide-react";
import { useTranslation } from "react-i18next";
import { approvalSourceText } from "@/components/CustomApproval/utils";
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import {
  ExprType,
  operatorDisplayLabel,
  type SimpleExpr,
} from "@/modules/cel/types";
import { useAppStore } from "@/stores/app";
import { displayRoleTitle } from "@/utils";
import { CEL_ATTRIBUTE_RESOURCE_ENVIRONMENT_ID } from "@/utils/cel-attributes";
import type { ApprovalRuleEditorSnapshot } from "../logic/approvalPageContext";
import type { ApprovalRuleDraft } from "../logic/approvalRuleDraft";

type Field = "title" | "description" | "condition" | "steps";

// CEL conversion unwraps single conditions and flattens adjacent ANDs or ORs.
function comparisonShape(expr: SimpleExpr): SimpleExpr {
  if (expr.type !== ExprType.ConditionGroup) return expr;
  if (expr.args.length === 1) return comparisonShape(expr.args[0]);
  const args = expr.args.flatMap((child) => {
    const item = comparisonShape(child);
    return item.type === ExprType.ConditionGroup &&
      item.operator === expr.operator
      ? item.args
      : [item];
  });
  return { ...expr, args };
}

export function changedApprovalFields(
  current: ApprovalRuleEditorSnapshot,
  draft: ApprovalRuleDraft
): Field[] {
  const fields: Field[] = [];
  if (current.title !== draft.title) fields.push("title");
  if (current.description !== draft.description) fields.push("description");
  const condition = comparisonShape(current.condition);
  const sameRaw =
    condition.type === ExprType.RawString &&
    condition.content.trim() === draft.condition.trim();
  if (
    !current.conditionComplete ||
    (!sameRaw && !isEqual(condition, comparisonShape(draft.conditionExpr)))
  )
    fields.push("condition");
  if (
    current.noApprovalRequired !== draft.noApprovalRequired ||
    !isEqual(current.roles, draft.roles)
  )
    fields.push("steps");
  return fields;
}

// Match occurrences in flow order first. A moved role still counts as
// present, but a second occurrence needs its own match.
function unmatchedSteps(roles: string[], other: string[]) {
  const unmatched = new Set(roles.keys());
  let next = 0;
  for (const role of other) {
    const index = roles.indexOf(role, next);
    if (index >= 0) {
      unmatched.delete(index);
      next = index + 1;
    } else {
      const moved = [...unmatched].find((i) => roles[i] === role);
      if (moved !== undefined) unmatched.delete(moved);
    }
  }
  return unmatched;
}

// Only summarize an entire, positive environment constraint. A clause in
// a group is not evidence that the whole rule applies to that environment.
function environmentScope(expr: SimpleExpr): string | null | undefined {
  if (expr.type === ExprType.ConditionGroup && expr.args.length === 1)
    return environmentScope(expr.args[0]);
  if (expr.type === ExprType.RawString && expr.content.trim() === "true")
    return null;
  if (
    expr.type === ExprType.Condition &&
    expr.operator === "_==_" &&
    expr.args[0] === CEL_ATTRIBUTE_RESOURCE_ENVIRONMENT_ID &&
    typeof expr.args[1] === "string"
  )
    return expr.args[1];
  return undefined;
}

// The form holds selector values, not necessarily the saved CEL string.
function selectorText(expr: SimpleExpr): string {
  if (expr.type === ExprType.RawString) return expr.content;
  if (expr.type === ExprType.ConditionGroup) {
    if (expr.args.length === 1) return selectorText(expr.args[0]);
    const join = ` ${operatorDisplayLabel(expr.operator)} `;
    return expr.args.map((arg) => `(${selectorText(arg)})`).join(join);
  }
  return [
    expr.args[0],
    expr.operator === "_==_" ? "==" : operatorDisplayLabel(expr.operator),
    JSON.stringify(expr.args[1]),
  ]
    .join(" ")
    .trim();
}

export function ApprovalRuleDraftComparison({
  current,
  draft,
  fields,
}: {
  current: ApprovalRuleEditorSnapshot;
  draft: ApprovalRuleDraft;
  fields: Field[];
}) {
  const { t } = useTranslation();
  const environments = useAppStore((state) => state.environmentList);
  const before = current.conditionComplete
    ? environmentScope(current.condition)
    : undefined;
  const after = environmentScope(draft.conditionExpr);
  const showEnvironment =
    fields.includes("condition") &&
    before !== undefined &&
    after !== undefined &&
    before !== after;
  const environmentTitle = (id: string | null | undefined) =>
    id === null
      ? t("common.all")
      : environments.find((env) => env.id === id)?.title || id;
  const roleTitles = new Map(
    [...current.roles, ...draft.roles].map((role) => [
      role,
      displayRoleTitle(role) || role,
    ])
  );
  const labels = {
    title: t("common.title"),
    description: t("common.description"),
    condition: showEnvironment
      ? t("common.environment")
      : t("cel.condition.self"),
    steps: t("agent.approval-rule-draft.steps"),
  };
  const condition = (proposed: boolean) => (
    <code className="block max-h-32 overflow-y-auto whitespace-pre-wrap wrap-anywhere">
      {proposed
        ? draft.condition
        : current.conditionComplete
          ? selectorText(current.condition)
          : t("agent.approval-rule-draft.incomplete")}
    </code>
  );
  const value = (field: Field, proposed: boolean) => {
    const rule = proposed ? draft : current;
    if (field === "steps") {
      if (rule.noApprovalRequired)
        return t("agent.approval-rule-draft.no-approval-title");
      if (!rule.roles.length) return t("common.empty");
      const changed = unmatchedSteps(
        rule.roles,
        (proposed ? current : draft).roles
      );
      return (
        <ol className="flex list-decimal flex-col gap-1 pl-4">
          {rule.roles.map((role, index) => {
            const title = roleTitles.get(role);
            const ambiguous = [...roleTitles].some(
              ([id, name]) => id !== role && name === title
            );
            return (
              <li key={index}>
                {!changed.has(index) ? (
                  title
                ) : proposed ? (
                  <ins className="bg-success/10 text-success-hover no-underline">
                    {title}
                  </ins>
                ) : (
                  <del className="bg-error/10 text-error-hover">{title}</del>
                )}
                {ambiguous && (
                  <span className="block text-control-light">{role}</span>
                )}
              </li>
            );
          })}
        </ol>
      );
    }
    if (field === "condition") {
      if (!showEnvironment) return condition(proposed);
      const id = proposed ? after : before;
      const title = environmentTitle(id);
      const label =
        id !== null && environmentTitle(before) === environmentTitle(after)
          ? `${title} (${id})`
          : title;
      return proposed ? (
        <ins className="bg-success/10 text-success-hover no-underline">
          {label}
        </ins>
      ) : (
        label
      );
    }
    return rule[field] || t("common.empty");
  };
  const currentLabel = t("agent.approval-rule-draft.current-form");
  const proposedLabel = t("agent.approval-rule-draft.proposed");
  return (
    <>
      <div className="min-w-0 max-w-full wrap-anywhere">
        <p className="font-semibold">{current.title}</p>
        <p className="text-xs text-control-light">
          {approvalSourceText(draft.source)} ·{" "}
          {t("agent.approval-rule-draft.changes", { count: fields.length })}
        </p>
      </div>
      <div className="@container w-full min-w-0 overflow-hidden rounded-sm border border-block-border bg-background">
        <Table className="table-fixed text-xs wrap-anywhere @max-sm:block">
          <TableHeader className="bg-control-bg/50 @max-sm:block">
            <TableRow className="@max-sm:grid @max-sm:grid-cols-2">
              <TableHead scope="col" className="w-2/7 px-2 @max-sm:sr-only">
                {t("agent.approval-rule-draft.field")}
              </TableHead>
              <TableHead scope="col" className="px-2">
                {currentLabel}
              </TableHead>
              <TableHead scope="col" className="px-2">
                {proposedLabel}
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody striped={false} className="@max-sm:block">
            {fields.map((field) => (
              <TableRow
                key={field}
                className="@max-sm:grid @max-sm:grid-cols-2"
              >
                <TableHead
                  scope="row"
                  className="p-2 align-top @max-sm:col-span-2 @max-sm:h-auto @max-sm:pb-0"
                >
                  {labels[field]}
                </TableHead>
                <TableCell className="p-2 align-top text-xs whitespace-pre-wrap @max-sm:pt-1">
                  {value(field, false)}
                </TableCell>
                <TableCell className="p-2 align-top text-xs whitespace-pre-wrap @max-sm:pt-1">
                  {value(field, true)}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      {showEnvironment && (
        <Collapsible className="w-full min-w-0 gap-1 text-xs">
          <CollapsibleTrigger className="group font-medium text-control">
            <ChevronRight className="size-3.5 shrink-0 group-aria-expanded:rotate-90" />
            {t("agent.approval-rule-draft.expressions")}
          </CollapsibleTrigger>
          <CollapsiblePanel>
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-2">
              <dt className="text-control-light">{currentLabel}</dt>
              <dd>{condition(false)}</dd>
              <dt className="text-control-light">{proposedLabel}</dt>
              <dd>{condition(true)}</dd>
            </dl>
          </CollapsiblePanel>
        </Collapsible>
      )}
    </>
  );
}
