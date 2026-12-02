import { create } from "@bufbuild/protobuf";
import { useMemo } from "react";
import { useCatalogTags } from "@/hooks/useCatalogTags";
import type {
  ConditionExpr,
  ConditionGroupExpr,
  Factor,
  Operator,
  SimpleExpr,
} from "@/modules/cel";
import { buildCELExpr, ExprType } from "@/modules/cel";
import type { DatabaseResource } from "@/types";
import { ExprSchema } from "@/types/proto-es/google/type/expr_pb";
import {
  type MaskingExemptionPolicy_Exemption,
  MaskingExemptionPolicy_ExemptionSchema,
} from "@/types/proto-es/v1/org_policy_service_pb";
import {
  batchConvertParsedExprToCELString,
  extractDatabaseResourceName,
  getDatabaseNameOptionConfig,
} from "@/utils";
import {
  CEL_ATTRIBUTE_RESOURCE_COLUMN_NAME,
  CEL_ATTRIBUTE_RESOURCE_DATABASE,
  CEL_ATTRIBUTE_RESOURCE_DATABASE_NAME,
  CEL_ATTRIBUTE_RESOURCE_INSTANCE_ID,
  CEL_ATTRIBUTE_RESOURCE_SCHEMA_NAME,
  CEL_ATTRIBUTE_RESOURCE_TABLE_NAME,
  CEL_ATTRIBUTE_RESOURCE_TAG_LEVEL,
  CEL_ATTRIBUTE_RESOURCE_TAG_SEMANTIC_TYPE,
} from "@/utils/cel-attributes";
import type { OptionConfig } from "@/utils/expr";
import { getLevelLabel } from "./catalogTags";
import { getExpressionsForDatabaseResource } from "./utils";

export type MaskingExemptionResourceMode = "ALL" | "EXPRESSION" | "SELECT";

interface BuildMaskingExemptionParams {
  radioValue: MaskingExemptionResourceMode;
  expr: ConditionGroupExpr;
  databaseResources: DatabaseResource[];
  memberList: string[];
  description: string;
  expirationTimestamp?: string;
}

export const buildMaskingExemption = async ({
  radioValue,
  expr,
  databaseResources,
  memberList,
  description,
  expirationTimestamp,
}: BuildMaskingExemptionParams): Promise<MaskingExemptionPolicy_Exemption> => {
  const extraExpressions: string[] = [];
  if (expirationTimestamp) {
    extraExpressions.push(
      `request.time < timestamp("${new Date(expirationTimestamp).toISOString()}")`
    );
  }

  if (radioValue === "EXPRESSION") {
    const parsedExpr = await buildCELExpr(
      rewriteMaskingExemptionDatabaseConditions(expr)
    );
    if (!parsedExpr) {
      throw new Error("Invalid masking exemption expression");
    }

    const [celString] = await batchConvertParsedExprToCELString([parsedExpr]);
    if (celString) {
      extraExpressions.push(`(${celString})`);
    }
  } else {
    const resources = radioValue === "SELECT" ? databaseResources : undefined;
    const resourceExpressions = (
      resources?.map(getExpressionsForDatabaseResource) ?? [[""]]
    ).map((parts) => parts.filter(Boolean).join(" && "));

    let resourceCondition = "";
    const nonEmpty = resourceExpressions.filter(Boolean);
    if (nonEmpty.length === 1) {
      resourceCondition = nonEmpty[0];
    } else if (nonEmpty.length > 1) {
      resourceCondition = nonEmpty
        .map((expression) => `(${expression})`)
        .join(" || ");
    }
    if (resourceCondition) {
      extraExpressions.push(`(${resourceCondition})`);
    }
  }

  return create(MaskingExemptionPolicy_ExemptionSchema, {
    members: memberList,
    condition: create(ExprSchema, {
      description,
      expression:
        extraExpressions.length > 0 ? extraExpressions.join(" && ") : "",
    }),
  });
};

const createDatabaseScopeExpr = (
  databaseFullName: string
): ConditionGroupExpr | undefined => {
  const { database, instanceName, databaseName } =
    extractDatabaseResourceName(databaseFullName);
  if (database !== databaseFullName) {
    return undefined;
  }

  return {
    type: ExprType.ConditionGroup,
    operator: "_&&_",
    args: [
      {
        type: ExprType.Condition,
        operator: "_==_",
        args: [CEL_ATTRIBUTE_RESOURCE_INSTANCE_ID, instanceName],
      },
      {
        type: ExprType.Condition,
        operator: "_==_",
        args: [CEL_ATTRIBUTE_RESOURCE_DATABASE_NAME, databaseName],
      },
    ],
  };
};

const rewriteDatabaseCondition = (condition: ConditionExpr): SimpleExpr => {
  if (condition.args[0] !== CEL_ATTRIBUTE_RESOURCE_DATABASE) {
    return condition;
  }

  const value = condition.args[1];
  let databaseFullNames: string[] | undefined;
  if (condition.operator === "_==_" && typeof value === "string") {
    databaseFullNames = [value];
  } else if (
    condition.operator === "@in" &&
    Array.isArray(value) &&
    value.every((database) => typeof database === "string")
  ) {
    databaseFullNames = value;
  }
  if (!databaseFullNames) {
    return condition;
  }

  const databaseScopes = databaseFullNames.map(createDatabaseScopeExpr);
  if (
    !databaseScopes.every(
      (scope): scope is ConditionGroupExpr => scope !== undefined
    )
  ) {
    return condition;
  }

  return {
    type: ExprType.ConditionGroup,
    operator: "_||_",
    args: databaseScopes,
  };
};

const rewriteDatabaseExpr = (expr: SimpleExpr): SimpleExpr => {
  if (expr.type === ExprType.ConditionGroup) {
    return {
      ...expr,
      args: expr.args.map(rewriteDatabaseExpr),
    };
  }
  if (expr.type === ExprType.Condition) {
    return rewriteDatabaseCondition(expr);
  }
  return expr;
};

// The editor's database picker uses a canonical database resource name, while
// masking-exemption CEL accepts the instance and database-name attributes.
export const rewriteMaskingExemptionDatabaseConditions = (
  expr: ConditionGroupExpr
): ConditionGroupExpr => rewriteDatabaseExpr(expr) as ConditionGroupExpr;

export const getMaskingExemptionSelectorConfig = (): {
  factorList: Factor[];
  factorOperatorOverrideMap: Map<Factor, Operator[]>;
} => ({
  factorList: [
    CEL_ATTRIBUTE_RESOURCE_DATABASE,
    CEL_ATTRIBUTE_RESOURCE_TABLE_NAME,
    CEL_ATTRIBUTE_RESOURCE_SCHEMA_NAME,
    CEL_ATTRIBUTE_RESOURCE_COLUMN_NAME,
    CEL_ATTRIBUTE_RESOURCE_TAG_SEMANTIC_TYPE,
    CEL_ATTRIBUTE_RESOURCE_TAG_LEVEL,
  ],
  factorOperatorOverrideMap: new Map<Factor, Operator[]>([
    [CEL_ATTRIBUTE_RESOURCE_DATABASE, ["_==_", "@in"]],
  ]),
});

export const useMaskingExemptionExprConfig = (
  projectName: string
): {
  factorList: Factor[];
  factorOperatorOverrideMap: Map<Factor, Operator[]>;
  factorOptionConfigMap: Map<Factor, OptionConfig>;
} => {
  const { factorList, factorOperatorOverrideMap } = useMemo(
    getMaskingExemptionSelectorConfig,
    []
  );

  const { semanticTypes, levels } = useCatalogTags();
  const factorOptionConfigMap = useMemo((): Map<Factor, OptionConfig> => {
    return factorList.reduce((map, factor) => {
      if (factor === CEL_ATTRIBUTE_RESOURCE_DATABASE) {
        map.set(factor, getDatabaseNameOptionConfig(projectName));
      } else if (factor === CEL_ATTRIBUTE_RESOURCE_TAG_SEMANTIC_TYPE) {
        map.set(factor, {
          options: semanticTypes.map((type) => ({
            label: `${type.title || type.id} (${type.id})`,
            value: type.id,
          })),
        });
      } else if (factor === CEL_ATTRIBUTE_RESOURCE_TAG_LEVEL) {
        map.set(factor, {
          options: levels.map((level) => ({
            label: getLevelLabel(levels, level.level),
            value: String(level.level),
          })),
        });
      } else {
        map.set(factor, { options: [] });
      }
      return map;
    }, new Map<Factor, OptionConfig>());
  }, [factorList, projectName, semanticTypes, levels]);

  return {
    factorList,
    factorOperatorOverrideMap,
    factorOptionConfigMap,
  };
};
