import { createContext, useContext } from "react";
import type { AsidePanelTab } from "@/modules/sql-editor/store";

export type OpenSQLEditorSidebar = (
  tab: AsidePanelTab,
  trigger: HTMLElement
) => void;

export const SQLEditorSidebarContext = createContext<OpenSQLEditorSidebar>(
  () => {}
);

export const useOpenSQLEditorSidebar = () =>
  useContext(SQLEditorSidebarContext);
