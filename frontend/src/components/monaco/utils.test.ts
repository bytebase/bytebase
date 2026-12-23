import { expect, test, vi } from "vitest";
import { buildAdviceHoverMessage } from "./utils";

vi.mock("monaco-editor", () => ({ Range: vi.fn() }));
vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));
vi.mock("./sqlFormatter", () => ({ formatSQL: vi.fn() }));

test.each([
  ["ERROR", "--vscode-editorError-foreground"],
  ["WARNING", "--vscode-editorWarning-foreground"],
] as const)(
  "uses the live Monaco %s color and escapes advice text",
  (severity, color) => {
    expect(
      buildAdviceHoverMessage({
        severity,
        source: "sql_review",
        message: "Check [id]",
      })
    ).toBe(
      `<span style="color:var(${color});">[${severity}]</span> sql\\_review\nCheck \\[id\\]`
    );
  }
);
