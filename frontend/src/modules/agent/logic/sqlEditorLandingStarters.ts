export type SqlEditorLandingStarterId =
  | "databases"
  | "recent-queries"
  | "projects";

export const SQL_EDITOR_LANDING_STARTER_KEYS = {
  databases: "agent.sql-editor-landing-starters.databases",
  "recent-queries": "agent.sql-editor-landing-starters.recent-queries",
  projects: "agent.sql-editor-landing-starters.projects",
} as const satisfies Record<SqlEditorLandingStarterId, string>;

export const SQL_EDITOR_LANDING_STARTER_PROMPT_KEYS = {
  databases: "agent.sql-editor-landing-starters.prompts.databases",
  "recent-queries": "agent.sql-editor-landing-starters.prompts.recent-queries",
  projects: "agent.sql-editor-landing-starters.prompts.projects",
} as const satisfies Record<SqlEditorLandingStarterId, string>;

export function getSqlEditorLandingStarterIds(
  project?: string
): SqlEditorLandingStarterId[] {
  return project ? ["databases", "recent-queries"] : ["projects"];
}
