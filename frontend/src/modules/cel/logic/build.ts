import { create } from "@bufbuild/protobuf";
import { createContextValues } from "@connectrpc/connect";
import { head } from "lodash-es";
import { celServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import type { Expr as CELExpr } from "@/types/proto-es/google/api/expr/v1alpha1/syntax_pb";
import {
  ConstantSchema,
  Expr_CallSchema,
  Expr_CreateListSchema,
  Expr_IdentSchema,
  ExprSchema,
} from "@/types/proto-es/google/api/expr/v1alpha1/syntax_pb";
import { BatchParseRequestSchema } from "@/types/proto-es/v1/cel_service_pb";
import { CEL_ATTRIBUTE_RESOURCE_CLASSIFICATION_LEVEL } from "@/utils/cel-attributes";
import type { ConditionExpr, ConditionGroupExpr, SimpleExpr } from "../types";
import {
  ExprType,
  isCollectionExpr,
  isCompareExpr,
  isConditionExpr,
  isConditionGroupExpr,
  isEqualityExpr,
  isListMembershipExpr,
  isPresenceExpr,
  isRawStringExpr,
  isStringExpr,
} from "../types";

export interface BuildCELExprOptions {
  /**
   * For MaskingRulePolicy, guard `< K` and `<= K` on
   * `resource.classification_level` with `resource.classification_level > 0`
   * so unclassified columns (level 0) are not matched.
   */
  guardClassificationUpperBound?: boolean;
}

const isPositiveClassificationGuard = (expr: SimpleExpr): boolean =>
  isCompareExpr(expr) &&
  expr.args[0] === CEL_ATTRIBUTE_RESOURCE_CLASSIFICATION_LEVEL &&
  typeof expr.args[1] === "number" &&
  ((expr.operator === "_>_" && expr.args[1] >= 0) ||
    (expr.operator === "_>=_" && expr.args[1] >= 1));

const seq = {
  id: 1,
  next() {
    return seq.id++;
  },
};

// Build CEL expr according to simple expr
export const buildCELExpr = async (
  expr: SimpleExpr,
  parseOrOptions?:
    | ((expressions: string[]) => Promise<CELExpr[]>)
    | BuildCELExprOptions
): Promise<CELExpr | undefined> => {
  const parse =
    typeof parseOrOptions === "function" ? parseOrOptions : undefined;
  const options =
    typeof parseOrOptions === "function" ? undefined : parseOrOptions;
  const guardUpperBound = options?.guardClassificationUpperBound === true;

  const convert = async (
    expr: SimpleExpr,
    hasPositiveClassificationGuard = false
  ): Promise<CELExpr | undefined> => {
    if (isConditionGroupExpr(expr)) {
      return convertGroup(expr, hasPositiveClassificationGuard);
    }
    if (isConditionExpr(expr)) {
      return convertCondition(expr, hasPositiveClassificationGuard);
    }
    if (isRawStringExpr(expr)) {
      if (!expr.content) {
        return undefined;
      }
      if (parse) return head(await parse([expr.content]));
      const request = create(BatchParseRequestSchema, {
        expressions: [expr.content],
      });
      const response = await celServiceClientConnect.batchParse(request, {
        contextValues: createContextValues().set(silentContextKey, true),
      });
      return head(response.expressions);
    }
    throw new Error(`unexpected type "${String(expr)}"`);
  };
  const convertCondition = (
    condition: ConditionExpr,
    hasPositiveClassificationGuard: boolean
  ): CELExpr => {
    if (isPresenceExpr(condition)) {
      const [factor] = condition.args;
      return wrapCallExpr("_!=_", [wrapIdentExpr(factor), wrapConstExpr("")]);
    }
    if (isEqualityExpr(condition)) {
      const { operator, args } = condition;
      const [factor, value] = args;
      return wrapCallExpr(operator, [
        wrapIdentExpr(factor),
        wrapConstExpr(value),
      ]);
    }
    if (isCompareExpr(condition)) {
      const { operator, args } = condition;
      const [factor, value] = args;
      const compareCall = wrapCallExpr(operator, [
        wrapIdentExpr(factor),
        wrapConstExpr(value),
      ]);
      if (
        guardUpperBound &&
        !hasPositiveClassificationGuard &&
        factor === CEL_ATTRIBUTE_RESOURCE_CLASSIFICATION_LEVEL &&
        (operator === "_<_" || operator === "_<=_") &&
        typeof value === "number"
      ) {
        return wrapCallExpr("_&&_", [
          wrapCallExpr("_>_", [wrapIdentExpr(factor), wrapConstExpr(0)]),
          compareCall,
        ]);
      }
      return compareCall;
    }
    if (isListMembershipExpr(condition)) {
      const { operator, args } = condition;
      const [factor, value] = args;
      const membership = wrapCallExpr("@in", [
        wrapConstExpr(value),
        wrapIdentExpr(factor),
      ]);
      if (operator === "@not_contains") {
        return wrapCallExpr("!_", [membership]);
      }
      return membership;
    }
    if (isStringExpr(condition)) {
      const { operator, args } = condition;
      const [factor, value] = args;
      if (operator === "@not_contains") {
        return wrapCallExpr("!_", [
          wrapCallExpr(
            "contains",
            [wrapConstExpr(value)],
            wrapIdentExpr(factor)
          ),
        ]);
      }
      return wrapCallExpr(
        operator,
        [wrapConstExpr(value)],
        wrapIdentExpr(factor)
      );
    }
    if (isCollectionExpr(condition)) {
      const { operator, args } = condition;
      const [factor, values] = args;
      if (operator === "@not_in") {
        return wrapCallExpr("!_", [
          wrapCallExpr("@in", [wrapIdentExpr(factor), wrapListExpr(values)]),
        ]);
      }
      return wrapCallExpr(operator, [
        wrapIdentExpr(factor),
        wrapListExpr(values),
      ]);
    }
    throw new Error(`unsupported condition '${JSON.stringify(condition)}'`);
  };
  const convertGroup = async (
    group: ConditionGroupExpr,
    inheritedPositiveGuard: boolean
  ): Promise<CELExpr | undefined> => {
    const { operator, args } = group;
    if (args.length === 0) {
      return undefined;
    }
    const nextPositiveGuard =
      operator === "_&&_"
        ? inheritedPositiveGuard || args.some(isPositiveClassificationGuard)
        : false;
    if (args.length === 1) {
      // A dangled Logical Group should be extracted as single condition
      return await convert(args[0], nextPositiveGuard);
    }
    const [left, ...rest] = args;
    return wrapCallExpr(
      operator,
      [
        await convert(left, nextPositiveGuard),
        await convertGroup(
          {
            type: ExprType.ConditionGroup,
            operator,
            args: rest,
          },
          nextPositiveGuard
        ),
      ].filter(Boolean) as CELExpr[]
    );
  };

  seq.id = 1;
  try {
    return await convert(expr);
  } catch (err) {
    if (parse) throw err;
    console.error(err);
    return undefined;
  }
};

const wrapCELExpr = (object: CELExpr["exprKind"]): CELExpr => {
  return create(ExprSchema, {
    id: BigInt(seq.next()),
    exprKind: object,
  });
};

const wrapConstExpr = (value: number | string | boolean | Date): CELExpr => {
  if (typeof value === "string") {
    return wrapCELExpr({
      case: "constExpr",
      value: create(ConstantSchema, {
        constantKind: {
          case: "stringValue",
          value,
        },
      }),
    });
  }
  if (typeof value === "number") {
    return wrapCELExpr({
      case: "constExpr",
      value: create(ConstantSchema, {
        constantKind: {
          case: "int64Value",
          value: BigInt(value),
        },
      }),
    });
  }
  if (typeof value === "boolean") {
    return wrapCELExpr({
      case: "constExpr",
      value: create(ConstantSchema, {
        constantKind: {
          case: "boolValue",
          value,
        },
      }),
    });
  }
  throw new Error(`unexpected value "${value}"`);
};

const wrapListExpr = (values: string[] | number[]): CELExpr => {
  return wrapCELExpr({
    case: "listExpr",
    value: create(Expr_CreateListSchema, {
      elements: values.map(wrapConstExpr),
    }),
  });
};

const wrapIdentExpr = (name: string): CELExpr => {
  return wrapCELExpr({
    case: "identExpr",
    value: create(Expr_IdentSchema, {
      name,
    }),
  });
};

const wrapCallExpr = (
  operator: string,
  args: CELExpr[],
  target?: CELExpr
): CELExpr => {
  const object = create(Expr_CallSchema, {
    function: operator,
    args,
  });
  if (target) {
    object.target = target;
  }
  return wrapCELExpr({
    case: "callExpr",
    value: object,
  });
};
