import { create, toJson } from "@bufbuild/protobuf";
import { Code, createContextValues } from "@connectrpc/connect";
import { isEqual } from "lodash-es";
import { celServiceClientConnect } from "@/api";
import { ignoredCodesContextKey, silentContextKey } from "@/api/context-key";
import { getApprovalFactorList } from "@/components/CustomApproval/utils";
import { buildCELExpr } from "@/modules/cel/logic/build";
import { resolveCELExpr, wrapAsGroup } from "@/modules/cel/logic/resolve";
import { canRenderAsSelector } from "@/modules/cel/logic/selector";
import { validateSimpleExpr } from "@/modules/cel/logic/validate";
import { type ConditionGroupExpr, ExprType } from "@/modules/cel/types";
import {
  type Expr,
  ExprSchema,
} from "@/types/proto-es/google/api/expr/v1alpha1/syntax_pb";
import {
  BatchDeparseRequestSchema,
  BatchParseRequestSchema,
} from "@/types/proto-es/v1/cel_service_pb";
import type { WorkspaceApprovalSetting_Rule_Source } from "@/types/proto-es/v1/setting_service_pb";
import { getMaskingDraftCELShape } from "./maskingDraftCEL";

export function createApprovalDraftCELConverters(check: () => void) {
  const options = {
    contextValues: createContextValues()
      .set(silentContextKey, true)
      .set(ignoredCodesContextKey, [Code.Unauthenticated]),
  };
  const read = async <T>(run: () => Promise<T>): Promise<T> => {
    check();
    const result = await run();
    check();
    return result;
  };
  const parse = async (expressions: string[]): Promise<Expr[]> => {
    const response = await read(() =>
      celServiceClientConnect.batchParse(
        create(BatchParseRequestSchema, { expressions }),
        options
      )
    );
    if (
      response.expressions.length !== expressions.length ||
      response.expressions.some((expression) => !expression.exprKind.case)
    )
      throw new Error("The approval rule condition could not be parsed.");
    return response.expressions;
  };
  const deparse = async (expressions: Expr[]): Promise<string[]> => {
    const response = await read(() =>
      celServiceClientConnect.batchDeparse(
        create(BatchDeparseRequestSchema, { expressions }),
        options
      )
    );
    if (
      response.expressions.length !== expressions.length ||
      response.expressions.some((expression) => !expression.trim())
    )
      throw new Error("The approval rule condition could not be converted.");
    return response.expressions;
  };
  return {
    parse,
    deparse,
    deparseLosslessly: async (expression: Expr): Promise<string> => {
      const [value] = await deparse([expression]);
      if (value.length > 20_000 || value.includes("\0"))
        throw new Error(
          "The approval rule draft fields are invalid or too long."
        );
      const condition = value.trim();
      const [roundtrip] = await parse([condition]);
      if (
        !isEqual(
          getMaskingDraftCELShape(expression, "rule"),
          getMaskingDraftCELShape(roundtrip, "rule")
        )
      )
        throw new Error(
          "The approval rule condition changed during conversion."
        );
      return condition;
    },
  };
}

export async function resolveSavedApprovalCondition(
  condition: string,
  expression: Expr,
  source: WorkspaceApprovalSetting_Rule_Source
): Promise<ConditionGroupExpr> {
  const resolved = resolveCELExpr(expression);
  const raw = wrapAsGroup({ type: ExprType.RawString, content: condition });
  if (
    !canRenderAsSelector(resolved, getApprovalFactorList(source)) ||
    !validateSimpleExpr(resolved)
  )
    return raw;
  const built = await buildCELExpr(resolved);
  if (!built) return raw;
  try {
    if (
      isEqual(
        getMaskingDraftCELShape(expression, "rule"),
        getMaskingDraftCELShape(built, "rule")
      )
    )
      return wrapAsGroup(resolved);
  } catch {
    // Unsupported saved expressions remain in their original raw form.
  }
  return raw;
}

export function approvalConditionShape(expression: Expr): unknown {
  // CEL expression and struct-entry IDs locate source text, not policy semantics.
  const normalize = (value: unknown): unknown => {
    if (Array.isArray(value)) return value.map(normalize);
    if (value && typeof value === "object")
      return Object.fromEntries(
        Object.entries(value)
          .filter(([key]) => key !== "id")
          .map(([key, item]) => [key, normalize(item)])
      );
    return value;
  };
  return normalize(toJson(ExprSchema, expression));
}
