import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useReducer, useState } from "react";
import { router } from "@/app/router";
import { WORKSPACE_ROUTE_403, WORKSPACE_ROUTE_404 } from "@/app/router/handles";
import { buildPermissionDeniedRouteQuery } from "@/app/router/permissionDenied";

// Only a completed initial read can reveal the detail view or start polling.
export function useDetailLoad<T>(
  pageKey: string,
  load: () => Promise<T>,
  apply: (result: T) => void
) {
  const [failedKey, setFailedKey] = useState<string>();
  const [attempt, retry] = useReducer((n: number) => n + 1, 0);
  useEffect(() => {
    let canceled = false;
    setFailedKey(undefined);
    void load().then(
      (result) => {
        if (!canceled) apply(result);
      },
      (error: unknown) => {
        if (canceled) return;
        if (error instanceof ConnectError) {
          if (error.code === Code.NotFound) {
            void router.push({ name: WORKSPACE_ROUTE_404 });
            return;
          }
          if (error.code === Code.PermissionDenied) {
            void router.push({
              name: WORKSPACE_ROUTE_403,
              query: buildPermissionDeniedRouteQuery({
                route: router.currentRoute.value,
              }),
            });
            return;
          }
        }
        setFailedKey(pageKey);
      }
    );
    return () => {
      canceled = true;
    };
  }, [pageKey, attempt, load, apply]);
  return failedKey === pageKey ? retry : undefined;
}
