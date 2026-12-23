import { SQL_EDITOR_HOME_MODULE } from "@/app/router/handles";

export const SQL_EDITOR_LANDING_QUERY_KEY = "home";
export const SQL_EDITOR_TAB_QUERY_KEY = "tab";

export function isSqlEditorWorkspaceLandingRoute(route: {
  name?: string;
  query: Record<string, unknown>;
}) {
  return (
    route.name === SQL_EDITOR_HOME_MODULE &&
    !(typeof route.query.project === "string" && route.query.project.trim()) &&
    !(
      typeof route.query[SQL_EDITOR_TAB_QUERY_KEY] === "string" &&
      String(route.query[SQL_EDITOR_TAB_QUERY_KEY]).trim()
    )
  );
}
