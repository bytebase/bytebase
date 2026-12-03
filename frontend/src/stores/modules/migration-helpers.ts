import { unknownUser } from "@/types";
import type { User } from "@/types/proto-es/v1/user_service_pb";
import { appStoreUtilBridge } from "@/utils/app-store-bridge";

// Non-hook helpers that read the app store (the single source of truth) via
// the util bridge.

export const getCurrentUserV1 = (): User => {
  return appStoreUtilBridge()?.currentUser() ?? unknownUser();
};
