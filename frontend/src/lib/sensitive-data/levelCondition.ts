import {
  type ConditionGroupExpr,
  ExprType,
  type SimpleExpr,
} from "@/modules/cel";
import { CEL_ATTRIBUTE_RESOURCE_TAG_LEVEL } from "@/utils/cel-attributes";

const isLevelFloor = (expr: SimpleExpr) =>
  expr.type === ExprType.Condition &&
  expr.args[0] === CEL_ATTRIBUTE_RESOURCE_TAG_LEVEL &&
  ((expr.operator === "_>_" && expr.args[1] === 0) ||
    (expr.operator === "_>=_" && expr.args[1] === 1));

// Untagged columns have level 0, so an upper bound alone would match them.
// Masking rules bound such comparisons below by level > 0 unless an enclosing
// conjunction already does.
export function excludeUntaggedLevels(
  expr: SimpleExpr,
  floored = false
): SimpleExpr {
  if (expr.type === ExprType.ConditionGroup) {
    const guarded =
      floored || (expr.operator === "_&&_" && expr.args.some(isLevelFloor));
    return {
      ...expr,
      args: expr.args.map(
        (arg) =>
          excludeUntaggedLevels(
            arg,
            guarded
          ) as ConditionGroupExpr["args"][number]
      ),
    };
  }
  if (
    floored ||
    expr.type !== ExprType.Condition ||
    expr.args[0] !== CEL_ATTRIBUTE_RESOURCE_TAG_LEVEL ||
    (expr.operator !== "_<_" && expr.operator !== "_<=_")
  )
    return expr;
  return {
    type: ExprType.ConditionGroup,
    operator: "_&&_",
    args: [
      {
        type: ExprType.Condition,
        operator: "_>_",
        args: [CEL_ATTRIBUTE_RESOURCE_TAG_LEVEL, 0],
      },
      expr,
    ],
  };
}
