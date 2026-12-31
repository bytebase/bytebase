import { create } from "@bufbuild/protobuf";
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { Plan_SpecSchema } from "@/types/proto-es/v1/plan_service_pb";
import { SheetSchema } from "@/types/proto-es/v1/sheet_service_pb";
import { IssueDetailStatementSection } from "./IssueDetailStatementSection";

const mocks = vi.hoisted(() => ({ sheet: undefined as unknown }));
vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/hooks/useAppState", () => ({
  useCurrentUser: () => ({ email: "member@example.com" }),
  useReleaseByName: () => undefined,
}));
vi.mock("@/hooks/useProjectByName", () => ({
  useProjectByName: () => ({ name: "projects/example" }),
}));
vi.mock("../context/IssueDetailContext", () => ({
  useIssueDetailContext: () => ({ projectId: "example", readonly: true, setEditing: vi.fn() }),
}));
vi.mock("@/stores/app", () => {
  const state = {
    projectsByName: {},
    fetchRelease: vi.fn(),
    getSheetByName: () => mocks.sheet,
    getOrFetchSheetByName: async () => mocks.sheet,
  };
  return { useAppStore: Object.assign((selector: (value: typeof state) => unknown) => selector(state), { getState: () => state }) };
});
vi.mock("@/components/monaco", () => ({
  ReadonlyMonaco: () => null,
  MonacoEditor: () => null,
  captureEditorViewAnchor: vi.fn(),
  focusEditorAtAnchor: vi.fn(),
}));

afterEach(cleanup);

test("places large-sheet download below the warning in a content-aligned action row", () => {
  const name = `projects/example/sheets/${"a".repeat(64)}`;
  mocks.sheet = create(SheetSchema, { name, content: new TextEncoder().encode("SELECT 1;"), contentSize: 10000000n });
  const spec = create(Plan_SpecSchema, { id: "example", config: { case: "changeDatabaseConfig", value: { sheet: name } } });
  render(<IssueDetailStatementSection forceReadonly spec={spec} />);
  const download = screen.getByRole("button", { name: "common.download" });
  const actions = download.closest('[data-slot="alert-actions"]');
  expect(actions).toHaveClass("mt-3", "justify-start", "gap-2");
  expect(actions?.parentElement).toHaveAttribute("data-slot", "alert-footer");
  expect(screen.getByRole("note")).toContainElement(download);
  expect(screen.getByRole("note")).toHaveTextContent("issue.statement-from-sheet-warning");
  expect(screen.queryByRole("alert")).toBeNull();
  expect(actions).not.toContainElement(screen.getByText("issue.statement-from-sheet-warning"));
  expect(download).toHaveClass("h-auto", "min-h-7", "px-2", "text-xs", "leading-4", "border-control-border", "whitespace-normal", "wrap-anywhere");
});

test("omits the large-sheet warning and its actions for a complete statement", () => {
  const name = `projects/example/sheets/${"b".repeat(64)}`;
  mocks.sheet = create(SheetSchema, { name, content: new TextEncoder().encode("SELECT 1;"), contentSize: 9n });
  const spec = create(Plan_SpecSchema, { id: "example", config: { case: "changeDatabaseConfig", value: { sheet: name } } });
  render(<IssueDetailStatementSection forceReadonly spec={spec} />);
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.queryByRole("note")).toBeNull();
  expect(screen.queryByRole("button", { name: "common.download" })).toBeNull();
});
