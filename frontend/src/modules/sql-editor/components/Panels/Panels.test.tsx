import { render, screen } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { Panels } from "./Panels";

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/hooks/useAppDatabaseMetadata", () => ({
  useAppDatabaseMetadata: () => ({ name: "", schemas: [] }),
}));
vi.mock("@/modules/sql-editor/hooks/useSQLEditorState", () => ({
  useConnectionOfCurrentSQLEditorTab: () => ({ database: { name: "" } }),
}));
vi.mock("@/modules/sql-editor/store/tab", () => ({
  useCurrentSQLEditorTab: () => ({ id: "denied" }),
  useSQLEditorTabState: (selector: (state: unknown) => unknown) =>
    selector({ currentTabId: "denied", tabsById: new Map([["denied", { mode: "UNAVAILABLE" }]]) }),
}));
vi.mock("./common/useViewStateNav", () => ({ useViewStateNav: () => ({ setSchema: vi.fn() }) }));
vi.mock("@/modules/sql-editor/components/DatabaseChooser", () => ({ DatabaseChooser: () => null }));
vi.mock("@/modules/sql-editor/components/DataExplorer/DataExplorerPanel", () => ({ DataExplorerPanel: () => null }));
vi.mock("@/modules/sql-editor/components/DiagramPanel", () => ({ DiagramPanel: () => null }));
vi.mock("@/modules/sql-editor/components/ExternalTablesPanel", () => ({ ExternalTablesPanel: () => null }));
vi.mock("@/modules/sql-editor/components/FunctionsPanel", () => ({ FunctionsPanel: () => null }));
vi.mock("@/modules/sql-editor/components/InfoPanel", () => ({ InfoPanel: () => null }));
vi.mock("@/modules/sql-editor/components/PackagesPanel", () => ({ PackagesPanel: () => null }));
vi.mock("@/modules/sql-editor/components/ProceduresPanel", () => ({ ProceduresPanel: () => null }));
vi.mock("@/modules/sql-editor/components/SchemaSelectToolbar", () => ({ SchemaSelectToolbar: () => null }));
vi.mock("@/modules/sql-editor/components/SequencesPanel", () => ({ SequencesPanel: () => null }));
vi.mock("@/modules/sql-editor/components/StandardPanel/StandardPanel", () => ({ StandardPanel: () => null }));
vi.mock("@/modules/sql-editor/components/TablesPanel", () => ({ TablesPanel: () => null }));
vi.mock("@/modules/sql-editor/components/TerminalPanel/TerminalPanel", () => ({ TerminalPanel: () => null }));
vi.mock("@/modules/sql-editor/components/TriggersPanel", () => ({ TriggersPanel: () => null }));
vi.mock("@/modules/sql-editor/components/ViewsPanel", () => ({ ViewsPanel: () => null }));

test("access denial has one shared severity icon", () => {
  render(<Panels />);
  const alert = screen.getByRole("alert");
  expect(alert).toHaveTextContent("database.access-denied");
  expect(alert.querySelectorAll("svg")).toHaveLength(1);
  expect(alert.querySelector("svg")).toHaveClass("lucide-circle-alert");
});
