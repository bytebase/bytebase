// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { beforeEach, expect, test, vi } from "vitest";
import { ExprSchema } from "@/types/proto-es/google/api/expr/v1alpha1/syntax_pb";
import { WorkspaceApprovalSettingSchema } from "@/types/proto-es/v1/setting_service_pb";
import { resolveLocalApprovalConfig } from "./workspaceApprovalSetting";

const mocks = vi.hoisted(() => ({ parse: vi.fn() }));
vi.mock("@/utils", () => ({ batchConvertCELStringToParsedExpr: mocks.parse }));
vi.mock("./role", () => ({ displayRoleTitle: (value: string) => value }));
beforeEach(() => mocks.parse.mockReset().mockResolvedValue([]));

test("a caller-owned parser resolves saved approval CEL without default client reads", async () => {
  const expression = create(ExprSchema, {
    exprKind: {
      case: "constExpr",
      value: { constantKind: { case: "boolValue", value: false } },
    },
  });
  const parse = vi.fn(async () => [expression]);
  const config = await resolveLocalApprovalConfig(
    create(WorkspaceApprovalSettingSchema, {
      rules: [
        { condition: { expression: "false" }, template: { title: "Existing" } },
      ],
    }),
    parse
  );
  expect(parse).toHaveBeenCalledWith(["false"]);
  expect(config.rules[0].conditionExpr?.args).toEqual([
    { type: "RawString", content: "false" },
  ]);
  expect(mocks.parse).not.toHaveBeenCalled();
});

test("ordinary approval configuration reads keep the default parser", async () => {
  await resolveLocalApprovalConfig(
    create(WorkspaceApprovalSettingSchema, {
      rules: [{ condition: { expression: "true" } }],
    })
  );
  expect(mocks.parse).toHaveBeenCalledWith(["true"]);
});
