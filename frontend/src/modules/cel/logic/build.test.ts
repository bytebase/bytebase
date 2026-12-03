// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ExprType, type SimpleExpr } from "@/modules/cel";
import { ExprSchema } from "@/types/proto-es/google/api/expr/v1alpha1/syntax_pb";
import {
  CEL_ATTRIBUTE_ISSUE_LABELS,
  CEL_ATTRIBUTE_STATEMENT_TEXT,
} from "@/utils/cel-attributes";
import { buildCELExpr } from "./build";

const mocks = vi.hoisted(() => ({ parse: vi.fn() }));
vi.mock("@/api", () => ({
  celServiceClientConnect: { batchParse: mocks.parse },
}));
beforeEach(() =>
  mocks.parse.mockReset().mockResolvedValue({
    expressions: [
      create(ExprSchema, {
        exprKind: {
          case: "constExpr",
          value: { constantKind: { case: "boolValue", value: true } },
        },
      }),
    ],
  })
);

describe("buildCELExpr", () => {
  it("uses a caller-owned parser for raw CEL without invoking the default client", async () => {
    const expression = create(ExprSchema, {
      exprKind: {
        case: "constExpr",
        value: { constantKind: { case: "boolValue", value: false } },
      },
    });
    const parse = vi.fn(async () => [expression]);
    expect(
      await buildCELExpr({ type: ExprType.RawString, content: "false" }, parse)
    ).toEqual(expression);
    expect(parse).toHaveBeenCalledWith(["false"]);
    expect(mocks.parse).not.toHaveBeenCalled();
  });

  it("propagates a caller-owned parser failure without a default retry", async () => {
    const parse = vi.fn(async () => {
      throw new Error("Owner changed");
    });
    await expect(
      buildCELExpr({ type: ExprType.RawString, content: "true" }, parse)
    ).rejects.toThrow("Owner changed");
    expect(mocks.parse).not.toHaveBeenCalled();
  });

  it("builds label membership as value in issue.labels", async () => {
    const expr: SimpleExpr = {
      type: ExprType.Condition,
      operator: "@contains",
      args: [CEL_ATTRIBUTE_ISSUE_LABELS, "prod"],
    };

    const built = await buildCELExpr(expr);

    expect(built?.exprKind.case).toBe("callExpr");
    if (built?.exprKind.case !== "callExpr") {
      throw new Error("expected callExpr");
    }
    const call = built.exprKind.value;
    expect(call.function).toBe("@in");

    const valueExpr = call.args[0];
    expect(valueExpr.exprKind.case).toBe("constExpr");
    if (valueExpr.exprKind.case !== "constExpr") {
      throw new Error("expected constExpr");
    }
    const constantKind = valueExpr.exprKind.value.constantKind;
    expect(constantKind.case).toBe("stringValue");
    if (constantKind.case !== "stringValue") {
      throw new Error("expected stringValue");
    }
    expect(constantKind.value).toBe("prod");

    const factorExpr = call.args[1];
    expect(factorExpr.exprKind.case).toBe("identExpr");
    if (factorExpr.exprKind.case !== "identExpr") {
      throw new Error("expected identExpr");
    }
    expect(factorExpr.exprKind.value.name).toBe(CEL_ATTRIBUTE_ISSUE_LABELS);
  });

  it("keeps string not contains as a target call", async () => {
    const expr: SimpleExpr = {
      type: ExprType.Condition,
      operator: "@not_contains",
      args: [CEL_ATTRIBUTE_STATEMENT_TEXT, "drop"],
    };

    const built = await buildCELExpr(expr);

    expect(built?.exprKind.case).toBe("callExpr");
    if (built?.exprKind.case !== "callExpr") {
      throw new Error("expected callExpr");
    }
    const negation = built.exprKind.value;
    expect(negation.function).toBe("!_");
    const containsExpr = negation.args[0];
    expect(containsExpr.exprKind.case).toBe("callExpr");
    if (containsExpr.exprKind.case !== "callExpr") {
      throw new Error("expected callExpr");
    }
    const contains = containsExpr.exprKind.value;
    expect(contains.function).toBe("contains");
    expect(contains.target?.exprKind.case).toBe("identExpr");
    if (contains.target?.exprKind.case !== "identExpr") {
      throw new Error("expected identExpr target");
    }
    expect(contains.target.exprKind.value.name).toBe(
      CEL_ATTRIBUTE_STATEMENT_TEXT
    );
  });
});
