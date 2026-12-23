import type { PlanDetailSliceCreator, SelectionSlice } from "./types";

export const createSelectionSlice: PlanDetailSliceCreator<SelectionSlice> = (
  set
) => ({
  displayedSpecId: undefined,
  setDisplayedSpecId: (displayedSpecId) => set({ displayedSpecId }),
});
