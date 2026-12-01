import { describe, expect, test } from "vitest";
import {
  getSqlEditorLandingStarterIds,
  SQL_EDITOR_LANDING_STARTER_KEYS,
  SQL_EDITOR_LANDING_STARTER_PROMPT_KEYS,
} from "./sqlEditorLandingStarters";

describe("getSqlEditorLandingStarterIds", () => {
  test("offers project-confined reads without padding Project Home", () => {
    expect(getSqlEditorLandingStarterIds("projects/orders")).toEqual([
      "databases",
      "recent-queries",
    ]);
  });

  test("offers only project discovery on Workspace Home", () => {
    expect(getSqlEditorLandingStarterIds()).toEqual(["projects"]);
  });

  test.each(["projects/orders", undefined])(
    "provides separate localized labels and actionable prompts for %s",
    (project) => {
      for (const id of getSqlEditorLandingStarterIds(project)) {
        expect(SQL_EDITOR_LANDING_STARTER_KEYS[id]).toBe(
          `agent.sql-editor-landing-starters.${id}`
        );
        expect(SQL_EDITOR_LANDING_STARTER_PROMPT_KEYS[id]).toBe(
          `agent.sql-editor-landing-starters.prompts.${id}`
        );
      }
    }
  );
});
