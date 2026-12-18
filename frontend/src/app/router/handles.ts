// Route-name constants and metadata for the React Router configuration.

import type { Permission } from "@/types/iam";

// --- Workspace ---
export const WORKSPACE_ROOT_MODULE = "workspace.root";
export const WORKSPACE_ROUTE_LANDING = "workspace.landing";
export const WORKSPACE_ROUTE_MY_ISSUES = "workspace.my-issues";
export const DATABASE_ROUTE_DASHBOARD = "workspace.database";
export const INSTANCE_ROUTE_DASHBOARD = "workspace.instance";
export const PROJECT_V1_ROUTE_DASHBOARD = "workspace.project";
export const ENVIRONMENT_V1_ROUTE_DASHBOARD = "workspace.environment";
export const WORKSPACE_ROUTE_SQL_REVIEW = "workspace.sql-review";
export const WORKSPACE_ROUTE_SQL_REVIEW_CREATE = `${WORKSPACE_ROUTE_SQL_REVIEW}.create`;
export const WORKSPACE_ROUTE_SQL_REVIEW_DETAIL = `${WORKSPACE_ROUTE_SQL_REVIEW}.detail`;
export const WORKSPACE_ROUTE_RISK_ASSESSMENT = "workspace.risk-assessment";
export const WORKSPACE_ROUTE_CUSTOM_APPROVAL = "workspace.custom-approval";
export const WORKSPACE_ROUTE_GLOBAL_MASKING = "workspace.global-masking";
export const WORKSPACE_ROUTE_SEMANTIC_TYPES = "workspace.semantic-types";
export const WORKSPACE_ROUTE_DATA_CLASSIFICATION =
  "workspace.data-classification";
export const WORKSPACE_ROUTE_AUDIT_LOG = "workspace.audit-log";
export const WORKSPACE_ROUTE_USERS = "workspace.users";
export const WORKSPACE_ROUTE_SERVICE_ACCOUNTS = "workspace.service-accounts";
export const WORKSPACE_ROUTE_WORKLOAD_IDENTITIES =
  "workspace.workload-identities";
export const WORKSPACE_ROUTE_MEMBERS = "workspace.members";
export const WORKSPACE_ROUTE_GROUPS = "workspace.groups";
export const WORKSPACE_ROUTE_ROLES = "workspace.roles";
export const WORKSPACE_ROUTE_IDENTITY_PROVIDERS =
  "workspace.identity-providers";
export const WORKSPACE_ROUTE_IDENTITY_PROVIDER_DETAIL = `${WORKSPACE_ROUTE_IDENTITY_PROVIDERS}.detail`;
export const WORKSPACE_ROUTE_INTEGRATION = "workspace.integration";
export const WORKSPACE_ROUTE_IM = `${WORKSPACE_ROUTE_INTEGRATION}.im`;
export const WORKSPACE_ROUTE_MCP = `${WORKSPACE_ROUTE_INTEGRATION}.mcp`;
export const WORKSPACE_ROUTE_EXPORT_DESTINATIONS = `${WORKSPACE_ROUTE_INTEGRATION}.export-destinations`;
export const WORKSPACE_ROUTE_403 = "error.403";
export const WORKSPACE_ROUTE_404 = "error.404";

// --- Auth ---
export const AUTH_SIGNIN_MODULE = "auth.signin";
export const AUTH_SIGNUP_MODULE = "auth.signup";
export const AUTH_MFA_MODULE = "auth.mfa";
export const AUTH_PASSWORD_RESET_MODULE = "auth.password.reset";
export const AUTH_PASSWORD_FORGOT_MODULE = "auth.password.forgot";
export const AUTH_OAUTH_CALLBACK_MODULE = "auth.oauth.callback";
export const AUTH_OIDC_CALLBACK_MODULE = "auth.oidc.callback";
export const AUTH_SETUP_MODULE = "auth.setup";
export const AUTH_2FA_SETUP_MODULE = "auth.2fa.setup";
export const OAUTH2_CONSENT_MODULE = "oauth2.consent";

// --- SQL Editor ---
export const SQL_EDITOR_HOME_MODULE = "sql-editor.home";
export const SQL_EDITOR_PROJECT_MODULE = "sql-editor.project";
export const SQL_EDITOR_INSTANCE_MODULE = "sql-editor.instance";
export const SQL_EDITOR_DATABASE_MODULE = "sql-editor.database";
export const SQL_EDITOR_SAVED_QUERY_MODULE = "sql-editor.saved-query";
export const SQL_EDITOR_QUERY_HISTORY_MODULE = "sql-editor.query-history";

// Opening the editor doesn't run SQL. An Access Grant can authorize the query.
export const SQL_EDITOR_REQUIRED_PERMISSIONS: Permission[] = [
  "bb.projects.get",
  "bb.databases.list",
  "bb.projects.getIamPolicy",
];

// --- Settings and account ---
export const SETTING_ROUTE = "setting";
export const SETTING_ROUTE_WORKSPACE = `${SETTING_ROUTE}.workspace`;
export const ACCOUNT_ROUTE = "account";
export const ACCOUNT_ROUTE_TWO_FACTOR = `${ACCOUNT_ROUTE}.two-factor`;
export const SETTING_ROUTE_WORKSPACE_GENERAL = `${SETTING_ROUTE_WORKSPACE}.general`;
export const SETTING_ROUTE_WORKSPACE_SUBSCRIPTION = `${SETTING_ROUTE_WORKSPACE}.subscription`;

// --- Instance ---
export const INSTANCE_ROUTE_CREATE = `${INSTANCE_ROUTE_DASHBOARD}.create`;
export const INSTANCE_ROUTE_DETAIL = `${INSTANCE_ROUTE_DASHBOARD}.detail`;
export const INSTANCE_ROUTE_DATABASE_DETAIL = `${INSTANCE_ROUTE_DASHBOARD}.database.detail`;

// --- Project ---
export const PROJECT_V1_ROUTE_DETAIL = `${PROJECT_V1_ROUTE_DASHBOARD}.detail`;
export const PROJECT_V1_ROUTE_INSTANCES = `${PROJECT_V1_ROUTE_DASHBOARD}.instance`;
export const PROJECT_V1_ROUTE_INSTANCE_CREATE = `${PROJECT_V1_ROUTE_INSTANCES}.create`;
export const PROJECT_V1_ROUTE_INSTANCE_DETAIL = `${PROJECT_V1_ROUTE_INSTANCES}.detail`;
export const PROJECT_V1_ROUTE_DATABASES = `${PROJECT_V1_ROUTE_DASHBOARD}.database`;
export const PROJECT_V1_ROUTE_MASKING_EXEMPTION = `${PROJECT_V1_ROUTE_DASHBOARD}.masking-exemption`;
export const PROJECT_V1_ROUTE_MASKING_EXEMPTION_CREATE = `${PROJECT_V1_ROUTE_DASHBOARD}.masking-exemption.create`;
export const PROJECT_V1_ROUTE_DATABASE_DETAIL = `${PROJECT_V1_ROUTE_DASHBOARD}.database.detail`;
export const PROJECT_V1_ROUTE_DATABASE_CHANGELOG_DETAIL = `${PROJECT_V1_ROUTE_DASHBOARD}.database.changelog.detail`;
export const PROJECT_V1_ROUTE_DATABASE_REVISION_DETAIL = `${PROJECT_V1_ROUTE_DASHBOARD}.database.revision.detail`;
export const PROJECT_V1_ROUTE_DATABASE_GROUPS = `${PROJECT_V1_ROUTE_DASHBOARD}.database-group`;
export const PROJECT_V1_ROUTE_DATABASE_GROUPS_CREATE = `${PROJECT_V1_ROUTE_DASHBOARD}.database-group.create`;
export const PROJECT_V1_ROUTE_DATABASE_GROUP_DETAIL = `${PROJECT_V1_ROUTE_DASHBOARD}.database-group.detail`;
export const PROJECT_V1_ROUTE_ISSUES = `${PROJECT_V1_ROUTE_DASHBOARD}.issue`;
export const PROJECT_V1_ROUTE_ISSUE_DETAIL = `${PROJECT_V1_ROUTE_ISSUES}.detail`;
export const PROJECT_V1_ROUTE_PLANS = `${PROJECT_V1_ROUTE_DASHBOARD}.plan`;
export const PROJECT_V1_ROUTE_PLAN_DETAIL = `${PROJECT_V1_ROUTE_DASHBOARD}.plan.detail`;
export const PROJECT_V1_ROUTE_PLAN_DETAIL_SPECS = `${PROJECT_V1_ROUTE_PLAN_DETAIL}.specs`;
export const PROJECT_V1_ROUTE_PLAN_DETAIL_SPEC_DETAIL = `${PROJECT_V1_ROUTE_PLAN_DETAIL}.spec.detail`;
export const PROJECT_V1_ROUTE_SYNC_SCHEMA = `${PROJECT_V1_ROUTE_DASHBOARD}.sync-schema`;
export const PROJECT_V1_ROUTE_AUDIT_LOGS = `${PROJECT_V1_ROUTE_DASHBOARD}.audit-logs`;
export const PROJECT_V1_ROUTE_WEBHOOKS = `${PROJECT_V1_ROUTE_DASHBOARD}.webhook`;
export const PROJECT_V1_ROUTE_WEBHOOK_CREATE = `${PROJECT_V1_ROUTE_DASHBOARD}.webhook.create`;
export const PROJECT_V1_ROUTE_WEBHOOK_DETAIL = `${PROJECT_V1_ROUTE_DASHBOARD}.webhook.detail`;
export const PROJECT_V1_ROUTE_ACCESS_GRANTS = `${PROJECT_V1_ROUTE_DASHBOARD}.access-grants`;
export const PROJECT_V1_ROUTE_MEMBERS = `${PROJECT_V1_ROUTE_DASHBOARD}.members`;
export const PROJECT_V1_ROUTE_SERVICE_ACCOUNTS = `${PROJECT_V1_ROUTE_DASHBOARD}.service-accounts`;
export const PROJECT_V1_ROUTE_WORKLOAD_IDENTITIES = `${PROJECT_V1_ROUTE_DASHBOARD}.workload-identities`;
export const PROJECT_V1_ROUTE_SETTINGS = `${PROJECT_V1_ROUTE_DASHBOARD}.settings`;
export const PROJECT_V1_ROUTE_RELEASES = `${PROJECT_V1_ROUTE_DASHBOARD}.release`;
export const PROJECT_V1_ROUTE_RELEASE_DETAIL = `${PROJECT_V1_ROUTE_DASHBOARD}.release.detail`;
export const PROJECT_V1_ROUTE_PLAN_ROLLOUT = `${PROJECT_V1_ROUTE_PLAN_DETAIL}.rollout`;
export const PROJECT_V1_ROUTE_PLAN_ROLLOUT_STAGE = `${PROJECT_V1_ROUTE_PLAN_ROLLOUT}.stage`;
export const PROJECT_V1_ROUTE_PLAN_ROLLOUT_TASK = `${PROJECT_V1_ROUTE_PLAN_ROLLOUT_STAGE}.task`;
export const PROJECT_V1_ROUTE_GITOPS = `${PROJECT_V1_ROUTE_DASHBOARD}.gitops`;
export const PROJECT_V1_ROUTE_SQL_REVIEW = `${PROJECT_V1_ROUTE_DASHBOARD}.sql-review`;

// --- Project route helpers ---
export const PLAN_DETAIL_PHASE_CHANGES = "changes";
export const PLAN_DETAIL_PHASE_REVIEW = "review";
export const PLAN_DETAIL_PHASE_DEPLOY = "deploy";

// A route whose path (not its query) owns the plan-detail selection. Kept in
// lockstep with the canonicalization and selection hooks that must agree on
// what a URL means.
export const isPlanDetailResourceRoute = (
  routeName: string | undefined
): boolean =>
  routeName === PROJECT_V1_ROUTE_PLAN_DETAIL_SPECS ||
  routeName === PROJECT_V1_ROUTE_PLAN_DETAIL_SPEC_DETAIL ||
  routeName === PROJECT_V1_ROUTE_PLAN_ROLLOUT ||
  routeName === PROJECT_V1_ROUTE_PLAN_ROLLOUT_STAGE ||
  routeName === PROJECT_V1_ROUTE_PLAN_ROLLOUT_TASK;

export const isPlanDetailPhase = (
  value: unknown
): value is
  | typeof PLAN_DETAIL_PHASE_CHANGES
  | typeof PLAN_DETAIL_PHASE_REVIEW
  | typeof PLAN_DETAIL_PHASE_DEPLOY =>
  value === PLAN_DETAIL_PHASE_CHANGES ||
  value === PLAN_DETAIL_PHASE_REVIEW ||
  value === PLAN_DETAIL_PHASE_DEPLOY;

// Normalize a query value (string | string[] | undefined) to a single string.
export function getRouteQueryString(
  value?: string | string[] | undefined
): string | undefined {
  if (typeof value === "string") return value;
  if (Array.isArray(value)) {
    return typeof value[0] === "string" ? value[0] : undefined;
  }
  return undefined;
}
