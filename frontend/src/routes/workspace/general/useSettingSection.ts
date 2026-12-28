import { useAppStore } from "@/stores/app";
import type { WorkspaceSlice } from "@/stores/app/types";
import type { WorkspaceProfileSetting } from "@/types/proto-es/v1/setting_service_pb";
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

// Match mergeWorkspaceProfilePaths: a zero maximum expiration is stored as unset.
function profileFields(payload: Partial<WorkspaceProfileSetting>) {
  const fields = { ...payload };
  for (const key of [
    "maximumRoleExpiration",
    "maximumRequestExpiration",
  ] as const) {
    const duration = fields[key];
    if (duration?.seconds === 0n && duration.nanos === 0)
      fields[key] = undefined;
  }
  return fields;
}

// Mirror NormalizeExternalURL without resolving dot segments or changing path case.
function savedExternalUrl(value: string) {
  const url = value.trim().replace(/\/$/, "");
  const pathStart = url.indexOf("/", url.indexOf("://") + 3);
  const origin = (pathStart < 0 ? url : url.slice(0, pathStart)).toLowerCase();
  const path = pathStart < 0 ? "" : url.slice(pathStart).replace(/\/$/, "");
  return (
    origin.replace(origin.startsWith("https:") ? /:443$/ : /:80$/, "") + path
  );
}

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
      const expected = profileFields(request.payload);
      if (expected.externalUrl)
        expected.externalUrl = savedExternalUrl(expected.externalUrl);
      const confirmed = matchesMask(profileFields(profile), expected, paths);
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
