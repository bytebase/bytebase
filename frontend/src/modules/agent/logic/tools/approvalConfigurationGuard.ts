import type { PreparedApiCall } from "./callApi";

export const APPROVAL_CONFIGURATION_NATIVE_ONLY =
  "Approval configuration must use a reviewed native new-rule draft and explicit native Create. Generic API or page-action requests cannot replace approval settings.";

// Typed drafts own approval validation; generic confirmation cannot replace native review.
export function isApprovalConfigurationRequest(call: PreparedApiCall): boolean {
  if (call.path !== "/bytebase.v1.SettingService/UpdateSetting") return false;
  try {
    const body: unknown = JSON.parse(call.body);
    if (!body || typeof body !== "object" || Array.isArray(body)) return true;
    const setting = (body as Record<string, unknown>).setting;
    return Boolean(
      setting &&
        typeof setting === "object" &&
        (setting as Record<string, unknown>).name ===
          "settings/WORKSPACE_APPROVAL"
    );
  } catch {
    return true;
  }
}
