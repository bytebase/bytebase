import { create } from "zustand";
import { createQueryHistorySlice } from "./queryHistory";
import { createTreeSlice } from "./tree";
import type { SQLEditorStoreState } from "./types";
import { createUIStateSlice } from "./uiState";
import { createWebTerminalSlice } from "./webTerminal";
import { createSavedQuerySaveSlice } from "./savedQuery";

export type { AsidePanelTab, QueryHistoryFilter } from "./types";
export { selectQueryHistoryEntry } from "./queryHistory";
export {
  MAXIMUM_RESULT_PANEL_SIZE,
  MINIMUM_RESULT_PANEL_SIZE,
} from "./uiState";

export const useSQLEditorStore = create<SQLEditorStoreState>()((...args) => ({
  ...createUIStateSlice(...args),
  ...createQueryHistorySlice(...args),
  ...createTreeSlice(...args),
  ...createWebTerminalSlice(...args),
  ...createSavedQuerySaveSlice(...args),
}));
