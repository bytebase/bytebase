// @vitest-environment node
import { expect, test } from "vitest";
import { isApprovalConfigurationRequest } from "./approvalConfigurationGuard";

test.each([
  {
    method: "UpdateSetting",
    body: '{"setting":{"name":"settings/WORKSPACE_APPROVAL"}}',
    blocked: true,
  },
  {
    method: "UpdateSetting",
    body: '{"setting":{"name":"settings/WORKSPACE_APPROVAL"},"validateOnly":true}',
    blocked: true,
  },
  {
    method: "GetSetting",
    body: '{"name":"settings/WORKSPACE_APPROVAL"}',
    blocked: false,
  },
  {
    method: "UpdateSetting",
    body: '{"setting":{"name":"settings/AI"}}',
    blocked: false,
  },
  { method: "UpdateSetting", body: "not-json", blocked: true },
  { method: "UpdateSetting", body: "[]", blocked: true },
])(
  "generic $method approval boundary for $body",
  ({ method, body, blocked }) => {
    expect(
      isApprovalConfigurationRequest({
        operationId: `bytebase.v1.SettingService.${method}`,
        path: `/bytebase.v1.SettingService/${method}`,
        body,
      })
    ).toBe(blocked);
  }
);

test("uses the actual dispatch path rather than mutable operation labels", () => {
  expect(
    isApprovalConfigurationRequest({
      operationId: "bytebase.v1.SQLService.Query",
      path: "/bytebase.v1.SettingService/UpdateSetting",
      body: '{"setting":{"name":"settings/WORKSPACE_APPROVAL"}}',
    })
  ).toBe(true);
});
