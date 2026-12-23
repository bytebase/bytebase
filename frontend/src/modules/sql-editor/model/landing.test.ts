import { describe, expect, test } from "vitest";
import { isSqlEditorWorkspaceLandingRoute } from "./landing";

describe("isSqlEditorWorkspaceLandingRoute", () => {
  test.each([{}, { home: "1" }, { project: "" }, { project: "  " }])(
    "recognizes an explicit workspace destination with query %j",
    (query) => {
      expect(
        isSqlEditorWorkspaceLandingRoute({ name: "sql-editor.home", query })
      ).toBe(true);
    }
  );

  test("preserves the legacy explicit project query", () => {
    expect(
      isSqlEditorWorkspaceLandingRoute({
        name: "sql-editor.home",
        query: { project: "sample" },
      })
    ).toBe(false);
  });

  test("keeps an explicitly selected local worksheet outside workspace Home", () => {
    expect(
      isSqlEditorWorkspaceLandingRoute({
        name: "sql-editor.home",
        query: { tab: "local-draft" },
      })
    ).toBe(false);
  });

  test.each([
    "sql-editor.project",
    "sql-editor.database",
    "sql-editor.saved-query",
    undefined,
  ])("does not treat %s as workspace Home", (name) => {
    expect(isSqlEditorWorkspaceLandingRoute({ name, query: {} })).toBe(false);
  });
});
