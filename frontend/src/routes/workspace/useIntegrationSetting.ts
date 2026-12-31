import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useState } from "react";
import { useAppStore } from "@/stores/app";
import { Setting_SettingName } from "@/types/proto-es/v1/setting_service_pb";

export function useIntegrationSetting(
  name: Setting_SettingName.APP_IM | Setting_SettingName.EXPORT
) {
  const setting = useAppStore((state) => state.getSettingByName(name));
  const [attempt, setAttempt] = useState(0);
  const [status, setStatus] = useState<"loading" | "settled" | "missing">(
    "loading"
  );

  useEffect(() => {
    let current = true;
    void useAppStore
      .getState()
      .getOrFetchSettingByName(name, { byCaller: true })
      .then(
        () => {
          if (current) setStatus("settled");
        },
        (error) => {
          if (!current) return;
          // EXPORT is created on first use. APP_IM is provisioned with the workspace.
          const missing =
            name === Setting_SettingName.EXPORT &&
            error instanceof ConnectError &&
            error.code === Code.NotFound;
          setStatus(missing ? "missing" : "settled");
        }
      );
    return () => {
      current = false;
    };
  }, [name, attempt]);

  return {
    payload: setting?.value?.value,
    loading: status === "loading",
    missing: status === "missing",
    retry: () => {
      setStatus("loading");
      setAttempt((n) => n + 1);
    },
  };
}
