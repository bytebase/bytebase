import { useAppStore } from "@/stores/app";
import type { WorkspaceSlice } from "@/stores/app/types";
import { matchesMask, saveAndVerify } from "@/utils/settingsSave";

export class FieldError extends Error {
  constructor(
    name: string,
    readonly inputId: string
  ) {
    super(name);
  }
}
export type SavedField = (name: string) => void;

export async function saveProfile(
  request: Parameters<WorkspaceSlice["updateWorkspaceProfile"]>[0]
) {
  const app = useAppStore.getState();
  await saveAndVerify(
    async () => {
      await app.updateWorkspaceProfile(request);
      return true;
    },
    async () => {
      const profile = await app.loadWorkspaceProfile(true, { byCaller: true });
      if (!profile) return undefined;
      const paths = request.updateMask.paths.map((path) =>
        path.replace(/^value\.workspace_profile\./, "")
      );
      const confirmed = matchesMask(profile, request.payload, paths);
      if (confirmed) {
        await app.fetchServerInfo({ byCaller: true }).catch(() => undefined);
      }
      return confirmed ? true : undefined;
    }
  );
}

/**
 * Handle exposed by each setting section via useImperativeHandle.
 * The parent GeneralPage calls these methods to coordinate save/cancel.
 */
export interface SectionHandle {
  isDirty: () => boolean;
  revert: () => void;
  isPending?: () => boolean;
  isInvalid?: () => boolean;
  revealErrors?: () => void;
  update: (onSaved?: SavedField) => Promise<void>;
}
